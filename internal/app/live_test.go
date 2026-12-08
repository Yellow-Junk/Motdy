package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"motdy/internal/sysinfo"
)

// liveEnv is one user's machine: a config, a template, state on disk, a clock
// and fake commands whose answers the test controls.
type liveEnv struct {
	t        *testing.T
	dir      string
	cfg      string
	now      time.Time
	mu       sync.Mutex
	commands map[string]string // command -> output
	failing  map[string]bool
	ran      []string
	builtins map[string]string // name -> current value
	resolved []string
	out      bytes.Buffer
	errOut   bytes.Buffer
}

func newLiveEnv(t *testing.T, tmpl, config string) *liveEnv {
	t.Helper()
	e := &liveEnv{
		t:        t,
		dir:      t.TempDir(),
		now:      time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC), // a Tuesday
		commands: map[string]string{},
		failing:  map[string]bool{},
		builtins: map[string]string{"MemoryPercent": "10%", "PublicIp": "203.0.113.7"},
	}
	e.cfg = filepath.Join(e.dir, "config.yaml")
	e.write("t.tmpl", tmpl)
	e.configure(config)
	return e
}

func (e *liveEnv) write(name, content string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.dir, name), []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *liveEnv) configure(config string) {
	e.write("config.yaml", "template: "+filepath.Join(e.dir, "t.tmpl")+"\noutput: "+filepath.Join(e.dir, "motd")+"\n"+config)
}

func (e *liveEnv) options() Options {
	e.out.Reset()
	e.errOut.Reset()
	e.ran, e.resolved = nil, nil
	vars := map[string]sysinfo.Variable{}
	for name := range e.builtins {
		vars[name] = sysinfo.Variable{Provider: func() (string, error) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.resolved = append(e.resolved, name)
			return e.builtins[name], nil
		}}
	}
	return Options{
		ConfigPath: e.cfg,
		Stdout:     &e.out,
		Stderr:     &e.errOut,
		NoColor:    true,
		Now:        func() time.Time { return e.now },
		Variables:  vars,
		StateDir:   filepath.Join(e.dir, "state", "reminders"),
		Runner: func(command string) (string, error) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.ran = append(e.ran, command)
			if e.failing[command] {
				return "", errors.New("boom")
			}
			return e.commands[command], nil
		},
		SnapshotDir: filepath.Join(e.dir, "state"),
	}
}

func (e *liveEnv) refresh() {
	e.t.Helper()
	if err := Refresh(e.options()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *liveEnv) show() string {
	e.t.Helper()
	if err := Show(e.options()); err != nil {
		e.t.Fatal(err)
	}
	return e.out.String()
}

const listing = `{{ range reminders }}[{{ .Name }}: {{ .Detail }}]{{ else }}ALL DONE{{ end }}`

const oneCheck = "reminders:\n  updates:\n    check: count-updates\n"

func TestRefreshGathersAndPrintsNothing(t *testing.T) {
	e := newLiveEnv(t, "{{.Containers}} {{.PublicIp}} {{.MemoryPercent}}", "commands:\n  Containers: count-containers\n"+oneCheck)
	e.refresh()

	if got := strings.Join(sorted(e.ran), ","); got != "count-containers,count-updates" {
		t.Errorf("ran %q", got)
	}
	if e.out.Len() != 0 {
		t.Errorf("stdout = %q", e.out.String())
	}
	if _, err := os.Stat(filepath.Join(e.dir, "motd")); err == nil {
		t.Error("refresh must not write the MOTD file")
	}
}

// The point of live mode: a shell never waits, and fast values are current.
func TestShowRunsNothingSlow(t *testing.T) {
	e := newLiveEnv(t, "{{.Containers}}|{{.PublicIp}}|{{.MemoryPercent}}|"+listing,
		"commands:\n  Containers: count-containers\n"+oneCheck)
	e.commands["count-containers"] = "2"
	e.commands["count-updates"] = "7"
	e.refresh()

	e.builtins["MemoryPercent"] = "55%"
	e.builtins["PublicIp"] = "198.51.100.1"
	got := e.show()

	if want := "2|203.0.113.7|55%|[updates: 7]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(e.ran) != 0 || strings.Join(e.resolved, ",") != "MemoryPercent" {
		t.Errorf("ran %v, resolved %v", e.ran, e.resolved)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "motd")); err == nil {
		t.Error("show prints; it must not write the MOTD file")
	}
}

func TestShowBeforeAnyRefresh(t *testing.T) {
	e := newLiveEnv(t, "<{{.Containers}}{{.PublicIp}}>"+listing, "commands:\n  Containers: count-containers\n"+oneCheck)
	if got, want := e.show(), "<>[updates: not checked yet]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(e.ran) != 0 || len(e.resolved) != 0 {
		t.Errorf("ran %v, resolved %v", e.ran, e.resolved)
	}
}

func TestShowAfterNothingIsDue(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.commands["count-updates"] = "0"
	e.refresh()
	if got := e.show(); got != "ALL DONE" {
		t.Errorf("got %q", got)
	}
}

func TestShowKeepsFailedChecks(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.failing["count-updates"] = true
	e.refresh()
	if !strings.Contains(e.errOut.String(), "boom") {
		t.Errorf("refresh should report why: %q", e.errOut.String())
	}
	if got := e.show(); got != "[updates: check failed]" {
		t.Errorf("got %q", got)
	}
}

func TestShowFollowsConfigChanges(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.commands["count-updates"] = "7"
	e.refresh()

	e.configure("reminders:\n  updates:\n    check: another-script\n")
	if got := e.show(); got != "[updates: not checked yet]" {
		t.Errorf("edited check: %q", got)
	}
	e.configure("reminders:\n  other:\n    check: count-updates\n")
	if got := e.show(); got != "[other: not checked yet]" {
		t.Errorf("renamed check: %q", got)
	}
	e.configure("")
	if got := e.show(); got != "ALL DONE" {
		t.Errorf("removed check: %q", got)
	}
}

func TestShowSeesDoneAtOnce(t *testing.T) {
	e := newLiveEnv(t, listing, "reminders:\n  nvim:\n    every: 14d\n")
	e.refresh()
	if got := e.show(); got != "[nvim: never done]" {
		t.Fatalf("got %q", got)
	}
	if err := Done(e.options(), "nvim"); err != nil {
		t.Fatal(err)
	}
	if got := e.show(); got != "ALL DONE" {
		t.Errorf("got %q", got)
	}
}

// A dead timer must not leave the MOTD claiming all is well.
func TestShowReportsAStaleRefresh(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.refresh()

	e.now = e.now.Add(23 * time.Hour)
	if got := e.show(); got != "ALL DONE" {
		t.Errorf("within a day: %q", got)
	}
	e.now = e.now.Add(26 * time.Hour)
	if got := e.show(); got != "[motdy-refresh: last ran 2 days ago]" {
		t.Errorf("stale: %q", got)
	}
}

func TestShowWithoutSlowDataNeedsNoRefresh(t *testing.T) {
	e := newLiveEnv(t, "{{.MemoryPercent}} "+listing, "")
	e.refresh()
	e.now = e.now.Add(72 * time.Hour)
	if got := e.show(); got != "10% ALL DONE" {
		t.Errorf("got %q", got)
	}
}

func TestShowDropsYesterdaysWeekdayOutput(t *testing.T) {
	e := newLiveEnv(t, "<{{.Task}}>", "weekday_commands:\n  Tuesday:\n    Task: tuesday-task\n  Wednesday:\n    Task: wednesday-task\n")
	e.commands["tuesday-task"] = "bins out"
	e.refresh()
	if got := e.show(); got != "<bins out>" {
		t.Fatalf("got %q", got)
	}
	e.now = e.now.Add(20 * time.Hour) // Wednesday, not refreshed yet
	if got := e.show(); got != "<>" {
		t.Errorf("got %q", got)
	}
}

func TestShowKeepsVariablePrecedence(t *testing.T) {
	e := newLiveEnv(t, "{{.A}} {{.B}} {{.C}}", `commands:
  A: cmd-a
  C: cmd-c
variables:
  A: static-a
  B: static-b
dynamic_commands:
  B:
    default: dyn-b
`)
	e.commands["dyn-b"] = "from-dynamic"
	e.commands["cmd-c"] = "from-command"
	e.refresh()
	e.configure("commands:\n  A: cmd-a\n  C: cmd-c\nvariables:\n  A: edited\ndynamic_commands:\n  B:\n    default: dyn-b\n")
	if got, want := e.show(), "edited from-dynamic from-command"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestShowAppendsRemindersForPlainTemplates(t *testing.T) {
	e := newLiveEnv(t, "hello", oneCheck)
	e.commands["count-updates"] = "3"
	e.refresh()
	if got := e.show(); !strings.HasPrefix(got, "hello\n") || !strings.Contains(got, "updates (3)") {
		t.Errorf("got %q", got)
	}
}

func TestShowSurvivesABrokenSnapshot(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.refresh()
	matches, _ := filepath.Glob(filepath.Join(e.dir, "state", "snapshot-*.json"))
	if len(matches) != 1 {
		t.Fatalf("snapshots: %v", matches)
	}
	if err := os.WriteFile(matches[0], []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := e.show(); got != "[updates: not checked yet]" {
		t.Errorf("got %q", got)
	}
	if !strings.Contains(e.errOut.String(), "read snapshot") {
		t.Errorf("stderr = %q", e.errOut.String())
	}
}

func TestStatus(t *testing.T) {
	e := newLiveEnv(t, "ignored", "reminders:\n  nvim:\n    every: 14d\n  updates:\n    check: count-updates\n")
	e.commands["count-updates"] = "3"
	e.refresh()
	if err := Status(e.options()); err != nil {
		t.Fatal(err)
	}
	if got, want := e.out.String(), "nvim\tnever done\nupdates\t3\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(e.ran) != 0 || len(e.resolved) != 0 {
		t.Errorf("status ran %v, resolved %v", e.ran, e.resolved)
	}

	e.configure("")
	if err := Status(e.options()); err != nil || e.out.Len() != 0 {
		t.Errorf("nothing due: %q, %v", e.out.String(), err)
	}
}

func TestLiveErrors(t *testing.T) {
	missing := func(e *liveEnv) Options {
		o := e.options()
		o.ConfigPath = filepath.Join(e.dir, "none.yaml")
		return o
	}
	badTemplate := func(e *liveEnv) Options {
		e.write("t.tmpl", "{{")
		return e.options()
	}
	failingTemplate := func(e *liveEnv) Options {
		e.write("t.tmpl", `{{ fail "no" }}`)
		return e.options()
	}
	noTemplate := func(e *liveEnv) Options {
		o := e.options()
		o.TemplatePath = "/no/such.tmpl"
		return o
	}
	e := newLiveEnv(t, "x", "")
	for name, fn := range map[string]func(Options) error{"refresh": Refresh, "show": Show, "status": Status} {
		if err := fn(missing(e)); err == nil {
			t.Errorf("%s without a config should fail", name)
		}
	}
	for name, fn := range map[string]func(Options) error{"refresh": Refresh, "show": Show} {
		if err := fn(noTemplate(e)); err == nil {
			t.Errorf("%s with a missing template should fail", name)
		}
		if err := fn(badTemplate(e)); err == nil {
			t.Errorf("%s with a broken template should fail", name)
		}
	}
	if err := Show(failingTemplate(e)); err == nil {
		t.Error("show should report a template that fails to execute")
	}

	// A snapshot that cannot be written is a failed refresh.
	e = newLiveEnv(t, "x", "")
	e.write("state", "a file where the directory belongs")
	if err := Refresh(e.options()); err == nil {
		t.Error("expected an error")
	}
}

// Without an explicit directory, results live next to the "done" records,
// where cron, systemd and the shell all look.
func TestLiveDefaultSnapshotDir(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	t.Setenv("HOME", e.dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(e.dir, "elsewhere"))
	o := e.options()
	o.SnapshotDir = ""
	if err := Refresh(o); err != nil {
		t.Fatal(err)
	}
	if matches, _ := filepath.Glob(filepath.Join(e.dir, ".local", "state", "motdy", "snapshot-*.json")); len(matches) != 1 {
		t.Errorf("snapshots: %v", matches)
	}

	t.Setenv("HOME", "")
	o = e.options()
	o.SnapshotDir = ""
	if err := Refresh(o); err == nil {
		t.Error("refresh needs somewhere to write")
	}
	o = e.options()
	o.SnapshotDir = ""
	if err := Show(o); err != nil || !strings.Contains(e.out.String(), "not checked yet") {
		t.Errorf("show still works: %q, %v", e.out.String(), err)
	}
}

func sorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

// The timer passes a full path; someone typing the command may not.
func TestShowFindsResultsByRelativeConfigPath(t *testing.T) {
	e := newLiveEnv(t, listing, oneCheck)
	e.commands["count-updates"] = "7"
	e.refresh()
	t.Chdir(e.dir)
	o := e.options()
	o.ConfigPath = "config.yaml"
	if err := Show(o); err != nil || e.out.String() != "[updates: 7]" {
		t.Errorf("got %q, %v", e.out.String(), err)
	}
}

// A command replacing a built-in must not fall back to the built-in's value,
// which would be a different thing under the same name.
func TestShowDoesNotSubstituteAnOverriddenBuiltin(t *testing.T) {
	e := newLiveEnv(t, "<{{.MemoryPercent}}>", "commands:\n  MemoryPercent: my-memory\n")
	if got := e.show(); got != "<>" {
		t.Errorf("before a refresh: %q", got)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestStatusReportsWriteErrors(t *testing.T) {
	e := newLiveEnv(t, "x", "reminders:\n  nvim:\n    every: 1d\n")
	o := e.options()
	o.Stdout = brokenWriter{}
	if err := Status(o); err == nil {
		t.Error("expected an error")
	}
}

func TestSnapshotPathWithoutAWorkingDirectory(t *testing.T) {
	e := newLiveEnv(t, "x", "")
	o := e.options()
	o.ConfigPath = "relative.yaml"
	gone := t.TempDir()
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := o.snapshotPath(); err == nil {
		t.Skip("this system resolves a removed working directory")
	}
}

func TestAgo(t *testing.T) {
	for age, want := range map[time.Duration]string{
		time.Hour:      "less than a day ago",
		30 * time.Hour: "1 day ago",
		72 * time.Hour: "3 days ago",
	} {
		if got := ago(age); got != want {
			t.Errorf("ago(%s) = %q, want %q", age, got, want)
		}
	}
}

// In live mode nothing reads the MOTD file, so "done" must not spend seconds
// rewriting it. Only the installer can know that: running "refresh" for a
// prompt must not change what happens to a file that is in use.
func TestDoneRewritesTheFileUnlessLive(t *testing.T) {
	e := newLiveEnv(t, listing, "reminders:\n  nvim:\n    every: 14d\n  updates:\n    check: count-updates\n")
	done := func() []string {
		t.Helper()
		if err := Done(e.options(), "nvim"); err != nil {
			t.Fatal(err)
		}
		return e.ran
	}
	e.refresh()
	if ran := done(); len(ran) != 1 {
		t.Errorf("a snapshot alone: ran %v, want the file rewritten", ran)
	}
	if err := SetLive(e.options(), true); err != nil {
		t.Fatal(err)
	}
	if ran := done(); len(ran) != 0 {
		t.Errorf("live mode: ran %v", ran)
	}
	if err := SetLive(e.options(), false); err != nil {
		t.Fatal(err)
	}
	if ran := done(); len(ran) != 1 {
		t.Errorf("after leaving live mode: ran %v", ran)
	}
	if err := SetLive(e.options(), false); err != nil {
		t.Errorf("clearing twice: %v", err)
	}
}

func TestSetLiveErrors(t *testing.T) {
	e := newLiveEnv(t, "x", "")
	e.write("state", "a file where the directory belongs")
	if err := SetLive(e.options(), true); err == nil {
		t.Error("expected an error")
	}
	t.Setenv("HOME", "")
	o := e.options()
	o.SnapshotDir = ""
	if err := SetLive(o, true); err == nil {
		t.Error("expected an error without a home directory")
	}
}

// Without a match, Run shows the value the variable already had. A built-in
// among those is read live, not frozen at the last refresh.
func TestShowUnmatchedDynamicCommandStaysLive(t *testing.T) {
	e := newLiveEnv(t, "{{.MemoryPercent}} {{.S}} {{.C}}", `variables:
  S: static
commands:
  C: cmd-c
dynamic_commands:
  MemoryPercent: {switch_cmd: which, cases: {go: dyn}}
  S: {switch_cmd: which, cases: {go: dyn}}
  C: {switch_cmd: which, cases: {go: dyn}}
`)
	e.commands["which"] = "stop"
	e.commands["cmd-c"] = "from-command"
	e.commands["dyn"] = "matched"
	if got := e.show(); got != "10% static " {
		t.Errorf("before a refresh: %q", got)
	}
	e.refresh()
	e.builtins["MemoryPercent"] = "55%"
	if got := e.show(); got != "55% static from-command" {
		t.Errorf("unmatched: %q", got)
	}
	e.commands["which"] = "go"
	e.refresh()
	if got := e.show(); got != "matched matched matched" {
		t.Errorf("matched: %q", got)
	}
}

func TestShowReportsAStalePublicIP(t *testing.T) {
	e := newLiveEnv(t, "{{.PublicIp}} "+listing, "")
	e.refresh()
	e.now = e.now.Add(49 * time.Hour)
	if got, want := e.show(), "203.0.113.7 [motdy-refresh: last ran 2 days ago]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if err := Status(e.options()); err != nil || e.out.String() != "motdy-refresh\tlast ran 2 days ago\n" {
		t.Errorf("status: %q, %v", e.out.String(), err)
	}
}

// Naming a file asks for that file, live mode or not.
func TestDoneRewritesAnExplicitOutput(t *testing.T) {
	e := newLiveEnv(t, listing, "reminders:\n  nvim:\n    every: 14d\n")
	if err := SetLive(e.options(), true); err != nil {
		t.Fatal(err)
	}
	named := filepath.Join(e.dir, "named")
	o := e.options()
	o.OutputPath = named
	if err := Done(o, "nvim"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(named); err != nil || string(data) != "ALL DONE" {
		t.Errorf("named file = %q, %v", data, err)
	}
}

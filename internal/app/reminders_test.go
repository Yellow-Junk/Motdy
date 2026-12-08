package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reminderSetup writes a config with the given reminders and returns options
// that render to a file with a movable clock.
type reminderSetup struct {
	t       *testing.T
	options Options
	output  string
	now     time.Time
	stderr  bytes.Buffer
}

func newReminderSetup(t *testing.T, tmpl, extra string) *reminderSetup {
	t.Helper()
	dir := t.TempDir()
	s := &reminderSetup{t: t, output: filepath.Join(dir, "motd"), now: fixedNow()}
	templatePath := writeFile(t, dir, "t.tmpl", tmpl)
	s.options = Options{
		ConfigPath: writeFile(t, dir, "config.yaml", "template: "+templatePath+"\noutput: "+s.output+"\ncolors: false\n"+extra),
		StateDir:   filepath.Join(dir, "state"),
		Now:        func() time.Time { return s.now },
		Variables:  fakeVariables(&map[string]int{}),
		Stderr:     &s.stderr,
		Runner: fakeRunner(map[string]string{
			"forty": "40", "zero": "0", "empty": "", "lines": "first\nsecond",
		}),
	}
	return s
}

func (s *reminderSetup) read() string {
	s.t.Helper()
	data, err := os.ReadFile(s.output)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *reminderSetup) render() string {
	s.t.Helper()
	if err := Run(s.options); err != nil {
		s.t.Fatal(err)
	}
	return s.read()
}

const intervalReminder = `reminders:
  nvim:
    text: Update Neovim plugins
    command: nvim-sync
    every: 14d
`

func TestReminders_IntervalLifecycle(t *testing.T) {
	s := newReminderSetup(t, "hello\n", intervalReminder)

	want := "hello\n\nTo do\n  • Update Neovim plugins (never done)  nvim-sync\n"
	if got := s.render(); got != want {
		t.Fatalf("never done: %q; want %q", got, want)
	}

	// Done rewrites the output file right away.
	if err := Done(s.options, "nvim"); err != nil {
		t.Fatal(err)
	}
	if got := s.read(); got != "hello\n" {
		t.Errorf("after done: %q", got)
	}

	s.now = s.now.Add(15 * 24 * time.Hour)
	if got := s.render(); !strings.Contains(got, "(last done 15 days ago)") {
		t.Errorf("overdue: %q", got)
	}
}

func TestReminders_Checks(t *testing.T) {
	s := newReminderSetup(t, "", `reminders:
  a-count:
    text: Flatpak updates
    check: forty
  b-zero:
    check: zero
  c-empty:
    check: empty
  d-multi:
    check: lines
  e-broken:
    check: explode
`)
	want := "\nTo do\n  • Flatpak updates (40)\n  • d-multi (first)\n  • e-broken (check failed)\n"
	if got := s.render(); got != want {
		t.Errorf("got %q; want %q", got, want)
	}
	if !strings.Contains(s.stderr.String(), `"e-broken"`) {
		t.Errorf("a failed check should warn: %q", s.stderr.String())
	}
}

func TestReminders_Misconfigured(t *testing.T) {
	s := newReminderSetup(t, "", `reminders:
  both:
    every: 1d
    check: forty
  neither:
    text: Nothing set
  typo:
    every: fortnight
  "bad/name":
    every: 1d
`)
	got := s.render()
	for _, want := range []string{
		"both (needs either every or check)",
		"Nothing set (needs either every or check)",
		`typo (invalid interval "fortnight"`,
		`bad/name (invalid reminder name`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}
}

func TestReminders_TemplateTakesOver(t *testing.T) {
	s := newReminderSetup(t, "{{ range reminders }}{{ .Name }}={{ .Detail }};{{ end }}", intervalReminder)
	if got := s.render(); got != "nvim=never done;" {
		t.Errorf("got %q", got)
	}

	s = newReminderSetup(t, "{{ len reminders }}", "")
	if got := s.render(); got != "0" {
		t.Errorf("without reminders: %q", got)
	}
}

func TestReminders_DoneInvalidatesCache(t *testing.T) {
	s := newReminderSetup(t, "x\n", intervalReminder+"cache_ttl: 1h\ncache_file: "+filepath.Join(t.TempDir(), "c")+"\n")
	if got := s.render(); !strings.Contains(got, "never done") {
		t.Fatalf("got %q", got)
	}
	if err := Done(s.options, "nvim"); err != nil {
		t.Fatal(err)
	}
	if got := s.render(); got != "x\n" {
		t.Errorf("stale cache served: %q", got)
	}
}

func TestDone_Errors(t *testing.T) {
	s := newReminderSetup(t, "", intervalReminder+"  updates:\n    check: forty\n")
	for name, args := range map[string][]string{
		"no names":       {},
		"unknown":        {"nope"},
		"check reminder": {"updates"},
	} {
		if err := Done(s.options, args...); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	// One bad name must not leave the others half applied.
	if err := Done(s.options, "nvim", "nope"); err == nil {
		t.Error("expected an error")
	}
	if got := s.render(); !strings.Contains(got, "never done") {
		t.Errorf("nvim was marked despite the error: %q", got)
	}

	broken := s.options
	broken.ConfigPath = "/nonexistent.yaml"
	if err := Done(broken, "nvim"); err == nil {
		t.Error("expected a config error")
	}
	blocked := s.options
	blocked.StateDir = writeFile(t, t.TempDir(), "file", "")
	if err := Done(blocked, "nvim"); err == nil {
		t.Error("expected a state error")
	}
}

func TestDone_Output(t *testing.T) {
	s := newReminderSetup(t, "", intervalReminder)
	var stdout bytes.Buffer

	// With stdout output there is no file to refresh and nothing to print.
	o := s.options
	o.OutputPath, o.Stdout = "-", &stdout
	if err := Done(o, "nvim"); err != nil || stdout.Len() != 0 {
		t.Errorf("stdout output: %q, %v", stdout.String(), err)
	}

	// A failed refresh does not undo the "done".
	o = s.options
	o.OutputPath = t.TempDir()
	if err := Done(o, "nvim"); err != nil {
		t.Errorf("refresh failure should only warn: %v", err)
	}
	if !strings.Contains(s.stderr.String(), "could not refresh") {
		t.Errorf("stderr = %q", s.stderr.String())
	}
}

func TestStateDir(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	if got, err := defaultStateDir(); err != nil || got != "/state/motdy/reminders" {
		t.Errorf("XDG: %q, %v", got, err)
	}
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/u")
	if got, err := defaultStateDir(); err != nil || got != "/home/u/.local/state/motdy/reminders" {
		t.Errorf("home: %q, %v", got, err)
	}
	t.Setenv("HOME", "")
	if _, err := defaultStateDir(); err == nil {
		t.Error("expected an error without a home directory")
	}

	s := newReminderSetup(t, "", intervalReminder)
	s.options.StateDir = ""
	if got := s.render(); !strings.Contains(got, "no home") && !strings.Contains(got, "HOME") {
		t.Errorf("unusable state should be visible: %q", got)
	}
	if err := Done(s.options, "nvim"); err == nil || errors.Unwrap(err) == nil {
		t.Errorf("Done without a state directory: %v", err)
	}
}

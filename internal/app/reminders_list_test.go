package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motdy/internal/config"
)

const listConfig = `reminders:
  nvim:
    text: Update plugins
    every: 14d
  backup:
    every: 1d
  flatpak:
    check: count-flatpak
  dnf:
    check: count-dnf
  broken:
    text: Neither
  twice:
    every: 1d
    check: x
  badinterval:
    every: soon
`

// rows parses the table into name -> fields after the name.
func rows(t *testing.T, out string) map[string][]string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "NAME") {
		t.Fatalf("no header:\n%s", out)
	}
	got := map[string][]string{}
	for _, line := range lines[1:] {
		if line == "" {
			break
		}
		cells := strings.Split(line, "  ")
		var kept []string
		for _, c := range cells {
			if c = strings.TrimSpace(c); c != "" {
				kept = append(kept, c)
			}
		}
		got[kept[0]] = kept[1:]
	}
	return got
}

func listEnv(t *testing.T) *liveEnv {
	t.Helper()
	e := newLiveEnv(t, listing, listConfig)
	e.commands["count-flatpak"] = "15"
	e.commands["count-dnf"] = "0"
	return e
}

func (e *liveEnv) list() string {
	e.t.Helper()
	if err := Reminders(e.options()); err != nil {
		e.t.Fatal(err)
	}
	return e.out.String()
}

func TestRemindersListsEveryReminderWithItsState(t *testing.T) {
	e := listEnv(t)
	if err := Done(e.options(), "nvim"); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	e.now = e.now.Add(3 * 24 * time.Hour)
	got := rows(t, e.list())

	want := map[string][]string{
		"nvim":        {"ok", "last done 3 days ago", "Tue Dec 22"},
		"backup":      {"due", "never done"},
		"flatpak":     {"due", "15"},
		"dnf":         {"ok", "nothing due"},
		"broken":      {"error", "needs either every or check"},
		"twice":       {"error", "needs either every or check"},
		"badinterval": {"error"},
	}
	for name, cells := range want {
		have, ok := got[name]
		if !ok {
			t.Errorf("%s is missing: %v", name, got)
			continue
		}
		for i, cell := range cells {
			if i >= len(have) || !strings.HasPrefix(have[i], cell) {
				t.Errorf("%s: %v, want %v", name, have, cells)
				break
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("rows: %v", got)
	}
}

func TestRemindersAreSortedByName(t *testing.T) {
	e := listEnv(t)
	e.refresh()
	var names []string
	for _, line := range strings.Split(e.list(), "\n")[1:] {
		if f := strings.Fields(line); len(f) > 0 {
			names = append(names, f[0])
		}
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] > names[i] {
			t.Errorf("not sorted: %v", names)
		}
	}
}

func TestRemindersNeverRunsChecks(t *testing.T) {
	e := listEnv(t)
	got := rows(t, e.list()) // no snapshot yet
	if len(e.ran) != 0 {
		t.Errorf("ran %v", e.ran)
	}
	if have := got["flatpak"]; len(have) < 2 || have[0] != "unknown" || have[1] != "not checked yet" {
		t.Errorf("flatpak: %v", have)
	}
}

func TestRemindersShowsSnoozes(t *testing.T) {
	e := listEnv(t)
	e.refresh()
	live(t, e)
	for _, name := range []string{"backup", "flatpak"} {
		if err := e.snooze(name); err != nil {
			t.Fatal(err)
		}
	}
	got := rows(t, e.list())
	for name, detail := range map[string]string{"backup": "never done", "flatpak": "15"} {
		have := got[name]
		if len(have) < 2 || have[0] != "snoozed" || !strings.Contains(have[1], "until Fri Dec 11 15:00") || !strings.Contains(have[1], detail) {
			t.Errorf("%s: %v", name, have)
		}
	}

	// It returns when the output grows: the list says so, like the MOTD.
	e.commands["count-flatpak"] = "16"
	e.refresh()
	if have := rows(t, e.list())["flatpak"]; have[0] != "due" {
		t.Errorf("flatpak: %v", have)
	}
	// A snooze of something not due is not news.
	if err := e.snooze("dnf"); err != nil {
		t.Fatal(err)
	}
	if have := rows(t, e.list())["dnf"]; have[0] != "ok" {
		t.Errorf("dnf: %v", have)
	}
}

func TestRemindersSaysWhenSavedResultsAreOld(t *testing.T) {
	e := listEnv(t)
	e.refresh()
	if strings.Contains(e.list(), "refresh") {
		t.Error("fresh results need no warning")
	}
	e.now = e.now.Add(3 * 24 * time.Hour)
	if out := e.list(); !strings.Contains(out, "Run: motdy -config "+e.cfg+" refresh") {
		t.Errorf("no warning:\n%s", out)
	}
}

func TestRemindersWithNoneConfigured(t *testing.T) {
	e := newLiveEnv(t, listing, "")
	if out := e.list(); out != "No reminders configured.\n" {
		t.Errorf("output: %q", out)
	}
	o := e.options()
	o.ConfigPath = filepath.Join(e.dir, "missing.yaml")
	if err := Reminders(o); err == nil {
		t.Error("expected an error for a missing config")
	}
}

func TestRemindersReportsAnUnwritableOutput(t *testing.T) {
	e := listEnv(t)
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	o := e.options()
	o.Stdout = f // closed: every write fails
	if err := Reminders(o); err == nil {
		t.Error("expected the write error")
	}
}

// The suggested command must refresh the results being listed.
func TestRefreshHintNamesTheConfigUnlessItIsTheDefault(t *testing.T) {
	e := listEnv(t)
	dir := filepath.Join(e.dir, "my configs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	spaced := filepath.Join(dir, "it's.yaml")
	data, err := os.ReadFile(e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spaced, data, 0o600); err != nil {
		t.Fatal(err)
	}
	e.cfg = spaced
	e.refresh()
	e.now = e.now.Add(3 * 24 * time.Hour)

	want := "motdy -config '" + dir + "/it'\\''s.yaml' refresh"
	if out := e.list(); !strings.Contains(out, "Run: "+want) {
		t.Errorf("table hint lacks %q:\n%s", want, out)
	}
	// The MOTD keeps the short command: themes clip long lines.
	if show := newMOTDWith(t, e, `{{ range reminders }}{{ .Command }}{{ end }}`); show != "motdy refresh" {
		t.Errorf("the MOTD's hint: %q", show)
	}

	// The default config needs no -config.
	if got := (&Options{ConfigPath: configDefaultPath()}).refreshCommand(); got != "motdy refresh" {
		t.Errorf("default: %q", got)
	}
}

func newMOTDWith(t *testing.T, e *liveEnv, tmpl string) string {
	t.Helper()
	e.write("t.tmpl", tmpl)
	return e.show()
}

func TestRemindersKeepsTabsInCheckOutputInOneCell(t *testing.T) {
	e := listEnv(t)
	e.commands["count-flatpak"] = "15\tfrom\tflathub\vand\fmore"
	e.refresh()
	got := rows(t, e.list())["flatpak"]
	if len(got) != 2 || got[0] != "due" || got[1] != "15 from flathub and more" {
		t.Errorf("flatpak: %q", got)
	}
}

func configDefaultPath() string { return config.DefaultPath() }

// The hint must reach the same file the listing read, so the path is not
// cleaned: "link/../x" means something else once "link" is followed.
func TestRefreshHintKeepsThePathAsGiven(t *testing.T) {
	e := listEnv(t)
	sub := filepath.Join(e.dir, "real", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, filepath.Join(e.dir, "link")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "real", "c.yaml"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	e.cfg = e.dir + "/link/../c.yaml" // the file in real/, not in e.dir (Join would clean it)
	if got, want := (&Options{ConfigPath: e.cfg}).refreshCommand(), "motdy -config "+e.dir+"/link/../c.yaml refresh"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// A relative path is made absolute without being cleaned either.
	t.Chdir(e.dir)
	if got, want := (&Options{ConfigPath: "link/../c.yaml"}).refreshCommand(), "motdy -config "+e.dir+"/link/../c.yaml refresh"; got != want {
		t.Errorf("relative: got %q, want %q", got, want)
	}
}

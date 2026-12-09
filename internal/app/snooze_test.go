package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const snoozeConfig = "reminders:\n  nvim:\n    text: Update plugins\n    every: 14d\n  updates:\n    text: Updates\n    check: count-updates\n"

func snoozeEnv(t *testing.T, count string) *liveEnv {
	t.Helper()
	e := newLiveEnv(t, listing, snoozeConfig)
	e.commands["count-updates"] = count
	return e
}

func (e *liveEnv) snooze(name string, duration ...string) error {
	e.t.Helper()
	return Snooze(e.options(), name, duration...)
}

// show and status after a refresh, as the shell and the prompt see it.
func (e *liveEnv) shown() (show, status string) {
	e.t.Helper()
	e.refresh()
	show = e.show()
	if err := Status(e.options()); err != nil {
		e.t.Fatal(err)
	}
	return show, e.out.String()
}

func TestSnoozeHidesAnEveryReminderUntilItsTime(t *testing.T) {
	e := snoozeEnv(t, "0")
	if show, _ := e.shown(); !strings.Contains(show, "[nvim:") {
		t.Fatalf("not due to begin with: %q", show)
	}
	if err := e.snooze("nvim"); err != nil {
		t.Fatal(err)
	}
	if want := "Snoozed nvim until Friday, December 11, 15:00\n"; !strings.Contains(e.out.String(), "Snoozed nvim until") {
		t.Errorf("output %q, want like %q", e.out.String(), want)
	}
	show, status := e.shown()
	if strings.Contains(show, "nvim") || strings.Contains(status, "nvim") {
		t.Errorf("still listed: %q / %q", show, status)
	}

	e.now = e.now.Add(72*time.Hour - time.Minute)
	if show, _ := e.shown(); strings.Contains(show, "nvim") {
		t.Errorf("back too early: %q", show)
	}
	e.now = e.now.Add(time.Minute)
	if show, status := e.shown(); !strings.Contains(show, "[nvim:") || !strings.Contains(status, "nvim\t") {
		t.Errorf("not back after three days: %q / %q", show, status)
	}
}

func TestSnoozeDurationAndCancel(t *testing.T) {
	e := snoozeEnv(t, "0")
	if err := e.snooze("nvim", "1w"); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(6 * 24 * time.Hour)
	if show, _ := e.shown(); strings.Contains(show, "nvim") {
		t.Errorf("a week means a week: %q", show)
	}
	if err := e.snooze("nvim", "0"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.out.String(), "cancelled") {
		t.Errorf("output: %q", e.out.String())
	}
	if show, _ := e.shown(); !strings.Contains(show, "[nvim:") {
		t.Errorf("still hidden after cancelling: %q", show)
	}
	if err := e.snooze("nvim", "0"); err != nil { // nothing to cancel is fine
		t.Fatal(err)
	}
}

func TestSnoozedCheckComesBackWhenItGrows(t *testing.T) {
	e := snoozeEnv(t, "22")
	live(t, e) // so that snoozing does not rewrite a file, which runs the checks
	e.refresh()
	if err := e.snooze("updates"); err != nil {
		t.Fatal(err)
	}
	if len(e.ran) != 0 {
		t.Errorf("a snapshot already knows the count, but ran %v", e.ran)
	}
	for count, hidden := range map[string]bool{"22": true, "9": true, "0": true, "23": false, "check failed": false} {
		e.commands["count-updates"] = count
		e.failing["count-updates"] = count == "check failed"
		show, status := e.shown()
		if got := !strings.Contains(show, "updates"); got != hidden {
			t.Errorf("count %q: hidden = %v in show", count, got)
		}
		if count != "0" && (strings.Contains(status, "updates") == hidden) {
			t.Errorf("count %q: status %q", count, status)
		}
	}

	e.failing["count-updates"] = false
	e.commands["count-updates"] = "22"
	e.now = e.now.Add(73 * time.Hour)
	if show, _ := e.shown(); !strings.Contains(show, "[updates: 22]") {
		t.Errorf("a finished snooze must show it again: %q", show)
	}
}

func TestSnoozeRunsTheCheckWhenThereIsNoSnapshot(t *testing.T) {
	e := snoozeEnv(t, "22")
	live(t, e)
	if err := e.snooze("updates"); err != nil {
		t.Fatal(err)
	}
	if len(e.ran) != 1 || e.ran[0] != "count-updates" {
		t.Errorf("ran %v", e.ran)
	}
	e.commands["count-updates"] = "30"
	if show, _ := e.shown(); !strings.Contains(show, "[updates: 30]") {
		t.Errorf("30 is more than the 22 it was snoozed at: %q", show)
	}

	// A broken check is snoozed as broken.
	e.failing["count-updates"] = true
	e.refresh()
	if err := os.Remove(mustSnapshot(t, e)); err != nil {
		t.Fatal(err)
	}
	if err := e.snooze("updates"); err != nil {
		t.Fatal(err)
	}
	if show, _ := e.shown(); strings.Contains(show, "updates") {
		t.Errorf("a failing check was not snoozed: %q", show)
	}
}

func live(t *testing.T, e *liveEnv) {
	t.Helper()
	if err := SetLive(e.options(), true); err != nil {
		t.Fatal(err)
	}
}

func mustSnapshot(t *testing.T, e *liveEnv) string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(e.dir, "state", "snapshot-*.json"))
	if len(m) != 1 {
		t.Fatalf("snapshots: %v", m)
	}
	return m[0]
}

func TestSnoozeErrors(t *testing.T) {
	e := snoozeEnv(t, "0")
	for name, call := range map[string]func() error{
		"unknown":      func() error { return e.snooze("nope") },
		"bad duration": func() error { return e.snooze("nvim", "soon") },
		"negative":     func() error { return e.snooze("nvim", "-2d") },
		"extra":        func() error { return e.snooze("nvim", "1d", "2d") },
		"no name":      func() error { return e.snooze("") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	o := e.options()
	o.ConfigPath = filepath.Join(e.dir, "missing.yaml")
	if err := Snooze(o, "nvim"); err == nil {
		t.Error("expected an error for a missing config")
	}
	if err := os.WriteFile(filepath.Join(e.dir, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o = e.options()
	o.StateDir = filepath.Join(e.dir, "blocked")
	if err := Snooze(o, "nvim"); err == nil {
		t.Error("expected an error when the snooze cannot be saved")
	}
	// Nothing was left behind by the failures.
	if show, _ := e.shown(); !strings.Contains(show, "[nvim:") {
		t.Errorf("a failed snooze hid it: %q", show)
	}
}

func TestDoneEndsASnooze(t *testing.T) {
	e := snoozeEnv(t, "0")
	if err := e.snooze("nvim", "30d"); err != nil {
		t.Fatal(err)
	}
	if err := Done(e.options(), "nvim"); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(15 * 24 * time.Hour) // due again, well inside the snooze
	if show, _ := e.shown(); !strings.Contains(show, "[nvim:") {
		t.Errorf("done must end the snooze: %q", show)
	}
}

func TestADamagedSnoozeNeverHidesAReminder(t *testing.T) {
	e := snoozeEnv(t, "0")
	if err := e.snooze("nvim"); err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(e.dir, "state", "reminders", ".snooze", "nvim")
	if err := os.WriteFile(damaged, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	show, _ := e.shown()
	if !strings.Contains(show, "[nvim:") {
		t.Errorf("hidden by a damaged record: %q", show)
	}
	if !strings.Contains(e.errOut.String(), "damaged") {
		t.Errorf("say so: %q", e.errOut.String())
	}
}

func TestRunRespectsSnoozeAndTheCache(t *testing.T) {
	e := newLiveEnv(t, listing, snoozeConfig+"cache_ttl: 1h\n")
	e.commands["count-updates"] = "22"
	read := func() string {
		if err := Run(e.options()); err != nil {
			t.Fatal(err)
		}
		return readMOTD(t, e)
	}
	if got := read(); !strings.Contains(got, "[nvim:") || !strings.Contains(got, "[updates: 22]") {
		t.Fatalf("run: %q", got)
	}
	for _, name := range []string{"nvim", "updates"} {
		if err := e.snooze(name); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(); got != "ALL DONE" {
		t.Errorf("a cached run ignored the snooze: %q", got)
	}
	if err := e.snooze("updates", "0"); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "[updates: 22]") || strings.Contains(got, "nvim") {
		t.Errorf("after cancelling: %q", got)
	}
}

func readMOTD(t *testing.T, e *liveEnv) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dir, "motd"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A badly named reminder is already listed with its problem; snooze records
// must not add a second complaint per run.
func TestAnInvalidlyNamedReminderIsListedWithoutSnoozeNoise(t *testing.T) {
	e := newLiveEnv(t, listing, "reminders:\n  bad name:\n    every: 1d\n")
	if show, _ := e.shown(); !strings.Contains(show, "[bad name:") {
		t.Errorf("show: %q", show)
	}
	if e.errOut.Len() != 0 {
		t.Errorf("stderr: %q", e.errOut.String())
	}
	if err := e.snooze("bad name"); err == nil {
		t.Error("a reminder with an unusable name cannot be snoozed")
	}
}

// A MOTD file that new shells print must follow a snooze, as it follows "done".
func TestSnoozeRefreshesTheMOTDFile(t *testing.T) {
	e := snoozeEnv(t, "22")
	if err := Run(e.options()); err != nil {
		t.Fatal(err)
	}
	if got := readMOTD(t, e); !strings.Contains(got, "nvim") || !strings.Contains(got, "updates") {
		t.Fatalf("to begin with: %q", got)
	}
	if err := e.snooze("nvim"); err != nil {
		t.Fatal(err)
	}
	if got := readMOTD(t, e); strings.Contains(got, "nvim") || !strings.Contains(got, "updates") {
		t.Errorf("after snoozing: %q", got)
	}
	if err := e.snooze("nvim", "0"); err != nil {
		t.Fatal(err)
	}
	if got := readMOTD(t, e); !strings.Contains(got, "nvim") {
		t.Errorf("after cancelling: %q", got)
	}

	// Live mode does not read the file, and an explicit output is still honoured.
	if err := SetLive(e.options(), true); err != nil {
		t.Fatal(err)
	}
	if err := e.snooze("nvim"); err != nil {
		t.Fatal(err)
	}
	if got := readMOTD(t, e); !strings.Contains(got, "nvim") {
		t.Errorf("live mode rewrote the file: %q", got)
	}
	o := e.options()
	o.OutputPath = filepath.Join(e.dir, "named")
	if err := Snooze(o, "nvim"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(o.OutputPath); err != nil {
		t.Errorf("an explicit output must be written: %v", err)
	}
}

// A failed refresh is not a failed snooze.
func TestSnoozeSurvivesAFailedRefresh(t *testing.T) {
	e := snoozeEnv(t, "22")
	e.write("config.yaml", "template: "+filepath.Join(e.dir, "missing.tmpl")+"\noutput: "+filepath.Join(e.dir, "motd")+"\n"+snoozeConfig)
	err := e.snooze("nvim")
	if err != nil {
		t.Fatalf("the snooze itself worked: %v", err)
	}
	if !strings.Contains(e.errOut.String(), "could not refresh") {
		t.Errorf("stderr: %q", e.errOut.String())
	}
}

// Crossing a snooze's end must change what a cached run shows, well before
// the cache itself expires.
func TestCachedRunShowsTheReminderWhenTheSnoozeEnds(t *testing.T) {
	e := newLiveEnv(t, listing, snoozeConfig+"cache_ttl: 3h\n")
	e.commands["count-updates"] = "22"
	read := func() string {
		if err := Run(e.options()); err != nil {
			t.Fatal(err)
		}
		return readMOTD(t, e)
	}
	if err := e.snooze("updates", "1h"); err != nil {
		t.Fatal(err)
	}
	if got := read(); strings.Contains(got, "updates") {
		t.Fatalf("snoozed: %q", got)
	}
	e.now = e.now.Add(61 * time.Minute)
	if got := read(); !strings.Contains(got, "[updates: 22]") {
		t.Errorf("the snooze has ended but a cached run still hides it: %q", got)
	}
}

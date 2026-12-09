package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForget(t *testing.T) {
	e := newLiveEnv(t, listing, "reminders:\n  nvim:\n    every: 1d\n")
	t.Setenv("XDG_CACHE_HOME", filepath.Join(e.dir, "cache"))
	cache := filepath.Join(e.dir, "cache", "motdy", "motd")
	e.refresh()
	if err := SetLive(e.options(), true); err != nil {
		t.Fatal(err)
	}
	if err := Done(e.options(), "nvim"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	e.write("cache/motdy/motd", "x")
	if err := TipKnown(withTips(e), ""); err != nil {
		t.Fatal(err)
	}
	e.write("state/unrelated", "x")

	left := func() []string {
		m, _ := filepath.Glob(filepath.Join(e.dir, "state", "*"))
		for i := range m {
			m[i] = filepath.Base(m[i])
		}
		return m
	}
	if err := Forget(e.options(), false); err != nil {
		t.Fatal(err)
	}
	if got := left(); len(got) != 3 { // reminders, learned tips and unrelated
		t.Errorf("left: %v", got)
	}
	if _, err := os.Stat(cache); err == nil {
		t.Error("the render cache remains")
	}
	if err := Forget(e.options(), true); err != nil {
		t.Fatal(err)
	}
	if got := left(); len(got) != 1 || got[0] != "unrelated" { // learned tips go with "done" records
		t.Errorf("left after purging: %v", got)
	}
}

func TestForgetErrors(t *testing.T) {
	e := newLiveEnv(t, "x", "")
	t.Setenv("HOME", "")
	o := e.options()
	o.SnapshotDir, o.StateDir = "", ""
	if err := Forget(o, true); err == nil {
		t.Error("expected an error without a home directory")
	}
}

func withTips(e *liveEnv) Options {
	e.configure("tips:\n  - text: one\nreminders:\n  nvim:\n    every: 1d\n")
	return e.options()
}

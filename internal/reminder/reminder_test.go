package reminder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseInterval(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"14d": 14 * 24 * time.Hour,
		"2w":  14 * 24 * time.Hour,
		"36h": 36 * time.Hour,
	} {
		got, err := ParseInterval(in)
		if err != nil || got != want {
			t.Errorf("ParseInterval(%q) = %s, %v; want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "14", "d", "1.5d", "-1d", "0d", "-3h", "soon", "99999999999w"} {
		if got, err := ParseInterval(in); err == nil {
			t.Errorf("ParseInterval(%q) = %s; want an error", in, got)
		}
	}
}

func TestState(t *testing.T) {
	s := State{Dir: filepath.Join(t.TempDir(), "state")}
	if _, done, err := s.LastDone("nvim"); done || err != nil {
		t.Fatalf("never done: %v, %v", done, err)
	}

	first := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, at := range []time.Time{first, first.Add(time.Hour)} {
		if err := s.MarkDone("nvim", at); err != nil {
			t.Fatal(err)
		}
		got, done, err := s.LastDone("nvim")
		if err != nil || !done || !got.Equal(at) {
			t.Errorf("LastDone = %s, %v, %v; want %s", got, done, err, at)
		}
	}
}

func TestStateRejectsPathsAsNames(t *testing.T) {
	s := State{Dir: t.TempDir()}
	for _, name := range []string{"", "..", "a/b", "../x", "a b"} {
		if err := s.MarkDone(name, time.Now()); err == nil {
			t.Errorf("MarkDone(%q) should fail", name)
		}
		if _, _, err := s.LastDone(name); err == nil {
			t.Errorf("LastDone(%q) should fail", name)
		}
	}
}

func TestStateErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := State{Dir: file}
	if err := s.MarkDone("a", time.Now()); err == nil {
		t.Error("MarkDone under a file should fail")
	}
	if _, _, err := s.LastDone("a"); err == nil {
		t.Error("an unreadable state is not the same as never done")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (State{Dir: dir}).MarkDone("a", time.Now()); err == nil {
		t.Error("MarkDone onto a directory should fail")
	}
}

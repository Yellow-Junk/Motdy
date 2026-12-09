package reminder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func TestSnoozeRoundTrip(t *testing.T) {
	s := State{Dir: filepath.Join(t.TempDir(), "reminders")}
	if _, ok, err := s.GetSnooze("flatpak"); ok || err != nil {
		t.Fatalf("nothing snoozed: %v, %v", ok, err)
	}
	want := Snooze{Until: t0.Add(72 * time.Hour), Baseline: "22 updates: a b"}
	if err := s.SetSnooze("flatpak", want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.GetSnooze("flatpak")
	if err != nil || !ok || !got.Until.Equal(want.Until) || got.Baseline != want.Baseline {
		t.Errorf("got %+v, %v, %v", got, ok, err)
	}
	if info, _ := os.Stat(filepath.Join(s.Dir, ".snooze", "flatpak")); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", info.Mode())
	}
	// A snooze is not a "done" record, and the other way round.
	if _, done, _ := s.LastDone("flatpak"); done {
		t.Error("snoozing marked it done")
	}

	if err := s.SetSnooze("flatpak", Snooze{Until: t0}); err != nil { // overwrites
		t.Fatal(err)
	}
	if got, _, _ := s.GetSnooze("flatpak"); got.Baseline != "" || !got.Until.Equal(t0) {
		t.Errorf("not overwritten: %+v", got)
	}
	for range 2 { // clearing twice is fine
		if err := s.ClearSnooze("flatpak"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := s.GetSnooze("flatpak"); ok {
		t.Error("still snoozed")
	}
}

func TestSnoozeErrors(t *testing.T) {
	dir := t.TempDir()
	s := State{Dir: dir}
	for _, name := range []string{"", "../x", "a.b", "a/b"} {
		if err := s.SetSnooze(name, Snooze{Until: t0}); err == nil {
			t.Errorf("%q should be refused", name)
		}
		if _, _, err := s.GetSnooze(name); err == nil {
			t.Errorf("%q should be refused", name)
		}
		if err := s.ClearSnooze(name); err == nil {
			t.Errorf("%q should be refused", name)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".snooze"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []string{"", "not a time\n", "2026-12-09\n"} {
		if err := os.WriteFile(filepath.Join(dir, ".snooze", "bad"), []byte(corrupt), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.GetSnooze("bad"); ok || err == nil {
			t.Errorf("%q: ok = %v, err = %v", corrupt, ok, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (State{Dir: filepath.Join(dir, "blocked")}).SetSnooze("x", Snooze{Until: t0}); err == nil {
		t.Error("a state dir that is a file cannot hold snoozes")
	}
	if err := os.Mkdir(filepath.Join(dir, ".snooze", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".snooze", "dir", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSnooze("dir"); err == nil {
		t.Error("expected an error removing a non-empty directory")
	}
}

func TestHides(t *testing.T) {
	until := t0.Add(time.Hour)
	for _, tt := range []struct {
		name     string
		sn       Snooze
		now      time.Time
		detail   string
		watch    bool
		wantHide bool
	}{
		{"before the end", Snooze{Until: until}, t0, "never done", false, true},
		{"at the end", Snooze{Until: until}, until, "never done", false, false},
		{"after the end", Snooze{Until: until}, until.Add(time.Hour), "never done", false, false},
		{"an every reminder's text changes daily", Snooze{Until: until, Baseline: "x"}, t0, "last done 5 days ago", false, true},
		{"same number", Snooze{Until: until, Baseline: "22"}, t0, "22", true, true},
		{"fewer", Snooze{Until: until, Baseline: "22"}, t0, "7", true, true},
		{"none left", Snooze{Until: until, Baseline: "22"}, t0, "", true, true},
		{"more", Snooze{Until: until, Baseline: "22"}, t0, "23", true, false},
		{"much more", Snooze{Until: until, Baseline: "9"}, t0, "10", true, false},
		{"same text", Snooze{Until: until, Baseline: "check failed"}, t0, "check failed", true, true},
		{"different text", Snooze{Until: until, Baseline: "check failed"}, t0, "22", true, false},
		{"number after text", Snooze{Until: until, Baseline: "disk full"}, t0, "22", true, false},
		{"padding is ignored", Snooze{Until: until, Baseline: " 22"}, t0, "22 ", true, true},
	} {
		if got := tt.sn.Hides(tt.now, tt.detail, tt.watch); got != tt.wantHide {
			t.Errorf("%s: Hides = %v", tt.name, got)
		}
	}
}

func TestHidesComparesDecimalReadingsAsNumbers(t *testing.T) {
	until := t0.Add(time.Hour)
	for _, tt := range []struct {
		baseline, detail string
		hide             bool
	}{
		{"2.5", "1.5", true},
		{"2.5", "2.50", true},
		{"2.5", "2.6", false},
		{"2", "1.5", true},
		{"2", "2.5", false},
		{"2.5", "2", true},
		{"0.9", "0.10", true},
		{"9007199254740993", "9007199254740993", true},
		{"9007199254740993", "9007199254740994", false},
		{"1e3", "999", false}, // not a plain number: compared as text
		{"NaN", "NaN", true},
		{"3 pending", "2 pending", false}, // text is only compared for equality
	} {
		sn := Snooze{Until: until, Baseline: tt.baseline}
		if got := sn.Hides(t0, tt.detail, true); got != tt.hide {
			t.Errorf("%q then %q: Hides = %v, want %v", tt.baseline, tt.detail, got, tt.hide)
		}
	}
}

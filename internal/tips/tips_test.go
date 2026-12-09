package tips

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"motdy/internal/config"
)

var three = []config.Tip{{Text: "one"}, {Text: "two", Command: "ls"}, {Text: "three"}}

func day(d int) time.Time { return time.Date(2026, 12, d, 15, 0, 0, 0, time.Local) }

func TestID(t *testing.T) {
	if id := ID(three[0]); !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(id) {
		t.Errorf("id = %q", id)
	}
	if ID(three[0]) == ID(three[1]) || ID(three[0]) != ID(config.Tip{Text: "one", Command: "other"}) {
		t.Error("an id follows the text only: editing the command keeps it")
	}
}

func TestPickIsTheSameAllDayAndAdvancesDaily(t *testing.T) {
	morning := time.Date(2026, 12, 8, 0, 0, 1, 0, time.Local)
	night := time.Date(2026, 12, 8, 23, 59, 0, 0, time.Local)
	if Pick(three, nil, morning).Text != Pick(three, nil, night).Text {
		t.Error("the tip changed during the day")
	}
	first := Pick(three, nil, day(8))
	for i := 1; i <= 3; i++ {
		got := Pick(three, nil, day(8+i))
		want := three[(indexOf(three, first.Text)+i)%3]
		if got.Text != want.Text {
			t.Errorf("day +%d = %q, want %q", i, got.Text, want.Text)
		}
	}
}

func indexOf(tips []config.Tip, text string) int {
	for i, tip := range tips {
		if tip.Text == text {
			return i
		}
	}
	return -1
}

func TestPickSkipsRetiredTipsWithoutShufflingTheRest(t *testing.T) {
	today := Pick(three, nil, day(8))
	other := three[(indexOf(three, today.Text)+1)%3]
	if got := Pick(three, map[string]bool{ID(other): true}, day(8)); got.Text != today.Text {
		t.Errorf("retiring another tip changed today's: %q", got.Text)
	}
	got := Pick(three, map[string]bool{ID(*today): true}, day(8))
	if got == nil || got.Text == today.Text {
		t.Errorf("a retired tip was shown: %+v", got)
	}
}

func TestPickWithNothingToShow(t *testing.T) {
	if Pick(nil, nil, day(8)) != nil {
		t.Error("no tips, no tip")
	}
	all := map[string]bool{}
	for _, tip := range three {
		all[ID(tip)] = true
	}
	if Pick(three, all, day(8)) != nil {
		t.Error("every tip is known")
	}
}

func TestLine(t *testing.T) {
	if got := Line(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	if got := Line(&three[0]); got != "one" {
		t.Errorf("no command = %q", got)
	}
	if got := Line(&three[1]); got != "two: ls" {
		t.Errorf("command = %q", got)
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "known")
	s := Store{Path: path}
	if known, err := s.Load(); err != nil || len(known) != 0 {
		t.Fatalf("missing file: %v, %v", known, err)
	}
	for range 2 { // retiring twice is fine
		if err := s.Retire("aaaaaaaa"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Retire("bbbbbbbb"); err != nil {
		t.Fatal(err)
	}
	known, err := s.Load()
	if err != nil || len(known) != 2 || !known["aaaaaaaa"] || !known["bbbbbbbb"] {
		t.Errorf("known = %v, %v", known, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", info.Mode())
	}
	if data, _ := os.ReadFile(path); strings.Count(string(data), "aaaaaaaa") != 1 {
		t.Errorf("duplicate line: %q", data)
	}
	// Blank lines and padding are ignored.
	if err := os.WriteFile(path, []byte("\n  cccccccc \n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if known, _ := s.Load(); len(known) != 1 || !known["cccccccc"] {
		t.Errorf("known = %v", known)
	}
}

func TestStoreErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Path: filepath.Join(file, "known")}).Retire("aaaaaaaa"); err == nil {
		t.Error("a parent that is a file cannot hold the store")
	}
	if _, err := (Store{Path: dir}).Load(); err == nil {
		t.Error("a directory cannot be read as the store")
	}
}

func TestFitClipsWordsThatCannotWrap(t *testing.T) {
	if got := Fit("short words stay: ls -la", 10); got != "short words stay: ls -la" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("é", 30)
	if got, want := Fit("go "+long+" now", 10), "go "+strings.Repeat("é", 9)+"… now"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := Fit("", 10); got != "" {
		t.Errorf("got %q", got)
	}
}

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motdy/internal/config"
	"motdy/internal/tips"
)

const tipConfig = "tips:\n  - text: Find big files\n    command: du -ah . | sort -h | tail\n  - text: Just a note\n"

const tipTemplate = `{{ with tip }}[{{ .Text }}|{{ .Command }}]{{ else }}[none]{{ end }} {{ tipLine }}`

// todaysTip is whichever of the two the date picks.
func todaysTip(e *liveEnv) config.Tip {
	cfg, err := config.Load(e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	return *tips.Pick(cfg.Tips, nil, e.now)
}

func TestTipsInTemplates(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig)
	want := todaysTip(e)
	wantOut := "[" + want.Text + "|" + want.Command + "] " + tips.Line(&want)
	if err := Run(e.options()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(e.dir, "motd")); got != wantOut {
		t.Errorf("run: %q, want %q", got, wantOut)
	}
	e.refresh()
	if got := e.show(); got != wantOut {
		t.Errorf("show: %q, want %q", got, wantOut)
	}

	e.configure("")
	if got := e.show(); got != "[none] " {
		t.Errorf("without tips: %q", got)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTipChangesWithTheDate(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig)
	seen := map[string]bool{}
	for range 2 {
		seen[e.show()] = true
		e.now = e.now.Add(24 * time.Hour)
	}
	if len(seen) != 2 {
		t.Errorf("two days, one tip: %v", seen)
	}
}

func TestTipKnownRetiresTheTipEverywhere(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig+"cache_ttl: 1h\n")
	today := todaysTip(e)
	if err := Run(e.options()); err != nil { // fills the cache
		t.Fatal(err)
	}
	if err := TipKnown(e.options(), ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.out.String(), "Retired") || !strings.Contains(e.out.String(), today.Text) {
		t.Errorf("output: %q", e.out.String())
	}
	if err := Run(e.options()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(e.dir, "motd")); strings.Contains(got, today.Text) {
		t.Errorf("a cached run still shows the retired tip: %q", got)
	}
	if got := e.show(); strings.Contains(got, today.Text) {
		t.Errorf("show: %q", got)
	}

	// By id, and until none is left.
	other := tips.ID(config.Tip{Text: "Just a note"})
	if today.Text == "Just a note" {
		other = tips.ID(config.Tip{Text: "Find big files"})
	}
	if err := TipKnown(e.options(), other); err != nil {
		t.Fatal(err)
	}
	if got := e.show(); got != "[none] " {
		t.Errorf("all learned: %q", got)
	}
	if err := TipKnown(e.options(), ""); err == nil || !strings.Contains(err.Error(), "no tip") {
		t.Errorf("err = %v", err)
	}
}

func TestTipKnownErrors(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig)
	if err := TipKnown(e.options(), "deadbeef"); err == nil || !strings.Contains(err.Error(), "motdy tip list") {
		t.Errorf("err = %v", err)
	}
	o := e.options()
	o.ConfigPath = filepath.Join(e.dir, "missing.yaml")
	if err := TipKnown(o, ""); err == nil {
		t.Error("expected an error for a missing config")
	}
	// The store cannot be written.
	if err := os.WriteFile(filepath.Join(e.dir, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o = e.options()
	o.SnapshotDir = filepath.Join(e.dir, "blocked")
	if err := TipKnown(o, ""); err == nil {
		t.Error("expected an error when the store cannot be written")
	}
}

func TestTipPrintsTodaysTip(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig)
	today := todaysTip(e)
	if err := Tip(e.options()); err != nil {
		t.Fatal(err)
	}
	want := today.Text + "\n"
	if today.Command != "" {
		want += "  " + today.Command + "\n"
	}
	if e.out.String() != want {
		t.Errorf("got %q, want %q", e.out.String(), want)
	}

	e.configure("")
	if err := Tip(e.options()); err != nil || !strings.Contains(e.out.String(), "motdy tip add") {
		t.Errorf("no tips: %q, %v", e.out.String(), err)
	}
	o := e.options()
	o.ConfigPath = filepath.Join(e.dir, "missing.yaml")
	if err := Tip(o); err == nil {
		t.Error("expected an error for a missing config")
	}
}

func TestTipList(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, tipConfig)
	today := todaysTip(e)
	if err := TipKnown(e.options(), ""); err != nil {
		t.Fatal(err)
	}
	if err := TipList(e.options()); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(e.out.String()), "\n") {
		id := strings.Fields(line)[0]
		learned := strings.Contains(line, "learned")
		if learned != (id == tips.ID(today)) {
			t.Errorf("line %q: learned = %v", line, learned)
		}
	}
	if !strings.Contains(e.out.String(), "Find big files") || !strings.Contains(e.out.String(), "Just a note") {
		t.Errorf("output: %q", e.out.String())
	}

	e.configure("")
	if err := TipList(e.options()); err != nil || !strings.Contains(e.out.String(), "motdy tip add") {
		t.Errorf("no tips: %q, %v", e.out.String(), err)
	}
	o := e.options()
	o.ConfigPath = filepath.Join(e.dir, "missing.yaml")
	if err := TipList(o); err == nil {
		t.Error("expected an error for a missing config")
	}
}

func TestTipAdd(t *testing.T) {
	e := newLiveEnv(t, tipTemplate, "")
	if err := TipAdd(e.options(), "Tail a journal", "journalctl -fu motdy-refresh"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.out.String(), "Added") {
		t.Errorf("output: %q", e.out.String())
	}
	cfg, err := config.Load(e.cfg)
	if err != nil || len(cfg.Tips) != 1 || cfg.Tips[0].Command != "journalctl -fu motdy-refresh" {
		t.Errorf("%+v, %v", cfg, err)
	}
	if err := TipAdd(e.options(), "", ""); err == nil {
		t.Error("a tip needs text")
	}
}

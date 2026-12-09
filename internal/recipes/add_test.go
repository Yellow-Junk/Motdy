package recipes

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"motdy/internal/config"
)

func writeConfig(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("the file no longer loads: %v", err)
	}
	return cfg
}

func TestAddCreatesTheSection(t *testing.T) {
	path := writeConfig(t, "c.yaml", "# mine\ntemplate: onepiece\n")
	r, _ := Get("failed-units")
	if err := Add(path, r); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# mine\ntemplate: onepiece\n") {
		t.Errorf("the rest changed:\n%s", data)
	}
	if got := load(t, path).Reminders["failed-units"]; !reflect.DeepEqual(got, r.Reminder) {
		t.Errorf("reminder = %+v, want %+v", got, r.Reminder)
	}
}

func TestAddAppendsToExistingReminders(t *testing.T) {
	original := "template: x\nreminders:\n  nvim:\n    every: 14d\n  # the updates\n  dnf:\n    check: |\n      echo 1\n\n# other\ncache_ttl: 5m\n"
	path := writeConfig(t, "c.yaml", original)
	r, _ := Get("reboot-required")
	if err := Add(path, r); err != nil {
		t.Fatal(err)
	}
	cfg := load(t, path)
	if len(cfg.Reminders) != 3 || cfg.Reminders["nvim"].Every != "14d" || cfg.Reminders["dnf"].Check != "echo 1\n" || cfg.CacheTTL != "5m" {
		t.Errorf("config = %+v", cfg)
	}
	if !reflect.DeepEqual(cfg.Reminders["reboot-required"], r.Reminder) {
		t.Errorf("recipe was changed in transit: %+v", cfg.Reminders["reboot-required"])
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "  # the updates\n") || !strings.Contains(string(data), "\n\n# other\ncache_ttl: 5m\n") {
		t.Errorf("comments or layout lost:\n%s", data)
	}
}

// Every recipe must survive the trip through a config file unchanged, scripts
// with quotes, dollars and backslashes included.
func TestEveryRecipeRoundTrips(t *testing.T) {
	for _, r := range All() {
		path := writeConfig(t, "c.yaml", "template: x\nreminders:\n  other:\n    every: 1d\n")
		if err := Add(path, r); err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
		if got := load(t, path).Reminders[r.Name]; !reflect.DeepEqual(got, r.Reminder) {
			t.Errorf("%s changed:\n got %+v\nwant %+v", r.Name, got, r.Reminder)
		}
	}
}

func TestAddRefusesWhatItCannotEdit(t *testing.T) {
	r, _ := Get("failed-units")
	for name, original := range map[string]string{
		"c.json": `{"template":"x"}`,
		"c.toml": "template = \"x\"\n",
		"a.yaml": "reminders: {}\n",
		"b.yaml": "{reminders: {a: {every: 1d}}}\n",
		"d.yaml": "not: [valid\n",
		"e.yaml": "reminders: &anchor\n  a:\n    every: 1d\n",
		"f.yaml": "reminders:\n  failed-units:\n    every: 1d\n",
		"g.yaml": "reminders:\n  a:\n    text: |\n      first\n      # hash line\n",
	} {
		path := writeConfig(t, name, original)
		err := Add(path, r)
		if err == nil || !strings.Contains(err.Error(), "add it to") {
			if name != "f.yaml" || err == nil || !strings.Contains(err.Error(), "already") {
				t.Errorf("%s: err = %v", name, err)
			}
		}
		if data, _ := os.ReadFile(path); string(data) != original {
			t.Errorf("%s was changed to %q", name, data)
		}
	}
	if err := Add(filepath.Join(t.TempDir(), "missing.yaml"), r); err == nil {
		t.Error("a missing config cannot be added to")
	}
}

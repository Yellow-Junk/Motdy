package tips

import (
	"os"
	"path/filepath"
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

func tipsOf(t *testing.T, path string) []config.Tip {
	t.Helper()
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Tips
}

func TestAddCreatesTheList(t *testing.T) {
	path := writeConfig(t, "c.yaml", "# mine\ntemplate: onepiece\n")
	if err := Add(path, config.Tip{Text: "Find big files", Command: "du -ah . | sort -h | tail"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# mine\ntemplate: onepiece\n") {
		t.Errorf("the rest changed:\n%s", data)
	}
	if got := tipsOf(t, path); len(got) != 1 || got[0].Text != "Find big files" || got[0].Command != "du -ah . | sort -h | tail" {
		t.Errorf("tips = %+v", got)
	}
}

func TestAddAppendsToTheEndOfTheList(t *testing.T) {
	original := "template: x\n" +
		"tips:\n  - text: first\n    command: ls\n  # a comment inside\n  - text: second\n" +
		"\n# next section\nreminders:\n  a:\n    every: 1d\n"
	path := writeConfig(t, "c.yaml", original)
	if err := Add(path, config.Tip{Text: "third"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := strings.Replace(original, "  - text: second\n", "  - text: second\n  - text: third\n", 1)
	if string(data) != want {
		t.Errorf("got:\n%s\nwant:\n%s", data, want)
	}
	if got := tipsOf(t, path); len(got) != 3 || got[2].Text != "third" {
		t.Errorf("tips = %+v", got)
	}
}

func TestAddWhenTipsAreTheLastSectionOrUnindented(t *testing.T) {
	for _, original := range []string{
		"tips:\n- text: first\n",
		"tips:\n  - text: first",
		"tips:\n  - text: first\n\n\n",
	} {
		path := writeConfig(t, "c.yaml", original)
		if err := Add(path, config.Tip{Text: "second"}); err != nil {
			t.Fatalf("%q: %v", original, err)
		}
		if got := tipsOf(t, path); len(got) != 2 || got[1].Text != "second" {
			t.Errorf("%q: tips = %+v", original, got)
		}
	}
}

// Values that YAML would otherwise read as something else.
func TestAddQuotesAwkwardText(t *testing.T) {
	for _, text := range []string{"a: b", "# not a comment", "- dash", "it's \"quoted\"", "yes", "123", "tab\there", "ünïcode ▸", "{braces}"} {
		path := writeConfig(t, "c.yaml", "template: x\n")
		if err := Add(path, config.Tip{Text: text, Command: "echo '" + text + "'"}); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if got := tipsOf(t, path); len(got) != 1 || got[0].Text != text || got[0].Command != "echo '"+text+"'" {
			t.Errorf("%q: tips = %+v", text, got)
		}
	}
}

func TestAddRefusesWhatItCannotEdit(t *testing.T) {
	for name, original := range map[string]string{
		"c.json":  `{"template":"x"}`,
		"c.toml":  "template = \"x\"\n",
		"c.yaml":  "tips: []\n",
		"d.yaml":  "{tips: [{text: a}]}\n",
		"e.yaml":  "not: [valid\n",
		"g.yaml":  "tips: &anchor\n  - text: a\n",
		"h.yaml":  "tips:\n  - text: a\ntips:\n  - text: b\n",
		"i.yaml":  "\"tips\":\n  - text: a\n",
		"jj.yaml": "tips: !!seq\n  - text: a\n",
	} {
		path := writeConfig(t, name, original)
		err := Add(path, config.Tip{Text: "new"})
		if err == nil || !strings.Contains(err.Error(), "add it to") {
			t.Errorf("%s: err = %v", name, err)
		}
		if data, _ := os.ReadFile(path); string(data) != original {
			t.Errorf("%s was changed to %q", name, data)
		}
	}
}

func TestAddValidatesTheTip(t *testing.T) {
	path := writeConfig(t, "c.yaml", "template: x\n")
	for _, tip := range []config.Tip{{}, {Text: "  "}, {Text: "two\nlines"}, {Text: "ok", Command: "a\nb"}} {
		if err := Add(path, tip); err == nil {
			t.Errorf("%+v should be refused", tip)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != "template: x\n" {
		t.Errorf("changed: %q", data)
	}
	if err := Add(filepath.Join(t.TempDir(), "missing.yaml"), config.Tip{Text: "x"}); err == nil {
		t.Error("a missing config cannot be added to")
	}
}

func TestAddLongTips(t *testing.T) {
	long := strings.Repeat("a long sentence with: colons, and words ", 12)
	path := writeConfig(t, "c.yaml", "template: x\n")
	if err := Add(path, config.Tip{Text: long, Command: long}); err != nil {
		t.Fatal(err)
	}
	if got := tipsOf(t, path); len(got) != 1 || got[0].Text != long || got[0].Command != long {
		t.Errorf("tips = %+v", got)
	}
}

// Text that looks like a comment but is part of a block scalar must survive.
func TestAddNeverChangesExistingTips(t *testing.T) {
	for _, original := range []string{
		"tips:\n  - text: |\n      first line\n      # not a comment\n",
		"tips:\n  - text: a\n    command: |\n      echo hi\n      # still the command\nreminders: {}\n",
		"tips:\n  - text: >\n      folded\n\n      # trailing\n\n",
	} {
		path := writeConfig(t, "c.yaml", original)
		before := tipsOf(t, path)
		err := Add(path, config.Tip{Text: "new"})
		if data, _ := os.ReadFile(path); err == nil {
			// Accepted only if every existing tip is exactly as it was.
			got := tipsOf(t, path)
			if len(got) != len(before)+1 || got[len(got)-1].Text != "new" {
				t.Errorf("%q: tips = %+v", original, got)
			}
			for i := range before {
				if got[i] != before[i] {
					t.Errorf("%q: tip %d changed from %+v to %+v", original, i, before[i], got[i])
				}
			}
		} else if string(data) != original {
			t.Errorf("%q: refused but changed to %q", original, data)
		}
	}
}

func TestAddNeverChangesOtherSettings(t *testing.T) {
	original := "tips:\n  - text: a\ncache_ttl: 5m\nvariables:\n  Greeting: hi\n"
	path := writeConfig(t, "c.yaml", original)
	if err := Add(path, config.Tip{Text: "b"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.CacheTTL != "5m" || cfg.Variables["Greeting"] != "hi" || len(cfg.Tips) != 2 {
		t.Errorf("%+v, %v", cfg, err)
	}
}

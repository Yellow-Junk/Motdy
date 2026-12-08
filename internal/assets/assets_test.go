package assets

import (
	"slices"
	"testing"

	"motdy/internal/config"
)

func TestTemplates(t *testing.T) {
	want := []string{"brutalist", "clean", "cyberpunk", "default", "fresh", "military", "minimal", "monkeypark", "onepiece", "retro", "sunset"}
	if got := TemplateNames(); !slices.Equal(got, want) {
		t.Errorf("TemplateNames() = %v; want %v", got, want)
	}
	for _, name := range want {
		if data, ok := Template(name); !ok || len(data) == 0 {
			t.Errorf("Template(%q) is missing or empty", name)
		}
	}
	if _, ok := Template("RETRO"); !ok {
		t.Error("template names should be case-insensitive")
	}
	if _, ok := Template("nope"); ok {
		t.Error("unknown template should not resolve")
	}
}

func TestDefaultConfig(t *testing.T) {
	for _, path := range []string{"/home/u/template.tmpl", `/odd: dir #1/"t".tmpl`} {
		cfg, err := config.Parse(DefaultConfig(path), config.FormatYAML)
		if err != nil {
			t.Fatalf("default config for %q does not parse: %v", path, err)
		}
		if cfg.Template != path {
			t.Errorf("Template = %q; want %q", cfg.Template, path)
		}
	}
}

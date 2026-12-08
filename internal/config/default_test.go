package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPath(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MOTDY_CONFIG", "")
	old := systemDir
	systemDir = system
	t.Cleanup(func() { systemDir = old })

	check := func(want string) {
		t.Helper()
		if got := DefaultPath(); got != want {
			t.Errorf("DefaultPath() = %q; want %q", got, want)
		}
	}
	create := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	check(filepath.Join(system, "config.yaml")) // nothing exists yet
	check(create(filepath.Join(system, "config.toml")))
	userJSON := create(filepath.Join(home, ".config", "motdy", "config.json"))
	check(userJSON) // the user config beats the system one
	check(create(filepath.Join(home, ".config", "motdy", "config.yaml")))

	t.Setenv("MOTDY_CONFIG", "/from/env.yaml")
	check("/from/env.yaml")
}

func TestParseAndLoadErrors(t *testing.T) {
	if _, err := Parse(nil, Format(99)); err == nil {
		t.Error("expected an error for an unknown format")
	}
	for _, format := range []Format{FormatJSON, FormatYAML, FormatTOML} {
		if _, err := Parse([]byte("{{{"), format); err == nil {
			t.Errorf("format %d: expected a syntax error", format)
		}
	}
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Error("expected an error for a missing file")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Error("expected a parse error")
	}
}

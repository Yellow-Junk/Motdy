package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motdy/internal/config"
	"motdy/internal/recipes"
)

func TestRecipesCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("template: minimal\noutput: \"-\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := realMain(append([]string{"-config", cfg}, args...), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := run("recipes")
	if code != 0 {
		t.Fatalf("recipes = %d, %q", code, errOut)
	}
	for _, r := range recipes.All() {
		if !strings.Contains(out, r.Name) || !strings.Contains(out, r.Description) {
			t.Errorf("listing lacks %s:\n%s", r.Name, out)
		}
	}
	if !strings.Contains(out, "motdy recipes add <name>") {
		t.Errorf("listing does not say how to add one:\n%s", out)
	}

	if code, out, errOut := run("recipes", "add", "failed-units"); code != 0 || out != "Added reminder failed-units to "+cfg+"\n" {
		t.Errorf("add = %d, %q, %q", code, out, errOut)
	}
	loaded, err := config.Load(cfg)
	if err != nil || loaded.Reminders["failed-units"].Check == "" {
		t.Errorf("config after add: %+v, %v", loaded, err)
	}
	if code, _, errOut := run("recipes", "add", "failed-units"); code != 1 || !strings.Contains(errOut, "already") {
		t.Errorf("adding twice = %d, %q", code, errOut)
	}
	for _, args := range [][]string{{"recipes", "add"}, {"recipes", "add", "nope"}, {"recipes", "add", "a", "b"}, {"recipes", "bogus"}} {
		if code, _, errOut := run(args...); code != 1 || !strings.HasPrefix(errOut, "motdy: ") {
			t.Errorf("%v = %d, %q; want a failure", args, code, errOut)
		}
	}
	if _, _, usage := run("-h"); !strings.Contains(usage, "motdy [flags] recipes") {
		t.Errorf("usage does not mention recipes: %q", usage)
	}
}

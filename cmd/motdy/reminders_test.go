package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemindersCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("template: minimal\noutput: \"-\"\nreminders:\n  nvim:\n    every: 14d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := realMain(append([]string{"-config", cfg}, args...), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	code, out, errOut := run("reminders")
	if code != 0 || !strings.HasPrefix(out, "NAME") || !strings.Contains(out, "nvim") || !strings.Contains(out, "never done") {
		t.Errorf("reminders = %d, %q, %q", code, out, errOut)
	}
	if code, _, errOut := run("reminders", "extra"); code != 1 || !strings.HasPrefix(errOut, "motdy: ") {
		t.Errorf("with an argument = %d, %q", code, errOut)
	}
	if _, _, usage := run("-h"); !strings.Contains(usage, "motdy [flags] reminders") {
		t.Errorf("usage does not mention reminders: %q", usage)
	}
}

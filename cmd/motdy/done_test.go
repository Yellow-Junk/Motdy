package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoneCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.yaml")
	content := "template: minimal\noutput: \"-\"\nreminders:\n  nvim:\n    every: 14d\n"
	if err := os.WriteFile(cfg, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := realMain(append([]string{"-config", cfg}, args...), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	if code, out, errOut := run("done", "nvim"); code != 0 || out != "Marked done: nvim\n" {
		t.Errorf("done = %d, %q, %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".local", "state", "motdy", "reminders", "nvim")); err != nil {
		t.Errorf("no record written: %v", err)
	}
	for _, args := range [][]string{{"done"}, {"done", "nope"}, {"bogus"}} {
		if code, _, errOut := run(args...); code != 1 || !strings.HasPrefix(errOut, "motdy: ") {
			t.Errorf("%v = %d, %q; want a failure", args, code, errOut)
		}
	}
	if _, _, usage := run("-h"); !strings.Contains(usage, "motdy [flags] done <name>") {
		t.Errorf("usage does not mention done: %q", usage)
	}
}

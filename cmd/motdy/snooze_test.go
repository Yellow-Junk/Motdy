package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnoozeCommand(t *testing.T) {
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

	if code, out, errOut := run("snooze", "nvim"); code != 0 || !strings.HasPrefix(out, "Snoozed nvim until ") {
		t.Errorf("snooze = %d, %q, %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".local", "state", "motdy", "reminders", ".snooze", "nvim")); err != nil {
		t.Errorf("no record written: %v", err)
	}
	if _, out, _ := run("status"); strings.Contains(out, "nvim") {
		t.Errorf("still listed: %q", out)
	}
	if code, out, _ := run("snooze", "nvim", "1w"); code != 0 || !strings.HasPrefix(out, "Snoozed nvim until ") {
		t.Errorf("with a duration = %d, %q", code, out)
	}
	if code, out, _ := run("snooze", "nvim", "0"); code != 0 || out != "Snooze cancelled for nvim\n" {
		t.Errorf("cancel = %d, %q", code, out)
	}
	for _, args := range [][]string{{"snooze"}, {"snooze", "nope"}, {"snooze", "nvim", "soon"}, {"snooze", "nvim", "1d", "2d"}} {
		if code, _, errOut := run(args...); code != 1 || !strings.HasPrefix(errOut, "motdy: ") {
			t.Errorf("%v = %d, %q; want a failure", args, code, errOut)
		}
	}
	if _, _, usage := run("-h"); !strings.Contains(usage, "motdy [flags] snooze <name> [duration]") {
		t.Errorf("usage does not mention snooze: %q", usage)
	}
}

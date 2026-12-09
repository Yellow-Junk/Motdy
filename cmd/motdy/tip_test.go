package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTipCommands(t *testing.T) {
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

	if code, out, _ := run("tip"); code != 0 || !strings.Contains(out, "motdy tip add") {
		t.Errorf("no tips: %d, %q", code, out)
	}
	if code, out, errOut := run("tip", "add", "Find big files", "du -ah . | sort -h | tail"); code != 0 || out != "Added: Find big files\n" {
		t.Fatalf("add = %d, %q, %q", code, out, errOut)
	}
	if code, out, _ := run("tip"); code != 0 || out != "Find big files\n  du -ah . | sort -h | tail\n" {
		t.Errorf("tip = %d, %q", code, out)
	}
	code, out, _ := run("tip", "list")
	fields := strings.Fields(out)
	if code != 0 || len(fields) < 2 || !strings.Contains(out, "Find big files: du -ah") {
		t.Fatalf("list = %d, %q", code, out)
	}
	if code, out, _ := run("tip", "known", fields[0]); code != 0 || out != "Retired: Find big files\n" {
		t.Errorf("known = %d, %q", code, out)
	}
	if _, out, _ := run("tip", "list"); !strings.Contains(out, "(learned)") {
		t.Errorf("list after known: %q", out)
	}
	if _, out, _ := run("tip"); !strings.Contains(out, "know all your tips") {
		t.Errorf("all learned: %q", out)
	}
	if code, out, _ := run("tip", "add", "A note only"); code != 0 || out != "Added: A note only\n" {
		t.Errorf("add without command = %d, %q", code, out)
	}
	if code, out, _ := run("tip", "known"); code != 0 || out != "Retired: A note only\n" {
		t.Errorf("known without id = %d, %q", code, out)
	}
}

func TestTipCommandErrors(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("template: minimal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"tip", "add"},
		{"tip", "add", "a", "b", "c"},
		{"tip", "list", "extra"},
		{"tip", "known", "a", "b"},
		{"tip", "bogus"},
		{"tip", "known", "deadbeef"},
		{"tip", "extra", "args", "here", "now"},
	} {
		var stdout, stderr bytes.Buffer
		code := realMain(append([]string{"-config", cfg}, args...), &stdout, &stderr)
		if code != 1 || !strings.HasPrefix(stderr.String(), "motdy: ") {
			t.Errorf("%v = %d, %q; want a failure", args, code, stderr.String())
		}
	}
	var out bytes.Buffer
	realMain([]string{"-h"}, &out, &out)
	if !strings.Contains(out.String(), "motdy [flags] tip") {
		t.Errorf("usage does not mention tip: %q", out.String())
	}
}

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestRealMain(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("template: minimal\noutput: \"-\"\nvariables:\n  Hostname: testbox\n  PublicIp: \"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"version", []string{"-version"}, 0, "Motdy Version: dev", ""},
		{"list", []string{"-list"}, 0, "Hostname", ""},
		{"help is not a failure", []string{"-h"}, 0, "", "-config"},
		{"unknown flag", []string{"-nope"}, 1, "", "flag provided but not defined"},
		{"render", []string{"-config", cfg, "-no-color"}, 0, "testbox", ""},
		{"missing config", []string{"-config", filepath.Join(dir, "none.yaml")}, 1, "", "motdy: load config"},
		{"install rejects bad mode", []string{"-install", "-mode", "bogus"}, 1, "", "unknown -mode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := realMain(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code = %d; want %d (stderr: %s)", code, tt.code, stderr.String())
			}
			if !strings.Contains(stdout.String(), tt.stdout) {
				t.Errorf("stdout = %q; want %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderr) {
				t.Errorf("stderr = %q; want %q", stderr.String(), tt.stderr)
			}
		})
	}

	for _, arg := range []string{"-version", "-list"} {
		if code := realMain([]string{arg}, brokenWriter{}, &bytes.Buffer{}); code != 1 {
			t.Errorf("%s with a broken stdout: exit code = %d; want 1", arg, code)
		}
	}
}

// TestMainProcess runs main() itself in a child process, since it exits.
func TestMainProcess(t *testing.T) {
	if os.Getenv("MOTDY_RUN_MAIN") == "1" {
		os.Args = []string{"motdy", "-version"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestMainProcess")
	cmd.Env = append(os.Environ(), "MOTDY_RUN_MAIN=1")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "Motdy Version") {
		t.Fatalf("main() = %q, %v", out, err)
	}
}

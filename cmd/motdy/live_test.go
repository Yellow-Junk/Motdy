package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func motdy(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := realMain(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestLiveCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.yaml")
	tmpl := filepath.Join(dir, "t.tmpl")
	if err := os.WriteFile(tmpl, []byte("{{.Greeting}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := "template: " + tmpl + "\noutput: " + filepath.Join(dir, "motd") +
		"\ncommands:\n  Greeting: echo hello\nreminders:\n  updates:\n    check: echo 3\n"
	if err := os.WriteFile(cfg, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := motdy("-config", cfg, "refresh"); code != 0 || out != "" || errOut != "" {
		t.Fatalf("refresh = %d, %q, %q", code, out, errOut)
	}
	if code, out, errOut := motdy("-config", cfg, "-no-color", "show"); code != 0 || !strings.HasPrefix(out, "hello\n") || !strings.Contains(out, "updates (3)") {
		t.Errorf("show = %d, %q, %q", code, out, errOut)
	}
	if code, out, _ := motdy("-config", cfg, "status"); code != 0 || out != "updates\t3\n" {
		t.Errorf("status = %d, %q", code, out)
	}
}

func TestLiveCommandsRejectArguments(t *testing.T) {
	for _, command := range []string{"refresh", "show", "status"} {
		code, _, errOut := motdy(command, "-no-color")
		if code != 1 || !strings.Contains(errOut, "takes no arguments") {
			t.Errorf("%s with arguments = %d, %q", command, code, errOut)
		}
	}
}

func TestUsageListsLiveCommands(t *testing.T) {
	_, _, usage := motdy("-h")
	for _, want := range []string{"refresh", "show", "status", "live"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q:\n%s", want, usage)
		}
	}
}

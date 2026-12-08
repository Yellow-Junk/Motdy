package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installSandbox keeps the real home, crontab and systemd out of reach.
func installSandbox(t *testing.T) (flags []string, bin, config string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", filepath.Join(dir, "no-tools"))
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("ZDOTDIR", "")
	bin = filepath.Join(dir, "bin", "motdy")
	config = filepath.Join(dir, "cfg", "config.yaml")
	return []string{"-install-bin", bin, "-install-config", config, "-install-template", filepath.Join(dir, "cfg", "t.tmpl")}, bin, config
}

func runCLI(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := realMain(args, &out, &out)
	return code, out.String()
}

func TestInstallAndUninstallCommands(t *testing.T) {
	flags, bin, config := installSandbox(t)
	code, out := runCLI(t, append(flags, "-mode", "none", "-theme", "fresh", "install")...)
	if code != 0 {
		t.Fatalf("install: %d\n%s", code, out)
	}
	if data, err := os.ReadFile(config); err != nil || !strings.Contains(string(data), "\ntemplate: fresh\n") {
		t.Errorf("config: %v", err)
	}

	code, out = runCLI(t, append(flags, "-force", "-purge", "uninstall")...)
	if code != 0 {
		t.Fatalf("uninstall: %d\n%s", code, out)
	}
	for _, path := range []string{bin, config} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s remains", path)
		}
	}
}

func TestInstallCommandErrors(t *testing.T) {
	flags, bin, _ := installSandbox(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"-theme", "nope", "install"}, "unknown theme"},
		{[]string{"-interval", "7m", "install"}, "unsupported -interval"},
		{[]string{"install", "-mode", "none"}, "flags go before the command"},
		{[]string{"uninstall", "now"}, "flags go before the command"},
		{[]string{"-config", "x.yaml", "uninstall"}, "use -install-config"},
		{[]string{"-template", "x.tmpl", "-install"}, "use -install-config"},
		{[]string{"-purge", "install"}, "-purge only applies to uninstall"},
		{[]string{"-theme", "fresh"}, "-theme and -interval only apply to install"},
		{[]string{"-theme", "fresh", "uninstall"}, "-theme and -interval only apply to install"},
	} {
		code, out := runCLI(t, append(flags, tt.args...)...)
		if code == 0 || !strings.Contains(out, tt.want) {
			t.Errorf("%v: code %d, output %q, want %q", tt.args, code, out, tt.want)
		}
	}
	if _, err := os.Stat(bin); err == nil {
		t.Error("a rejected command installed something")
	}
}

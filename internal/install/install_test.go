package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testBin = "/home/user/.local/bin/motdy"

func TestCronEntryIn(t *testing.T) {
	crontab := "0 * * * * /usr/bin/backup\n@hourly " + testBin + " -config /etc/motdy/config.yaml\n"

	if !cronEntryIn(crontab, testBin) {
		t.Error("expected cron entry for motdy binary to be detected")
	}
	if cronEntryIn(crontab, "/usr/bin/motdy") {
		t.Error("different binary path should not match")
	}
	if cronEntryIn("", testBin) {
		t.Error("empty crontab should not match")
	}
}

// Only jobs the installer wrote may go: ones with its marker, and the exact
// form of the 0.3.0 installer is only removed after asking.
func TestRemoveCronLines(t *testing.T) {
	mine := "@daily " + testBin + " -config /etc/motdy/config.yaml\n" +
		"0 8 * * 1 " + testBin + " -output /srv/report\n" +
		"@reboot cd /srv && " + testBin + "\n" +
		// Looks like 0.3.0, but only the user can tell.
		"@hourly " + testBin + " -config /c.yaml -template /t.tmpl\n"
	crontab := "0 * * * * /usr/bin/backup\n" +
		rcMarker + "\n@hourly " + testBin + " -config /etc/motdy/config.yaml\n" +
		mine

	got, removed := removeCronLines(crontab, testBin)
	if want := "0 * * * * /usr/bin/backup\n" + mine; !removed || got != want {
		t.Errorf("removed = %v, got:\n%s\nwant:\n%s", removed, got, want)
	}
	if _, removed := removeCronLines(mine, testBin); removed {
		t.Error("hand-written jobs are not ours")
	}
	if _, removed := removeCronLines(crontab, "/opt/other"); removed {
		t.Error("expected no removal for absent binary path")
	}
}

func TestShellRCPath(t *testing.T) {
	tests := []struct {
		shell   string
		wantEnd string
		wantErr bool
	}{
		{"/bin/zsh", ".zshrc", false},
		{"/usr/bin/bash", ".bashrc", false},
		{"fish", filepath.Join(".config", "fish", "conf.d", "motdy.fish"), false},
		{"/bin/dash", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.shell, func(t *testing.T) {
			t.Setenv("SHELL", tt.shell)
			t.Setenv("ZDOTDIR", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			got, err := shellRCPath()
			if (err != nil) != tt.wantErr {
				t.Fatalf("shellRCPath() error = %v; wantErr %v", err, tt.wantErr)
			}
			if err == nil && !strings.HasSuffix(got, tt.wantEnd) {
				t.Errorf("shellRCPath() = %q; want suffix %q", got, tt.wantEnd)
			}
		})
	}
}

func TestAddShellEntry(t *testing.T) {
	dir := t.TempDir()
	rcPath := filepath.Join(dir, ".zshrc")
	if err := os.WriteFile(rcPath, []byte("export EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := testBin + " -config /home/user/.config/motdy/config.yaml -output -"

	added, err := addShellEntry(rcPath, testBin, command)
	if err != nil || !added {
		t.Fatalf("addShellEntry() = %v, %v; want true, nil", added, err)
	}

	data, _ := os.ReadFile(rcPath)
	content := string(data)
	if !strings.Contains(content, rcMarker) || !strings.Contains(content, command) {
		t.Errorf("rc file missing marker or command:\n%s", content)
	}
	if !strings.HasPrefix(content, "export EDITOR=vim") {
		t.Error("existing rc content was modified")
	}

	// Idempotent: a second call must not append again.
	added, err = addShellEntry(rcPath, testBin, command)
	if err != nil || added {
		t.Errorf("second addShellEntry() = %v, %v; want false, nil", added, err)
	}
	data, _ = os.ReadFile(rcPath)
	if strings.Count(string(data), command) != 1 {
		t.Error("command was appended more than once")
	}
}

func TestRemoveShellEntry(t *testing.T) {
	dir := t.TempDir()
	rcPath := filepath.Join(dir, ".zshrc")
	command := testBin + " -output -"
	original := "export EDITOR=vim\n" + rcMarker + "\n" + command + "\nexport PAGER=less\n"
	if err := os.WriteFile(rcPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	if !shellEntryExists(rcPath, testBin) {
		t.Fatal("expected shell entry to be detected")
	}

	if err := removeShellEntry(rcPath, testBin); err != nil {
		t.Fatalf("removeShellEntry() failed: %v", err)
	}

	data, _ := os.ReadFile(rcPath)
	got := string(data)
	if strings.Contains(got, testBin) || strings.Contains(got, rcMarker) {
		t.Errorf("motdy lines still present:\n%s", got)
	}
	if !strings.Contains(got, "export EDITOR=vim") || !strings.Contains(got, "export PAGER=less") {
		t.Errorf("unrelated lines were removed:\n%s", got)
	}
	if shellEntryExists(rcPath, testBin) {
		t.Error("entry should no longer be detected after removal")
	}
}

func TestSelectMode(t *testing.T) {
	tests := []struct {
		name  string
		mode  string
		input string
		want  runMode
	}{
		{"flag cron", "cron", "", modeCron},
		{"flag shell", "shell", "", modeShell},
		{"flag none", "none", "", modeNone},
		{"prompt 1", "", "1\n", modeLive},
		{"prompt 2", "", "2\n", modeCron},
		{"prompt 3", "", "3\n", modeShell},
		{"prompt 4", "", "4\n", modeCronShell},
		{"prompt 5", "", "5\n", modeNone},
		{"prompt word", "", "shell\n", modeShell},
		{"prompt empty defaults live", "", "\n", modeLive},
		{"non-interactive defaults live", "", "", modeLive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &Options{
				Mode:   tt.mode,
				Stdout: &bytes.Buffer{},
				Stdin:  strings.NewReader(tt.input),
			}
			if got := o.selectMode(); got != tt.want {
				t.Errorf("selectMode() = %v; want %v", got, tt.want)
			}
		})
	}
}

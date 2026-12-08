package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motdy/internal/sysinfo"
)

// fixedNow is a deterministic Wednesday (2026-09-30).
func fixedNow() time.Time {
	return time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
}

// fakeRunner returns canned output per command, or an error for unknown
// commands.
func fakeRunner(outputs map[string]string) Runner {
	return func(command string) (string, error) {
		if out, ok := outputs[command]; ok {
			return out, nil
		}
		return "", fmt.Errorf("unknown command %q", command)
	}
}

// fakeVariables returns a builtin registry with deterministic providers plus
// a call counter for laziness assertions.
func fakeVariables(calls *map[string]int) map[string]sysinfo.Variable {
	var mu sync.Mutex
	count := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		(*calls)[name]++
	}
	return map[string]sysinfo.Variable{
		"Hostname": {Provider: func() (string, error) {
			count("Hostname")
			return "testhost.example.com", nil
		}},
		"DistroID": {Provider: func() (string, error) {
			count("DistroID")
			return "fedora", nil
		}},
		"PublicIp": {Provider: func() (string, error) {
			count("PublicIp")
			return "", errors.New("network unavailable")
		}},
	}
}

// writeFile is a small test helper creating a file under dir.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", name, err)
	}
	return path
}

func TestRun_EndToEnd(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}

	templatePath := writeFile(t, dir, "motd.tmpl",
		"Host: {{ .Hostname }} | User: {{ .User }} | Task: {{ .DailyTask }}")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
commands:
  User: "get-user"
weekday_commands:
  Wednesday:
    DailyTask: "get-task"
  Monday:
    DailyTask: "get-monday-task"
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner: fakeRunner(map[string]string{
			"get-user": "testuser",
			"get-task": "update plugins",
		}),
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}

	want := "Host: testhost.example.com | User: testuser | Task: update plugins"
	if string(out) != want {
		t.Errorf("output = %q; want %q", string(out), want)
	}

	// Hostname is referenced by the template so it must be resolved exactly
	// once; PublicIp is not referenced and must stay lazy (never invoked).
	if calls["Hostname"] != 1 {
		t.Errorf("Hostname provider called %d times; want 1", calls["Hostname"])
	}
	if calls["PublicIp"] != 0 {
		t.Errorf("PublicIp provider called %d times; want 0 (lazy)", calls["PublicIp"])
	}
}

func TestRun_DynamicCommandOnBuiltinSwitch(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}

	templatePath := writeFile(t, dir, "motd.tmpl", "Updates: {{ .Updates }}")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
dynamic_commands:
  Updates:
    switch_var: DistroID
    cases:
      fedora: "check-fedora-updates"
      ubuntu: "check-ubuntu-updates"
    default: "check-unknown"
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner: fakeRunner(map[string]string{
			"check-fedora-updates": "5 updates",
			"check-unknown":        "Unknown",
		}),
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	if string(out) != "Updates: 5 updates" {
		t.Errorf("output = %q; want %q", string(out), "Updates: 5 updates")
	}
}

func TestRun_CommandError(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}

	templatePath := writeFile(t, dir, "motd.tmpl", "Value: [{{ .Broken }}]")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
commands:
  Broken: "explode"
`)

	var stderr bytes.Buffer
	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner:     fakeRunner(map[string]string{}),
		Stderr:     &stderr,
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	if string(out) != "Value: [[Error running command]]" {
		t.Errorf("output = %q; want %q", string(out), "Value: [[Error running command]]")
	}
	if stderr.Len() == 0 {
		t.Error("expected a warning on stderr for the failed command")
	}
}

func TestRun_StdoutOutput(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}

	templatePath := writeFile(t, dir, "motd.tmpl", "hi {{ .Hostname }}")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: "-"
`)

	var stdout bytes.Buffer
	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner:     fakeRunner(nil),
		Stdout:     &stdout,
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}
	if stdout.String() != "hi testhost.example.com" {
		t.Errorf("stdout = %q; want %q", stdout.String(), "hi testhost.example.com")
	}
}

func TestRun_CommandOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}

	templatePath := writeFile(t, dir, "motd.tmpl", "{{ .Hostname }}")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
commands:
  Hostname: "custom-hostname-cmd"
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner: fakeRunner(map[string]string{
			"custom-hostname-cmd": "overridden",
		}),
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	if string(out) != "overridden" {
		t.Errorf("output = %q; want %q", string(out), "overridden")
	}
}

func TestRun_CommandsRunInParallel(t *testing.T) {
	dir := t.TempDir()

	templatePath := writeFile(t, dir, "motd.tmpl", "{{ .One }} {{ .Two }}")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
commands:
  One: "cmd-one"
  Two: "cmd-two"
`)

	// Each command takes 200ms; run serially this would take >= 400ms.
	start := time.Now()
	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner: func(command string) (string, error) {
			time.Sleep(200 * time.Millisecond)
			return command, nil
		},
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}
	if elapsed >= 350*time.Millisecond {
		t.Errorf("commands appear serialized: took %s; want < 350ms", elapsed)
	}
}

func TestShellRunner_Timeout(t *testing.T) {
	runner := shellRunner(50 * time.Millisecond)
	start := time.Now()
	_, err := runner("sleep 5")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected a timeout error for a sleeping command")
	}
	if elapsed >= 2*time.Second {
		t.Errorf("command was not cut off: took %s", elapsed)
	}
}

func TestRun_CachesRenderedOutput(t *testing.T) {
	dir := t.TempDir()

	templatePath := writeFile(t, dir, "motd.tmpl", "value: {{ .Val }}")
	outputPath := filepath.Join(dir, "motd.out")
	cachePath := filepath.Join(dir, "cache", "motd")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
cache_ttl: 5m
cache_file: `+cachePath+`
commands:
  Val: "get-value"
`)

	runs := 0
	opts := Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner: func(command string) (string, error) {
			runs++
			return fmt.Sprintf("run-%d", runs), nil
		},
	}

	// First run populates the cache.
	if err := Run(opts); err != nil {
		t.Fatalf("first Run() failed: %v", err)
	}
	if out, _ := os.ReadFile(outputPath); string(out) != "value: run-1" {
		t.Fatalf("first run output = %q; want %q", string(out), "value: run-1")
	}

	// Second run within the TTL must not execute any commands.
	if err := Run(opts); err != nil {
		t.Fatalf("cached Run() failed: %v", err)
	}
	if runs != 1 {
		t.Errorf("runner executed %d times; want 1 (second run served from cache)", runs)
	}
	if out, _ := os.ReadFile(outputPath); string(out) != "value: run-1" {
		t.Errorf("cached run output = %q; want %q", string(out), "value: run-1")
	}

	// Past the TTL the variables are resolved again: age the cache file
	// beyond the TTL instead of moving the clock, since the file's mtime is
	// real wall time.
	stale := fixedNow().Add(-6 * time.Minute)
	if err := os.Chtimes(cachePath, stale, stale); err != nil {
		t.Fatalf("failed to age cache file: %v", err)
	}
	if err := Run(opts); err != nil {
		t.Fatalf("stale-cache Run() failed: %v", err)
	}
	if runs != 2 {
		t.Errorf("runner executed %d times; want 2 after TTL expiry", runs)
	}
	if out, _ := os.ReadFile(outputPath); string(out) != "value: run-2" {
		t.Errorf("post-expiry output = %q; want %q", string(out), "value: run-2")
	}
}

func TestDurationSetting(t *testing.T) {
	tests := []struct {
		name       string
		opt        time.Duration
		env        string
		configured string
		fallback   time.Duration
		want       time.Duration
	}{
		{"option wins", time.Second, "2s", "3s", time.Minute, time.Second},
		{"env over config", 0, "2s", "3s", time.Minute, 2 * time.Second},
		{"config over fallback", 0, "", "3s", time.Minute, 3 * time.Second},
		{"fallback", 0, "", "", time.Minute, time.Minute},
		{"explicit zero disables", 0, "0", "", time.Minute, 0},
		{"invalid env falls to config", 0, "bogus", "3s", time.Minute, 3 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MOTDY_TEST_DUR", tt.env)
			o := &Options{Stderr: io.Discard}
			o.withDefaults()
			got := o.durationSetting(tt.opt, "MOTDY_TEST_DUR", tt.configured, tt.fallback)
			if got != tt.want {
				t.Errorf("durationSetting() = %s; want %s", got, tt.want)
			}
		})
	}
}

func TestRun_BuiltinTemplate(t *testing.T) {
	dir := t.TempDir()
	calls := map[string]int{}
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: minimal
output: `+outputPath+`
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&calls),
		Runner:     fakeRunner(nil),
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	if !strings.Contains(string(out), "testhost.example.com") {
		t.Errorf("output = %q; want it to contain the hostname", string(out))
	}
	if calls["Hostname"] != 1 {
		t.Errorf("Hostname provider called %d times; want 1", calls["Hostname"])
	}
}

func TestRun_BuiltinTemplateOverrideFlag(t *testing.T) {
	dir := t.TempDir()
	configPath := writeFile(t, dir, "config.yaml",
		`template: minimal
output: `+filepath.Join(dir, "motd.out")+`
`)

	var stdout bytes.Buffer
	err := Run(Options{
		ConfigPath:   configPath,
		TemplatePath: "cyberpunk.tmpl",
		OutputPath:   "-",
		Now:          fixedNow,
		Variables:    fakeVariables(&map[string]int{}),
		Runner:       fakeRunner(nil),
		Stdout:       &stdout,
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "TESTHOST.EXAMPLE.COM") {
		t.Errorf("stdout = %q; want cyberpunk banner with uppercased hostname", stdout.String())
	}
}

func TestRun_UnknownBuiltinTemplate(t *testing.T) {
	dir := t.TempDir()
	configPath := writeFile(t, dir, "config.yaml",
		`template: nope-not-a-theme
output: `+filepath.Join(dir, "motd.out")+`
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner:     fakeRunner(nil),
	})
	if err == nil {
		t.Fatal("expected an error for unknown template, got nil")
	}
	if !strings.Contains(err.Error(), "built-in") {
		t.Errorf("error = %q; want it to mention built-in templates", err.Error())
	}
}

func TestRun_FileTemplateShadowsBuiltin(t *testing.T) {
	dir := t.TempDir()
	templatePath := writeFile(t, dir, "minimal.tmpl", "custom: {{ .Hostname }}")
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`template: `+templatePath+`
output: `+outputPath+`
`)

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner:     fakeRunner(nil),
	})
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}
	out, _ := os.ReadFile(outputPath)
	if string(out) != "custom: testhost.example.com" {
		t.Errorf("output = %q; want file contents, not the built-in", string(out))
	}
}

func TestRun_MissingConfig(t *testing.T) {
	err := Run(Options{
		ConfigPath: "/nonexistent/path/to/config.yaml",
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner:     fakeRunner(nil),
	})
	if err == nil {
		t.Error("expected an error for missing config, got nil")
	}
}

func TestRun_MissingTemplate(t *testing.T) {
	dir := t.TempDir()
	outputPath := filepath.Join(dir, "motd.out")
	configPath := writeFile(t, dir, "config.yaml",
		`output: `+outputPath+"\n")

	err := Run(Options{
		ConfigPath: configPath,
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Runner:     fakeRunner(nil),
	})
	if err == nil {
		t.Error("expected an error for missing template, got nil")
	}
}

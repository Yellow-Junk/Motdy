package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"motdy/internal/config"
	"motdy/internal/sysinfo"
)

// renderRun runs motdy with the given template and extra config, returning
// stdout and stderr.
func renderRun(t *testing.T, tmpl, extra string, mutate func(*Options)) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	templatePath := writeFile(t, dir, "t.tmpl", tmpl)
	var stdout, stderr bytes.Buffer
	o := Options{
		ConfigPath: writeFile(t, dir, "config.yaml", "template: "+templatePath+"\noutput: \"-\"\n"+extra),
		Now:        fixedNow,
		Variables:  fakeVariables(&map[string]int{}),
		Stdout:     &stdout,
		Stderr:     &stderr,
	}
	if mutate != nil {
		mutate(&o)
	}
	err := Run(o)
	return stdout.String(), stderr.String(), err
}

func TestShellRunner(t *testing.T) {
	for _, timeout := range []time.Duration{0, time.Second} {
		if out, err := shellRunner(timeout)("echo '  hi  '"); err != nil || out != "hi" {
			t.Errorf("timeout %s: got %q, %v", timeout, out, err)
		}
		if _, err := shellRunner(timeout)("exit 3"); err == nil {
			t.Errorf("timeout %s: expected an error for a failing command", timeout)
		}
	}

	// A pipeline keeps stdout open in processes other than "sh" itself.
	start := time.Now()
	if _, err := shellRunner(100 * time.Millisecond)("sleep 5 | cat"); err == nil {
		t.Error("expected a timeout error")
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Errorf("pipeline was not cut off: took %s", elapsed)
	}

	// A successful command that leaves a background child still succeeds.
	start = time.Now()
	out, err := shellRunner(3 * time.Second)("echo ok; sleep 2 &")
	if err != nil || out != "ok" {
		t.Errorf("background child: got %q, %v", out, err)
	}
	if elapsed := time.Since(start); elapsed >= 1500*time.Millisecond {
		t.Errorf("waited for the background child: %s", elapsed)
	}
}

func TestRun_DefaultRunnerAndDefaults(t *testing.T) {
	out, _, err := renderRun(t, "{{ .A }}", "commands:\n  A: echo real\n", nil)
	if err != nil || out != "real" {
		t.Fatalf("got %q, %v", out, err)
	}

	var o Options
	t.Setenv("MOTDY_CONFIG", "/from/env.yaml")
	o.withDefaults()
	if o.Stdout == nil || o.Stderr == nil || o.Now == nil || o.Variables == nil || o.ConfigPath != "/from/env.yaml" {
		t.Errorf("defaults not applied: %+v", o)
	}
}

func TestRun_Precedence(t *testing.T) {
	var calls atomic.Int32
	counting := map[string]sysinfo.Variable{}
	for _, name := range []string{"FromCommand", "FromStatic", "FromDynamic"} {
		counting[name] = sysinfo.Variable{Provider: func() (string, error) {
			calls.Add(1)
			return "builtin", nil
		}}
	}
	extra := `commands:
  FromCommand: echo command
  Day: echo plain
weekday_commands:
  Wednesday:
    Day: echo weekday
variables:
  FromStatic: static
dynamic_commands:
  FromDynamic:
    default: echo dynamic
`
	out, _, err := renderRun(t, "{{.FromCommand}} {{.Day}} {{.FromStatic}} {{.FromDynamic}}", extra,
		func(o *Options) { o.Variables = counting })
	if err != nil || out != "command weekday static dynamic" {
		t.Fatalf("got %q, %v", out, err)
	}
	if calls.Load() != 0 {
		t.Errorf("overridden built-ins were evaluated %d times", calls.Load())
	}
}

func TestRun_BuiltinsRunInParallel(t *testing.T) {
	slow := sysinfo.Variable{Provider: func() (string, error) {
		time.Sleep(200 * time.Millisecond)
		return "x", nil
	}}
	start := time.Now()
	_, _, err := renderRun(t, "{{.A}}{{.B}}{{.C}}", "", func(o *Options) {
		o.Variables = map[string]sysinfo.Variable{"A": slow, "B": slow, "C": slow}
	})
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 450*time.Millisecond {
		t.Errorf("built-ins appear serialized: %s", elapsed)
	}
}

func TestRun_DynamicCommandBranches(t *testing.T) {
	extra := `commands:
  Kind: echo b
dynamic_commands:
  FromCmd:
    switch_cmd: echo a
    cases: {a: echo matched-cmd}
  FromVar:
    switch_var: Kind
    cases: {b: echo matched-var}
  BrokenSwitch:
    switch_cmd: exit 1
    default: echo fallback
  Undefined:
    switch_var: NoSuchThing
  OnBuiltin:
    switch_var: PublicIp
    default: echo offline
`
	tmpl := "{{.FromCmd}},{{.FromVar}},{{.BrokenSwitch}},[{{.Undefined}}],{{.OnBuiltin}},[{{.PublicIp}}]"
	out, stderr, err := renderRun(t, tmpl, extra, nil)
	if err != nil || out != "matched-cmd,matched-var,fallback,[],offline,[]" {
		t.Fatalf("got %q, %v", out, err)
	}
	for _, want := range []string{"switch command", "is undefined", `could not resolve variable "PublicIp"`} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr %q lacks %q", stderr, want)
		}
	}
	if n := strings.Count(stderr, `could not resolve variable "PublicIp"`); n != 1 {
		t.Errorf("PublicIp resolved %d times; want 1", n)
	}
}

func TestRun_InvalidDurationWarns(t *testing.T) {
	out, stderr, err := renderRun(t, "ok", "command_timeout: \"5\"\n", nil)
	if err != nil || out != "ok" || !strings.Contains(stderr, "invalid duration") {
		t.Errorf("got %q, %q, %v", out, stderr, err)
	}
}

func TestRun_CacheIsInvalidatedByInputs(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	t.Setenv("MOTDY_CACHE_FILE", cache)
	t.Setenv("MOTDY_CACHE_TTL", "1h")
	t.Setenv("NO_COLOR", "")
	t.Setenv("SSH_CONNECTION", "")
	configPath := writeFile(t, dir, "config.yaml", "template: "+writeFile(t, dir, "a.tmpl", "A")+"\noutput: \"-\"\n")
	run := func(template string) string {
		t.Helper()
		var stdout bytes.Buffer
		if err := Run(Options{ConfigPath: configPath, TemplatePath: template, Stdout: &stdout}); err != nil {
			t.Fatal(err)
		}
		return stdout.String()
	}

	if got := run(""); got != "A" {
		t.Fatalf("first run = %q", got)
	}
	if got := run(""); got != "A" {
		t.Errorf("cached run = %q; the key line must not leak into output", got)
	}
	if got := run(writeFile(t, dir, "b.tmpl", "B")); got != "B" {
		t.Errorf("another template served %q from cache", got)
	}
	info, err := os.Stat(cache)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("cache mode = %v, %v; want 0600", info.Mode(), err)
	}
}

func TestCacheFile(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("MOTDY_CACHE_FILE", "")
	o := &Options{}

	got, err := o.cacheFile(loadConfig(t, ""), true)
	if err != nil || !strings.HasSuffix(got, filepath.Join("motdy", "motd")) {
		t.Errorf("default = %q, %v", got, err)
	}
	if got, _ := o.cacheFile(loadConfig(t, "cache_file: ~/c\n"), false); got != "/home/u/c.nocolor" {
		t.Errorf("config value = %q", got)
	}
	o.CacheFile = "/opt/c"
	if got, _ := o.cacheFile(loadConfig(t, ""), true); got != "/opt/c" {
		t.Errorf("option = %q", got)
	}
}

func TestRun_CacheProblemsAreNotFatal(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("MOTDY_CACHE_FILE", "")
	out, stderr, err := renderRun(t, "ok", "cache_ttl: 1m\n", nil)
	if err != nil || out != "ok" || !strings.Contains(stderr, "caching disabled") {
		t.Errorf("no cache dir: got %q, %q, %v", out, stderr, err)
	}

	dir := t.TempDir() // a directory cannot be replaced by the cache file
	out, stderr, err = renderRun(t, "ok", "cache_ttl: 1m\ncache_file: "+dir+"\n", nil)
	if err != nil || out != "ok" || !strings.Contains(stderr, "could not write cache") {
		t.Errorf("unwritable cache: got %q, %q, %v", out, stderr, err)
	}

	file := writeFile(t, t.TempDir(), "plain", "")
	if err := writeCache(filepath.Join(file, "sub", "c"), "k", nil); err == nil {
		t.Error("expected an error when the parent is a file")
	}
	if _, ok := readCache(t.TempDir(), "k", time.Hour, time.Now()); ok {
		t.Error("reading a directory must be a miss")
	}
}

func TestRun_Errors(t *testing.T) {
	tests := map[string]struct {
		tmpl, extra string
		mutate      func(*Options)
	}{
		"template syntax":    {tmpl: "{{ .Broken"},
		"template execution": {tmpl: `{{ fail "x" }}`},
		"empty output":       {tmpl: "x", mutate: func(o *Options) { o.OutputPath = "$UNSET_MOTDY_VAR" }},
		"template home":      {tmpl: "x", mutate: func(o *Options) { o.TemplatePath = "~/t" }},
		"output home":        {tmpl: "x", mutate: func(o *Options) { o.OutputPath = "~/o" }},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if strings.HasSuffix(name, "home") {
				t.Setenv("HOME", "")
			}
			if name == "empty output" {
				tt.mutate = func(o *Options) {
					o.OutputPath = ""
					o.ConfigPath = writeFile(t, t.TempDir(), "config.yaml", "template: minimal\n")
				}
			}
			if _, _, err := renderRun(t, tt.tmpl, tt.extra, tt.mutate); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestWriteOutputErrors(t *testing.T) {
	o := &Options{Stdout: failingWriter{}}
	file := writeFile(t, t.TempDir(), "plain", "")
	for _, path := range []string{"-", filepath.Join(file, "sub", "motd"), t.TempDir()} {
		if err := o.writeOutput(path, []byte("x")); err == nil {
			t.Errorf("writeOutput(%q) should fail", path)
		}
	}
}

func TestResolveTemplate_Unreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	path := writeFile(t, t.TempDir(), "t.tmpl", "x")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveTemplate(path, ""); err == nil {
		t.Error("expected a read error")
	}
}

func loadConfig(t *testing.T, content string) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(content), config.FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// A dynamic command may switch on the built-in it replaces.
func TestRun_DynamicCommandSwitchesOnOverriddenBuiltin(t *testing.T) {
	extra := "dynamic_commands:\n  DistroID:\n    switch_var: DistroID\n    cases: {fedora: echo Fedora}\n"
	out, _, err := renderRun(t, "{{.DistroID}}", extra, nil)
	if err != nil || out != "Fedora" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestRun_UnmatchedDynamicCommandKeepsValue(t *testing.T) {
	extra := `commands:
  Kept: echo from-command
dynamic_commands:
  Kept:
    switch_cmd: echo nothing
  Hostname:
    switch_cmd: echo nothing
  Silent:
    default: "true"
`
	out, _, err := renderRun(t, "{{.Kept}} {{.Hostname}} [{{.Silent}}]", extra, nil)
	if err != nil || out != "from-command testhost.example.com []" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestRun_NamedRootInDiskTemplate(t *testing.T) {
	out, _, err := renderRun(t, `{{ define "t.tmpl" }}Welcome!{{ end }}`, "", nil)
	if err != nil || out != "Welcome!" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestCacheKey_WorkingDirectory(t *testing.T) {
	o := &Options{Now: fixedNow}
	withCommands := loadConfig(t, "commands:\n  A: pwd\n")
	plain := loadConfig(t, "")
	t.Chdir(t.TempDir())
	first, firstPlain := o.cacheKey(withCommands, nil, true), o.cacheKey(plain, nil, true)
	t.Chdir(t.TempDir())
	if o.cacheKey(withCommands, nil, true) == first {
		t.Error("command output must not be shared between directories")
	}
	if o.cacheKey(plain, nil, true) != firstPlain {
		t.Error("without commands the directory is irrelevant")
	}
}

func TestRun_CacheDistinguishesTemplateNames(t *testing.T) {
	dir := t.TempDir()
	both := `{{ define "a.tmpl" }}A{{ end }}{{ define "b.tmpl" }}B{{ end }}`
	a, b := writeFile(t, dir, "a.tmpl", both), writeFile(t, dir, "b.tmpl", both)
	extra := "cache_ttl: 1h\ncache_file: " + filepath.Join(dir, "cache") + "\n"
	for path, want := range map[string]string{a: "A", b: "B"} {
		out, _, err := renderRun(t, "", extra, func(o *Options) { o.TemplatePath = path })
		if err != nil || out != want {
			t.Errorf("%s = %q, %v; want %q", filepath.Base(path), out, err, want)
		}
	}
}

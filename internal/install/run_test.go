package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motdy/internal/config"
)

// sandbox isolates HOME, SHELL and the crontab command so tests never touch
// the real user's files.
type sandbox struct {
	home, crontab string
	out           bytes.Buffer
}

// fakeCrontab mimics crontab(1). FAKE_CRON_MODE injects failures.
const fakeCrontab = `#!/bin/sh
case "$1" in
-l)
	[ "$FAKE_CRON_MODE" = readfail ] && { echo "permission denied" >&2; exit 1; }
	[ -f "$FAKE_CRONTAB" ] || { echo "no crontab for tester" >&2; exit 1; }
	/bin/cat "$FAKE_CRONTAB" ;;
-)
	[ "$FAKE_CRON_MODE" = writefail ] && exit 1
	/bin/cat > "$FAKE_CRONTAB" ;;
esac
`

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "path")
	s := &sandbox{home: filepath.Join(dir, "home"), crontab: filepath.Join(dir, "crontab")}
	for _, d := range []string{bin, s.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "crontab"), []byte(fakeCrontab), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", s.home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("FAKE_CRONTAB", s.crontab)
	t.Setenv("FAKE_CRON_MODE", "")
	return s
}

func (s *sandbox) options(mode, input string) Options {
	return Options{
		BinPath:      "~/bin/motdy",
		ConfigPath:   "~/cfg/config.yaml",
		TemplatePath: "~/cfg/template.tmpl",
		Schedule:     "@hourly",
		Mode:         mode,
		Stdout:       &s.out,
		Stdin:        strings.NewReader(input),
	}
}

func (s *sandbox) read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRun_CronThenShellThenCron(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	cfgPath := filepath.Join(s.home, "cfg", "config.yaml")
	rc := filepath.Join(s.home, ".bashrc")
	userLines := "alias m=" + bin + "\n"
	write(t, rc, userLines)
	write(t, s.crontab, "0 1 * * * /usr/bin/backup\n")

	if err := Run(s.options("cron", "")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(bin); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("binary not installed as executable: %v", err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil || cfg.Template != filepath.Join(s.home, "cfg", "template.tmpl") {
		t.Fatalf("installed config: %+v, %v", cfg, err)
	}
	want := "0 1 * * * /usr/bin/backup\n" + rcMarker + "\n@hourly " + bin + " -config " + cfgPath + "\n"
	if got := s.read(t, s.crontab); got != want {
		t.Fatalf("crontab = %q; want %q", got, want)
	}

	// Switch to shell mode: accept removal of the cron job.
	o := s.options("shell", "y\n")
	o.Force = true
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != "0 1 * * * /usr/bin/backup\n" {
		t.Errorf("crontab after switching = %q", got)
	}
	guarded := "case $- in *i*) " + bin + " -config " + cfgPath + " -output - ;; esac"
	if got := s.read(t, rc); got != userLines+"\n"+rcMarker+"\n"+guarded+"\n" {
		t.Errorf("rc = %q", got)
	}
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "already set up") {
		t.Error("expected a second shell install to be a no-op")
	}

	// "none" leaves things alone; back to cron removes only our rc entry.
	if err := Run(s.options("none", "")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "left untouched") {
		t.Error("expected a note about existing integrations")
	}
	if err := Run(s.options("cron", "n\nn\ny\n")); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, rc); got != userLines {
		t.Errorf("rc after switching back = %q; want only the user's lines", got)
	}
}

func TestSetupCronJob_ReplacesOldInstallAndKeepsCustom(t *testing.T) {
	s := newSandbox(t)
	bin := "/opt/motdy"

	// The 0.3.0 installer wrote -template and pointed at config.json.
	write(t, s.crontab, "@daily "+bin+" -config /old/config.json -template /old/t.txt\n")
	if _, err := setupCronJob(&s.out, bin, "/new/config.yaml", "@hourly"); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != rcMarker+"\n@hourly /opt/motdy -config /new/config.yaml\n" {
		t.Errorf("crontab = %q", got)
	}

	// A marked job is replaced; a hand-written -config job is not.
	if _, err := setupCronJob(&s.out, bin, "/newer/config.yaml", "@daily"); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != rcMarker+"\n@daily /opt/motdy -config /newer/config.yaml\n" {
		t.Errorf("marked job not replaced: %q", got)
	}

	custom := "*/5 * * * * " + bin + " -config /mine.yaml -output /tmp/m\n"
	write(t, s.crontab, custom)
	if _, err := setupCronJob(&s.out, bin, "/new/config.yaml", "@hourly"); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != custom {
		t.Errorf("hand-written entry was changed: %q", got)
	}
}

func TestCron_QuotingAndMatching(t *testing.T) {
	s := newSandbox(t)
	bin := "/my apps/100%/motdy"
	for range 2 {
		if _, err := setupCronJob(&s.out, bin, "/a b/c.yaml", "@hourly"); err != nil {
			t.Fatal(err)
		}
	}
	want := rcMarker + "\n" + `@hourly '/my apps/100\%/motdy' -config '/a b/c.yaml'` + "\n"
	if got := s.read(t, s.crontab); got != want {
		t.Errorf("crontab = %q; want %q", got, want)
	}
	if err := removeCronJob(bin); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != "" {
		t.Errorf("crontab after removal = %q", got)
	}
	if err := removeCronJob(bin); err != nil {
		t.Errorf("removing a missing entry: %v", err)
	}
	if cronEntryIn("@daily /opt/motdy-backup\n# @daily /opt/motdy\n0 1 * * * /usr/bin/stat /opt/motdy\n", "/opt/motdy") {
		t.Error("only a job that runs the binary may match")
	}
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("shellQuote = %q", got)
	}
}

func TestUnreadableCrontabIsNeverOverwritten(t *testing.T) {
	s := newSandbox(t)
	write(t, s.crontab, "0 1 * * * /usr/bin/backup\n")
	t.Setenv("FAKE_CRON_MODE", "readfail")

	if err := Run(s.options("cron", "")); err == nil {
		t.Error("expected cron mode to fail")
	}
	if err := removeCronJob("/opt/motdy"); err == nil {
		t.Error("expected removal to fail")
	}
	if got := s.read(t, s.crontab); got != "0 1 * * * /usr/bin/backup\n" {
		t.Errorf("crontab was modified: %q", got)
	}
}

func TestCronWriteFailures(t *testing.T) {
	s := newSandbox(t)
	t.Setenv("FAKE_CRON_MODE", "writefail")
	if err := Run(s.options("cron", "")); err == nil {
		t.Error("expected an error when the crontab cannot be written")
	}

	t.Setenv("FAKE_CRON_MODE", "writefail")
	write(t, s.crontab, rcMarker+"\n@hourly "+filepath.Join(s.home, "bin", "motdy")+" -config x\n")
	if err := Run(s.options("shell", "n\nn\ny\n")); err != nil {
		t.Fatalf("a failed cron removal is not fatal: %v", err)
	}
	if !strings.Contains(s.out.String(), "Could not remove cron job") {
		t.Errorf("output = %s", s.out.String())
	}
}

func TestRun_ShellEdgeCases(t *testing.T) {
	s := newSandbox(t)
	t.Setenv("SHELL", "/bin/dash")
	if err := Run(s.options("shell", "")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "manually") {
		t.Error("expected manual instructions for an unsupported shell")
	}

	t.Setenv("SHELL", "/usr/bin/fish")
	if err := Run(s.options("shell", "n\nn\nn\n")); err != nil {
		t.Fatal(err)
	}
	fish := s.read(t, filepath.Join(s.home, ".config", "fish", "conf.d", "motdy.fish"))
	if !strings.Contains(fish, "status is-interactive; and ") {
		t.Errorf("fish entry = %q", fish)
	}

	t.Setenv("SHELL", "/bin/zsh")
	if err := os.Mkdir(filepath.Join(s.home, ".zshrc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Run(s.options("shell", "n\nn\nn\n")); err == nil {
		t.Error("expected an error when the rc file cannot be updated")
	}
}

func TestRun_ValidationAndFileErrors(t *testing.T) {
	s := newSandbox(t)
	for name, mutate := range map[string]func(*Options){
		"mode":        func(o *Options) { o.Mode = "shel" },
		"config type": func(o *Options) { o.ConfigPath = "~/config.json" },
		"no ext":      func(o *Options) { o.ConfigPath = "~/config" },
	} {
		o := s.options("none", "")
		mutate(&o)
		if err := Run(o); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if entries, _ := os.ReadDir(s.home); len(entries) != 0 {
		t.Errorf("validation failures must not write anything: %v", entries)
	}

	blocker := filepath.Join(s.home, "file")
	write(t, blocker, "")
	inside := filepath.Join(blocker, "x")
	for name, mutate := range map[string]func(*Options){
		"binary":   func(o *Options) { o.BinPath = inside },
		"config":   func(o *Options) { o.ConfigPath = inside + ".yaml" },
		"template": func(o *Options) { o.TemplatePath = inside },
		"dir":      func(o *Options) { o.TemplatePath, o.Force = s.home, true },
	} {
		o := s.options("none", "")
		o.Force = true
		mutate(&o)
		if err := Run(o); err == nil {
			t.Errorf("%s: expected a write error", name)
		}
	}

	t.Setenv("HOME", "")
	for _, mutate := range []func(*Options){
		func(o *Options) {},
		func(o *Options) { o.BinPath = "/tmp/b" },
		func(o *Options) { o.BinPath, o.ConfigPath = "/tmp/b", "/tmp/c.yaml" },
	} {
		o := s.options("none", "")
		mutate(&o)
		if err := Run(o); err == nil {
			t.Error("expected an error without a home directory")
		}
	}
	if _, err := shellRCPath(); err == nil {
		t.Error("expected shellRCPath to fail without a home directory")
	}
}

func TestInstallBinaryAndOverwrite(t *testing.T) {
	s := newSandbox(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	o := s.options("none", "")
	if ok, err := o.installBinary(self); !ok || err != nil || !strings.Contains(s.out.String(), "already installed") {
		t.Errorf("installing onto itself: %v, %s", err, s.out.String())
	}

	target := filepath.Join(s.home, "motdy")
	write(t, target, "old")
	o.Stdin = strings.NewReader("n\n")
	if ok, err := o.installBinary(target); ok || err != nil || s.read(t, target) != "old" {
		t.Errorf("declined overwrite changed the file: %v", err)
	}
	o.Stdin = strings.NewReader("yes\n")
	if ok, err := o.installBinary(target); !ok || err != nil || s.read(t, target) == "old" {
		t.Errorf("accepted overwrite did nothing: %v", err)
	}
	o.Stdin = strings.NewReader("n\n")
	if err := o.writeAsset(target, []byte("new")); err != nil {
		t.Errorf("declined asset: %v", err)
	}

	for name, src := range map[string]string{"missing": "/nonexistent", "directory": s.home} {
		if err := copyFile(src, filepath.Join(s.home, "dst")); err == nil {
			t.Errorf("copyFile(%s) should fail", name)
		}
	}
}

func TestShellEntryErrors(t *testing.T) {
	s := newSandbox(t)
	missing := filepath.Join(s.home, "missing")
	if err := removeShellEntry(missing, testBin); err != nil || shellEntryExists(missing, testBin) {
		t.Errorf("a missing rc file is not an error: %v", err)
	}
	if err := removeShellEntry(s.home, testBin); err == nil {
		t.Error("expected an error reading a directory")
	}
	rc := filepath.Join(s.home, "rc")
	write(t, rc, "export A=1")
	if err := removeShellEntry(rc, testBin); err != nil || s.read(t, rc) != "export A=1" {
		t.Errorf("nothing to remove must leave the file alone: %v", err)
	}
	if _, err := addShellEntry(filepath.Join(rc, "x"), testBin, "line"); err == nil {
		t.Error("expected an error when the parent is a file")
	}

	if os.Geteuid() != 0 {
		if err := os.Chmod(rc, 0o400); err != nil {
			t.Fatal(err)
		}
		if _, err := addShellEntry(rc, testBin, "line"); err == nil {
			t.Error("expected an error writing a read-only file")
		}
	}

	// A failed rc cleanup is reported, not fatal.
	if os.Geteuid() != 0 {
		bin := filepath.Join(s.home, "bin", "motdy")
		write(t, filepath.Join(s.home, ".bashrc"), rcMarker+"\n"+bin+" -output -\n")
		if err := os.Chmod(filepath.Join(s.home, ".bashrc"), 0o400); err != nil {
			t.Fatal(err)
		}
		if err := Run(s.options("cron", "y\n")); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(s.out.String(), "Could not remove shell entry") {
			t.Errorf("output = %s", s.out.String())
		}
	}
}

func TestWithDefaults(t *testing.T) {
	var o Options
	o.withDefaults()
	if o.Stdout != os.Stdout || o.Stdin != os.Stdin {
		t.Error("defaults should be the process streams")
	}
}

func TestRun_DeclinedBinaryKeepsAutomation(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	old := "@hourly " + bin + " -config /old/config.json -template /old/t.txt\n"
	write(t, bin, "an older release")
	write(t, s.crontab, old)

	if err := Run(s.options("cron", "n\n")); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != old {
		t.Errorf("crontab changed although the old binary was kept: %q", got)
	}
}

func TestFailedSwitchKeepsTheWorkingIntegration(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	rc := filepath.Join(s.home, ".bashrc")
	entry := rcMarker + "\n" + bin + " -output -\n"
	write(t, rc, entry)
	t.Setenv("FAKE_CRON_MODE", "writefail")
	if err := Run(s.options("cron", "y\n")); err == nil {
		t.Fatal("expected the cron setup to fail")
	}
	if got := s.read(t, rc); got != entry {
		t.Errorf("shell entry removed although cron failed: %q", got)
	}

	t.Setenv("FAKE_CRON_MODE", "")
	t.Setenv("SHELL", "/bin/dash")
	job := "@hourly " + bin + " -config x\n"
	write(t, s.crontab, job)
	o := s.options("shell", "y\n")
	o.Force = true
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.crontab); got != job {
		t.Errorf("cron job removed without a replacement: %q", got)
	}
}

func TestShellRCPath_RelocatedConfig(t *testing.T) {
	newSandbox(t)
	t.Setenv("ZDOTDIR", "/z")
	t.Setenv("XDG_CONFIG_HOME", "/x")
	for shell, want := range map[string]string{"zsh": "/z/.zshrc", "fish": "/x/fish/conf.d/motdy.fish"} {
		t.Setenv("SHELL", shell)
		if got, err := shellRCPath(); err != nil || got != want {
			t.Errorf("shellRCPath(%s) = %q, %v; want %q", shell, got, err, want)
		}
	}
}

func TestWrappedCronJobsAreKept(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	job := "@daily /usr/bin/backup && " + bin + "\n"
	write(t, s.crontab, job)

	for _, mode := range []string{"cron", "shell"} {
		o := s.options(mode, "y\n")
		o.Force = true
		if err := Run(o); err != nil {
			t.Fatal(err)
		}
		if got := s.read(t, s.crontab); got != job {
			t.Errorf("%s mode changed a wrapped job: %q", mode, got)
		}
	}
	if !strings.Contains(s.out.String(), "hand-written cron job also runs motdy") {
		t.Errorf("expected a notice: %s", s.out.String())
	}
	if cronWraps("@daily cd /srv && /usr/bin/stat "+bin+"\n", bin) {
		t.Error("an argument is not an invocation")
	}
}

func TestIdenticalButNotExecutableBinaryIsReplaced(t *testing.T) {
	s := newSandbox(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(s.home, "motdy")
	write(t, target, s.read(t, self))

	o := s.options("none", "")
	o.Force = true
	if ok, err := o.installBinary(target); !ok || err != nil || !executable(target) {
		t.Errorf("binary left unusable: %v, %v", ok, err)
	}
}

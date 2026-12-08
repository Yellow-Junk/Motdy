package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCronShellMode(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	rc := filepath.Join(s.home, ".bashrc")
	write(t, rc, "export A=1\n")
	rendered := ""
	run := func(mode, input string) {
		t.Helper()
		o := s.options(mode, input)
		o.Force = true
		o.Render = func(config string) error { rendered = config; return nil }
		if err := Run(o); err != nil {
			t.Fatal(err)
		}
	}

	run("cron-shell", "")
	if rendered != filepath.Join(s.home, "cfg", "config.yaml") {
		t.Errorf("the file must exist before the first cron run; rendered %q", rendered)
	}
	if !cronEntryIn(s.read(t, s.crontab), bin) {
		t.Error("no cron job")
	}
	show := "case $- in *i*) cat " + filepath.Join(s.home, ".motdy.txt") + " 2>/dev/null ;; esac # shows output of " + bin
	if got := s.read(t, rc); got != "export A=1\n\n"+rcMarker+"\n"+show+"\n" {
		t.Errorf("rc = %q", got)
	}
	run("cron-shell", "")
	if got := strings.Count(s.read(t, rc), rcMarker); got != 1 {
		t.Errorf("%d entries after a second install", got)
	}

	// Switching to shell mode replaces the cat entry.
	run("shell", "y\n")
	if got := s.read(t, rc); strings.Contains(got, "cat ") || !strings.Contains(got, "-output -") {
		t.Errorf("rc = %q", got)
	}
	// And plain cron mode offers to remove the entry.
	run("cron-shell", "")
	run("cron", "y\n")
	if got := s.read(t, rc); got != "export A=1\n" {
		t.Errorf("rc after cron mode = %q", got)
	}
}

func TestCronShellMode_Problems(t *testing.T) {
	s := newSandbox(t)
	configPath := filepath.Join(s.home, "cfg", "config.yaml")
	o := s.options("cron-shell", "n\n")
	o.Render = func(string) error { return errors.New("boom") }

	// A failed first render is reported; cron will try again.
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "boom") {
		t.Errorf("output = %s", s.out.String())
	}

	// There is nothing to show when the config prints to stdout or is broken.
	for _, content := range []string{"output: \"-\"\n", "{{{"} {
		write(t, configPath, content)
		o = s.options("cron-shell", "n\nn\n")
		if err := Run(o); err == nil {
			t.Errorf("config %q: expected an error", content)
		}
	}

	write(t, configPath, "output: ~/m.txt\n")
	t.Setenv("SHELL", "/bin/dash")
	o = s.options("cron-shell", "n\nn\n")
	o.Render = func(string) error { return nil }
	if err := Run(o); err != nil || !strings.Contains(s.out.String(), "manually") {
		t.Errorf("unsupported shell: %v", err)
	}
}

func TestCronShellPromptChoice(t *testing.T) {
	s := newSandbox(t)
	o := s.options("", "4\n")
	if got := o.selectMode(); got != modeCronShell {
		t.Errorf("selectMode() = %v", got)
	}
}

func TestDefaultRenderWritesTheOutputFile(t *testing.T) {
	s := newSandbox(t)
	tmpl := filepath.Join(s.home, "t.tmpl")
	out := filepath.Join(s.home, "motd")
	cfg := filepath.Join(s.home, "config.yaml")
	write(t, tmpl, "hi")
	write(t, cfg, "template: "+tmpl+"\noutput: "+out+"\n")

	o := Options{}
	o.withDefaults()
	if err := o.Render(cfg); err != nil || s.read(t, out) != "hi" {
		t.Errorf("Render: %v", err)
	}
}

// A relative output would be a different file for cron (run from $HOME) than
// for the installer.
func TestCronShellMode_RelativeOutput(t *testing.T) {
	s := newSandbox(t)
	write(t, filepath.Join(s.home, "cfg", "config.yaml"), "output: motd.txt\n")
	if err := Run(s.options("cron-shell", "n\nn\n")); err == nil {
		t.Error("expected an error for a relative output")
	}
	if _, err := os.Stat(s.crontab); err == nil {
		t.Error("nothing may be scheduled")
	}
}

// A hand-written job may write elsewhere, so the shell must not be pointed at
// a file nothing refreshes.
func TestCronShellMode_HandWrittenJob(t *testing.T) {
	s := newSandbox(t)
	bin := filepath.Join(s.home, "bin", "motdy")
	write(t, s.crontab, "@daily "+bin+" -output /elsewhere\n")
	o := s.options("cron-shell", "")
	o.Render = func(string) error { t.Error("nothing should be rendered"); return nil }
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.home, ".bashrc")); err == nil {
		t.Error("a shell entry was added")
	}
	if !strings.Contains(s.out.String(), "No shell entry added") {
		t.Errorf("output = %s", s.out.String())
	}
}

func TestShowEntryBelongsToItsBinary(t *testing.T) {
	rc := filepath.Join(t.TempDir(), "rc")
	write(t, rc, rcMarker+"\ncat /a.txt 2>/dev/null # shows output of /opt/a/motdy\n")
	if shellEntryExists(rc, "/opt/b/motdy") {
		t.Error("another installation's entry was claimed")
	}
	if !shellEntryExists(rc, "/opt/a/motdy") {
		t.Error("own entry not recognised")
	}
}

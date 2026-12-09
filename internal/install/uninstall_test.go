package install

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShellModeKeepsHandWrittenCronJobs(t *testing.T) {
	s := newLiveSandbox(t)
	mine := "@daily " + s.bin + " -output /srv/motd\n"
	write(t, s.crontab, mine)
	s.mustInstall(t, "shell", "\n\n")
	if got := s.read(t, s.crontab); got != mine {
		t.Errorf("crontab = %q", got)
	}
	if !strings.Contains(s.out.String(), "hand-written") {
		t.Errorf("it should be mentioned: %s", s.out.String())
	}
}

func TestLiveIsTheDefaultMode(t *testing.T) {
	for _, input := range []string{"", "\n", "1\n"} {
		s := newLiveSandbox(t)
		s.mustInstall(t, "", input)
		if !exists(s.unit("timer")) {
			t.Errorf("input %q: %s", input, s.out.String())
		}
	}
}

func TestInstallTheme(t *testing.T) {
	s := newLiveSandbox(t)
	o := s.options("none", "")
	o.Force, o.Theme = true, "OnePiece"
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if got := s.read(t, s.cfg); !strings.Contains(got, "\ntemplate: onepiece\n") {
		t.Errorf("config:\n%s", got)
	}

	// An existing config is kept, with only its template line changed.
	write(t, s.cfg, "# mine\ntemplate: /somewhere.tmpl\ncache_ttl: 5m\n")
	o = s.options("none", "n\nn\n")
	o.Theme = "fresh"
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if got, want := s.read(t, s.cfg), "# mine\ntemplate: fresh\ncache_ttl: 5m\n"; got != want {
		t.Errorf("config = %q, want %q", got, want)
	}

	write(t, s.cfg, "cache_ttl: 5m\n")
	o = s.options("none", "n\nn\n")
	o.Theme = "fresh"
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	if got, want := s.read(t, s.cfg), "cache_ttl: 5m\ntemplate: fresh\n"; got != want {
		t.Errorf("config = %q, want %q", got, want)
	}
}

func TestInstallThemeErrors(t *testing.T) {
	s := newLiveSandbox(t)
	o := s.options("none", "")
	o.Theme = "nope"
	if err := Run(o); err == nil || !strings.Contains(err.Error(), "onepiece") || exists(s.bin) {
		t.Errorf("unknown theme must fail before installing and list the themes: %v", err)
	}

	if err := os.MkdirAll(s.cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	o = s.options("none", "n\nn\n")
	o.Theme = "fresh"
	if err := Run(o); err == nil {
		t.Error("expected an error when the config cannot be changed")
	}
}

func TestInstallInterval(t *testing.T) {
	for interval, calendar := range map[time.Duration]string{
		0:                "*:0/15",
		time.Minute:      "*:0/1",
		30 * time.Minute: "*:0/30",
		time.Hour:        "0/1:00",
		6 * time.Hour:    "0/6:00",
	} {
		s := newLiveSandbox(t)
		o := s.options("live", "")
		o.Force, o.Interval = true, interval
		o.Refresh = func(string) error { return nil }
		if err := Run(o); err != nil {
			t.Fatalf("%s: %v", interval, err)
		}
		if got := s.read(t, s.unit("timer")); !strings.Contains(got, "\nOnCalendar="+calendar+"\n") {
			t.Errorf("%s:\n%s", interval, got)
		}
	}
}

// Only steps that divide the hour or the day repeat evenly, and anything near
// a day would trip the staleness warning.
func TestInstallIntervalErrors(t *testing.T) {
	for _, interval := range []time.Duration{-time.Minute, 30 * time.Second, 7 * time.Minute, 90 * time.Minute, 5 * time.Hour, 24 * time.Hour} {
		s := newLiveSandbox(t)
		o := s.options("live", "")
		o.Interval = interval
		if err := Run(o); err == nil || exists(s.bin) {
			t.Errorf("%s: err = %v", interval, err)
		}
	}
	s := newLiveSandbox(t)
	o := s.options("cron", "")
	o.Interval = time.Hour
	if err := Run(o); err == nil {
		t.Error("an interval means nothing outside live mode")
	}
}

type installed struct {
	*liveSandbox
	template, records string
}

func newInstalled(t *testing.T, mode string) installed {
	t.Helper()
	s := newLiveSandbox(t)
	write(t, s.rc, "export A=1\n")
	s.mustInstall(t, mode, "")
	state := filepath.Join(s.home, ".local", "state", "motdy")
	i := installed{
		liveSandbox: s,
		template:    filepath.Join(s.home, "cfg", "template.tmpl"),
		records:     filepath.Join(state, "reminders", "nvim"),
	}
	write(t, i.records, "")
	write(t, filepath.Join(state, "backup", "keep"), "")
	return i
}

func (i installed) uninstall(t *testing.T, input string, change func(*Options)) error {
	t.Helper()
	o := i.options("", input)
	if change != nil {
		change(&o)
	}
	i.out.Reset()
	return Uninstall(o)
}

func (i installed) snapshots(t *testing.T) int {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(i.home, ".local", "state", "motdy", "snapshot-*"))
	return len(m)
}

func TestUninstall(t *testing.T) {
	for _, mode := range []string{"live", "cron", "shell", "cron-shell", "none"} {
		t.Run(mode, func(t *testing.T) {
			i := newInstalled(t, mode)
			if err := i.uninstall(t, "y\n", nil); err != nil {
				t.Fatal(err, i.out.String())
			}
			for _, path := range []string{i.bin, i.unit("service"), i.unit("timer")} {
				if exists(path) {
					t.Errorf("%s remains", path)
				}
			}
			if got := i.read(t, i.rc); got != "export A=1\n" {
				t.Errorf("rc = %q", got)
			}
			if exists(i.crontab) && strings.Contains(i.read(t, i.crontab), "motdy") {
				t.Errorf("crontab = %q", i.read(t, i.crontab))
			}
			if i.snapshots(t) != 0 {
				t.Error("saved results remain")
			}
			for _, path := range []string{i.cfg, i.template, i.records} {
				if !exists(path) {
					t.Errorf("%s should be kept without -purge", path)
				}
			}
			if !strings.Contains(i.out.String(), "Kept") {
				t.Errorf("say what was kept: %s", i.out.String())
			}
		})
	}
}

func TestUninstallPurge(t *testing.T) {
	i := newInstalled(t, "live")
	output := filepath.Join(i.home, ".motdy.txt")
	write(t, output, "motd")
	if err := i.uninstall(t, "", func(o *Options) { o.Purge, o.Force = true, true }); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{i.cfg, i.template, i.records, filepath.Dir(i.cfg), filepath.Dir(i.records)} {
		if exists(path) {
			t.Errorf("%s remains", path)
		}
	}
	// Whatever else lives in these places is not motdy's to delete, and
	// neither is an output file it merely wrote to.
	for _, path := range []string{filepath.Join(i.home, ".local", "state", "motdy", "backup", "keep"), output} {
		if !exists(path) {
			t.Errorf("%s was deleted", path)
		}
	}
}

func TestUninstallAsksFirst(t *testing.T) {
	i := newInstalled(t, "live")
	for _, input := range []string{"", "\n", "n\n"} {
		if err := i.uninstall(t, input, nil); err != nil {
			t.Fatal(err)
		}
		if !exists(i.bin) || !exists(i.unit("timer")) {
			t.Fatalf("input %q uninstalled", input)
		}
	}
}

func TestUninstallLeavesWhatItDidNotWrite(t *testing.T) {
	i := newInstalled(t, "none")
	mine := "@daily " + i.bin + " -output /srv/motd\n"
	write(t, i.crontab, mine)
	write(t, i.rc, "alias m='"+i.bin+"'\n")
	theirs := rcMarker + "\n[Service]\nExecStart=/opt/other/motdy refresh\n"
	write(t, i.unit("service"), theirs)
	zshrc := filepath.Join(i.home, ".zshrc")
	write(t, zshrc, "x\n\n"+rcMarker+"\ncase $- in *i*) "+i.bin+" -config c show ;; esac\n")

	if err := i.uninstall(t, "y\n", nil); err != nil {
		t.Fatal(err)
	}
	if i.read(t, i.crontab) != mine || i.read(t, i.unit("service")) != theirs || i.read(t, i.rc) != "alias m='"+i.bin+"'\n" {
		t.Error("something hand-written or foreign was changed")
	}
	for _, want := range []string{"hand-written", i.rc} {
		if !strings.Contains(i.out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, i.out.String())
		}
	}
	// Entries in shells other than the current one are found too.
	if got := i.read(t, zshrc); got != "x\n" {
		t.Errorf("zshrc = %q", got)
	}
}

func TestUninstallRemovesTheFishFile(t *testing.T) {
	i := newInstalled(t, "none")
	t.Setenv("SHELL", "/usr/bin/fish")
	i.mustInstall(t, "live", "")
	fish := filepath.Join(i.home, ".config", "fish", "conf.d", "motdy.fish")
	if !exists(fish) {
		t.Fatal("no fish entry")
	}
	if err := i.uninstall(t, "y\n", nil); err != nil || exists(fish) {
		t.Errorf("err = %v, fish file remains = %v", err, exists(fish))
	}
}

// If something that runs the binary could not be removed, the binary stays.
func TestUninstallIncomplete(t *testing.T) {
	for name, env := range map[string][2]string{
		"timer":         {"FAKE_SYSTEMD", "disablefail"},
		"crontab read":  {"FAKE_CRON_MODE", "readfail"},
		"crontab write": {"FAKE_CRON_MODE", "writefail"},
	} {
		t.Run(name, func(t *testing.T) {
			mode := "live"
			if name != "timer" {
				mode = "cron"
			}
			i := newInstalled(t, mode)
			t.Setenv(env[0], env[1])
			if err := i.uninstall(t, "y\n", nil); err == nil || !exists(i.bin) {
				t.Errorf("err = %v, binary present = %v\n%s", err, exists(i.bin), i.out.String())
			}
		})
	}

	i := newInstalled(t, "none")
	if err := os.Remove(i.rc); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(i.rc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := i.uninstall(t, "y\n", nil); err == nil || !exists(i.bin) {
		t.Errorf("unreadable rc: %v", err)
	}
}

func TestUninstallTwiceAndWithoutCrontab(t *testing.T) {
	i := newInstalled(t, "live")
	if err := os.Remove(filepath.Join(os.Getenv("PATH"), "crontab")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := i.uninstall(t, "y\n", nil); err != nil {
			t.Fatal(err, i.out.String())
		}
	}
}

func TestUninstallProblemsWithFiles(t *testing.T) {
	i := newInstalled(t, "none")
	if err := i.uninstall(t, "y\n", func(o *Options) { o.BinPath = filepath.Dir(i.cfg) }); err == nil {
		t.Error("a directory is not a binary to remove")
	}
	if err := os.Remove(i.template); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(i.template, "inside"), "")
	if err := i.uninstall(t, "y\n", func(o *Options) { o.Purge = true }); err == nil {
		t.Error("expected an error for a template that cannot be removed")
	}
}

// Upgrading by reinstalling must not reset a chosen interval.
func TestReinstallKeepsTheInterval(t *testing.T) {
	s := newLiveSandbox(t)
	o := s.options("live", "")
	o.Force, o.Interval = true, 30*time.Minute
	o.Refresh = func(string) error { return nil }
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	s.mustInstall(t, "live", "")
	if got := s.read(t, s.unit("timer")); !strings.Contains(got, "OnCalendar=*:0/30\n") {
		t.Errorf("timer:\n%s", got)
	}
}

// An unmarked job in the 0.3.0 form may be the user's own: ask, default no.
func TestUnmarkedOldStyleJobsAreOnlyRemovedWhenConfirmed(t *testing.T) {
	for _, mode := range []string{"live", "shell", "uninstall"} {
		t.Run(mode, func(t *testing.T) {
			i := newInstalled(t, "none")
			job := "@daily " + i.bin + " -config /srv/c.yaml -template /srv/t.tmpl\n"
			act := func(answer string, force bool) {
				t.Helper()
				// install: keep config and template; uninstall: confirm first.
				input := "n\nn\n" + answer
				if mode == "uninstall" {
					input = "y\n" + answer
				}
				i.mustReinstallOrUninstall(t, mode, input, force)
			}
			for _, answer := range []string{"", "\n", "n\n"} {
				write(t, i.crontab, job)
				act(answer, false)
				if got := i.read(t, i.crontab); got != job {
					t.Fatalf("answer %q: crontab = %q", answer, got)
				}
			}
			act("", true)
			if got := i.read(t, i.crontab); got != job {
				t.Fatalf("-force must not decide this: %q", got)
			}
			act("y\n", false)
			if got := i.read(t, i.crontab); strings.Contains(got, "/srv/c.yaml") {
				t.Errorf("confirmed job remains: %q\n%s", got, i.out.String())
			}
		})
	}
}

func (i installed) mustReinstallOrUninstall(t *testing.T, mode, input string, force bool) {
	t.Helper()
	i.out.Reset()
	o := i.options(mode, input)
	o.Force = force
	o.Refresh = func(string) error { return nil }
	run := Run
	if mode == "uninstall" {
		o.Mode, run = "", Uninstall
	}
	if err := run(o); err != nil {
		t.Fatal(err, i.out.String())
	}
}

func TestUninstallKeepsAFileThatIsNotMotdy(t *testing.T) {
	i := newInstalled(t, "none")
	write(t, i.bin, "#!/bin/sh\necho something else\n")
	if err := i.uninstall(t, "y\n", nil); err != nil {
		t.Fatal(err)
	}
	if !exists(i.bin) || !strings.Contains(i.out.String(), "not a motdy binary") {
		t.Errorf("output: %s", i.out.String())
	}
}

// Editing line by line cannot handle every YAML shape; never write a broken one.
func TestInstallThemeRefusesWhatItCannotEdit(t *testing.T) {
	for _, original := range []string{
		"{cache_ttl: 5m}\n",
		"{template: old, cache_ttl: 5m}\n",
		"\"template\": old\n",
		"template: >\n  old\n",
		"not: [valid\n",
	} {
		s := newLiveSandbox(t)
		write(t, s.cfg, original)
		o := s.options("none", "n\nn\n")
		o.Theme = "fresh"
		if err := Run(o); err == nil || !strings.Contains(err.Error(), "set template: fresh") {
			t.Errorf("%q: err = %v", original, err)
		}
		if got := s.read(t, s.cfg); got != original {
			t.Errorf("%q was rewritten to %q", original, got)
		}
	}
}

// editingReader changes the crontab just before the user answers.
type editingReader struct {
	answer *strings.Reader
	edit   func()
}

func (r *editingReader) Read(p []byte) (int, error) {
	if r.edit != nil {
		r.edit()
		r.edit = nil
	}
	return r.answer.Read(p)
}

// An edit saved while a question is open must survive the answer.
func TestCrontabEditedDuringAQuestion(t *testing.T) {
	const added = "@daily /usr/bin/added-meanwhile\n"
	for name, job := range map[string]func(i installed) string{
		"old style": func(i installed) string {
			return "@daily " + i.bin + " -config /c -template /t\n"
		},
		"marked": func(i installed) string {
			return rcMarker + "\n@daily " + i.bin + " -config " + i.cfg + "\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			i := newInstalled(t, "none")
			write(t, i.crontab, job(i))
			o := i.options("live", "")
			o.Refresh = func(string) error { return nil }
			// Keep config and template, then the question about the job.
			o.Stdin = io.MultiReader(strings.NewReader("n\n"), strings.NewReader("n\n"),
				&editingReader{strings.NewReader("y\n"), func() { write(t, i.crontab, job(i)+added) }})
			i.out.Reset()
			if err := Run(o); err != nil {
				t.Fatal(err)
			}
			if got := i.read(t, i.crontab); !strings.Contains(got, added) {
				t.Errorf("the edit was lost: %q\n%s", got, i.out.String())
			}
		})
	}
}

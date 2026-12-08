package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSystemctl records its calls. FAKE_SYSTEMD injects failures.
const fakeSystemctl = `#!/bin/sh
echo "$*" >> "$FAKE_SYSTEMCTL_LOG"
case "$FAKE_SYSTEMD:$*" in
down:*) echo "Failed to connect to bus" >&2; exit 1 ;;
enablefail:*enable*) echo "unit is masked" >&2; exit 1 ;;
reloadfail:*daemon-reload*) exit 1 ;;
disablefail:*disable*) echo "nope" >&2; exit 1 ;;
esac
`

type liveSandbox struct {
	*sandbox
	log, units, bin, cfg, rc string
	refreshed                []string
}

func newLiveSandbox(t *testing.T) *liveSandbox {
	t.Helper()
	s := &liveSandbox{sandbox: newSandbox(t)}
	s.log = filepath.Join(s.home, "systemctl.log")
	s.units = filepath.Join(s.home, ".config", "systemd", "user")
	s.bin = filepath.Join(s.home, "bin", "motdy")
	s.cfg = filepath.Join(s.home, "cfg", "config.yaml")
	s.rc = filepath.Join(s.home, ".bashrc")
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "systemctl"), []byte(fakeSystemctl), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_SYSTEMCTL_LOG", s.log)
	t.Setenv("FAKE_SYSTEMD", "")
	return s
}

// install runs the installer, answering any questions with input.
func (s *liveSandbox) install(mode, input string) error {
	o := s.options(mode, input)
	o.Force = true
	o.Refresh = func(config string) error {
		s.refreshed = append(s.refreshed, config)
		return nil
	}
	o.Render = func(string) error { return nil }
	return Run(o)
}

func (s *liveSandbox) mustInstall(t *testing.T, mode, input string) {
	t.Helper()
	if err := s.install(mode, input); err != nil {
		t.Fatal(err)
	}
}

func (s *liveSandbox) showLine() string {
	return rcMarker + "\ncase $- in *i*) " + s.bin + " -config " + s.cfg + " show ;; esac\n"
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *liveSandbox) unit(suffix string) string {
	return filepath.Join(s.units, "motdy-refresh."+suffix)
}

func TestLiveMode_Systemd(t *testing.T) {
	s := newLiveSandbox(t)
	write(t, s.rc, "export A=1\n")
	s.mustInstall(t, "live", "")

	service := s.read(t, s.unit("service"))
	for _, want := range []string{rcMarker, "Type=oneshot", "ExecStart=" + s.bin + " -config " + s.cfg + " refresh\n"} {
		if !strings.Contains(service, want) {
			t.Errorf("service lacks %q:\n%s", want, service)
		}
	}
	timer := s.read(t, s.unit("timer"))
	for _, want := range []string{rcMarker, "OnCalendar=*:0/15", "Persistent=true", "WantedBy=timers.target"} {
		if !strings.Contains(timer, want) {
			t.Errorf("timer lacks %q:\n%s", want, timer)
		}
	}
	calls := s.read(t, s.log)
	reload, enable := strings.Index(calls, "--user daemon-reload"), strings.Index(calls, "--user enable --now motdy-refresh.timer")
	if reload < 0 || enable < reload {
		t.Errorf("calls:\n%s", calls)
	}
	if len(s.refreshed) != 1 || s.refreshed[0] != s.cfg {
		t.Errorf("first refresh: %v", s.refreshed)
	}
	if got := s.read(t, s.rc); got != "export A=1\n\n"+s.showLine() {
		t.Errorf("rc = %q", got)
	}
	if exists(s.crontab) {
		t.Error("no cron job belongs next to a timer")
	}

	s.mustInstall(t, "live", "")
	if got := strings.Count(s.read(t, s.rc), rcMarker); got != 1 {
		t.Errorf("%d shell entries after reinstalling", got)
	}
}

func TestLiveMode_MigratesFromCronShell(t *testing.T) {
	s := newLiveSandbox(t)
	s.mustInstall(t, "cron-shell", "")
	s.mustInstall(t, "live", "\n")

	if got := s.read(t, s.crontab); strings.Contains(got, "motdy") {
		t.Errorf("old cron job remains:\n%s", got)
	}
	if got := s.read(t, s.rc); got != "\n"+s.showLine() {
		t.Errorf("rc = %q", got)
	}
}

func TestLiveMode_HandWrittenUnit(t *testing.T) {
	for _, suffix := range []string{"service", "timer"} {
		s := newLiveSandbox(t)
		write(t, s.unit(suffix), "[Unit]\nDescription=mine\n")
		s.mustInstall(t, "live", "")
		if got := s.read(t, s.unit(suffix)); got != "[Unit]\nDescription=mine\n" {
			t.Errorf("%s was overwritten: %q", suffix, got)
		}
		if exists(s.rc) || exists(s.log) && strings.Contains(s.read(t, s.log), "enable") || len(s.refreshed) != 0 {
			t.Errorf("%s: setup continued\n%s", suffix, s.out.String())
		}
		if !strings.Contains(s.out.String(), "left unchanged") {
			t.Errorf("output: %s", s.out.String())
		}
	}
}

func TestLiveMode_Failures(t *testing.T) {
	for _, mode := range []string{"enablefail", "reloadfail"} {
		s := newLiveSandbox(t)
		t.Setenv("FAKE_SYSTEMD", mode)
		if err := s.install("live", ""); err == nil {
			t.Errorf("%s: expected an error", mode)
		}
		if exists(s.rc) {
			t.Errorf("%s: a shell entry was added although nothing refreshes", mode)
		}
	}

	s := newLiveSandbox(t)
	write(t, filepath.Join(s.home, ".config", "systemd"), "a file")
	if err := s.install("live", ""); err == nil {
		t.Error("expected an error when units cannot be written")
	}

	s = newLiveSandbox(t)
	write(t, s.cfg, "{{ not yaml")
	if err := Run(s.options("live", "n\nn\n")); err == nil || exists(s.unit("timer")) {
		t.Errorf("broken config: err = %v", err)
	}

	s = newLiveSandbox(t)
	if err := os.MkdirAll(s.rc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.install("live", ""); err == nil {
		t.Error("expected an error when the rc file cannot be written")
	}
}

func TestLiveMode_WithoutSystemd(t *testing.T) {
	s := newLiveSandbox(t)
	t.Setenv("FAKE_SYSTEMD", "down")
	s.mustInstall(t, "live", "")

	want := rcMarker + "\n@hourly " + s.bin + " -config " + s.cfg + " refresh\n"
	if got := s.read(t, s.crontab); got != want {
		t.Errorf("crontab = %q, want %q", got, want)
	}
	if got := s.read(t, s.rc); got != "\n"+s.showLine() {
		t.Errorf("rc = %q", got)
	}
	if exists(s.unit("timer")) {
		t.Error("wrote a unit nothing can run")
	}

	// Back to a plain cron job: the refresh job is replaced, not duplicated.
	s.mustInstall(t, "cron", "\n")
	if got := s.read(t, s.crontab); strings.Count(got, "motdy -config") != 1 || strings.Contains(got, "refresh") {
		t.Errorf("crontab = %q", got)
	}
}

func TestLiveMode_WithoutSystemdOrWritableCron(t *testing.T) {
	s := newLiveSandbox(t)
	t.Setenv("FAKE_SYSTEMD", "down")
	t.Setenv("FAKE_CRON_MODE", "writefail")
	if err := s.install("live", ""); err == nil || exists(s.rc) {
		t.Errorf("err = %v", err)
	}

	t.Setenv("FAKE_CRON_MODE", "")
	write(t, s.crontab, "@daily "+s.bin+" -output /elsewhere\n")
	s.mustInstall(t, "live", "")
	if exists(s.rc) || len(s.refreshed) != 0 {
		t.Error("a hand-written job means nothing is known to refresh")
	}
}

func TestLiveMode_FirstRefreshFailureAndUnknownShell(t *testing.T) {
	s := newLiveSandbox(t)
	t.Setenv("SHELL", "/bin/dash")
	o := s.options("live", "")
	o.Force = true
	o.Refresh = func(string) error { return errors.New("boom") }
	if err := Run(o); err != nil {
		t.Fatal(err)
	}
	out := s.out.String()
	for _, want := range []string{"boom", "manually", s.bin + " -config " + s.cfg + " show"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestLeavingLiveModeRemovesTheTimer(t *testing.T) {
	for _, mode := range []string{"cron", "shell", "cron-shell"} {
		s := newLiveSandbox(t)
		s.mustInstall(t, "live", "")

		s.mustInstall(t, mode, "n\nn\n")
		if !exists(s.unit("timer")) {
			t.Errorf("%s: removed although declined", mode)
		}
		s.mustInstall(t, mode, "\n\n\n")
		if exists(s.unit("timer")) || exists(s.unit("service")) {
			t.Errorf("%s: units remain\n%s", mode, s.out.String())
		}
		if calls := s.read(t, s.log); !strings.Contains(calls, "--user disable --now motdy-refresh.timer") {
			t.Errorf("%s: calls:\n%s", mode, calls)
		}
	}
}

func TestLeavingLiveMode_Problems(t *testing.T) {
	s := newLiveSandbox(t)
	s.mustInstall(t, "live", "")
	t.Setenv("FAKE_SYSTEMD", "disablefail")
	s.mustInstall(t, "cron", "\n\n")
	if !strings.Contains(s.out.String(), "Could not remove the refresh timer") || !exists(s.unit("timer")) {
		t.Errorf("output: %s", s.out.String())
	}

	// A timer belonging to another installation is not ours to remove.
	s = newLiveSandbox(t)
	write(t, s.unit("service"), rcMarker+"\n[Service]\nExecStart=/opt/other/motdy -config x refresh\n")
	write(t, s.unit("timer"), rcMarker+"\n")
	s.mustInstall(t, "cron", "\n\n")
	if !exists(s.unit("timer")) {
		t.Error("removed another installation's timer")
	}
}

func TestNoneModeLeavesTheTimer(t *testing.T) {
	s := newLiveSandbox(t)
	s.mustInstall(t, "live", "")
	s.out.Reset()
	s.mustInstall(t, "none", "")
	if !exists(s.unit("timer")) || !strings.Contains(s.out.String(), "left untouched") {
		t.Errorf("output: %s", s.out.String())
	}
}

func TestLiveModeIsOfferedAndHonoursXDGConfigHome(t *testing.T) {
	s := newLiveSandbox(t)
	xdg := filepath.Join(s.home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	s.mustInstall(t, "", "5\n")
	if !exists(filepath.Join(xdg, "systemd", "user", "motdy-refresh.timer")) {
		t.Errorf("output: %s", s.out.String())
	}
}

// systemd expands % and $ and splits on spaces.
func TestSystemdQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/motdy": "/usr/bin/motdy",
		"/my apps/motdy": `"/my apps/motdy"`,
		`/a"b\c`:         `"/a\"b\\c"`,
		"/100%/$HOME":    `"/100%%/$$HOME"`,
	} {
		if got := systemdQuote(in); got != want {
			t.Errorf("systemdQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestDefaultRefreshWritesASnapshot(t *testing.T) {
	s := newSandbox(t)
	tmpl := filepath.Join(s.home, "t.tmpl")
	cfg := filepath.Join(s.home, "config.yaml")
	write(t, tmpl, "hi")
	write(t, cfg, "template: "+tmpl+"\noutput: \"-\"\n")

	o := Options{}
	o.withDefaults()
	if err := o.Refresh(cfg); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(s.home, ".local", "state", "motdy", "snapshot-*.json")); len(m) != 1 {
		t.Errorf("snapshots: %v", m)
	}
}

func TestUnitDirWithoutAHome(t *testing.T) {
	newSandbox(t)
	t.Setenv("HOME", "")
	if _, err := unitDir(); err == nil {
		t.Error("expected an error")
	}
	if timerExists("/bin/motdy") {
		t.Error("no home, no timer")
	}
	o := Options{}
	if installed, err := o.installTimer("/bin/motdy", "/c.yaml"); installed || err == nil {
		t.Errorf("installed = %v, err = %v", installed, err)
	}
}

func TestLiveMode_UnreadableOrUnwritableUnits(t *testing.T) {
	s := newLiveSandbox(t)
	if err := os.MkdirAll(s.unit("service"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.install("live", ""); err == nil || exists(s.rc) {
		t.Errorf("a directory where a unit belongs: %v", err)
	}

	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	s = newLiveSandbox(t)
	if err := os.MkdirAll(filepath.Dir(s.units), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.units, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := s.install("live", ""); err == nil || exists(s.rc) {
		t.Errorf("read-only unit directory: %v", err)
	}
}

func TestLiveMode_OldCronJobCannotBeRemoved(t *testing.T) {
	s := newLiveSandbox(t)
	s.mustInstall(t, "cron", "")
	t.Setenv("FAKE_CRON_MODE", "writefail")
	s.mustInstall(t, "live", "\n")
	if !strings.Contains(s.out.String(), "Could not remove cron job") {
		t.Errorf("output: %s", s.out.String())
	}
}

// Only the installer's own job for this configuration is replaced by the
// timer; the others do things the timer does not.
func TestLiveMode_KeepsOtherCronJobs(t *testing.T) {
	s := newLiveSandbox(t)
	own := rcMarker + "\n@hourly " + s.bin + " -config " + s.cfg + "\n"
	others := "@daily " + s.bin + " -config " + s.cfg + " -output /srv/motd\n" +
		rcMarker + "\n@daily " + s.bin + " -config /other.yaml\n" +
		"0 1 * * * /usr/bin/true\n"
	write(t, s.crontab, others+own)
	s.mustInstall(t, "live", "\n")
	if got := s.read(t, s.crontab); got != others {
		t.Errorf("crontab = %q, want %q", got, others)
	}
}

func TestLiveMode_RefusesAnotherInstallationsTimer(t *testing.T) {
	s := newLiveSandbox(t)
	theirs := rcMarker + "\n[Service]\nExecStart=/opt/other/motdy -config x refresh\n"
	write(t, s.unit("service"), theirs)
	write(t, s.unit("timer"), rcMarker+"\n")
	s.mustInstall(t, "live", "")
	if got := s.read(t, s.unit("service")); got != theirs || exists(s.rc) {
		t.Errorf("took over: %q", got)
	}
	if !strings.Contains(s.out.String(), "another installation") {
		t.Errorf("output: %s", s.out.String())
	}
}

// The installer records live mode, which is what lets "done" skip the file.
func TestInstallerRecordsLiveMode(t *testing.T) {
	s := newLiveSandbox(t)
	markers := func() int {
		m, _ := filepath.Glob(filepath.Join(s.home, ".local", "state", "motdy", "*.live"))
		return len(m)
	}
	s.mustInstall(t, "live", "")
	if markers() != 1 {
		t.Fatalf("%d markers after a live install", markers())
	}
	s.mustInstall(t, "none", "")
	if markers() != 1 {
		t.Error("none mode changes no integration")
	}
	for _, mode := range []string{"cron", "shell", "cron-shell"} {
		s.mustInstall(t, "live", "\n\n")
		s.mustInstall(t, mode, "\n\n\n")
		if markers() != 0 {
			t.Errorf("%s: still marked live", mode)
		}
	}

	// A marker that cannot be written is worth a warning, not a failed install.
	s = newLiveSandbox(t)
	write(t, filepath.Join(s.home, ".local"), "a file")
	s.mustInstall(t, "live", "")
	if !strings.Contains(s.out.String(), "Could not record") {
		t.Errorf("output: %s", s.out.String())
	}
}

package recipes

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// usableName is what a reminder name may be, as its records are files.
var usableName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func TestCatalog(t *testing.T) {
	all := All()
	if len(all) < 6 {
		t.Fatalf("only %d recipes", len(all))
	}
	names := make([]string, len(all))
	for i, r := range all {
		names[i] = r.Name
		if r.Description == "" || r.Reminder.Text == "" || r.Reminder.Check == "" || r.Reminder.Every != "" {
			t.Errorf("%s: incomplete: %+v", r.Name, r)
		}
		if !usableName.MatchString(r.Name) {
			t.Errorf("%q is not a usable reminder name", r.Name)
		}
		if got, ok := Get(r.Name); !ok || got.Name != r.Name {
			t.Errorf("Get(%q) = %v, %v", r.Name, got, ok)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Errorf("not sorted: %v", names)
	}
	if _, ok := Get("nope"); ok {
		t.Error("Get found a recipe that does not exist")
	}
	// The catalog must not be changeable from outside.
	all[0].Name = "changed"
	if All()[0].Name == "changed" {
		t.Error("All returns the catalog itself")
	}
}

// sandbox is a PATH holding only what a recipe needs, plus the stand-ins a
// test writes, so a recipe never meets the real tools of the machine.
type sandbox struct {
	t    *testing.T
	bin  string
	home string
}

func newSandbox(t *testing.T, real ...string) *sandbox {
	t.Helper()
	s := &sandbox{t: t, bin: t.TempDir(), home: t.TempDir()}
	for _, tool := range append([]string{"awk", "grep", "wc", "tr", "tail", "head", "find", "dirname", "cat", "sh"}, real...) {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s is not installed", tool)
		}
		if err := os.Symlink(path, filepath.Join(s.bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// stub installs a tool that runs script.
func (s *sandbox) stub(name, script string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// run executes a recipe's check and returns its first output line and exit status.
func (s *sandbox) run(name string, env ...string) (string, int) {
	s.t.Helper()
	r, ok := Get(name)
	if !ok {
		s.t.Fatalf("no recipe %q", name)
	}
	cmd := exec.Command("/bin/sh", "-c", r.Reminder.Check)
	cmd.Env = append([]string{"PATH=" + s.bin, "HOME=" + s.home, "LC_ALL=C"}, env...)
	out, err := cmd.Output()
	status := 0
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		s.t.Fatal(err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line), status
}

func TestRebootRequired(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "reboot-required")
	for name, tt := range map[string]struct {
		stub       string
		file       bool
		want       string
		wantStatus int
	}{
		"debian marker":           {file: true, want: "reboot needed"},
		"no tool, no marker":      {want: ""},
		"needs-restarting says 0": {stub: "exit 0", want: "0"},
		"needs-restarting says 1": {stub: "exit 1", want: "reboot needed"},
		"needs-restarting broke":  {stub: "exit 3", wantStatus: 3},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			if tt.stub != "" {
				s.stub("needs-restarting", tt.stub)
			}
			_ = os.Remove(marker)
			if tt.file {
				if err := os.WriteFile(marker, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, status := s.run("reboot-required", "REBOOT_REQUIRED_FILE="+marker)
			if got != tt.want || status != tt.wantStatus {
				t.Errorf("got %q (exit %d), want %q (exit %d)", got, status, tt.want, tt.wantStatus)
			}
		})
	}
}

func TestSecurityUpdates(t *testing.T) {
	dnfOut := "Name Type Severity Package Issued\n" +
		"FEDORA-1 security Moderate kernel-1.x86_64 2026-12-08\n" +
		"FEDORA-1 security Moderate kernel-core-1.x86_64 2026-12-08\n" +
		"FEDORA-2 bugfix Low foo-1.x86_64 2026-12-08\n"
	aptOut := "Inst libc6 [2.1] (2.2 Debian-Security:12/stable-security [amd64])\n" +
		"Inst vim [1] (2 Debian:12/stable [amd64])\n" +
		"Inst curl [7] (8 Debian-Security:12/stable-security [amd64])\n"

	s := newSandbox(t)
	if got, status := s.run("security-updates"); got != "" || status != 0 {
		t.Errorf("no package manager: %q, %d", got, status)
	}
	s.stub("dnf", "cat <<'EOF'\n"+dnfOut+"EOF")
	if got, _ := s.run("security-updates"); got != "2" {
		t.Errorf("dnf: %q", got)
	}
	s.stub("dnf", "exit 1")
	if got, status := s.run("security-updates"); got != "" || status != 1 {
		t.Errorf("a failing dnf must fail the check: %q, %d", got, status)
	}

	s = newSandbox(t)
	s.stub("apt-get", "cat <<'EOF'\n"+aptOut+"EOF")
	if got, _ := s.run("security-updates"); got != "2" {
		t.Errorf("apt: %q", got)
	}
	s.stub("apt-get", "echo none")
	if got, _ := s.run("security-updates"); got != "0" {
		t.Errorf("apt without security updates: %q", got)
	}
}

func TestFailedUnits(t *testing.T) {
	s := newSandbox(t)
	if got, status := s.run("failed-units"); got != "" || status != 0 {
		t.Errorf("no systemd: %q, %d", got, status)
	}
	s.stub("systemctl", `if [ "$1" = "--user" ]; then echo "a.service loaded failed"; else printf 'b.service loaded failed\nc.service loaded failed\n'; fi`)
	if got, _ := s.run("failed-units"); got != "3" {
		t.Errorf("system and user units: %q", got)
	}
	s.stub("systemctl", "exit 0")
	if got, _ := s.run("failed-units"); got != "0" {
		t.Errorf("none failed: %q", got)
	}
	s.stub("systemctl", "echo 'Failed to connect to bus' >&2; exit 1") // cron has no user bus
	if got, status := s.run("failed-units"); got != "0" || status != 0 {
		t.Errorf("an unreachable user bus is not a failure: %q, %d", got, status)
	}
}

func TestDiskFull(t *testing.T) {
	for _, tt := range []struct{ df, want string }{
		{"Use%\n 58%", "0"},
		{"Use%\n 89%", "0"},
		{"Use%\n 90%", "90% full"},
		{"Use%\n100%", "100% full"},
	} {
		s := newSandbox(t)
		s.stub("df", "cat <<'EOF'\n"+tt.df+"\nEOF")
		if got, _ := s.run("disk-full"); got != tt.want {
			t.Errorf("df %q: got %q, want %q", tt.df, got, tt.want)
		}
	}
	s := newSandbox(t)
	s.stub("df", "exit 1")
	if _, status := s.run("disk-full"); status == 0 {
		t.Error("a df that fails must fail the check")
	}
}

func TestMiseOutdated(t *testing.T) {
	s := newSandbox(t)
	if got, status := s.run("mise-outdated"); got != "" || status != 0 {
		t.Errorf("no mise: %q, %d", got, status)
	}
	s.stub("mise", `[ "$1" = outdated ] && [ "$2" = --no-header ] || exit 9
printf 'go 1.26 1.27\nnode 22 24\n'`)
	if got, _ := s.run("mise-outdated"); got != "2" {
		t.Errorf("two outdated: %q", got)
	}
	s.stub("mise", "exit 0")
	if got, _ := s.run("mise-outdated"); got != "0" {
		t.Errorf("none outdated: %q", got)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGitUnpushed(t *testing.T) {
	s := newSandbox(t, "git")
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	git(t, root, "init", "-q", "--bare", remote)
	clone := func(name string) string {
		dir := filepath.Join(root, "work", name)
		git(t, root, "clone", "-q", remote, dir)
		return dir
	}
	first := clone("clean")
	if err := os.WriteFile(filepath.Join(first, "f"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, first, "add", "f")
	git(t, first, "commit", "-q", "-m", "one")
	git(t, first, "push", "-q", "origin", "HEAD")

	env := "MOTDY_GIT_DIR=" + filepath.Join(root, "work")
	if got, status := s.run("git-unpushed", env); got != "0" || status != 0 {
		t.Fatalf("everything pushed: %q, %d", got, status)
	}

	unpushed := clone("unpushed")
	if err := os.WriteFile(filepath.Join(unpushed, "g"), []byte("2"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, unpushed, "add", "g")
	git(t, unpushed, "commit", "-q", "-m", "two")

	dirty := clone("dirty path")
	if err := os.WriteFile(filepath.Join(dirty, "f"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Uncommitted changes are everyday work, not something forgotten.
	if got, _ := s.run("git-unpushed", env); got != "1" {
		t.Errorf("one unpushed, one merely modified: %q", got)
	}
	again := clone("another unpushed")
	if err := os.WriteFile(filepath.Join(again, "h"), []byte("3"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, again, "add", "h")
	git(t, again, "commit", "-q", "-m", "three")
	if got, _ := s.run("git-unpushed", env); got != "2" {
		t.Errorf("two repositories with unpushed commits: %q", got)
	}

	if got, status := s.run("git-unpushed", "MOTDY_GIT_DIR="+filepath.Join(root, "nowhere")); got != "0" || status != 0 {
		t.Errorf("a missing directory is nothing to report: %q, %d", got, status)
	}
	// The default is ~/Development.
	if got, _ := s.run("git-unpushed"); got != "0" {
		t.Errorf("default directory: %q", got)
	}
}

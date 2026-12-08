package assets

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"motdy/internal/config"
	"motdy/internal/reminder"
)

func defaultReminders(t *testing.T) map[string]config.Reminder {
	t.Helper()
	cfg, err := config.Parse(DefaultConfig("t"), config.FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Reminders
}

func TestDefaultRemindersAreValid(t *testing.T) {
	reminders := defaultReminders(t)
	if len(reminders) == 0 {
		t.Fatal("the default config should demonstrate reminders")
	}
	for name, r := range reminders {
		if (r.Every == "") == (r.Check == "") {
			t.Errorf("%s needs exactly one of every and check", name)
		}
		if r.Every != "" {
			if _, err := reminder.ParseInterval(r.Every); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// TestDefaultChecks runs the shipped check scripts against fake tools: they
// must count updates, stay quiet without the tool and fail when it fails.
func TestDefaultChecks(t *testing.T) {
	reminders := defaultReminders(t)
	tools := map[string]struct{ tool, updates, none string }{
		"dnf-updates": {"dnf",
			"printf 'a.x86_64 1.0 updates\\nb.noarch 2.0 updates\\nObsoleting packages\\nc.noarch 1 fedora\\n'; exit 100", "exit 0"},
		"apt-updates": {"apt-get",
			// Upgrades needing new dependencies only show with --with-new-pkgs,
			// and those dependencies are not upgrades.
			"case \"$*\" in *--with-new-pkgs*) printf 'Reading...\\nInst a [1] (2)\\nInst newdep (1)\\nInst b [1] (2)\\nConf a\\n';; esac", "echo 'Reading...'"},
		"flatpak-updates": {"flatpak", "printf 'A\\nB\\n'", "exit 0"},
	}
	for name, tt := range tools {
		t.Run(name, func(t *testing.T) {
			run := func(body string) (string, error) {
				bin := t.TempDir()
				for _, helper := range []string{"awk", "grep", "wc"} {
					path, err := exec.LookPath(helper)
					if err != nil {
						t.Skipf("%s not available", helper)
					}
					if err := os.Symlink(path, filepath.Join(bin, helper)); err != nil {
						t.Fatal(err)
					}
				}
				if body != "" {
					if err := os.WriteFile(filepath.Join(bin, tt.tool), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				cmd := exec.Command("/bin/sh", "-c", reminders[name].Check)
				cmd.Env = []string{"PATH=" + bin}
				out, err := cmd.Output()
				return strings.TrimSpace(string(out)), err
			}

			if out, err := run(tt.updates); err != nil || out != "2" {
				t.Errorf("with updates: %q, %v; want 2", out, err)
			}
			if out, err := run(tt.none); err != nil || (out != "" && out != "0") {
				t.Errorf("up to date: %q, %v; want nothing", out, err)
			}
			if out, err := run(""); err != nil || out != "" {
				t.Errorf("tool missing: %q, %v; want nothing", out, err)
			}
			if _, err := run("exit 1"); err == nil {
				t.Error("a broken tool must not look up to date")
			}
		})
	}
}

// Cron jobs are not an active login session, so polkit refuses to read some
// Flatpak remotes there. A systemd user service is allowed.
func TestDefaultFlatpakCheckUsesTheUserSession(t *testing.T) {
	check := defaultReminders(t)["flatpak-updates"].Check
	run := func(systemdRun string) string {
		bin := t.TempDir()
		grep, err := exec.LookPath("grep")
		if err != nil {
			t.Skip("grep not available")
		}
		if err := os.Symlink(grep, filepath.Join(bin, "grep")); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			"flatpak":     `[ "$IN_SESSION" ] && printf 'A\nB\nC\n' || printf 'A\n'`,
			"systemd-run": systemdRun,
		} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("/bin/sh", "-c", check)
		cmd.Env = []string{"PATH=" + bin}
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}

	// Skips the options and runs the command "inside the session".
	works := `while case "$1" in -p) shift 2;; -*) shift;; *) false;; esac; do :; done; IN_SESSION=1 exec "$@"`
	works = strings.Replace(works, `exec "$@"`, `export IN_SESSION; [ "$1" = true ] || exec "$@"`, 1)
	if got := run(works); got != "3" {
		t.Errorf("with a user manager: %q, want 3", got)
	}
	if got := run("exit 1"); got != "1" {
		t.Errorf("without a user manager: %q, want flatpak run directly", got)
	}
}

// A user service does not inherit the caller's environment, so variables that
// relocate the Flatpak installation have to be passed on.
func TestDefaultFlatpakCheckForwardsLocationVariables(t *testing.T) {
	check := defaultReminders(t)["flatpak-updates"].Check
	bin := t.TempDir()
	grep, err := exec.LookPath("grep")
	if err != nil {
		t.Skip("grep not available")
	}
	if err := os.Symlink(grep, filepath.Join(bin, "grep")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"flatpak": `[ "$FLATPAK_USER_DIR" = "/my apps" ] && [ "$XDG_DATA_HOME" = /data ] && printf 'A\nB\n' || exit 0`,
		// Like a service on systemd 249: only variables given with
		// --setenv=NAME=value survive, and a name without a value is an error.
		"systemd-run": `unset FLATPAK_USER_DIR XDG_DATA_HOME
while :; do case "$1" in --setenv=*=*) export "${1#--setenv=}"; shift;; --setenv=*) exit 1;; -p) shift 2;; -*) shift;; *) break;; esac; done
[ "$1" = true ] || exec "$@"`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", check)
	cmd.Env = []string{"PATH=" + bin, "FLATPAK_USER_DIR=/my apps", "XDG_DATA_HOME=/data"}
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "2" {
		t.Errorf("got %q, %v; want 2", out, err)
	}
}

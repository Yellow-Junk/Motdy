package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"motdy/internal/assets"
	"motdy/internal/render"
	"motdy/internal/sysinfo"
)

func staticVariables(values map[string]string) map[string]sysinfo.Variable {
	vars := make(map[string]sysinfo.Variable, len(values))
	for name, value := range values {
		vars[name] = sysinfo.Variable{Provider: func() (string, error) { return value, nil }}
	}
	return vars
}

func brutalist(t *testing.T, extra string) string {
	t.Helper()
	out, _, err := renderRun(t, "", extra, func(o *Options) {
		o.TemplatePath = "brutalist"
		o.NoColor = true
		o.StateDir = t.TempDir()
		o.Variables = staticVariables(map[string]string{
			"Hostname":      "a-very-long-host-name-that-goes-on-and-on.example.internal.lan",
			"OSRelease":     "Fedora Linux 44 (KDE Plasma Desktop Edition)",
			"Kernel":        "7.3.6-200.fc44.x86_64",
			"Date":          "Wednesday, September 30, 2026",
			"MemoryPercent": "50.00%",
			"DiskPercent":   "100%",
			"PrivateIp":     "wlan0: 10.0.0.2, tun0: fd7a:115c:a1e0::803a:8440",
			"PublicIp":      "203.0.113.7",
			"LoggedInUsers": "3",
			"RandomQuote":   "Programs must be written for people to read, and only incidentally for machines to execute. — Abelson",
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBrutalistTheme(t *testing.T) {
	out := brutalist(t, "reminders:\n  nvim:\n    text: Update Neovim plugins\n    command: nvim-sync\n    every: 1d\n")

	for _, want := range []string{
		"01", "UPDATE NEOVIM PLUGINS", "never done", "nvim-sync",
		strings.Repeat("█", 15) + strings.Repeat("░", 15) + "  50%",
		strings.Repeat("█", 30) + " 100%",
		"10.0.0.2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "To do") {
		t.Error("the theme lists reminders itself; none should be appended")
	}
	if strings.Contains(out, "fd7a") {
		t.Error("only the first private address belongs on the poster")
	}
	for _, line := range strings.Split(out, "\n") {
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("line is %d columns: %q", n, line)
		}
	}
}

// Truncation must not cut a character in half.
func TestBrutalistTheme_LongMultiByteText(t *testing.T) {
	long := strings.Repeat("é·", 60)
	out := brutalist(t, "reminders:\n  x:\n    text: "+long+"\n    command: "+long+"\n    every: 1d\n")
	if !utf8.ValidString(out) {
		t.Errorf("invalid UTF-8:\n%q", out)
	}
	if !strings.Contains(out, "é·é…") && !strings.Contains(out, "é·…") {
		t.Errorf("long text should end in an ellipsis:\n%s", out)
	}
}

func TestBrutalistTheme_NothingDue(t *testing.T) {
	if out := brutalist(t, ""); !strings.Contains(out, "PLAN FULFILLED") {
		t.Errorf("output:\n%s", out)
	}
}

// The MOTD is written hourly, so values that go stale in minutes are out.
func TestBrutalistTheme_NoStaleValues(t *testing.T) {
	for _, theme := range []string{"brutalist", "default"} {
		data, _ := assets.Template(theme)
		tmpl, err := render.Parse(theme, data, false)
		if err != nil {
			t.Fatal(err)
		}
		used := render.ReferencedVars(tmpl)
		for _, name := range []string{"Time", "Uptime", "LoadAvg"} {
			if used[name] {
				t.Errorf("theme %s uses %s", theme, name)
			}
		}
	}
}

// Variables other themes show must not disappear on switching.
func TestBrutalistTheme_UpdateVariables(t *testing.T) {
	out := brutalist(t, "variables:\n  UpdatesAvailable: \"7 pending\"\n  UpdateCommand: sudo upgrade\n  DailyTask: water the plants\n")
	for _, want := range []string{"7 pending", "sudo upgrade", "water the plants"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

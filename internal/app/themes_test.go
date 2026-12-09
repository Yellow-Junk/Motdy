package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"motdy/internal/assets"
	"motdy/internal/render"
	"motdy/internal/sysinfo"
)

// themes lists the poster themes with what each says when nothing is due.
var themes = map[string]string{
	"brutalist":  "PLAN FULFILLED",
	"cyberpunk":  "NO OPEN CONTRACTS",
	"military":   "ALL OBJECTIVES COMPLETE",
	"monkeypark": "ALL BANANAS PICKED",
	"fresh":      "all clear",
	"onepiece":   "CALM SEAS",
}

func staticVariables(values map[string]string) map[string]sysinfo.Variable {
	vars := make(map[string]sysinfo.Variable, len(values))
	for name, value := range values {
		vars[name] = sysinfo.Variable{Provider: func() (string, error) { return value, nil }}
	}
	return vars
}

func renderTheme(t *testing.T, theme, extra string) string {
	t.Helper()
	out, _, err := renderRun(t, "", extra, func(o *Options) {
		o.TemplatePath = theme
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

func checkLines(t *testing.T, out string) {
	t.Helper()
	if !utf8.ValidString(out) {
		t.Errorf("invalid UTF-8:\n%q", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("line is %d columns: %q", n, line)
		}
	}
}

func wantAll(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestThemes(t *testing.T) {
	for theme, allDone := range themes {
		t.Run(theme, func(t *testing.T) {
			out := renderTheme(t, theme, "reminders:\n  nvim:\n    text: Update Neovim plugins\n    command: nvim-sync\n    every: 1d\n"+
				"variables:\n  UpdatesAvailable: \"7 pending\"\n  UpdateCommand: sudo upgrade\n  DailyTask: water the plants\n  Containers: \"4\"\n")
			wantAll(t, out, "Update Neovim plugins", "never done", "nvim-sync", "50%", "100%",
				"10.0.0.2", "203.0.113.7", "7 pending", "sudo upgrade", "water the plants", "Programs must be written", "Abelson")
			checkLines(t, out)
			if strings.Contains(out, "To do") {
				t.Error("the theme lists reminders itself; none should be appended")
			}
			if strings.Contains(out, "fd7a") {
				t.Error("only the first private address belongs on the poster")
			}
			if strings.Contains(out, allDone) {
				t.Errorf("says %q while something is due", allDone)
			}
		})
	}
}

func TestThemes_NothingDue(t *testing.T) {
	for theme, allDone := range themes {
		t.Run(theme, func(t *testing.T) {
			out := renderTheme(t, theme, "")
			if !strings.Contains(out, allDone) {
				t.Errorf("output lacks %q:\n%s", allDone, out)
			}
			checkLines(t, out)
		})
	}
}

func TestThemes_LongMultiByteText(t *testing.T) {
	long := strings.Repeat("é·", 60)
	for theme := range themes {
		t.Run(theme, func(t *testing.T) {
			out := renderTheme(t, theme, "reminders:\n  x:\n    text: "+long+"\n    command: "+long+"\n    every: 1d\n"+
				"variables:\n  UpdatesAvailable: "+long+"\n  UpdateCommand: "+long+"\n  DailyTask: "+long+"\n  Containers: "+long+"\n")
			wantAll(t, out, "…")
			checkLines(t, out)
		})
	}
}

// The MOTD is written hourly, so values that go stale in minutes are out.
func TestThemes_NoStaleValues(t *testing.T) {
	names := []string{"default"}
	for theme := range themes {
		names = append(names, theme)
	}
	for _, theme := range names {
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

// A failed lookup yields an empty value, which must not read as 0% used.
func TestThemes_UnknownUsage(t *testing.T) {
	for theme := range themes {
		t.Run(theme, func(t *testing.T) {
			out := renderTheme(t, theme, "variables:\n  MemoryPercent: \"\"\n  DiskPercent: \"0%\"\n")
			wantAll(t, out, "n/a", "0%")
			if n := strings.Count(out, "0%"); n != 1 {
				t.Errorf("want only the disk at 0%%, found %d:\n%s", n, out)
			}
		})
	}
}

// A tip takes the quote's place. Poster themes also keep to 80 columns, even
// for tips with long words, which cannot be wrapped.
func TestThemes_ShowTheTip(t *testing.T) {
	poster := map[string]bool{}
	names := []string{"default", "clean", "minimal", "retro", "sunset"}
	for theme := range themes {
		names = append(names, theme)
		poster[theme] = true
	}
	words := strings.Repeat("é· ", 60)
	token := strings.Repeat("x", 200)
	for _, theme := range names {
		t.Run(theme, func(t *testing.T) {
			out := renderTheme(t, theme, "tips:\n  - text: Find big files\n    command: du -ah | sort -h\n")
			wantAll(t, out, "Find big files", "du -ah | sort -h")
			if strings.Contains(out, "Abelson") {
				t.Errorf("the quote is still shown:\n%s", out)
			}
			if poster[theme] {
				checkLines(t, out)
				for _, long := range []string{words, token} {
					checkLines(t, renderTheme(t, theme, "tips:\n  - text: "+long+"\n    command: "+long+"\n"))
				}
			}
		})
	}
}

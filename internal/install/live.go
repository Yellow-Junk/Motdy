package install

// Live mode: something runs "motdy refresh" in the background, and new shells
// run "motdy show". A systemd user timer is preferred over cron because it
// belongs to the login session, which some update checks require.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"motdy/internal/app"
	"motdy/internal/config"
)

const (
	serviceUnit = "motdy-refresh.service"
	timerUnit   = "motdy-refresh.timer"
)

// systemdQuote quotes s for use as one word of an ExecStart line.
func systemdQuote(s string) string {
	if safeWord.MatchString(s) {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s) + `"`
}

// onCalendar turns a refresh interval into a systemd calendar expression. Only
// steps that divide the hour or the day repeat evenly, and at most 12 hours
// stays clear of the staleness warning.
func onCalendar(interval time.Duration) (string, error) {
	switch minutes := int(interval / time.Minute); {
	case interval%time.Minute != 0 || minutes < 1:
	case minutes < 60 && 60%minutes == 0:
		return fmt.Sprintf("*:0/%d", minutes), nil
	case minutes%60 == 0 && minutes <= 12*60 && 24%(minutes/60) == 0:
		return fmt.Sprintf("0/%d:00", minutes/60), nil
	}
	return "", fmt.Errorf("unsupported -interval %s: use 1m to 30m dividing an hour, or 1h, 2h, 3h, 4h, 6h, 8h or 12h", interval)
}

// calendarLine matches the schedule in a timer unit.
var calendarLine = regexp.MustCompile(`(?m)^OnCalendar=(.+)$`)

// schedule is the timer's calendar expression: the requested interval, else
// what an existing timer has, else every 15 minutes.
func (o *Options) schedule(timerPath string) string {
	if o.Interval != 0 {
		calendar, _ := onCalendar(o.Interval) // validated by Run
		return calendar
	}
	if data, err := os.ReadFile(timerPath); err == nil {
		if m := calendarLine.FindSubmatch(data); m != nil {
			return string(m[1])
		}
	}
	return "*:0/15"
}

// unitDir is where systemd looks for the user's own units.
func unitDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "systemd", "user"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "systemd", "user"), nil
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %w %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// userSystemd reports whether this user has a systemd manager to talk to.
func userSystemd() bool {
	return systemctl("show-environment") == nil
}

// installTimer writes and starts the refresh timer. Units somebody else wrote
// are left alone, in which case it reports false.
func (o *Options) installTimer(binPath, configPath string) (bool, error) {
	dir, err := unitDir()
	if err != nil {
		return false, err
	}
	calendar := o.schedule(filepath.Join(dir, timerUnit))
	units := map[string]string{
		serviceUnit: fmt.Sprintf("%s\n[Unit]\nDescription=Gather data for the message of the day\n\n"+
			"[Service]\nType=oneshot\nExecStart=%s -config %s refresh\n",
			rcMarker, systemdQuote(binPath), systemdQuote(configPath)),
		timerUnit: rcMarker + "\n[Unit]\nDescription=Refresh the message of the day data\n\n" +
			"[Timer]\nOnCalendar=" + calendar + "\nPersistent=true\n\n[Install]\nWantedBy=timers.target\n",
	}

	for name := range units {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !strings.HasPrefix(string(data), rcMarker+"\n") {
			o.printf("%s exists and was not written by motdy: left unchanged.\n", filepath.Join(dir, name))
			return false, nil
		}
		// Taking it over would silently stop the other one's refreshes.
		if name == serviceUnit && !timerExists(binPath) {
			o.printf("%s belongs to another installation of motdy: left unchanged.\n", filepath.Join(dir, name))
			return false, nil
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	for name, content := range units {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return false, err
		}
	}
	if err := systemctl("daemon-reload"); err != nil {
		return false, err
	}
	if err := systemctl("enable", "--now", timerUnit); err != nil {
		return false, err
	}
	// A running timer keeps its old schedule until restarted.
	if err := systemctl("restart", timerUnit); err != nil {
		return false, err
	}
	o.printf("Refresh timer enabled (OnCalendar=%s): %s\n", calendar, filepath.Join(dir, timerUnit))
	return true, nil
}

// timerExists reports whether the installer's timer for binPath is present.
func timerExists(binPath string) bool {
	dir, err := unitDir()
	if err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, serviceUnit))
	return err == nil && strings.HasPrefix(string(data), rcMarker+"\n") &&
		strings.Contains(string(data), "\nExecStart="+systemdQuote(binPath)+" ")
}

func removeTimer() error {
	if err := systemctl("disable", "--now", timerUnit); err != nil {
		return err
	}
	// timerExists just read this directory.
	dir, _ := unitDir()
	err := errors.Join(os.Remove(filepath.Join(dir, serviceUnit)), os.Remove(filepath.Join(dir, timerUnit)))
	return errors.Join(err, systemctl("daemon-reload"))
}

// offerTimerRemoval asks to drop the refresh timer once another mode has
// replaced it.
func (o *Options) offerTimerRemoval(binPath string) {
	if !timerExists(binPath) || !o.confirmYesNo("A motdy refresh timer exists. Remove it?", true) {
		return
	}
	if err := removeTimer(); err != nil {
		o.printf("Could not remove the refresh timer: %v\n", err)
	}
}

// recordLive tells motdy whether the MOTD file is still read.
func (o *Options) recordLive(configPath string, live bool) {
	if err := app.SetLive(app.Options{ConfigPath: configPath}, live); err != nil {
		o.printf("Could not record the run mode: %v\n", err)
	}
}

// removeOwnCronJob drops the jobs the installer wrote for this configuration.
// Hand-written jobs and other configurations do things the timer does not.
func removeOwnCronJob(crontab, binPath, configPath string) (string, bool) {
	own := "-config " + cronEscape(shellQuote(configPath))
	var kept []string
	removed, marked := false, false
	for _, line := range strings.Split(crontab, "\n") {
		args, runs := cronCommand(line, binPath)
		owned := runs && marked && (args == own || args == own+" refresh")
		marked = line == rcMarker
		if owned {
			removed = true
			if n := len(kept); n > 0 && kept[n-1] == rcMarker {
				kept = kept[:n-1]
			}
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), removed
}

// removeOwnCronJobNow works on the crontab as it is after the question.
func removeOwnCronJobNow(binPath, configPath string) error {
	current, err := currentCron()
	if err != nil {
		return err
	}
	rest, _ := removeOwnCronJob(current, binPath, configPath)
	return writeCron(rest)
}

// setupLive schedules "motdy refresh" and makes new shells run "motdy show".
// The shell entry is only added once something is known to refresh.
func (o *Options) setupLive(binPath, configPath, rcPath string, rcErr error) error {
	if _, err := config.Load(configPath); err != nil {
		return err
	}

	if userSystemd() {
		installed, err := o.installTimer(binPath, configPath)
		if err != nil {
			return fmt.Errorf("failed to set up the refresh timer: %w", err)
		}
		if !installed {
			return nil
		}
		// Only now that the replacement runs may the old job go.
		crontab, cronErr := currentCron()
		if _, found := removeOwnCronJob(crontab, binPath, configPath); cronErr == nil && found &&
			o.confirmYesNo("The motdy cron job is no longer needed. Remove it?", true) {
			if err := removeOwnCronJobNow(binPath, configPath); err != nil {
				o.printf("Could not remove cron job: %v\n", err)
			}
		}
		if cronErr == nil {
			if err := o.offerOldStyleJobs(binPath); err != nil {
				o.printf("Could not remove cron job: %v\n", err)
			}
		}
	} else {
		o.println("No systemd user manager, using cron instead.")
		scheduled, err := setupCronJob(o.Stdout, binPath, configPath, o.Schedule, "refresh")
		if err != nil {
			return fmt.Errorf("failed to setup cron job: %w", err)
		}
		if !scheduled {
			return nil
		}
	}

	if err := o.Refresh(configPath); err != nil {
		o.printf("Could not gather data yet (it will be retried): %v\n", err)
	}

	command := fmt.Sprintf("%s -config %s show", shellQuote(binPath), shellQuote(configPath))
	if rcErr != nil {
		o.printf("Could not detect a supported shell (%v).\n", rcErr)
		o.printf("Add this to your shell startup file manually:\n  %s\n", command)
		o.recordLive(configPath, true)
		return nil
	}
	if _, err := addShellEntry(rcPath, binPath, interactiveOnly(rcPath, command)); err != nil {
		return fmt.Errorf("failed to update %s: %w", rcPath, err)
	}
	o.recordLive(configPath, true)
	o.printf("New shells will run motdy show (%s)\n", rcPath)
	return nil
}

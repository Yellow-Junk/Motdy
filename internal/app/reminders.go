package app

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"motdy/internal/color"
	"motdy/internal/config"
	"motdy/internal/reminder"
)

// defaultStateDir is where "motdy done" records are kept, per user. It
// deliberately ignores XDG_STATE_HOME: cron does not see variables exported by
// the shell, and would bring finished reminders back.
func defaultStateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve state directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "motdy", "reminders"), nil
}

func (o *Options) state() (reminder.State, error) {
	if o.StateDir != "" {
		return reminder.State{Dir: o.StateDir}, nil
	}
	dir, err := defaultStateDir()
	return reminder.State{Dir: dir}, err
}

func item(name string, r config.Reminder, detail string) reminder.Item {
	return reminder.Item{Name: name, Text: cmp.Or(r.Text, name), Command: r.Command, Detail: detail}
}

// intervalReminders returns the due "every" reminders and the misconfigured
// ones. It runs no commands, so it is cheap enough to do before reading the
// cache.
func (o *Options) intervalReminders(cfg *config.Config) []reminder.Item {
	var due []reminder.Item
	for name, r := range cfg.Reminders {
		switch {
		case (r.Every == "") == (r.Check == ""):
			due = append(due, item(name, r, "needs either every or check"))
		case r.Every != "":
			if detail, isDue := o.overdue(name, r.Every); isDue {
				due = append(due, item(name, r, detail))
			}
		}
	}
	return sortItems(due)
}

// overdue reports whether an interval reminder is due, and why. Problems are
// listed too: a reminder that silently never fires is worse than a noisy one.
func (o *Options) overdue(name, every string) (string, bool) {
	interval, err := reminder.ParseInterval(every)
	if err != nil {
		return err.Error(), true
	}
	state, err := o.state()
	if err != nil {
		return err.Error(), true
	}
	last, done, err := state.LastDone(name)
	if err != nil {
		return err.Error(), true
	}
	if !done {
		return "never done", true
	}
	age := o.Now().Sub(last)
	if age < interval {
		return "", false
	}
	return "last done " + ago(age), true
}

func ago(age time.Duration) string {
	switch days := int(age / (24 * time.Hour)); days {
	case 0:
		return "less than a day ago"
	case 1:
		return "1 day ago"
	default:
		return fmt.Sprintf("%d days ago", days)
	}
}

// checkReminders returns the due "check" reminders.
func (o *Options) checkReminders(cfg *config.Config) []reminder.Item {
	var due []reminder.Item
	for name, detail := range o.runChecks(cfg) {
		if detail != "" {
			due = append(due, item(name, cfg.Reminders[name], detail))
		}
	}
	return due
}

// runChecks runs every "check" command in parallel and returns what to show
// for each: empty when the command prints nothing or "0", "check failed" when
// it fails.
func (o *Options) runChecks(cfg *config.Config) map[string]string {
	var (
		details = make(map[string]string)
		mu      sync.Mutex
		wg      sync.WaitGroup
	)
	for name, r := range cfg.Reminders {
		if r.Check == "" || r.Every != "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			detail := o.runCheck(name, r)
			mu.Lock()
			defer mu.Unlock()
			details[name] = detail
		}()
	}
	wg.Wait()
	return details
}

// runCheck runs one check: empty when it prints nothing or "0", "check failed"
// when it fails, else its first line.
func (o *Options) runCheck(name string, r config.Reminder) string {
	out, err := o.Runner(r.Check)
	detail, _, _ := strings.Cut(out, "\n")
	switch {
	case err != nil:
		o.warnf("check for reminder %q failed: %v", name, err)
		return "check failed"
	case detail == "0":
		return ""
	}
	return detail
}

func sortItems(items []reminder.Item) []reminder.Item {
	slices.SortFunc(items, func(a, b reminder.Item) int { return strings.Compare(a.Name, b.Name) })
	return items
}

// formatReminders renders the section appended to templates that do not call
// {{ reminders }} themselves.
func formatReminders(items []reminder.Item, colorsEnabled bool) string {
	var b strings.Builder
	b.WriteString("\n" + color.Wrap(colorsEnabled, "bold", "To do") + "\n")
	for _, it := range items {
		_, _ = fmt.Fprintf(&b, "  • %s (%s)", it.Text, it.Detail)
		if it.Command != "" {
			b.WriteString("  " + color.Wrap(colorsEnabled, "dim", it.Command))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Done records that the named interval reminders were just done and refreshes
// the MOTD file, so a cron-written one does not keep nagging.
func Done(o Options, names ...string) error {
	o.withDefaults()

	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("name the reminder you did: motdy done <name>")
	}
	// Check every name first, so a typo changes nothing.
	for _, name := range names {
		r, ok := cfg.Reminders[name]
		if !ok {
			return fmt.Errorf("no reminder %q in %s", name, o.ConfigPath)
		}
		if r.Every == "" {
			return fmt.Errorf("reminder %q is not an \"every\" reminder: it clears when its check does", name)
		}
	}

	state, err := o.state()
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := state.MarkDone(name, o.Now()); err != nil {
			return fmt.Errorf("mark %q done: %w", name, err)
		}
		// Doing it ends any wait to be reminded of it.
		if err := state.ClearSnooze(name); err != nil {
			return fmt.Errorf("end the snooze of %q: %w", name, err)
		}
	}

	o.refreshOutput(cfg, "marked done")
	return nil
}

// refreshOutput rewrites the MOTD file after a change, so that shells that
// print it do not keep nagging. Live mode does not read the file, unless one
// was named. A failure only costs the refresh: what happened is not undone.
func (o *Options) refreshOutput(cfg *config.Config, what string) {
	output, err := resolvePath("output", o.OutputPath, cfg.Output)
	if err != nil || output == "-" || (o.OutputPath == "" && o.isLive()) {
		return
	}
	if err := Run(*o); err != nil {
		o.warnf("%s, but could not refresh the MOTD: %v", what, err)
	}
}

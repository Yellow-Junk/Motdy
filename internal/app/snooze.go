package app

import (
	"fmt"
	"sort"
	"strings"

	"motdy/internal/config"
	"motdy/internal/reminder"
)

const defaultSnooze = "3d"

// Snooze hides a reminder for a while: the given duration ("3d", "2w", "36h"),
// three days by default, or "0" to cancel. A check reminder comes back early
// if its output grows.
func Snooze(o Options, name string, duration ...string) error {
	o.withDefaults()
	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	if len(duration) > 1 {
		return fmt.Errorf("snooze takes a name and one duration")
	}
	r, ok := cfg.Reminders[name]
	if !ok {
		return fmt.Errorf("no reminder %q in %s", name, o.ConfigPath)
	}
	state, err := o.state()
	if err != nil {
		return err
	}

	length := defaultSnooze
	if len(duration) == 1 {
		length = duration[0]
	}
	if length == "0" {
		if err := state.ClearSnooze(name); err != nil {
			return err
		}
		_, err := fmt.Fprintf(o.Stdout, "Snooze cancelled for %s\n", name)
		o.refreshOutput(cfg, "snooze cancelled")
		return err
	}
	interval, err := reminder.ParseInterval(length)
	if err != nil {
		return err
	}

	sn := reminder.Snooze{Until: o.Now().Add(interval)}
	if r.Check != "" && r.Every == "" {
		sn.Baseline = o.currentDetail(cfg, name, r)
	}
	if err := state.SetSnooze(name, sn); err != nil {
		return fmt.Errorf("snooze %q: %w", name, err)
	}
	_, err = fmt.Fprintf(o.Stdout, "Snoozed %s until %s\n", name, sn.Until.Format("Monday, January 2, 15:04"))
	o.refreshOutput(cfg, "snoozed")
	return err
}

// currentDetail is what a check says now: the saved result if there is one, so
// that snoozing is instant, else the check itself.
func (o *Options) currentDetail(cfg *config.Config, name string, r config.Reminder) string {
	if s, found := o.loadSnapshot(); found {
		if check, ok := s.Checks[name]; ok && check.Script == r.Check {
			return check.Detail
		}
	}
	o.defaultRunner(cfg)
	return o.runCheck(name, r)
}

// withoutSnoozed drops the reminders the user has put off. A record that
// cannot be read never hides anything: a reminder that silently never fires is
// worse than a noisy one.
func (o *Options) withoutSnoozed(cfg *config.Config, items []reminder.Item) []reminder.Item {
	state, err := o.state()
	if err != nil {
		return items // already reported with each reminder
	}
	kept := make([]reminder.Item, 0, len(items))
	for _, it := range items {
		if !reminder.ValidName(it.Name) {
			kept = append(kept, it)
			continue
		}
		sn, ok, err := state.GetSnooze(it.Name)
		switch {
		case err != nil:
			o.warnf("%v", err)
		case ok && sn.Hides(o.Now(), it.Detail, cfg.Reminders[it.Name].Check != ""):
			continue
		}
		kept = append(kept, it)
	}
	return kept
}

// snoozeIdentity summarizes every active snooze, so that a cached rendering is not
// served after one changes.
func (o *Options) snoozeIdentity(cfg *config.Config) string {
	state, err := o.state()
	if err != nil {
		return ""
	}
	var parts []string
	for name := range cfg.Reminders {
		if !reminder.ValidName(name) {
			continue
		}
		// An ended snooze hides nothing, so it must not keep the key the same.
		if sn, ok, _ := state.GetSnooze(name); ok && o.Now().Before(sn.Until) {
			parts = append(parts, fmt.Sprintf("%s=%d|%s", name, sn.Until.Unix(), sn.Baseline))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

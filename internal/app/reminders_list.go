package app

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"motdy/internal/config"
	"motdy/internal/reminder"
	"motdy/internal/snapshot"
)

// row is one line of "motdy reminders".
type row struct{ name, state, detail, next string }

// Reminders prints every reminder with its state: due, ok, snoozed, unknown
// (not checked yet) or error. It reads saved results and never runs a check,
// so it is as fast as "motdy status".
func Reminders(o Options) error {
	o.withDefaults()
	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	if len(cfg.Reminders) == 0 {
		_, err := fmt.Fprintln(o.Stdout, "No reminders configured.")
		return err
	}
	s, found := o.loadSnapshot()

	names := make([]string, 0, len(cfg.Reminders))
	for name := range cfg.Reminders {
		names = append(names, name)
	}
	sort.Strings(names)

	var table bytes.Buffer
	tw := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSTATE\tDETAIL\tNEXT\t")
	for _, name := range names {
		r := o.reminderRow(cfg, s, name)
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t\n", r.name, r.state, cell(r.detail), r.next)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	var out strings.Builder
	for _, line := range strings.Split(strings.TrimRight(table.String(), "\n"), "\n") {
		out.WriteString(strings.TrimRight(line, " ") + "\n")
	}

	for _, it := range o.dueFromSnapshot(cfg, s, found) {
		if it.Name == staleItemName {
			out.WriteString("\nSaved results are old (" + it.Detail + "). Run: " + o.refreshCommand() + "\n")
		}
	}
	_, err = fmt.Fprint(o.Stdout, out.String())
	return err
}

// cell makes check output safe for the table: a tab or similar control
// character would start a new column.
func cell(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\v' || r == '\f' || r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, s)
}

func (o *Options) reminderRow(cfg *config.Config, s snapshot.Snapshot, name string) row {
	r := cfg.Reminders[name]
	switch {
	case (r.Every == "") == (r.Check == ""):
		return row{name: name, state: "error", detail: "needs either every or check"}
	case r.Every != "":
		return o.everyRow(cfg, name, r)
	}

	check, ok := s.Checks[name]
	switch {
	case !ok || check.Script != r.Check:
		return row{name: name, state: "unknown", detail: "not checked yet"}
	case check.Detail == "":
		return row{name: name, state: "ok", detail: "nothing due"}
	}
	return o.snoozedRow(cfg, row{name: name, state: "due", detail: check.Detail})
}

func (o *Options) everyRow(cfg *config.Config, name string, r config.Reminder) row {
	interval, err := reminder.ParseInterval(r.Every)
	if err != nil {
		return row{name: name, state: "error", detail: err.Error()}
	}
	if detail, due := o.overdue(name, r.Every); due {
		return o.snoozedRow(cfg, row{name: name, state: "due", detail: detail})
	}
	state, _ := o.state() // overdue found it fine, or the reminder would be due
	last, _, _ := state.LastDone(name)
	return row{name: name, state: "ok", detail: "last done " + ago(o.Now().Sub(last)), next: last.Add(interval).Format("Mon Jan 2")}
}

// snoozedRow marks a due reminder that is being put off, by the same rule as
// the MOTD.
func (o *Options) snoozedRow(cfg *config.Config, r row) row {
	if !reminder.ValidName(r.name) {
		return r
	}
	state, err := o.state()
	if err != nil {
		return r
	}
	if sn, ok, _ := state.GetSnooze(r.name); ok && sn.Hides(o.Now(), r.detail, cfg.Reminders[r.name].Check != "") {
		r.state, r.detail = "snoozed", "until "+sn.Until.Format("Mon Jan 2 15:04")+" ("+r.detail+")"
	}
	return r
}

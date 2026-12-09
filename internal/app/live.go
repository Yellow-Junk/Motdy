package app

// Live mode splits a run in two. Refresh does everything slow in the
// background and saves a snapshot; Show combines that with values read on the
// spot, so opening a shell never waits.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"

	"motdy/internal/config"
	"motdy/internal/reminder"
	"motdy/internal/render"
	"motdy/internal/snapshot"
	"motdy/internal/sysinfo"
)

// staleAfter is how old a snapshot may be before it is reported: well beyond a
// night of suspend, short enough to notice a dead timer.
// refreshCommand is the command that refreshes the results of this config:
// results are kept per config, so a non-default one must be named. Only
// "motdy reminders" prints it: the MOTD's own hint stays short, as themes clip
// long lines.
func (o *Options) refreshCommand() string {
	if o.ConfigPath == config.DefaultPath() {
		return "motdy refresh"
	}
	// Not filepath.Abs: it cleans, and "link/../x" is not "x" once link is
	// followed, as loading the config does.
	path := o.ConfigPath
	if !filepath.IsAbs(path) {
		if wd, err := os.Getwd(); err == nil {
			path = wd + string(filepath.Separator) + path
		}
	}
	return "motdy -config " + shellWord(path) + " refresh"
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord quotes s for a POSIX shell, only when it needs it.
func shellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// staleItemName is the reminder-like item that says refreshes stopped.
const staleItemName = "motdy-refresh"

const staleAfter = 24 * time.Hour

// SetLive records whether new shells run "motdy show" for this configuration,
// in which case nothing reads the MOTD file. The installer calls it: whether a
// snapshot exists says nothing, as "refresh" may also just feed a prompt.
func SetLive(o Options, live bool) error {
	o.withDefaults()
	marker, err := o.liveMarker()
	if err != nil {
		return err
	}
	if !live {
		if err := os.Remove(marker); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0o600)
}

func (o *Options) liveMarker() (string, error) {
	path, err := o.snapshotPath()
	return strings.TrimSuffix(path, ".json") + ".live", err
}

func (o *Options) isLive() bool {
	marker, err := o.liveMarker()
	if err != nil {
		return false
	}
	_, err = os.Stat(marker)
	return err == nil
}

// Refresh runs the custom commands, reminder checks and slow built-ins and
// saves their results for Show and Status. It prints nothing.
func Refresh(o Options) error {
	o.withDefaults()

	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	tmpl, _, err := o.parseTemplate(cfg)
	if err != nil {
		return err
	}
	path, err := o.snapshotPath()
	if err != nil {
		return err
	}
	o.defaultRunner(cfg)

	var details map[string]string
	done := make(chan struct{})
	go func() {
		defer close(done)
		details = o.runChecks(cfg)
	}()
	vars, matched := o.collect(tmpl, cfg)
	<-done

	s := snapshot.Snapshot{
		Taken:   o.Now(),
		Weekday: o.Now().Weekday().String(),
		Vars:    map[string]string{},
		Checks:  map[string]snapshot.Check{},
	}
	for name, value := range vars {
		if matched[name] || o.gathered(cfg, name) {
			s.Vars[name] = value
		}
	}
	for name, detail := range details {
		s.Checks[name] = snapshot.Check{Script: cfg.Reminders[name].Check, Detail: detail}
	}
	if err := snapshot.Save(path, s); err != nil {
		return fmt.Errorf("save snapshot: %w", err)
	}
	return nil
}

// Show prints the MOTD from the last snapshot and live values. It runs no
// commands and no slow built-ins.
func Show(o Options) error {
	o.withDefaults()

	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	tmpl, colorsEnabled, err := o.parseTemplate(cfg)
	if err != nil {
		return err
	}
	s, found := o.loadSnapshot()

	fast := *cfg
	fast.Commands, fast.WeekdayCommands, fast.DynamicCommands = nil, nil, nil
	all := o.Variables
	o.Variables = maps.Clone(all)
	maps.DeleteFunc(o.Variables, func(name string, _ sysinfo.Variable) bool { return sysinfo.Slow(name) })
	vars, _ := o.collect(tmpl, &fast)

	// Output of yesterday's weekday commands no longer applies.
	if s.Weekday != o.Now().Weekday().String() {
		for _, commands := range cfg.WeekdayCommands {
			for name := range commands {
				delete(s.Vars, name)
			}
		}
	}
	// A live value must not stand in for one the background supplies. A dynamic
	// command without a default may not match, and then it is the right value.
	for name := range vars {
		if o.gathered(cfg, name) || cfg.DynamicCommands[name].Default != "" {
			delete(vars, name)
		}
	}
	for name, value := range s.Vars {
		if _, dynamic := cfg.DynamicCommands[name]; dynamic || o.gathered(cfg, name) {
			vars[name] = value
		}
	}

	var rendered bytes.Buffer
	if err := writeMOTD(&rendered, tmpl, vars, o.dueFromSnapshot(cfg, s, found), colorsEnabled); err != nil {
		return err
	}
	_, err = o.Stdout.Write(rendered.Bytes())
	return err
}

// Status prints one "name<TAB>detail" line per due reminder, for shell prompts
// and other programs. It runs no commands.
func Status(o Options) error {
	o.withDefaults()

	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	s, found := o.loadSnapshot()
	for _, it := range o.dueFromSnapshot(cfg, s, found) {
		if _, err := fmt.Fprintf(o.Stdout, "%s\t%s\n", it.Name, it.Detail); err != nil {
			return err
		}
	}
	return nil
}

// gathered reports whether a variable always comes from Refresh rather than
// being read by Show. Dynamic commands come on top when they match.
func (o *Options) gathered(cfg *config.Config, name string) bool {
	if _, static := cfg.Variables[name]; static {
		return false
	}
	_, command := cfg.Commands[name]
	_, weekday := cfg.WeekdayCommands[o.Now().Weekday().String()][name]
	return command || weekday || sysinfo.Slow(name)
}

// dueFromSnapshot lists what is due without running anything. Whatever is
// unknown or outdated is listed too, so it never looks finished.
func (o *Options) dueFromSnapshot(cfg *config.Config, s snapshot.Snapshot, found bool) []reminder.Item {
	due := o.intervalReminders(cfg)
	for name, r := range cfg.Reminders {
		if r.Check == "" || r.Every != "" {
			continue
		}
		check, ok := s.Checks[name]
		switch {
		case !ok || check.Script != r.Check:
			due = append(due, item(name, r, "not checked yet"))
		case check.Detail != "":
			due = append(due, item(name, r, check.Detail))
		}
	}
	due = o.withoutSnoozed(cfg, sortItems(due))

	gathers := len(s.Checks)+len(s.Vars)+len(cfg.Commands)+len(cfg.WeekdayCommands)+len(cfg.DynamicCommands) > 0
	if age := o.Now().Sub(s.Taken); found && gathers && age > staleAfter {
		due = append(due, reminder.Item{
			Name:    staleItemName,
			Text:    "Background refresh",
			Command: "motdy refresh",
			Detail:  "last ran " + ago(age),
		})
	}
	return due
}

// snapshotPath is where this configuration's results are kept.
func (o *Options) snapshotPath() (string, error) {
	dir := o.SnapshotDir
	if dir == "" {
		reminders, err := defaultStateDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Dir(reminders)
	}
	config, err := filepath.Abs(o.ConfigPath)
	if err != nil {
		return "", err
	}
	return snapshot.Path(dir, config), nil
}

// loadSnapshot returns the saved results, if any. A broken file is reported
// and ignored: a shell must still open.
func (o *Options) loadSnapshot() (snapshot.Snapshot, bool) {
	path, err := o.snapshotPath()
	if err != nil {
		o.warnf("%v", err)
		return snapshot.Snapshot{}, false
	}
	s, found, err := snapshot.Load(path)
	if err != nil {
		o.warnf("%v", err)
	}
	return s, found
}

// parseTemplate resolves and parses the template, reporting whether colors are
// on.
func (o *Options) parseTemplate(cfg *config.Config) (*template.Template, bool, error) {
	name, data, err := resolveTemplate(o.TemplatePath, cfg.Template)
	if err != nil {
		return nil, false, err
	}
	colorsEnabled := cfg.ColorsEnabled() && !o.NoColor && os.Getenv("NO_COLOR") == ""
	tmpl, err := render.Parse(name, data, colorsEnabled)
	return tmpl, colorsEnabled, err
}

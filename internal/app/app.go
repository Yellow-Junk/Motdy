// Package app orchestrates motdy: it loads the configuration, resolves
// template variables (built-ins, custom commands, weekday and dynamic
// commands), renders the template and writes the MOTD.
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"motdy/internal/assets"
	"motdy/internal/config"
	"motdy/internal/paths"
	"motdy/internal/reminder"
	"motdy/internal/render"
	"motdy/internal/sysinfo"
	"motdy/internal/tips"
)

// Runner executes a shell command and returns its trimmed output.
type Runner func(command string) (string, error)

// Options configures a single motdy run.
type Options struct {
	// ConfigPath is the configuration file to load. Defaults to the
	// auto-detected path (MOTDY_CONFIG, ~/.config/motdy, /etc/motdy).
	ConfigPath string
	// TemplatePath overrides the template configured in the config file.
	TemplatePath string
	// OutputPath overrides the output configured in the config file.
	// "-" writes the rendered MOTD to Stdout.
	OutputPath string
	// NoColor disables ANSI styling helpers.
	NoColor bool

	// Stdout receives the MOTD when OutputPath is "-". Defaults to os.Stdout.
	Stdout io.Writer
	// Stderr receives non-fatal warnings. Defaults to os.Stderr.
	Stderr io.Writer

	// Now supplies the current time (selects weekday commands, drives cache
	// expiry). Defaults to time.Now; tests inject a fixed clock.
	Now func() time.Time
	// Runner executes custom commands. Defaults to "sh -c" bounded by the
	// resolved command timeout.
	Runner Runner
	// CommandTimeout bounds each custom command. Zero falls back to the
	// MOTDY_COMMAND_TIMEOUT env var, then config command_timeout, then the
	// default. A resolved value <= 0 disables the timeout.
	CommandTimeout time.Duration
	// CacheTTL caches the rendered output for the duration. Zero falls back
	// to MOTDY_CACHE_TTL / config cache_ttl; a resolved 0 disables caching.
	CacheTTL time.Duration
	// CacheFile overrides the cache path. Falls back to MOTDY_CACHE_FILE /
	// config cache_file / <user-cache-dir>/motdy/motd.
	CacheFile string
	// StateDir holds the "motdy done" records. Defaults to
	// ~/.local/state/motdy/reminders.
	StateDir string
	// SnapshotDir holds what "motdy refresh" gathered. Defaults to
	// ~/.local/state/motdy.
	SnapshotDir string
	// Variables is the built-in variable registry. Defaults to
	// sysinfo.Variables; tests may substitute fakes.
	Variables map[string]sysinfo.Variable

	// warnMu serializes warnings from concurrently running providers.
	warnMu *sync.Mutex
}

func (o *Options) withDefaults() {
	o.warnMu = &sync.Mutex{}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Variables == nil {
		o.Variables = sysinfo.Variables
	}
	if o.ConfigPath == "" {
		o.ConfigPath = config.DefaultPath()
	}
}

// defaultCommandTimeout bounds user-defined commands when nothing else
// configures a limit, so a stuck command can't hang a shell prompt.
const defaultCommandTimeout = 5 * time.Second

// pipeGrace is how long to wait for a finished or killed command's output
// pipe to close before giving up on it.
const pipeGrace = 500 * time.Millisecond

// withStderr adds a failed command's last line of stderr to its error.
func withStderr(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
	if last := lines[len(lines)-1]; last != "" {
		return fmt.Errorf("%w: %s", err, last)
	}
	return err
}

// shellRunner is the default Runner. Commands run via "sh -c", so pipes and
// other shell features keep working for user-defined commands. A
// non-positive timeout disables the deadline.
func shellRunner(timeout time.Duration) Runner {
	return func(command string) (string, error) {
		ctx := context.Background()
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		if timeout > 0 {
			// Kill the whole process group: killing only "sh" would leave
			// pipeline members holding stdout open, blocking past the
			// deadline.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.WaitDelay = pipeGrace
		}
		out, err := cmd.Output()
		// ErrWaitDelay means the shell succeeded but left a background child
		// holding the pipe; the output collected so far is good.
		if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", fmt.Errorf("command timed out after %s", timeout)
			}
			return "", withStderr(err)
		}
		return strings.TrimSpace(string(out)), nil
	}
}

// Run executes a full motdy run: load config, resolve variables, render and
// write the MOTD.
func Run(o Options) error {
	o.withDefaults()

	cfg, err := config.Load(o.ConfigPath)
	if err != nil {
		return err
	}

	templateName, templateData, err := resolveTemplate(o.TemplatePath, cfg.Template)
	if err != nil {
		return err
	}
	outputPath, err := resolvePath("output", o.OutputPath, cfg.Output)
	if err != nil {
		return err
	}

	colorsEnabled := cfg.ColorsEnabled() && !o.NoColor && os.Getenv("NO_COLOR") == ""
	tmpl, err := render.Parse(templateName, templateData, colorsEnabled)
	if err != nil {
		return err
	}

	o.defaultRunner(cfg)

	intervals := o.intervalReminders(cfg)
	tip := o.todaysTip(cfg)

	// Serve a fresh cached rendering without resolving anything — this is
	// what keeps per-shell invocations instant.
	cachePath, key := "", ""
	if ttl := o.durationSetting(o.CacheTTL, "MOTDY_CACHE_TTL", cfg.CacheTTL, 0); ttl > 0 {
		if p, err := o.cacheFile(cfg, colorsEnabled); err != nil {
			o.warnf("caching disabled: %v", err)
		} else {
			// The name picks the root template, so it is part of the identity.
			// So are the due reminders: "motdy done" must show at once.
			// So is the tip: "motdy tip known" must show at once too.
			identity := fmt.Appendf(nil, "%s\x00%s\x00%v\x00%v", templateName, templateData, intervals, tip)
			cachePath, key = p, o.cacheKey(cfg, identity, colorsEnabled)
			if data, ok := readCache(p, key, ttl, o.Now()); ok {
				return o.writeOutput(outputPath, data)
			}
		}
	}

	var checks []reminder.Item
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		checks = o.checkReminders(cfg)
	}()
	vars, _ := o.collect(tmpl, cfg)
	wg.Wait()
	due := sortItems(append(intervals, checks...))

	var rendered bytes.Buffer
	if err := writeMOTD(&rendered, tmpl, vars, due, tip, colorsEnabled); err != nil {
		return err
	}

	if cachePath != "" {
		if err := writeCache(cachePath, key, rendered.Bytes()); err != nil {
			o.warnf("could not write cache %s: %v", cachePath, err)
		}
	}
	return o.writeOutput(outputPath, rendered.Bytes())
}

// writeMOTD renders the template, adding the due reminders at the end unless
// the template lists them itself.
func writeMOTD(rendered *bytes.Buffer, tmpl *template.Template, vars map[string]string, due []reminder.Item, tip *config.Tip, colorsEnabled bool) error {
	listed := false
	tmpl.Funcs(template.FuncMap{"reminders": func() []reminder.Item {
		listed = true
		return due
	}, "tip": func() *config.Tip { return tip }, "tipLine": func() string { return tips.Fit(tips.Line(tip), 60) }})
	if err := render.Execute(tmpl, rendered, vars); err != nil {
		return err
	}
	if !listed && len(due) > 0 {
		if b := rendered.Bytes(); len(b) > 0 && b[len(b)-1] != '\n' {
			rendered.WriteByte('\n')
		}
		rendered.WriteString(formatReminders(due, colorsEnabled))
	}
	return nil
}

// defaultRunner sets up the shell runner with the resolved timeout.
func (o *Options) defaultRunner(cfg *config.Config) {
	timeout := o.durationSetting(o.CommandTimeout, "MOTDY_COMMAND_TIMEOUT", cfg.CommandTimeout, defaultCommandTimeout)
	if o.Runner == nil {
		o.Runner = shellRunner(timeout)
	}
}

// durationSetting resolves a duration: explicit option > env var > config
// value > fallback. An explicit "0" disables rather than falling through.
func (o *Options) durationSetting(opt time.Duration, envVar, configured string, fallback time.Duration) time.Duration {
	if opt != 0 {
		return opt
	}
	for _, v := range []string{os.Getenv(envVar), configured} {
		if v == "" {
			continue
		}
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
		o.warnf("ignoring invalid duration %q (%s or its config key): use e.g. \"5s\" or \"5m\"", v, envVar)
	}
	return fallback
}

// cacheFile resolves the rendered-output cache path, keyed by color mode so
// colored and plain renderings never share a file.
func (o *Options) cacheFile(cfg *config.Config, colorsEnabled bool) (string, error) {
	path := o.CacheFile
	if path == "" {
		path = os.Getenv("MOTDY_CACHE_FILE")
	}
	if path == "" {
		path = cfg.CacheFile
	}
	if path == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve cache directory: %w", err)
		}
		path = filepath.Join(dir, "motdy", "motd")
	}
	if !colorsEnabled {
		path += ".nocolor"
	}
	return paths.Expand(path)
}

// cacheKey fingerprints everything that changes what a rendering looks like,
// so editing the config or previewing another template never serves a stale
// result. The SSH connection is included so one client never sees another's
// address.
func (o *Options) cacheKey(cfg *config.Config, templateData []byte, colorsEnabled bool) string {
	// Marshalling a Config (strings, bools and maps) cannot fail.
	encoded, _ := json.Marshal(cfg)
	h := sha256.New()
	// Commands inherit the working directory (think "git branch"), so their
	// output is only reusable from the same place.
	dir := ""
	if len(cfg.Commands)+len(cfg.WeekdayCommands)+len(cfg.DynamicCommands)+len(cfg.Reminders) > 0 {
		dir, _ = os.Getwd()
	}
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%t\x00%s\x00%s\x00%s",
		encoded, templateData, colorsEnabled, o.Now().Weekday(), os.Getenv("SSH_CONNECTION"), dir)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// readCache returns cached output younger than ttl that was stored under key.
func readCache(path, key string, ttl time.Duration, now time.Time) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || now.Sub(info.ModTime()) > ttl {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return bytes.CutPrefix(data, []byte(key+"\n"))
}

// writeCache atomically stores data under key, so a concurrently starting
// shell never reads a half-written MOTD.
func writeCache(path, key string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".motdy-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename

	_, writeErr := tmp.Write(append([]byte(key+"\n"), data...))
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeOutput delivers rendered bytes to stdout ("-") or a file.
func (o *Options) writeOutput(outputPath string, data []byte) error {
	if outputPath == "-" {
		_, err := o.Stdout.Write(data)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outputPath, data, 0o644); err != nil {
		return fmt.Errorf("write MOTD %s: %w", outputPath, err)
	}
	return nil
}

// resolveTemplate locates the template content: the override wins over the
// configured value. An existing file path is read from disk (with ~ and env
// expansion); otherwise a bare name matching an embedded built-in template
// ("minimal", "cyberpunk", ...; a trailing ".tmpl" is allowed) resolves to
// that template.
func resolveTemplate(override, configured string) (string, []byte, error) {
	value := override
	if value == "" {
		value = configured
	}
	if value == "" {
		return "", nil, fmt.Errorf("template path is not specified in config, env, or args")
	}

	expanded, err := paths.Expand(value)
	if err != nil {
		return "", nil, fmt.Errorf("template path: %w", err)
	}
	if info, statErr := os.Stat(expanded); statErr == nil && !info.IsDir() {
		data, err := os.ReadFile(expanded)
		if err != nil {
			return "", nil, fmt.Errorf("read template %s: %w", expanded, err)
		}
		return filepath.Base(expanded), data, nil
	}

	if filepath.Base(value) == value {
		name := strings.TrimSuffix(strings.ToLower(value), ".tmpl")
		if data, ok := assets.Template(name); ok {
			return name, data, nil
		}
	}

	return "", nil, fmt.Errorf("template %q not found on disk and no built-in template with that name exists (built-ins: %s)",
		value, strings.Join(assets.TemplateNames(), ", "))
}

// resolvePath returns the override when set, otherwise the configured path,
// with ~ and environment variables expanded.
func resolvePath(kind, override, configured string) (string, error) {
	path := override
	if path == "" {
		path = configured
	}
	if path == "" {
		return "", fmt.Errorf("%s path is not specified in config, env, or args", kind)
	}
	expanded, err := paths.Expand(path)
	if err != nil {
		return "", fmt.Errorf("%s path: %w", kind, err)
	}
	return expanded, nil
}

// collect resolves every template variable. Precedence, highest first:
// dynamic commands, static variables, weekday commands, commands, built-ins.
// Built-ins are evaluated lazily — only when referenced by the template or by
// a dynamic command's switch_var, and not overridden.
//
// It also reports which dynamic commands supplied a value.
//
// Resolution runs in two phases so independent providers and commands never
// serialize: phase 1 gathers everything dynamic commands may depend on, then
// phase 2 runs the dynamic commands themselves.
func (o *Options) collect(tmpl *template.Template, cfg *config.Config) (vars map[string]string, matched map[string]bool) {
	vars, matched = make(map[string]string), make(map[string]bool)
	var mu sync.Mutex
	set := func(name, value string) {
		mu.Lock()
		defer mu.Unlock()
		vars[name] = value
	}

	var wg sync.WaitGroup
	spawn := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}

	commands := make(map[string]string)
	maps.Copy(commands, cfg.Commands)
	maps.Copy(commands, cfg.WeekdayCommands[o.Now().Weekday().String()])

	resolveBuiltin := o.builtinResolver()
	overridden := func(name string) bool {
		_, isCommand := commands[name]
		_, isStatic := cfg.Variables[name]
		// Without a default a dynamic command may not match, and then the
		// built-in is still needed.
		return isCommand || isStatic || cfg.DynamicCommands[name].Default != ""
	}

	// Phase 1: built-ins referenced by the template or used as switch
	// inputs, plus all plain and weekday commands.
	referenced := render.ReferencedVars(tmpl)
	for _, dyn := range cfg.DynamicCommands {
		if dyn.SwitchVar != "" {
			referenced[dyn.SwitchVar] = true
		}
	}
	for name := range referenced {
		if overridden(name) {
			continue
		}
		spawn(func() {
			if value, ok := resolveBuiltin(name); ok {
				set(name, value)
			}
		})
	}
	for name, command := range commands {
		spawn(func() { set(name, o.run(name, command)) })
	}
	wg.Wait()

	maps.Copy(vars, cfg.Variables)

	// Phase 2: dynamic commands switch on a snapshot of the phase-1 results,
	// so the outcome does not depend on which of them finishes first.
	snapshot := maps.Clone(vars)
	lookup := func(name string) (string, bool) {
		value, ok := snapshot[name]
		return value, ok
	}
	for name, dyn := range cfg.DynamicCommands {
		spawn(func() {
			if value, ok := o.runDynamic(name, dyn, lookup, resolveBuiltin); ok {
				set(name, value)
				mu.Lock()
				defer mu.Unlock()
				matched[name] = true
			}
		})
	}
	wg.Wait()

	return vars, matched
}

// builtinResolver returns a function evaluating built-in variables at most
// once each, without making different providers wait for one another.
func (o *Options) builtinResolver() func(string) (string, bool) {
	var mu sync.Mutex
	cache := make(map[string]func() string)

	return func(name string) (string, bool) {
		builtin, ok := o.Variables[name]
		if !ok {
			return "", false
		}
		mu.Lock()
		resolve, ok := cache[name]
		if !ok {
			resolve = sync.OnceValue(func() string {
				value, err := builtin.Provider()
				if err != nil {
					o.warnf("could not resolve variable %q: %v", name, err)
					return ""
				}
				return value
			})
			cache[name] = resolve
		}
		mu.Unlock()
		return resolve(), true
	}
}

// warnf writes a non-fatal warning to Stderr. Write failures are ignored:
// warnings are best-effort diagnostics.
func (o *Options) warnf(format string, args ...any) {
	o.warnMu.Lock()
	defer o.warnMu.Unlock()
	_, _ = fmt.Fprintf(o.Stderr, "motdy: "+format+"\n", args...)
}

// run executes a user-defined command, mapping failures to a placeholder so
// one broken command cannot take down the whole MOTD.
func (o *Options) run(name, command string) string {
	out, err := o.Runner(command)
	if err != nil {
		o.warnf("command for variable %q failed: %v", name, err)
		return "[Error running command]"
	}
	return out
}

// runDynamic evaluates a DynamicCommand: compute the switch value, pick the
// matching case (or the default) and run it. It reports false when nothing
// matched, so the caller keeps whatever value the variable already has.
func (o *Options) runDynamic(name string, dyn config.DynamicCommand, lookup func(string) (string, bool), resolveBuiltin func(string) (string, bool)) (string, bool) {
	switchValue := ""

	switch {
	case dyn.SwitchCmd != "":
		if out, err := o.Runner(dyn.SwitchCmd); err == nil {
			switchValue = out
		} else {
			o.warnf("switch command for variable %q failed: %v", name, err)
		}
	case dyn.SwitchVar != "":
		if value, ok := lookup(dyn.SwitchVar); ok {
			switchValue = value
		} else if value, ok := resolveBuiltin(dyn.SwitchVar); ok {
			switchValue = value
		} else {
			o.warnf("switch variable %q for %q is undefined", dyn.SwitchVar, name)
		}
	}

	if command, ok := dyn.Cases[switchValue]; ok {
		return o.run(name, command), true
	}
	if dyn.Default != "" {
		return o.run(name, dyn.Default), true
	}
	return "", false
}

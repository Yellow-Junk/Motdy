// Package install implements motdy's self-installer: it copies the binary,
// writes the default configuration and template, and wires up how motdy runs
// — a refresh timer, a cron job and/or a shell startup entry.
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"motdy/internal/app"
	"motdy/internal/assets"
	"motdy/internal/config"
	"motdy/internal/paths"
)

// Options configures the installer.
type Options struct {
	BinPath      string
	ConfigPath   string
	TemplatePath string
	// Schedule is the cron schedule expression, used in cron mode.
	Schedule string
	// Mode selects how motdy runs: "live", "cron", "shell", "cron-shell"
	// or "none".
	// Empty means the user is asked interactively.
	Mode  string
	Force bool
	// Theme selects a built-in template, also in an existing config.
	Theme string
	// Interval is how often the live mode timer refreshes. Zero keeps the
	// current setting, or 15 minutes for a new timer.
	Interval time.Duration
	// Purge makes Uninstall remove configuration and "done" records too.
	Purge bool

	// Stdout receives progress output. Defaults to os.Stdout.
	Stdout io.Writer
	// Stdin is used for confirmations and the mode prompt.
	// Defaults to os.Stdin.
	Stdin io.Reader
	// Render generates the MOTD once, so cron-shell mode has a file to show
	// before the first cron run. Defaults to a normal motdy run.
	Render func(configPath string) error
	// Refresh gathers the slow data once, so live mode has it before the
	// first timer run. Defaults to "motdy refresh".
	Refresh func(configPath string) error
}

func (o *Options) withDefaults() {
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stdin == nil {
		o.Stdin = os.Stdin
	}
	if o.Render == nil {
		o.Render = func(configPath string) error {
			return app.Run(app.Options{ConfigPath: configPath, Stdout: o.Stdout})
		}
	}
	if o.Refresh == nil {
		o.Refresh = func(configPath string) error {
			return app.Refresh(app.Options{ConfigPath: configPath})
		}
	}
}

// printf/println write progress output. Write errors are intentionally
// ignored: installation status printing is best-effort.
func (o *Options) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(o.Stdout, format, args...)
}

func (o *Options) println(args ...any) {
	_, _ = fmt.Fprintln(o.Stdout, args...)
}

// prompt reads a single token of user input. An unreadable or empty answer
// returns "".
func (o *Options) prompt(question string) string {
	o.printf("%s", question)
	var response string
	if _, err := fmt.Fscanln(o.Stdin, &response); err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(response))
}

// confirmYesNo asks a yes/no question, returning defaultYes on empty input.
func (o *Options) confirmYesNo(question string, defaultYes bool) bool {
	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	switch o.prompt(question + suffix) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	default:
		return defaultYes
	}
}

// absPath expands path and makes it absolute: cron and shell startup files do
// not run from the installer's working directory.
func absPath(path string) (string, error) {
	expanded, err := paths.Expand(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(expanded)
}

// Run performs the installation.
func Run(o Options) error {
	o.withDefaults()

	// Validate before touching anything on disk.
	if o.Mode != "" {
		if _, ok := parseMode(o.Mode); !ok {
			return fmt.Errorf("unknown -mode %q (use live, cron, shell, cron-shell or none)", o.Mode)
		}
	}
	if format, err := config.FormatForPath(o.ConfigPath); err != nil || format != config.FormatYAML {
		return fmt.Errorf("the default config is YAML: %s must end in .yaml or .yml", o.ConfigPath)
	}

	theme := strings.ToLower(o.Theme)
	if _, ok := assets.Template(theme); theme != "" && !ok {
		return fmt.Errorf("unknown theme %q (available: %s)", o.Theme, strings.Join(assets.TemplateNames(), ", "))
	}
	if o.Interval != 0 {
		if _, err := onCalendar(o.Interval); err != nil {
			return err
		}
		if mode, ok := parseMode(o.Mode); ok && mode != modeLive {
			return fmt.Errorf("-interval applies to live mode only; use -schedule with cron")
		}
	}

	o.println("Starting motdy installation...")

	binPath, err := absPath(o.BinPath)
	if err != nil {
		return err
	}
	configPath, err := absPath(o.ConfigPath)
	if err != nil {
		return err
	}
	templatePath, err := absPath(o.TemplatePath)
	if err != nil {
		return err
	}

	installed, err := o.installBinary(binPath)
	if err != nil {
		return err
	}
	if err := o.writeAsset(configPath, assets.DefaultConfig(templatePath)); err != nil {
		return err
	}
	if err := o.writeAsset(templatePath, assets.DefaultTemplate); err != nil {
		return err
	}

	if theme != "" {
		if err := setTemplate(configPath, theme); err != nil {
			return fmt.Errorf("select theme: %w", err)
		}
		o.printf("Theme: %s\n", theme)
	}

	if !installed {
		// The binary that stays behind may be an older release that cannot
		// read the new config.
		o.printf("%s was not replaced, so cron and shell setup are left unchanged.\n", binPath)
		return nil
	}

	mode := o.selectMode()
	if err := o.setupTrigger(binPath, configPath, mode); err != nil {
		return err
	}

	o.println("\nInstallation complete!")
	return nil
}

// runMode identifies how motdy should be invoked after installation.
type runMode int

const (
	modeCron      runMode = iota // scheduled, writes to the configured output file
	modeShell                    // prints the MOTD on every interactive shell
	modeNone                     // no integration
	modeCronShell                // cron writes the file, new shells print it
	modeLive                     // background refresh, shells show live values
)

// parseMode maps a -mode value to a run mode.
func parseMode(mode string) (runMode, bool) {
	switch strings.ToLower(mode) {
	case "cron":
		return modeCron, true
	case "shell", "rc", "zshrc", "bashrc":
		return modeShell, true
	case "none", "skip":
		return modeNone, true
	case "cron-shell":
		return modeCronShell, true
	case "live":
		return modeLive, true
	}
	return modeCron, false
}

// selectMode resolves the run mode from the Mode option, falling back to an
// interactive prompt. Empty or invalid input means live mode.
func (o *Options) selectMode() runMode {
	if mode, ok := parseMode(o.Mode); ok {
		return mode
	}

	o.println("\nHow should motdy run?")
	o.println("  [1] Live       — checks run in the background, new shells show current values (recommended)")
	o.println("  [2] Cron job   — regenerate the output file on a schedule")
	o.println("  [3] Shell rc   — run everything each time you open a shell")
	o.println("  [4] Both       — cron updates the file, new shells print it (a copy up to an hour old)")
	o.println("  [5] None       — run motdy manually")
	switch o.prompt("Choice [1]: ") {
	case "2", "cron", "c":
		return modeCron
	case "3", "shell", "s", "rc":
		return modeShell
	case "4", "both", "cron-shell":
		return modeCronShell
	case "5", "none", "n":
		return modeNone
	default:
		return modeLive
	}
}

// setupTrigger installs the chosen run mode and offers to remove the other
// integration if one already exists.
func (o *Options) setupTrigger(binPath, configPath string, mode runMode) error {
	rcPath, rcErr := shellRCPath()
	rcExists := rcErr == nil && shellEntryExists(rcPath, binPath)

	// An unreadable crontab only matters when we are about to write one.
	crontab, cronErr := currentCron()
	cronExists := cronErr == nil && cronEntryIn(crontab, binPath)

	switch mode {
	case modeCron:
		o.println("Setting up cron job...")
		if _, err := setupCronJob(o.Stdout, binPath, configPath, o.Schedule); err != nil {
			return fmt.Errorf("failed to setup cron job: %w", err)
		}
		// Only now that the replacement exists may the old one go.
		if rcExists && o.confirmYesNo(fmt.Sprintf("A motdy shell entry exists in %s. Remove it?", rcPath), true) {
			if err := removeShellEntry(rcPath, binPath); err != nil {
				o.printf("Could not remove shell entry: %v\n", err)
			}
		}
		o.offerTimerRemoval(binPath)
		o.recordLive(configPath, false)

	case modeCronShell:
		return o.setupCronShell(binPath, configPath, rcPath, rcErr)

	case modeLive:
		return o.setupLive(binPath, configPath, rcPath, rcErr)

	case modeShell:
		command := fmt.Sprintf("%s -config %s -output -", shellQuote(binPath), shellQuote(configPath))
		if rcErr != nil {
			o.printf("Could not detect a supported shell (%v).\n", rcErr)
			o.printf("Add this to your shell startup file manually:\n  %s\n", command)
			return nil
		}
		added, err := addShellEntry(rcPath, binPath, interactiveOnly(rcPath, command))
		if err != nil {
			return fmt.Errorf("failed to update %s: %w", rcPath, err)
		}
		if added {
			o.printf("Added motdy to %s\n", rcPath)
		} else {
			o.printf("motdy is already set up in %s\n", rcPath)
		}
		if cronErr == nil {
			if _, ours := removeCronLines(crontab, binPath); ours && o.confirmYesNo("The motdy cron job is no longer needed. Remove it?", true) {
				if err := removeCronJob(binPath); err != nil {
					o.printf("Could not remove cron job: %v\n", err)
				}
			}
			if err := o.offerOldStyleJobs(binPath); err != nil {
				o.printf("Could not remove cron job: %v\n", err)
			}
		}
		o.offerTimerRemoval(binPath)
		o.recordLive(configPath, false)

	case modeNone:
		if cronExists || rcExists || timerExists(binPath) {
			o.println("Note: existing motdy integrations were left untouched.")
		}
	}
	return nil
}

// setupCronShell schedules motdy and makes new shells print the file it
// writes, so slow checks never delay a prompt.
func (o *Options) setupCronShell(binPath, configPath, rcPath string, rcErr error) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	output, err := paths.Expand(cfg.Output)
	if err != nil {
		return err
	}
	// Cron and this installer run from different directories, so a relative
	// path would name two files.
	if !filepath.IsAbs(output) {
		return fmt.Errorf("cron-shell mode needs an absolute or ~/ file as \"output\" in %s", configPath)
	}

	o.println("Setting up cron job...")
	scheduled, err := setupCronJob(o.Stdout, binPath, configPath, o.Schedule)
	if err != nil {
		return fmt.Errorf("failed to setup cron job: %w", err)
	}
	if !scheduled {
		// That job may write elsewhere; the shell would show a stale file.
		o.printf("No shell entry added. Remove your job with crontab -e and install again,\n"+
			"or make it write %s and add the cat line yourself.\n", output)
		return nil
	}
	if err := o.Render(configPath); err != nil {
		o.printf("Could not generate the MOTD yet (cron will retry): %v\n", err)
	}

	command := fmt.Sprintf("cat %s 2>/dev/null", shellQuote(output))
	if rcErr != nil {
		o.printf("Could not detect a supported shell (%v).\n", rcErr)
		o.printf("Add this to your shell startup file manually:\n  %s\n", command)
		return nil
	}
	// The trailing comment records which installation owns the line.
	line := interactiveOnly(rcPath, command) + showSuffix + binPath
	if _, err := addShellEntry(rcPath, binPath, line); err != nil {
		return fmt.Errorf("failed to update %s: %w", rcPath, err)
	}
	o.printf("New shells will show %s (%s)\n", output, rcPath)
	o.offerTimerRemoval(binPath)
	o.recordLive(configPath, false)
	return nil
}

// installBinary copies the running executable to binPath. It reports whether
// binPath now holds this build.
func (o *Options) installBinary(binPath string) (bool, error) {
	currentExec, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("failed to get current executable path: %w", err)
	}

	if sameFile(currentExec, binPath) || (executable(binPath) && sameContent(currentExec, binPath)) {
		o.printf("This build is already installed at %s. Skipping binary installation.\n", binPath)
		return true, nil
	}

	if !o.confirmOverwrite(binPath) {
		o.printf("Skipping binary installation to: %s\n", binPath)
		return false, nil
	}

	o.printf("Installing binary to: %s\n", binPath)
	if err := copyFile(currentExec, binPath); err != nil {
		return false, fmt.Errorf("failed to install binary: %w", err)
	}
	return true, nil
}

// templateLine matches the config's template setting.
var templateLine = regexp.MustCompile(`(?m)^template:.*$`)

// setTemplate points the config at a built-in theme, leaving the rest of the
// file, comments included, as it is.
func setTemplate(configPath, theme string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	line := []byte("template: " + theme)
	if _, err := config.Load(configPath); err != nil {
		return fmt.Errorf("set template: %s in %s yourself: %w", theme, configPath, err)
	}
	if templateLine.Match(data) {
		data = templateLine.ReplaceAllLiteral(data, line)
	} else {
		data = append(append(bytes.TrimRight(data, "\n"), '\n'), append(line, '\n')...)
	}
	if err := checkTemplate(data, theme); err != nil {
		return fmt.Errorf("set template: %s in %s yourself: %w", theme, configPath, err)
	}
	return os.WriteFile(configPath, data, 0o644)
}

// checkTemplate verifies that an edited config still loads and selects theme.
// Editing by line cannot handle every YAML shape.
func checkTemplate(data []byte, theme string) error {
	tmp, err := os.CreateTemp("", "motdy-*.yaml")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	cfg, err := config.Load(tmp.Name())
	if err != nil {
		return err
	}
	if cfg.Template != theme {
		return fmt.Errorf("this file cannot be edited automatically")
	}
	return nil
}

// writeAsset writes content to path, creating parent directories.
func (o *Options) writeAsset(path string, content []byte) error {
	if !o.confirmOverwrite(path) {
		o.printf("Skipping: %s\n", path)
		return nil
	}

	o.printf("Writing: %s\n", path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

// confirmOverwrite reports whether writing to path may proceed: true when
// the file does not exist or Force is set; otherwise the user is asked.
func (o *Options) confirmOverwrite(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return true
	}
	if o.Force {
		return true
	}
	return o.confirmYesNo(fmt.Sprintf("File %s already exists. Overwrite?", path), false)
}

// executable reports whether path is a regular file its owner can run.
func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o100 != 0
}

// sameContent reports whether both files can be read and hold the same bytes.
func sameContent(a, b string) bool {
	aData, aErr := os.ReadFile(a)
	bData, bErr := os.ReadFile(b)
	return aErr == nil && bErr == nil && bytes.Equal(aData, bData)
}

// sameFile reports whether both paths exist and are the same file.
func sameFile(a, b string) bool {
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}

// copyFile copies a regular file preserving its mode bits. The copy is
// renamed into place, so a failure leaves an existing dst untouched and a
// running dst does not cause "text file busy".
func copyFile(src, dst string) error {
	stat, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}

	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".motdy-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename

	_, copyErr := io.Copy(tmp, source)
	if err := errors.Join(copyErr, tmp.Chmod(stat.Mode()), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// safeWord matches paths that need no quoting in a shell or crontab line.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_./+-]+$`)

// shellQuote quotes s for use as a single shell word when necessary.
func shellQuote(s string) string {
	if safeWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// cronSchedule matches the time fields in front of a crontab command.
var cronSchedule = regexp.MustCompile(`^\s*(@\w+|[0-9*]\S*\s+\S+\s+\S+\s+\S+\s+\S+)\s+`)

// cronCommand returns what follows binPath when the crontab line runs it. A
// line that merely mentions the path (say "stat /path/motdy") does not run it.
func cronCommand(line, binPath string) (args string, runs bool) {
	schedule := cronSchedule.FindString(line)
	if schedule == "" {
		return "", false
	}
	command := line[len(schedule):]
	for _, form := range []string{cronEscape(shellQuote(binPath)), binPath} {
		if rest, ok := strings.CutPrefix(command, form); ok && (rest == "" || rest[0] == ' ') {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

// shellSeparator splits a command list into its simple commands.
var shellSeparator = regexp.MustCompile(`&&|\|\||;|\|`)

// cronWraps reports whether a job runs binPath after another command, as in
// "cd /srv && motdy". Such a line is never removed, because that would take
// the user's other commands with it.
func cronWraps(crontab, binPath string) bool {
	for _, line := range strings.Split(crontab, "\n") {
		schedule := cronSchedule.FindString(line)
		if schedule == "" {
			continue
		}
		for _, command := range shellSeparator.Split(line[len(schedule):], -1)[1:] {
			if _, runs := cronCommand(schedule+strings.TrimSpace(command), binPath); runs {
				return true
			}
		}
	}
	return false
}

// cronEscape escapes "%", which cron otherwise turns into a newline.
func cronEscape(s string) string {
	return strings.ReplaceAll(s, "%", `\%`)
}

// currentCron returns the user's crontab. A user without one yields "". Any
// other failure is returned: treating it as empty would make the next write
// replace the whole crontab.
func currentCron() (string, error) {
	cmd := exec.Command("crontab", "-l")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr strings.Builder
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(stderr.String(), "no crontab for") {
			return "", nil
		}
		return "", fmt.Errorf("read crontab: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func writeCron(crontab string) error {
	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(crontab)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to install new crontab: %w", err)
	}
	return nil
}

// cronEntryIn reports whether the crontab runs binPath.
func cronEntryIn(crontab, binPath string) bool {
	for _, line := range strings.Split(crontab, "\n") {
		if _, runs := cronCommand(line, binPath); runs {
			return true
		}
	}
	return false
}

// removeCronLines strips the jobs the installer wrote for binPath, which are
// the marked ones. Anything else may be the user's own.
func removeCronLines(crontab, binPath string) (string, bool) {
	var kept []string
	removed, marked := false, false
	for _, line := range strings.Split(crontab, "\n") {
		_, runs := cronCommand(line, binPath)
		owned := runs && marked
		marked = line == rcMarker
		if owned {
			removed = true
			kept = kept[:len(kept)-1] // the marker
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), removed
}

// offerOldStyleJobs asks about unmarked jobs in the form the 0.3.0 installer
// wrote, one by one: the user may have written the same by hand, so the default
// is to keep them. It then points out whatever still runs motdy by hand.
func (o *Options) offerOldStyleJobs(binPath string) error {
	current, err := currentCron()
	if err != nil {
		return err
	}
	var kept []string
	removed, marked := false, false
	for _, line := range strings.Split(current, "\n") {
		args, runs := cronCommand(line, binPath)
		candidate := runs && !marked && legacyArgs.MatchString(args)
		marked = line == rcMarker
		if candidate && !o.Force && o.confirmYesNo(fmt.Sprintf(
			"This unmarked cron job looks like one from motdy 0.3.0:\n  %s\nRemove it?", line), false) {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	rest := strings.Join(kept, "\n")
	if removed {
		// The questions may have stayed open for a while.
		if now, err := currentCron(); err != nil || now != current {
			return errors.Join(err, errors.New("the crontab changed while asking: run this again"))
		}
		if err := writeCron(rest); err != nil {
			return err
		}
	}
	if other, _ := removeCronLines(rest, binPath); cronEntryIn(other, binPath) || cronWraps(other, binPath) {
		o.println("A hand-written cron job also runs motdy; edit it yourself with crontab -e.")
	}
	return nil
}

// legacyArgs is the exact argument list the 0.3.0 installer wrote, from
// before jobs carried a marker.
var legacyArgs = regexp.MustCompile(`^-config \S+ -template \S+$`)

// setupCronJob registers a cron entry for motdy. An entry from an earlier
// install is replaced, so a changed schedule or config path takes effect;
// hand-written entries are left alone, in which case it reports false.
func setupCronJob(stdout io.Writer, binPath, configPath, schedule string, subcommand ...string) (bool, error) {
	// No -template: the config file decides, so editing it takes effect.
	cronLine := fmt.Sprintf("%s %s -config %s", schedule,
		cronEscape(shellQuote(binPath)), cronEscape(shellQuote(configPath)))
	for _, word := range subcommand {
		cronLine += " " + word
	}

	current, err := currentCron()
	if err != nil {
		return false, err
	}

	var kept []string
	custom, marked := false, false
	for _, line := range strings.Split(strings.TrimRight(current, "\n"), "\n") {
		args, runs := cronCommand(line, binPath)
		owned := runs && (marked || legacyArgs.MatchString(args))
		marked = line == rcMarker
		if owned {
			if n := len(kept); n > 0 && kept[n-1] == rcMarker {
				kept = kept[:n-1]
			}
			continue
		}
		custom = custom || runs || cronWraps(line, binPath)
		kept = append(kept, line)
	}
	if custom {
		_, _ = fmt.Fprintln(stdout, "A hand-written motdy cron job exists, leaving the crontab unchanged.")
		return false, nil
	}

	newCron := strings.TrimLeft(strings.Join(append(kept, rcMarker, cronLine), "\n"), "\n") + "\n"
	if err := writeCron(newCron); err != nil {
		return false, err
	}
	_, _ = fmt.Fprintf(stdout, "Cron job scheduled as: %s\n", schedule)
	return true, nil
}

// removeCronJob deletes the installer's crontab jobs for binPath.
func removeCronJob(binPath string) error {
	current, err := currentCron()
	if err != nil {
		return err
	}
	newCron, removed := removeCronLines(current, binPath)
	if !removed {
		return nil
	}
	return writeCron(newCron)
}

// rcMarker tags the shell startup entry and the cron job the installer
// wrote, so they can be found and replaced without touching the user's own.
const rcMarker = "# MOTD generated by motdy"

// shellRCFiles maps a shell name to its startup file, relative to $HOME.
// fish uses a dedicated conf.d file so the entry can be removed cleanly.
var shellRCFiles = map[string]string{
	"zsh":  ".zshrc",
	"bash": ".bashrc",
	"fish": ".config/fish/conf.d/motdy.fish",
}

// shellRCPath resolves the startup file for the user's login shell.
func shellRCPath() (string, error) {
	shell := filepath.Base(os.Getenv("SHELL"))
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	name, ok := shellRCFiles[shell]
	if !ok {
		return "", fmt.Errorf("unsupported shell %q", shell)
	}
	// zsh and fish can be told to read their configuration elsewhere.
	switch {
	case shell == "zsh" && os.Getenv("ZDOTDIR") != "":
		return filepath.Join(os.Getenv("ZDOTDIR"), name), nil
	case shell == "fish" && os.Getenv("XDG_CONFIG_HOME") != "":
		return filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "fish", "conf.d", "motdy.fish"), nil
	}
	return filepath.Join(home, name), nil
}

// interactiveOnly guards command so it only runs in interactive shells.
// bash reads ~/.bashrc for "ssh host cmd" too, where output breaks scp and
// rsync.
func interactiveOnly(rcPath, command string) string {
	if strings.HasSuffix(rcPath, ".fish") {
		return "status is-interactive; and " + command
	}
	return "case $- in *i*) " + command + " ;; esac"
}

// showSuffix ends a cron-shell entry, followed by the binary it belongs to.
const showSuffix = " # shows output of "

// ownedEntry reports whether a line below the marker is the installer's entry
// for binPath: running it, or printing its output.
func ownedEntry(line, binPath string) bool {
	return strings.Contains(line, shellQuote(binPath)+" ") || strings.HasSuffix(line, showSuffix+binPath)
}

// splitShellEntry separates the installer's entry for binPath (the marker and
// the line below it) from the rest of an rc file. Other lines mentioning
// binPath belong to the user and are never touched.
func splitShellEntry(content, binPath string) (rest string, entry []string) {
	lines := strings.Split(content, "\n")
	var kept []string
	for i := 0; i < len(lines); i++ {
		if lines[i] == rcMarker && i+1 < len(lines) && ownedEntry(lines[i+1], binPath) {
			entry = append(entry, lines[i+1])
			i++
			// Drop the blank line the installer added above the marker.
			if n := len(kept); n > 0 && kept[n-1] == "" {
				kept = kept[:n-1]
			}
			continue
		}
		kept = append(kept, lines[i])
	}
	return strings.Join(kept, "\n"), entry
}

// shellEntryExists reports whether the rc file has an installer entry for
// binPath.
func shellEntryExists(rcPath, binPath string) bool {
	data, err := os.ReadFile(rcPath)
	if err != nil {
		return false
	}
	_, entry := splitShellEntry(string(data), binPath)
	return len(entry) > 0
}

// addShellEntry appends the marker + line to rcPath, replacing an outdated
// entry for binPath. It reports whether the file was modified.
func addShellEntry(rcPath, binPath, line string) (bool, error) {
	data, err := os.ReadFile(rcPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	rest, entry := splitShellEntry(string(data), binPath)
	if len(entry) == 1 && entry[0] == line {
		return false, nil
	}
	if rest != "" && !strings.HasSuffix(rest, "\n") {
		rest += "\n"
	}

	if err := os.MkdirAll(filepath.Dir(rcPath), 0o755); err != nil {
		return false, err
	}
	// WriteFile keeps the mode of an existing file and follows symlinks.
	if err := os.WriteFile(rcPath, []byte(rest+"\n"+rcMarker+"\n"+line+"\n"), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// removeShellEntry deletes the installer's entry for binPath from rcPath.
func removeShellEntry(rcPath, binPath string) error {
	data, err := os.ReadFile(rcPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	rest, entry := splitShellEntry(string(data), binPath)
	if len(entry) == 0 {
		return nil
	}
	return os.WriteFile(rcPath, []byte(rest), 0o644)
}

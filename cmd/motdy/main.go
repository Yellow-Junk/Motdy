// Command motdy generates a dynamic Message of the Day (MOTD).
//
// It renders a Go template with built-in system variables plus any custom
// command outputs defined in a JSON, YAML or TOML configuration file.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"motdy/internal/app"
	"motdy/internal/assets"
	"motdy/internal/buildinfo"
	"motdy/internal/config"
	"motdy/internal/install"
	"motdy/internal/recipes"
	"motdy/internal/sysinfo"
)

func main() {
	os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr))
}

// realMain runs motdy and returns the process exit code.
func realMain(args []string, stdout, stderr io.Writer) int {
	err := run(args, stdout, stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "motdy: %v\n", err)
	return 1
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("motdy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, "Usage:\n  motdy [flags]              generate the MOTD\n"+
			"  motdy [flags] done <name>  record that you did a reminder\n"+
			"  motdy [flags] recipes      list ready-made reminders (recipes add <name> adds one)\n"+
			"  motdy [flags] install      install, and set up how motdy runs\n"+
			"  motdy [flags] uninstall    remove what install set up (-purge: config too)\n"+
			"\nLive mode (flags go before the command):\n"+
			"  motdy [flags] refresh      gather the slow data in the background\n"+
			"  motdy [flags] show         print the MOTD without waiting for anything\n"+
			"  motdy [flags] status       list due reminders, for prompts and scripts\n"+
			"\nFlags:\n")
		fs.PrintDefaults()
	}

	configFile := fs.String("config", config.DefaultPath(), "Path to the configuration file (env MOTDY_CONFIG)")
	templateOverride := fs.String("template", os.Getenv("MOTDY_TEMPLATE"), "Override template path (env MOTDY_TEMPLATE)")
	outputOverride := fs.String("output", os.Getenv("MOTDY_OUTPUT"), "Override output path, \"-\" for stdout (env MOTDY_OUTPUT)")
	noColor := fs.Bool("no-color", false, "Disable ANSI colors (also respects the NO_COLOR env var)")
	listVars := fs.Bool("list", false, "List built-in template variables and exit")

	installFlag := fs.Bool("install", false, "Same as the install command")
	installBin := fs.String("install-bin", "~/.local/bin/motdy", "Path to install the binary")
	installConfig := fs.String("install-config", "~/.config/motdy/config.yaml", "Path to install the default config")
	installTemplate := fs.String("install-template", "~/.config/motdy/template.tmpl", "Path to install the default template")
	installSchedule := fs.String("schedule", "@hourly", "Cron schedule expression for motdy")
	installMode := fs.String("mode", "", "How motdy runs after install: live, cron, shell, cron-shell or none (empty = ask)")
	force := fs.Bool("force", false, "Overwrite existing files on install, do not ask on uninstall")
	theme := fs.String("theme", "", "Built-in theme to select during install")
	interval := fs.Duration("interval", 0, "How often live mode refreshes, e.g. 15m or 1h (default 15m)")
	purge := fs.Bool("purge", false, "Uninstall: also remove config, template and \"done\" records")
	version := fs.Bool("version", false, "Print version information and exit")

	if err := fs.Parse(args); err != nil {
		return err
	}

	options := app.Options{
		ConfigPath:   *configFile,
		TemplatePath: *templateOverride,
		OutputPath:   *outputOverride,
		NoColor:      *noColor,
		Stdout:       stdout,
		Stderr:       stderr,
	}

	command := fs.Arg(0)
	if *installFlag && command == "" {
		command = "install"
	}
	installing := command == "install" || command == "uninstall"
	switch {
	case *purge && command != "uninstall":
		return fmt.Errorf("-purge only applies to uninstall")
	case (*theme != "" || *interval != 0) && command != "install":
		return fmt.Errorf("-theme and -interval only apply to install")
	}

	if installing {
		if fs.NArg() > 1 {
			return fmt.Errorf("%s takes no arguments (flags go before the command)", command)
		}
		var wrong []string
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "config" || f.Name == "template" || f.Name == "output" {
				wrong = append(wrong, "-"+f.Name)
			}
		})
		if len(wrong) > 0 {
			return fmt.Errorf("%s does not apply to %s: use -install-config or -install-template", strings.Join(wrong, " "), command)
		}
		o := install.Options{
			BinPath:      *installBin,
			ConfigPath:   *installConfig,
			TemplatePath: *installTemplate,
			Schedule:     *installSchedule,
			Mode:         *installMode,
			Force:        *force,
			Theme:        *theme,
			Interval:     *interval,
			Purge:        *purge,
			Stdout:       stdout,
		}
		if command == "uninstall" {
			return install.Uninstall(o)
		}
		return install.Run(o)
	}

	switch {
	case fs.NArg() > 0:
		return runCommand(options, fs.Args(), stdout)
	case *version:
		_, err := fmt.Fprintf(stdout, "Motdy Version: %s\nBuild Time:    %s\nGit Commit:    %s\n",
			buildinfo.Version, buildinfo.BuildTime, buildinfo.GitCommit)
		return err
	case *listVars:
		return listVariables(stdout)
	}

	return app.Run(options)
}

// runCommand handles the positional arguments.
func runCommand(options app.Options, args []string, stdout io.Writer) error {
	live := map[string]func(app.Options) error{"refresh": app.Refresh, "show": app.Show, "status": app.Status}
	if run, ok := live[args[0]]; ok {
		if len(args) > 1 {
			return fmt.Errorf("%s takes no arguments (flags go before the command)", args[0])
		}
		return run(options)
	}
	if args[0] == "recipes" {
		return runRecipes(options, args[1:], stdout)
	}
	if args[0] != "done" {
		return fmt.Errorf("unknown command %q (use install, uninstall, done, recipes, refresh, show or status)", args[0])
	}
	if err := app.Done(options, args[1:]...); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "Marked done: %s\n", strings.Join(args[1:], ", "))
	return err
}

// runRecipes lists the recipe catalog, or adds one to the config.
func runRecipes(options app.Options, args []string, stdout io.Writer) error {
	switch {
	case len(args) == 0:
		var b strings.Builder
		b.WriteString("Ready-made reminders:\n")
		for _, r := range recipes.All() {
			_, _ = fmt.Fprintf(&b, "  %-17s %s\n", r.Name, r.Description)
		}
		b.WriteString("\nAdd one to your config with: motdy recipes add <name>\n")
		_, err := io.WriteString(stdout, b.String())
		return err
	case args[0] != "add":
		return fmt.Errorf("unknown recipes command %q (use: recipes, or recipes add <name>)", args[0])
	case len(args) != 2:
		return fmt.Errorf("recipes add takes one recipe name (see: motdy recipes)")
	}
	r, ok := recipes.Get(args[1])
	if !ok {
		return fmt.Errorf("no recipe called %q (see: motdy recipes)", args[1])
	}
	if err := recipes.Add(options.ConfigPath, r); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "Added reminder %s to %s\n", r.Name, options.ConfigPath)
	return err
}

// listVariables prints the built-in template variables and their meaning.
func listVariables(w io.Writer) error {
	var b strings.Builder
	b.WriteString("Built-in template variables (usable as {{.Name}}):\n")
	for _, name := range sysinfo.Names() {
		_, _ = fmt.Fprintf(&b, "  %-15s %s\n", name, sysinfo.Variables[name].Description)
	}
	b.WriteString("\nStyling helpers: {{ red .Var }}, {{ color \"bold,cyan\" .Var }}, " +
		"plus all Sprig functions (upper, default, printf, ...)\n")
	b.WriteString("Due reminders: {{ range reminders }}{{ .Text }} {{ .Detail }} {{ .Command }}{{ end }}\n")

	b.WriteString("\nBuilt-in templates (set `template:` to a name, or use -template):\n")
	for _, name := range assets.TemplateNames() {
		_, _ = fmt.Fprintf(&b, "  %s\n", name)
	}

	_, err := w.Write([]byte(b.String()))
	return err
}

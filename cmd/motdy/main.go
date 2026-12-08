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

	installFlag := fs.Bool("install", false, "Install motdy, default config, template, and setup cron job")
	installBin := fs.String("install-bin", "~/.local/bin/motdy", "Path to install the binary")
	installConfig := fs.String("install-config", "~/.config/motdy/config.yaml", "Path to install the default config")
	installTemplate := fs.String("install-template", "~/.config/motdy/template.tmpl", "Path to install the default template")
	installSchedule := fs.String("schedule", "@hourly", "Cron schedule expression for motdy")
	installMode := fs.String("mode", "", "How motdy runs after install: live, cron, shell, cron-shell or none (empty = ask)")
	force := fs.Bool("force", false, "Force overwrite of existing files during installation")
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

	switch {
	case fs.NArg() > 0:
		return runCommand(options, fs.Args(), stdout)
	case *version:
		_, err := fmt.Fprintf(stdout, "Motdy Version: %s\nBuild Time:    %s\nGit Commit:    %s\n",
			buildinfo.Version, buildinfo.BuildTime, buildinfo.GitCommit)
		return err
	case *listVars:
		return listVariables(stdout)
	case *installFlag:
		return install.Run(install.Options{
			BinPath:      *installBin,
			ConfigPath:   *installConfig,
			TemplatePath: *installTemplate,
			Schedule:     *installSchedule,
			Mode:         *installMode,
			Force:        *force,
			Stdout:       stdout,
		})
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
	if args[0] != "done" {
		return fmt.Errorf("unknown command %q (use done, refresh, show or status)", args[0])
	}
	if err := app.Done(options, args[1:]...); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "Marked done: %s\n", strings.Join(args[1:], ", "))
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

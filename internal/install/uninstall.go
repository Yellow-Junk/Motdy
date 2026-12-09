package install

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"motdy/internal/app"
)

// Uninstall removes what the installer set up: the refresh timer, shell
// entries, cron jobs, saved results and the binary. Configuration and "done"
// records stay unless Purge is set. Anything the user wrote is only reported.
func Uninstall(o Options) error {
	o.withDefaults()

	var binPath, configPath, templatePath string
	for _, p := range []struct {
		in  string
		out *string
	}{{o.BinPath, &binPath}, {o.ConfigPath, &configPath}, {o.TemplatePath, &templatePath}} {
		path, err := absPath(p.in)
		if err != nil {
			return err
		}
		*p.out = path
	}

	if !o.Force && !o.confirmYesNo(fmt.Sprintf("Uninstall motdy (%s)?", binPath), false) {
		o.println("Nothing was changed.")
		return nil
	}

	// First everything that would run the binary.
	var errs []error
	if timerExists(binPath) {
		if err := removeTimer(); err != nil {
			errs = append(errs, fmt.Errorf("refresh timer: %w", err))
		} else {
			o.println("Removed the refresh timer.")
		}
	}
	errs = append(errs, o.removeShellEntries(binPath), o.removeCronEntries(binPath))
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("uninstall incomplete, %s was kept: %w", binPath, err)
	}

	if err := app.Forget(app.Options{ConfigPath: configPath}, o.Purge); err != nil {
		return fmt.Errorf("remove saved data: %w", err)
	}
	files := []string{binPath}
	if o.Purge {
		files = append(files, configPath, templatePath)
	}
	for _, file := range files {
		if info, err := os.Stat(file); err == nil && info.IsDir() {
			return fmt.Errorf("%s is a directory, not removing it", file)
		}
		if _, err := os.Stat(file); err == nil && file == binPath && !isMotdy(file) {
			o.printf("%s is not a motdy binary: left in place.\n", file)
			continue
		}
		err := os.Remove(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		o.printf("Removed %s\n", file)
	}

	if o.Purge {
		_ = os.Remove(filepath.Dir(configPath)) // only succeeds when empty
	} else {
		o.printf("Kept your configuration (%s) and \"done\" records. Use -purge to remove them.\n", configPath)
	}
	o.println("\nmotdy is uninstalled.")
	return nil
}

// startupFiles lists every file the installer may have added a shell entry to,
// whichever shell is in use now.
func startupFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	files := []string{
		filepath.Join(home, shellRCFiles["zsh"]),
		filepath.Join(home, shellRCFiles["bash"]),
		filepath.Join(home, shellRCFiles["fish"]),
	}
	if dir := os.Getenv("ZDOTDIR"); dir != "" {
		files = append(files, filepath.Join(dir, ".zshrc"))
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		files = append(files, filepath.Join(dir, "fish", "conf.d", "motdy.fish"))
	}
	return files
}

func (o *Options) removeShellEntries(binPath string) error {
	var errs []error
	for _, file := range startupFiles() {
		if shellEntryExists(file, binPath) {
			if err := removeShellEntry(file, binPath); err != nil {
				errs = append(errs, err)
				continue
			}
			o.printf("Removed the entry in %s\n", file)
		}
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		switch {
		// motdy.fish exists only for the entry.
		case strings.HasSuffix(file, "motdy.fish") && strings.TrimSpace(string(data)) == "":
			errs = append(errs, os.Remove(file))
		case strings.Contains(string(data), binPath):
			o.printf("%s still refers to motdy in a line you wrote.\n", file)
		}
	}
	return errors.Join(errs...)
}

func (o *Options) removeCronEntries(binPath string) error {
	if _, err := exec.LookPath("crontab"); err != nil {
		return nil // no cron, nothing scheduled
	}
	current, err := currentCron()
	if err != nil {
		return err
	}
	if rest, ours := removeCronLines(current, binPath); ours {
		if err := writeCron(rest); err != nil {
			return err
		}
		o.println("Removed the cron job.")
	}
	return o.offerOldStyleJobs(binPath)
}

// isMotdy reports whether path is a build of motdy, of any version. Install
// leaves a file alone when the user says so, and so must Uninstall.
func isMotdy(path string) bool {
	info, err := buildinfo.ReadFile(path)
	return err == nil && info.Main.Path == "motdy"
}

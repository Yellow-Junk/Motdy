// Package config loads motdy configuration files.
//
// JSON, YAML and TOML are supported; the format is selected by file
// extension (.json, .yaml/.yml, .toml).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"
)

// DynamicCommand selects a command to run based on a switch value. The value
// is either produced by SwitchCmd (a shell command) or taken from SwitchVar
// (a previously resolved variable, including built-ins like "DistroID").
type DynamicCommand struct {
	SwitchCmd string            `json:"switch_cmd,omitempty" yaml:"switch_cmd,omitempty" toml:"switch_cmd,omitempty"`
	SwitchVar string            `json:"switch_var,omitempty" yaml:"switch_var,omitempty" toml:"switch_var,omitempty"`
	Cases     map[string]string `json:"cases" yaml:"cases" toml:"cases"`
	Default   string            `json:"default,omitempty" yaml:"default,omitempty" toml:"default,omitempty"`
}

// Reminder is something to be told about only when it needs doing. Exactly
// one of Every and Check decides when that is.
type Reminder struct {
	// Text describes what to do. Defaults to the reminder's name.
	Text string `json:"text,omitempty" yaml:"text,omitempty" toml:"text,omitempty"`
	// Command is shown as a hint. motdy never runs it.
	Command string `json:"command,omitempty" yaml:"command,omitempty" toml:"command,omitempty"`
	// Every makes it due this long after "motdy done" (e.g. "14d", "2w").
	Every string `json:"every,omitempty" yaml:"every,omitempty" toml:"every,omitempty"`
	// Check is a shell command; the reminder is due when it prints something
	// other than "0", or fails.
	Check string `json:"check,omitempty" yaml:"check,omitempty" toml:"check,omitempty"`
}

// Config is the motdy configuration file structure.
// Tip is something worth remembering, such as a handy command.
type Tip struct {
	// Text says what the tip is. Required.
	Text string `json:"text" yaml:"text" toml:"text"`
	// Command is the command it is about. motdy never runs it.
	Command string `json:"command,omitempty" yaml:"command,omitempty" toml:"command,omitempty"`
}

type Config struct {
	// Template is the path to the Go template used to render the MOTD.
	Template string `json:"template" yaml:"template" toml:"template"`
	// Output is the path the rendered MOTD is written to, or "-" for stdout.
	Output string `json:"output" yaml:"output" toml:"output"`
	// Colors controls ANSI styling helpers in templates. Nil means enabled.
	Colors *bool `json:"colors,omitempty" yaml:"colors,omitempty" toml:"colors,omitempty"`
	// CommandTimeout bounds each custom command (Go duration, e.g. "5s").
	// Empty uses the default; "0" disables the timeout.
	CommandTimeout string `json:"command_timeout,omitempty" yaml:"command_timeout,omitempty" toml:"command_timeout,omitempty"`
	// CacheTTL enables rendered-output caching for the given duration
	// (e.g. "5m"). Empty or "0" disables caching.
	CacheTTL string `json:"cache_ttl,omitempty" yaml:"cache_ttl,omitempty" toml:"cache_ttl,omitempty"`
	// CacheFile overrides the rendered-output cache location.
	// Defaults to <user-cache-dir>/motdy/motd.
	CacheFile string `json:"cache_file,omitempty" yaml:"cache_file,omitempty" toml:"cache_file,omitempty"`
	// Reminders maps a name to something that is listed only when due.
	Reminders map[string]Reminder `json:"reminders,omitempty" yaml:"reminders,omitempty" toml:"reminders,omitempty"`
	// Tips is the personal cheat sheet: one is shown per day.
	Tips []Tip `json:"tips,omitempty" yaml:"tips,omitempty" toml:"tips,omitempty"`
	// Variables defines static template variables.
	Variables map[string]string `json:"variables,omitempty" yaml:"variables,omitempty" toml:"variables,omitempty"`
	// Commands maps template variable names to shell commands.
	Commands map[string]string `json:"commands,omitempty" yaml:"commands,omitempty" toml:"commands,omitempty"`
	// WeekdayCommands maps weekday names ("Monday", ...) to command maps
	// that only run on that day.
	WeekdayCommands map[string]map[string]string `json:"weekday_commands,omitempty" yaml:"weekday_commands,omitempty" toml:"weekday_commands,omitempty"`
	// DynamicCommands run one of several commands depending on a switch value.
	DynamicCommands map[string]DynamicCommand `json:"dynamic_commands,omitempty" yaml:"dynamic_commands,omitempty" toml:"dynamic_commands,omitempty"`
}

// ColorsEnabled reports whether ANSI color template functions produce
// styling. Colors are enabled unless explicitly disabled.
func (c *Config) ColorsEnabled() bool {
	return c.Colors == nil || *c.Colors
}

// Format identifies a supported configuration file format.
type Format int

const (
	FormatJSON Format = iota
	FormatYAML
	FormatTOML
)

// ErrUnknownFormat is returned for config files with an unrecognized
// extension.
var ErrUnknownFormat = errors.New("unknown config format (supported: .json, .yaml, .yml, .toml)")

// FormatForPath returns the config Format implied by the file extension.
func FormatForPath(path string) (Format, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		return FormatJSON, nil
	case ".yaml", ".yml":
		return FormatYAML, nil
	case ".toml":
		return FormatTOML, nil
	default:
		return 0, ErrUnknownFormat
	}
}

// Parse decodes raw configuration data in the given format.
func Parse(data []byte, format Format) (*Config, error) {
	var cfg Config
	var err error

	switch format {
	case FormatJSON:
		err = json.Unmarshal(data, &cfg)
	case FormatYAML:
		err = yaml.Unmarshal(data, &cfg)
	case FormatTOML:
		err = toml.Unmarshal(data, &cfg)
	default:
		return nil, ErrUnknownFormat
	}
	if err != nil {
		return nil, err
	}
	for i, tip := range cfg.Tips {
		if strings.TrimSpace(tip.Text) == "" {
			return nil, fmt.Errorf("tip %d has no text", i+1)
		}
	}
	return &cfg, nil
}

// Load reads and parses the configuration file at path.
func Load(path string) (*Config, error) {
	format, err := FormatForPath(path)
	if err != nil {
		return nil, fmt.Errorf("load config %s: %w", path, err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load config %s: %w", path, err)
	}

	cfg, err := Parse(data, format)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, nil
}

// configNames are the recognized config file names, in priority order.
var configNames = []string{
	"config.yaml",
	"config.yml",
	"config.json",
	"config.toml",
}

// systemDir holds the system-wide config; a variable so tests can move it.
var systemDir = "/etc/motdy"

// DefaultPath resolves the configuration file path: the MOTDY_CONFIG
// environment variable takes precedence, then the first existing config in
// ~/.config/motdy/, then the first existing config in /etc/motdy/. If no
// config exists anywhere, the path where a system-wide YAML config is
// expected is returned so error messages point at a sensible location.
func DefaultPath() string {
	if env := os.Getenv("MOTDY_CONFIG"); env != "" {
		return env
	}

	dirs := []string{}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".config", "motdy"))
	}
	dirs = append(dirs, systemDir)

	for _, dir := range dirs {
		for _, name := range configNames {
			candidate := filepath.Join(dir, name)
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}

	return filepath.Join(systemDir, configNames[0])
}

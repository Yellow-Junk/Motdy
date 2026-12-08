package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	jsonConfig = `{
		"template": "/etc/motdy/template.tmpl",
		"output": "/etc/motd",
		"colors": false,
		"variables": {"Owner": "sysadmin"},
		"commands": {"Motivation": "echo hi"},
		"weekday_commands": {"Wednesday": {"UpdateCommand": "echo update"}},
		"dynamic_commands": {
			"UpdatesAvailable": {
				"switch_var": "DistroID",
				"cases": {"fedora": "echo dnf"},
				"default": "echo unknown"
			}
		}
	}`

	yamlConfig = `template: /etc/motdy/template.tmpl
output: /etc/motd
colors: false
variables:
  Owner: sysadmin
commands:
  Motivation: echo hi
weekday_commands:
  Wednesday:
    UpdateCommand: echo update
dynamic_commands:
  UpdatesAvailable:
    switch_var: DistroID
    cases:
      fedora: echo dnf
    default: echo unknown
`

	tomlConfig = `template = "/etc/motdy/template.tmpl"
output = "/etc/motd"
colors = false

[variables]
Owner = "sysadmin"

[commands]
Motivation = "echo hi"

[weekday_commands.Wednesday]
UpdateCommand = "echo update"

[dynamic_commands.UpdatesAvailable]
switch_var = "DistroID"
default = "echo unknown"

[dynamic_commands.UpdatesAvailable.cases]
fedora = "echo dnf"
`
)

func assertConfig(t *testing.T, cfg *Config) {
	t.Helper()

	if cfg.Template != "/etc/motdy/template.tmpl" {
		t.Errorf("Template = %q; want /etc/motdy/template.tmpl", cfg.Template)
	}
	if cfg.Output != "/etc/motd" {
		t.Errorf("Output = %q; want /etc/motd", cfg.Output)
	}
	if cfg.ColorsEnabled() {
		t.Error("ColorsEnabled() = true; want false")
	}
	if cfg.Variables["Owner"] != "sysadmin" {
		t.Errorf("Variables[Owner] = %q; want sysadmin", cfg.Variables["Owner"])
	}
	if cfg.Commands["Motivation"] != "echo hi" {
		t.Errorf("Commands[Motivation] = %q; want echo hi", cfg.Commands["Motivation"])
	}
	if cfg.WeekdayCommands["Wednesday"]["UpdateCommand"] != "echo update" {
		t.Errorf("WeekdayCommands[Wednesday][UpdateCommand] = %q; want echo update",
			cfg.WeekdayCommands["Wednesday"]["UpdateCommand"])
	}

	dyn := cfg.DynamicCommands["UpdatesAvailable"]
	if dyn.SwitchVar != "DistroID" {
		t.Errorf("SwitchVar = %q; want DistroID", dyn.SwitchVar)
	}
	if dyn.Cases["fedora"] != "echo dnf" {
		t.Errorf("Cases[fedora] = %q; want echo dnf", dyn.Cases["fedora"])
	}
	if dyn.Default != "echo unknown" {
		t.Errorf("Default = %q; want echo unknown", dyn.Default)
	}
}

func TestParse_Formats(t *testing.T) {
	tests := []struct {
		name   string
		data   string
		format Format
	}{
		{"JSON", jsonConfig, FormatJSON},
		{"YAML", yamlConfig, FormatYAML},
		{"TOML", tomlConfig, FormatTOML},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tt.data), tt.format)
			if err != nil {
				t.Fatalf("Parse() failed: %v", err)
			}
			assertConfig(t, cfg)
		})
	}
}

func TestFormatForPath(t *testing.T) {
	tests := []struct {
		path    string
		want    Format
		wantErr error
	}{
		{"config.json", FormatJSON, nil},
		{"config.yaml", FormatYAML, nil},
		{"config.yml", FormatYAML, nil},
		{"config.toml", FormatTOML, nil},
		{"config.YAML", FormatYAML, nil},
		{"config.ini", 0, ErrUnknownFormat},
		{"config", 0, ErrUnknownFormat},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, err := FormatForPath(tt.path)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("FormatForPath(%q) error = %v; want %v", tt.path, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("FormatForPath(%q) = %v; want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(tomlConfig), 0o644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	assertConfig(t, cfg)
}

func TestLoad_UnknownFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.ini")
	if err := os.WriteFile(path, []byte("[x]"), 0o644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	if _, err := Load(path); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("Load() error = %v; want ErrUnknownFormat", err)
	}
}

func TestColorsEnabled_Default(t *testing.T) {
	cfg, err := Parse([]byte(`{"template": "x.tmpl", "output": "x"}`), FormatJSON)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}
	if !cfg.ColorsEnabled() {
		t.Error("ColorsEnabled() = false; want true when unset")
	}
}

package recipes

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"motdy/internal/config"
	"motdy/internal/yamledit"
)

// Add writes the recipe into the config file as a reminder named after it.
// Only YAML is edited, as text, so comments and layout survive. The result
// is checked by loading it again: it must be the original config plus the new
// reminder, or nothing is written and the user is asked to add it by hand.
func Add(path string, r Recipe) error {
	byHand := func(why string) error {
		return fmt.Errorf("%s: add it to %s yourself", why, path)
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".yaml" && ext != ".yml" {
		return byHand("only YAML configs can be edited")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("add recipe: %w", err)
	}
	before, err := config.Parse(data, config.FormatYAML)
	if err != nil {
		return byHand("the config does not parse")
	}
	if _, ok := before.Reminders[r.Name]; ok {
		return fmt.Errorf("the config already has a reminder called %q", r.Name)
	}

	var enc bytes.Buffer
	e := yaml.NewEncoder(&enc)
	e.SetIndent(2)
	if err := e.Encode(map[string]config.Reminder{r.Name: r.Reminder}); err != nil {
		return err
	}
	if err := e.Close(); err != nil {
		return err
	}
	body := strings.Split(strings.TrimRight(enc.String(), "\n"), "\n")

	edited := yamledit.AppendToBlock(data, "reminders", func(indent string) []string {
		out := make([]string, len(body))
		for i, l := range body {
			if l == "" {
				out[i] = l
				continue
			}
			out[i] = indent + l
		}
		return out
	})

	after, err := config.Parse(edited, config.FormatYAML)
	if err != nil {
		return byHand("the edit would break the config")
	}
	want := *before
	want.Reminders = map[string]config.Reminder{r.Name: r.Reminder}
	for k, v := range before.Reminders {
		want.Reminders[k] = v
	}
	if !reflect.DeepEqual(*after, want) {
		return byHand("the edit would change something else")
	}

	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".motdy-*")
	if err != nil {
		return fmt.Errorf("add recipe: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(edited); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("add recipe: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("add recipe: %w", err)
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return fmt.Errorf("add recipe: %w", err)
	}
	return os.Rename(tmp.Name(), path)
}

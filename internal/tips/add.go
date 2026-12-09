package tips

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"motdy/internal/config"
)

// tipsKey is the line that opens the list in a block-style YAML config.
var tipsKey = regexp.MustCompile(`^tips:[ \t]*(#.*)?$`)

// itemStart is the first line of a list entry.
var itemStart = regexp.MustCompile(`^([ \t]*)- `)

// Add appends a tip to the YAML config, leaving the rest of the file, comments
// included, as it is. Editing text cannot cover every YAML shape, so the
// result is checked and nothing is written unless the config comes out the
// same, plus the one new tip.
func Add(path string, tip config.Tip) error {
	yourself := fmt.Errorf("add it to %s yourself", path)
	if strings.TrimSpace(tip.Text) == "" || strings.ContainsAny(tip.Text+tip.Command, "\r\n") {
		return fmt.Errorf("a tip needs text, and text and command must each be one line")
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".yaml" && ext != ".yml" {
		return fmt.Errorf("only YAML configs can be edited: %w", yourself)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	before, err := config.Parse(data, config.FormatYAML)
	if err != nil {
		return fmt.Errorf("%v: %w", err, yourself)
	}

	entry, err := yaml.Marshal(struct {
		Text    string `yaml:"text"`
		Command string `yaml:"command,omitempty"`
	}{tip.Text, tip.Command})
	if err != nil {
		return err
	}

	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(data) == 0 {
		lines = nil
	}
	at, indent := -1, "  "
	for i, line := range lines {
		if !tipsKey.MatchString(line) {
			continue
		}
		at = i // the last line of the list, once the loop below has run
		for j := i + 1; j < len(lines); j++ {
			line := lines[j]
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") && line[0] != ' ' && line[0] != '\t' && line[0] != '-' {
				break
			}
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				at = j
			}
			if m := itemStart.FindStringSubmatch(line); m != nil && j == i+1 {
				indent = m[1]
			}
		}
		break
	}

	var added []string
	for i, line := range strings.Split(strings.TrimRight(string(entry), "\n"), "\n") {
		if i == 0 {
			added = append(added, indent+"- "+line)
		} else {
			added = append(added, indent+"  "+line)
		}
	}
	var out []string
	if at < 0 {
		out = append(append(lines, ""), "tips:")
		out = append(out, added...)
		if len(lines) == 0 {
			out = out[1:]
		}
	} else {
		out = append(append(append([]string{}, lines[:at+1]...), added...), lines[at+1:]...)
	}
	edited := []byte(strings.Join(out, "\n") + "\n")

	// Everything must come out as it went in, plus the new tip: text that only
	// looks like a comment, such as the end of a block scalar, is not safe.
	want := *before
	want.Tips = append(append([]config.Tip{}, before.Tips...), tip)
	after, err := config.Parse(edited, config.FormatYAML)
	if err != nil || !reflect.DeepEqual(*after, want) {
		return fmt.Errorf("the file has a layout this cannot edit: %w", yourself)
	}
	return os.WriteFile(path, edited, 0o644)
}

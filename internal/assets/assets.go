// Package assets embeds the default configuration and templates that the
// motdy installer writes to disk, plus the built-in template collection
// selectable by name from the config file.
package assets

import (
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// templatePlaceholder in DefaultConfig is replaced with the actual template
// install path at install time.
const templatePlaceholder = "__MOTDY_TEMPLATE_PATH__"

//go:embed config.yaml
var defaultConfig string

//go:embed template.tmpl
var DefaultTemplate []byte

//go:embed templates/*.tmpl
var templatesFS embed.FS

// builtinTemplates maps selectable template names to their content. The
// standard template is registered as "default".
var builtinTemplates = loadTemplates()

func loadTemplates() map[string][]byte {
	m := map[string][]byte{"default": DefaultTemplate}
	// The embedded files are fixed at compile time, so reading them cannot
	// fail; assets_test.go checks that every theme is registered.
	names, _ := fs.Glob(templatesFS, "templates/*.tmpl")
	for _, name := range names {
		data, _ := templatesFS.ReadFile(name)
		m[strings.TrimSuffix(path.Base(name), ".tmpl")] = data
	}
	return m
}

// Template returns the embedded template registered under name.
func Template(name string) ([]byte, bool) {
	data, ok := builtinTemplates[strings.ToLower(name)]
	return data, ok
}

// TemplateNames returns the sorted names of the built-in templates.
func TemplateNames() []string {
	names := make([]string, 0, len(builtinTemplates))
	for name := range builtinTemplates {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// DefaultConfig returns the default configuration with the template path
// placeholder replaced by the given install location.
func DefaultConfig(templatePath string) []byte {
	// A JSON string is a valid YAML double-quoted scalar, which keeps paths
	// containing ": " or "#" intact. Marshalling a string cannot fail.
	quoted, _ := json.Marshal(templatePath)
	return []byte(strings.ReplaceAll(defaultConfig, templatePlaceholder, string(quoted)))
}

// Package color provides ANSI styling helpers for templates.
package color

import (
	"fmt"
	"strings"
	"text/template"
)

// reset terminates any active ANSI attributes.
const reset = "\x1b[0m"

// codes maps style names to ANSI SGR parameters.
var codes = map[string]string{
	// Text attributes.
	"bold":      "1",
	"dim":       "2",
	"italic":    "3",
	"underline": "4",
	"blink":     "5",
	"invert":    "7",
	"strike":    "9",

	// Standard foreground colors.
	"black":   "30",
	"red":     "31",
	"green":   "32",
	"yellow":  "33",
	"blue":    "34",
	"magenta": "35",
	"cyan":    "36",
	"white":   "37",

	// Standard background colors.
	"bg-black":   "40",
	"bg-red":     "41",
	"bg-green":   "42",
	"bg-yellow":  "43",
	"bg-blue":    "44",
	"bg-magenta": "45",
	"bg-cyan":    "46",
	"bg-white":   "47",

	// Bright foreground colors.
	"gray":           "90",
	"grey":           "90",
	"bright-red":     "91",
	"bright-green":   "92",
	"bright-yellow":  "93",
	"bright-blue":    "94",
	"bright-magenta": "95",
	"bright-cyan":    "96",
	"bright-white":   "97",

	// Bright background colors.
	"bg-gray":           "100",
	"bg-grey":           "100",
	"bg-bright-red":     "101",
	"bg-bright-green":   "102",
	"bg-bright-yellow":  "103",
	"bg-bright-blue":    "104",
	"bg-bright-magenta": "105",
	"bg-bright-cyan":    "106",
	"bg-bright-white":   "107",
}

// Names returns all supported style names.
func Names() []string {
	names := make([]string, 0, len(codes))
	for name := range codes {
		names = append(names, name)
	}
	return names
}

// Wrap applies the named styles to v and returns the styled string. Multiple
// styles may be combined with commas or spaces, e.g. "bold,red". Unknown style
// names are ignored. When enabled is false the plain text is returned.
func Wrap(enabled bool, styles string, v any) string {
	s := fmt.Sprintf("%v", v)
	if !enabled {
		return s
	}

	params := make([]string, 0, 4)
	for _, name := range strings.FieldsFunc(styles, func(r rune) bool {
		return r == ',' || r == ' '
	}) {
		if code, ok := codes[strings.ToLower(strings.TrimSpace(name))]; ok {
			params = append(params, code)
		}
	}
	if len(params) == 0 {
		return s
	}

	return "\x1b[" + strings.Join(params, ";") + "m" + s + reset
}

// funcName converts a style name into a valid template function identifier:
// hyphens are removed and the following letter capitalized
// ("bright-red" -> "brightRed", "bg-blue" -> "bgBlue").
func funcName(style string) string {
	var b strings.Builder
	upper := false
	for _, r := range style {
		if r == '-' {
			upper = true
			continue
		}
		if upper {
			r = []rune(strings.ToUpper(string(r)))[0]
			upper = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FuncMap returns a template.FuncMap exposing every style as a function
// (e.g. {{ red .Hostname }}, {{ brightCyan .Var }}, {{ bgBlue .Var }}) plus
// the generic "color" function, which accepts a comma- or space-separated
// list of style names: {{ color "bold,cyan" .Kernel }}.
func FuncMap(enabled bool) template.FuncMap {
	funcs := template.FuncMap{
		"color": func(styles string, v any) string {
			return Wrap(enabled, styles, v)
		},
	}
	for _, name := range Names() {
		funcs[funcName(name)] = func(v any) string {
			return Wrap(enabled, name, v)
		}
	}
	return funcs
}

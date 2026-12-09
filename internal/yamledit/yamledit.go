// Package yamledit makes small edits to YAML text without rewriting it, so
// that comments and layout survive. Callers must check the result by parsing
// it: the edits are line-based and know nothing about YAML.
package yamledit

import (
	"regexp"
	"strings"
)

// AppendToBlock adds an entry at the end of the top-level block started by
// "key:". entry receives the block's indent and returns the lines to add.
// A missing key is created at the end of the file.
func AppendToBlock(data []byte, key string, entry func(indent string) []string) []byte {
	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.SplitAfter(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}

	start := -1
	head := regexp.MustCompile(`^` + regexp.QuoteMeta(key) + `:[ \t]*(#.*)?\n?$`)
	for i, line := range lines {
		if head.MatchString(line) {
			start = i
			break
		}
	}
	if start < 0 {
		var out strings.Builder
		out.WriteString(text)
		if text != "" {
			out.WriteString("\n")
		}
		out.WriteString(key + ":\n")
		for _, l := range entry("  ") {
			out.WriteString(l + "\n")
		}
		return []byte(out.String())
	}

	// The block runs until the next line that starts at column 0 and is
	// neither a comment nor a list item.
	last, indent := start, "  "
	found := false
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' && !strings.HasPrefix(line, "- ") {
			break
		}
		if !found {
			indent = line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			found = true
		}
		last = i
	}

	var out strings.Builder
	for _, l := range lines[:last+1] {
		out.WriteString(l)
	}
	for _, l := range entry(indent) {
		out.WriteString(l + "\n")
	}
	for _, l := range lines[last+1:] {
		out.WriteString(l)
	}
	return []byte(out.String())
}

// Package render wraps Go's text/template engine with motdy's function set
// (Sprig helpers plus ANSI color functions) and utilities for inspecting
// which template variables a template references.
package render

import (
	"fmt"
	"io"
	"text/template"
	"text/template/parse"

	"github.com/Masterminds/sprig/v3"

	"motdy/internal/color"
	"motdy/internal/config"
	"motdy/internal/reminder"
)

// FuncMap builds the template function set: all of Sprig's functions plus
// the ANSI styling helpers from the color package. When colorsEnabled is
// false the styling functions render their input unstyled.
func FuncMap(colorsEnabled bool) template.FuncMap {
	funcs := sprig.TxtFuncMap()
	funcs["clip"] = clip
	// Placeholder so templates parse; the app supplies the due reminders.
	funcs["reminders"] = func() []reminder.Item { return nil }
	funcs["tip"] = func() *config.Tip { return nil }
	funcs["tipLine"] = func() string { return "" }
	for name, fn := range color.FuncMap(colorsEnabled) {
		funcs[name] = fn
	}
	return funcs
}

// clip shortens s to at most width characters, ending in an ellipsis. Sprig's
// abbrev counts bytes and can cut a character in half.
func clip(width int, s string) string {
	runes := []rune(s)
	if width < 1 || len(runes) <= width {
		return s
	}
	return string(runes[:width-1]) + "…"
}

// Parse parses raw template content under the given display name.
// Undefined variables render as empty strings so sections guarded by
// {{if .Var}} degrade gracefully.
func Parse(name string, data []byte, colorsEnabled bool) (*template.Template, error) {
	tmpl, err := template.New(name).
		Funcs(FuncMap(colorsEnabled)).
		Option("missingkey=zero").
		Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse template %s: %w", name, err)
	}
	return tmpl, nil
}

// Execute renders the template into w.
func Execute(tmpl *template.Template, w io.Writer, vars map[string]string) error {
	if err := tmpl.Execute(w, vars); err != nil {
		return fmt.Errorf("execute template: %w", err)
	}
	return nil
}

// ReferencedVars returns the set of top-level variable names the template
// references: {{.Field}}, {{$.Field}} and {{index . "Field"}}.
func ReferencedVars(tmpl *template.Template) map[string]bool {
	vars := make(map[string]bool)
	for _, t := range tmpl.Templates() {
		if t.Root == nil {
			continue
		}
		walkNode(t.Root, vars)
	}
	return vars
}

func walkNode(node parse.Node, vars map[string]bool) {
	// Note: typed-nil checks happen at the call sites; parse trees never
	// contain nil elements inside List/Command/Pipe node slices.
	if node == nil {
		return
	}

	switch n := node.(type) {
	case *parse.ListNode:
		for _, child := range n.Nodes {
			walkNode(child, vars)
		}
	case *parse.ActionNode:
		if n.Pipe != nil {
			walkNode(n.Pipe, vars)
		}
	case *parse.IfNode:
		walkBranch(&n.BranchNode, vars)
	case *parse.RangeNode:
		walkBranch(&n.BranchNode, vars)
	case *parse.WithNode:
		walkBranch(&n.BranchNode, vars)
	case *parse.TemplateNode:
		if n.Pipe != nil {
			walkNode(n.Pipe, vars)
		}
	case *parse.VariableNode:
		// "$" is the root data, so {{$.Field}} is a top-level reference.
		if len(n.Ident) > 1 && n.Ident[0] == "$" {
			vars[n.Ident[1]] = true
		}
	case *parse.BreakNode, *parse.ContinueNode, *parse.CommentNode:
		// No variable references to collect.
	case *parse.PipeNode:
		for _, cmd := range n.Cmds {
			walkNode(cmd, vars)
		}
	case *parse.CommandNode:
		collectIndex(n.Args, vars)
		for _, arg := range n.Args {
			walkNode(arg, vars)
		}
	case *parse.FieldNode:
		if len(n.Ident) > 0 {
			vars[n.Ident[0]] = true
		}
	case *parse.ChainNode:
		walkNode(n.Node, vars)
	}
}

// collectIndex records the key of an {{index . "Field"}} call.
func collectIndex(args []parse.Node, vars map[string]bool) {
	if len(args) < 3 {
		return
	}
	if fn, ok := args[0].(*parse.IdentifierNode); !ok || fn.Ident != "index" {
		return
	}
	if target := args[1].String(); target != "." && target != "$" {
		return
	}
	if key, ok := args[2].(*parse.StringNode); ok {
		vars[key.Text] = true
	}
}

func walkBranch(b *parse.BranchNode, vars map[string]bool) {
	if b.Pipe != nil {
		walkNode(b.Pipe, vars)
	}
	if b.List != nil {
		walkNode(b.List, vars)
	}
	if b.ElseList != nil {
		walkNode(b.ElseList, vars)
	}
}

package color

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
)

func TestWrap(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		styles  string
		input   string
		want    string
	}{
		{"single color", true, "red", "hello", "\x1b[31mhello\x1b[0m"},
		{"bright color", true, "bright-cyan", "hi", "\x1b[96mhi\x1b[0m"},
		{"grey alias", true, "grey", "x", "\x1b[90mx\x1b[0m"},
		{"background", true, "bg-blue", "x", "\x1b[44mx\x1b[0m"},
		{"combined comma", true, "bold,red", "hi", "\x1b[1;31mhi\x1b[0m"},
		{"combined space", true, "bold red", "hi", "\x1b[1;31mhi\x1b[0m"},
		{"unknown style", true, "sparkle", "hi", "hi"},
		{"disabled", false, "bold,red", "hi", "hi"},
		{"non-string input", true, "green", "42", "\x1b[32m42\x1b[0m"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Wrap(tt.enabled, tt.styles, tt.input); got != tt.want {
				t.Errorf("Wrap(%v, %q, %q) = %q; want %q", tt.enabled, tt.styles, tt.input, got, tt.want)
			}
		})
	}
}

func TestFuncMap(t *testing.T) {
	funcs := FuncMap(true)

	for _, name := range []string{"red", "bold", "color", "bgYellow", "brightMagenta"} {
		if _, ok := funcs[name]; !ok {
			t.Errorf("FuncMap missing function %q", name)
		}
	}

	tmpl, err := template.New("t").Funcs(funcs).Parse(`{{ red "x" }}{{ color "bold,blue" "y" }}{{ "z" | underline }}`)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	want := "\x1b[31mx\x1b[0m\x1b[1;34my\x1b[0m\x1b[4mz\x1b[0m"
	if buf.String() != want {
		t.Errorf("rendered = %q; want %q", buf.String(), want)
	}
}

func TestFuncMap_Disabled(t *testing.T) {
	funcs := FuncMap(false)
	tmpl, err := template.New("t").Funcs(funcs).Parse(`{{ red "x" }}`)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}
	if strings.Contains(buf.String(), "\x1b[") {
		t.Errorf("expected no ANSI escapes when disabled, got %q", buf.String())
	}
}

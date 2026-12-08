package render

import (
	"bytes"
	"testing"
	"text/template"
)

func TestReferencedVars(t *testing.T) {
	src := `{{ .Hostname }} {{ .Bar.Baz }}
{{ if .UpdateCommand }}cmd{{ end }}
{{ range .Items }}{{ . }}{{ end }}
{{ with .Nested }}{{ .Field }}{{ end }}
{{ .DailyTask | upper }}
{{ color "bold" .Kernel }}
{{ printf "%s" .Date }}`

	tmpl, err := template.New("test").Funcs(FuncMap(true)).Parse(src)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}

	got := ReferencedVars(tmpl)
	want := []string{"Hostname", "Bar", "UpdateCommand", "Items", "Nested", "DailyTask", "Kernel", "Date"}

	for _, name := range want {
		if !got[name] {
			t.Errorf("ReferencedVars missing %q", name)
		}
	}
}

func TestParse_MissingKeyRendersEmpty(t *testing.T) {
	tmpl, err := Parse("t", []byte(`[{{ .Missing }}]`), true)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}
	var buf bytes.Buffer
	if err := Execute(tmpl, &buf, map[string]string{}); err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}
	if buf.String() != "[]" {
		t.Errorf("rendered = %q; want %q", buf.String(), "[]")
	}
}

func TestParseAndExecuteErrors(t *testing.T) {
	if _, err := Parse("bad", []byte("{{ .Unclosed "), true); err == nil {
		t.Error("expected a parse error")
	}
	tmpl, err := Parse("t", []byte(`{{ fail "boom" }}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(tmpl, &bytes.Buffer{}, nil); err == nil {
		t.Error("expected an execution error")
	}
}

func TestReferencedVars_RootIndexAndSubtemplates(t *testing.T) {
	src := `{{ define "sub" }}{{ . }}{{ end -}}
{{ range .List }}{{ $.Rooted }}{{ break }}{{ continue }}{{ else }}{{ .Elsewhere }}{{ end }}
{{ template "sub" .Passed }}{{ template "sub" }}
{{ index . "Indexed" }}{{ index $ "RootIndexed" }}
{{ index .Other "Nope" }}{{ index . .Dynamic }}{{ len "x" }}{{ (index . "Chained").Field }}
{{/* comment */}}{{ $x := 1 }}{{ $x }}`
	tmpl, err := Parse("t", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	got := ReferencedVars(tmpl)
	for _, name := range []string{"List", "Rooted", "Elsewhere", "Passed", "Indexed", "RootIndexed", "Other", "Dynamic", "Chained"} {
		if !got[name] {
			t.Errorf("ReferencedVars missing %q", name)
		}
	}
	if got["Nope"] || got["x"] {
		t.Errorf("ReferencedVars picked up a non-reference: %v", got)
	}
	walkNode(nil, got)
	if len(ReferencedVars(template.New("empty"))) != 0 {
		t.Error("an unparsed template references nothing")
	}
}

func TestExecute_SprigAndColor(t *testing.T) {
	tmpl, err := template.New("t").Funcs(FuncMap(true)).Parse(`{{ .Name | upper | cyan }}`)
	if err != nil {
		t.Fatalf("Parse() failed: %v", err)
	}

	var buf bytes.Buffer
	if err := Execute(tmpl, &buf, map[string]string{"Name": "motdy"}); err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	want := "\x1b[36mMOTDY\x1b[0m"
	if buf.String() != want {
		t.Errorf("rendered = %q; want %q", buf.String(), want)
	}
}

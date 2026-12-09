package config

import (
	"strings"
	"testing"
)

func TestTipsParseInEveryFormat(t *testing.T) {
	for format, data := range map[Format]string{
		FormatYAML: "tips:\n  - text: Find big files\n    command: du -ah . | sort -h | tail\n  - text: Just a note\n",
		FormatJSON: `{"tips":[{"text":"Find big files","command":"du -ah . | sort -h | tail"},{"text":"Just a note"}]}`,
		FormatTOML: "[[tips]]\ntext = \"Find big files\"\ncommand = \"du -ah . | sort -h | tail\"\n[[tips]]\ntext = \"Just a note\"\n",
	} {
		cfg, err := Parse([]byte(data), format)
		if err != nil {
			t.Fatalf("%v: %v", format, err)
		}
		if len(cfg.Tips) != 2 || cfg.Tips[0].Text != "Find big files" || cfg.Tips[0].Command != "du -ah . | sort -h | tail" || cfg.Tips[1].Command != "" {
			t.Errorf("%v: %+v", format, cfg.Tips)
		}
	}
}

func TestTipNeedsText(t *testing.T) {
	_, err := Parse([]byte("tips:\n  - text: ok\n  - command: ls\n"), FormatYAML)
	if err == nil || !strings.Contains(err.Error(), "tip 2") {
		t.Errorf("err = %v", err)
	}
	if _, err := Parse([]byte("tips:\n  - text: \"  \"\n"), FormatYAML); err == nil {
		t.Error("blank text is no text")
	}
}

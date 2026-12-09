package yamledit

import "testing"

func entry(lines ...string) func(string) []string {
	return func(indent string) []string {
		out := make([]string, len(lines))
		for i, line := range lines {
			out[i] = indent + line
		}
		return out
	}
}

func TestAppendToBlock(t *testing.T) {
	for name, tt := range map[string]struct{ in, want string }{
		"key missing, file empty":     {"", "k:\n  - new\n"},
		"key missing":                 {"a: 1\n", "a: 1\n\nk:\n  - new\n"},
		"no trailing newline":         {"a: 1", "a: 1\n\nk:\n  - new\n"},
		"empty block":                 {"k:\nb: 2\n", "k:\n  - new\nb: 2\n"},
		"after the last item":         {"k:\n  - one\n  - two\nb: 2\n", "k:\n  - one\n  - two\n  - new\nb: 2\n"},
		"unindented items":            {"k:\n- one\nb: 2\n", "k:\n- new\n- one\nb: 2\n"[:0] + "k:\n- one\n- new\nb: 2\n"},
		"comments and blanks inside":  {"k:\n  - one\n  # note\n\n# next\nb: 2\n", "k:\n  - one\n  - new\n  # note\n\n# next\nb: 2\n"},
		"block is the last thing":     {"k:\n  - one", "k:\n  - one\n  - new\n"},
		"trailing blank lines":        {"k:\n  - one\n\n\n", "k:\n  - one\n  - new\n\n\n"},
		"trailing comment on the key": {"k: # items\n  - one\n", "k: # items\n  - one\n  - new\n"},
		"four-space indent":           {"k:\n    - one\n", "k:\n    - one\n    - new\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := string(AppendToBlock([]byte(tt.in), "k", entry("- new"))); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAppendToBlockIgnoresOtherKeysWithTheSamePrefix(t *testing.T) {
	got := string(AppendToBlock([]byte("kk:\n  - x\nk2: 1\n"), "k", entry("- new")))
	if want := "kk:\n  - x\nk2: 1\n\nk:\n  - new\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

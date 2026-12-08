package paths

import "testing"

func TestExpand(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	t.Setenv("SUB", "dir")
	for in, want := range map[string]string{
		"~":          "/home/u",
		"~/a/b":      "/home/u/a/b",
		"/x/$SUB/y":  "/x/dir/y",
		"plain":      "plain",
		"~other/dir": "~other/dir",
	} {
		got, err := Expand(in)
		if err != nil || got != want {
			t.Errorf("Expand(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestExpand_NoHome(t *testing.T) {
	t.Setenv("HOME", "")
	for _, in := range []string{"~", "~/x"} {
		if _, err := Expand(in); err == nil {
			t.Errorf("Expand(%q) should fail without a home directory", in)
		}
	}
}

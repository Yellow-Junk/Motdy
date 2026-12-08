package render

import "testing"

func TestClip(t *testing.T) {
	for _, c := range []struct {
		width    int
		in, want string
	}{
		{5, "abc", "abc"},
		{3, "abc", "abc"},
		{3, "éééé", "éé…"},
		{0, "abc", "abc"},
	} {
		if got := clip(c.width, c.in); got != c.want {
			t.Errorf("clip(%d, %q) = %q, want %q", c.width, c.in, got, c.want)
		}
	}
}

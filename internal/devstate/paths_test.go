package devstate

import (
	"path/filepath"
	"testing"
)

func TestSameCheckout(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "w", "repo")
	cases := []struct {
		a, b string
		want bool
	}{
		{root, root, true},
		{root, root + string(filepath.Separator), true},
		{filepath.Join(root, "backend"), root, true},
		{root, filepath.Join(root, "backend"), true},
		{root, root + "-other", false},
		{root, filepath.Join(string(filepath.Separator), "w", "other"), false},
		{"", root, false},
	}
	for _, c := range cases {
		if got := SameCheckout(c.a, c.b); got != c.want {
			t.Errorf("SameCheckout(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

package devstate

import (
	"os"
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

func TestSameCheckoutSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks")
	}
	if !SameCheckout(link, real) || !SameCheckout(filepath.Join(link, "sub"), real) {
		t.Fatal("a symlinked path is not the same checkout")
	}
}

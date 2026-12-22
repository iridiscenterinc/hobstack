package devstate

import (
	"path/filepath"
	"runtime"
	"strings"
)

// SameCheckout says whether two folders touch the same working tree: the same path, or one inside the other.
// Paths are compared cleaned, with symlinks resolved, without case on macOS and Windows (their file systems ignore it by default).
func SameCheckout(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = norm(a), norm(b)
	return a == b || inside(a, b) || inside(b, a)
}

func norm(p string) string {
	p = filepath.Clean(p)
	// symlinks resolved: git answers with the real path (/private/var/... on macOS for /var/...)
	p = resolve(p)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// inside: child is under parent.
func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// resolve resolves the symlinks of the longest existing part of p (a folder that does not exist keeps its tail).
func resolve(p string) string {
	tail := ""
	for cur := p; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, tail)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
	}
}

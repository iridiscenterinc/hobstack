package devstate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigCacheUntilFilesChange(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("compose.yaml", "services: {a: {image: x}}\n")
	calls := 0
	var fail error
	c := NewConfigCache()
	c.read = func(ctx context.Context, d string, sel Selection) (string, []Service, []string, error) {
		calls++
		if fail != nil {
			return "", nil, nil, fail
		}
		return "demo", []Service{{Name: "a"}}, []string{}, nil
	}
	sel := Selection{Files: []string{"compose.yaml"}}
	ctx := context.Background()
	for range 3 {
		if p, s, _, err := c.Get(ctx, dir, sel); err != nil || p != "demo" || len(s) != 1 {
			t.Fatalf("got %q %v %v", p, s, err)
		}
	}
	if calls != 1 {
		t.Fatalf("unchanged files read %d times, want 1", calls)
	}
	// another selection is its own entry
	c.Get(ctx, dir, Selection{Files: []string{"compose.yaml"}, Profiles: []string{"dev"}})
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	// an edited compose file, a new .env and a new override each read again
	write("compose.yaml", "services: {a: {image: y}}\n")
	c.Get(ctx, dir, sel)
	write(".env", "X=1\n")
	c.Get(ctx, dir, sel)
	write("compose.override.yaml", "services: {}\n")
	c.Get(ctx, dir, sel)
	if calls != 5 {
		t.Fatalf("calls = %d, want 5 (one per change)", calls)
	}
	// errors are not kept
	write("compose.yaml", "broken")
	fail = errors.New("bad")
	c.Get(ctx, dir, sel)
	fail = nil
	if _, _, _, err := c.Get(ctx, dir, sel); err != nil || calls != 7 {
		t.Fatalf("after an error: err %v, calls %d, want a fresh read (7)", err, calls)
	}
}

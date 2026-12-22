//go:build !windows

package devstate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeTool puts a script named name on PATH that leaves a child holding stdout open (an ssh behind git, the compose
// plugin behind docker) and then hangs itself.
func fakeTool(t *testing.T, name string) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\nsleep 30 &\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestTimeoutKillsTheChildren(t *testing.T) {
	for _, c := range []struct {
		name string
		run  func() error
	}{
		{"git", func() error {
			_, err := Git(context.Background(), t.TempDir(), 300*time.Millisecond, "status")
			return err
		}},
		{"git", func() error {
			_, err := GitOutput(context.Background(), t.TempDir(), 300*time.Millisecond, "pull")
			return err
		}},
		{"docker", func() error {
			_, err := Docker(context.Background(), t.TempDir(), 300*time.Millisecond, "ps")
			return err
		}},
		{"docker", func() error {
			_, err := DockerOutput(context.Background(), t.TempDir(), 300*time.Millisecond, "up")
			return err
		}},
	} {
		fakeTool(t, c.name)
		start := time.Now()
		err := c.run()
		if took := time.Since(start); took > 8*time.Second {
			t.Fatalf("%s returned after %s: the timeout was not enforced", c.name, took)
		}
		if err == nil || !strings.Contains(err.Error(), "took too long") {
			t.Fatalf("%s: err = %v", c.name, err)
		}
	}
}

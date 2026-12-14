package hooks

import (
	"path/filepath"
	"testing"

	"hobstack/internal/store"
)

// A rule deleted while a run is going: the wrapper stays silent and succeeds.
func TestWrapperMissingFile(t *testing.T) {
	code, out, errs := runWrapper(t, filepath.Join(t.TempDir(), "gone.json"), "{}")
	if code != 0 || out != "" || errs != "" {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

// Output with nothing to strip is passed byte for byte.
func TestWrapperKeepsOriginalBytes(t *testing.T) {
	needUnixShell(t)
	file := ruleFile(t, store.Hook{Event: store.HookPostToolUse, Action: store.HookActionCommand,
		Text: `printf '%s' '{ "b":1,  "a":2 }'`})
	if _, out, _ := runWrapper(t, file, "{}"); out != `{ "b":1,  "a":2 }` {
		t.Fatalf("out = %q", out)
	}
}

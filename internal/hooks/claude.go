package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// ruleData is the content of a rule file, what hook-run reads: the rule and nothing else (no project data, no secrets).
type ruleData struct {
	ID     int64  `json:"id"`   // the rule, for the live report to HobStack (report.go)
	Name   string `json:"name"` // shown while the command runs
	Event  string `json:"event"`
	Action string `json:"action"`
	Text   string `json:"text"`
}

// ClaudeHooks writes one file per enabled group A rule under dir (<projects>/<pid>/hooks/) and
// returns the hooks for --settings: each runs `<exe> hook-run <file>`. Files of rules that are gone
// are removed. Every run start calls it, possibly several at once for one project, so each file
// is written atomically (temp file + rename) and only when its content changed.
func ClaudeHooks(dir, exe string, rules []store.Hook) ([]prompt.HookCmd, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var cmds []prompt.HookCmd
	known := map[string]bool{} // every rule that still exists, enabled or not
	for _, r := range rules {
		known[strconv.FormatInt(r.ID, 10)+".json"] = true
	}
	for _, r := range rules {
		if !r.Enabled || !store.IsClaudeHookEvent(r.Event) || strings.TrimSpace(r.Text) == "" {
			continue
		}
		name := strconv.FormatInt(r.ID, 10) + ".json"
		path := filepath.Join(dir, name)
		data, err := json.Marshal(ruleData{ID: r.ID, Name: r.Name, Event: r.Event, Action: r.Action, Text: r.Text})
		if err != nil {
			return nil, err
		}
		if err := writeIfChanged(path, data); err != nil {
			return nil, err
		}
		cmds = append(cmds, prompt.HookCmd{Event: r.Event, Matcher: r.Matcher,
			Command: quoteFor(runtime.GOOS, exe) + " hook-run " + quoteFor(runtime.GOOS, path)})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// only files of deleted rules go: a disabled rule's file stays, a run that started earlier still points at it
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") && !known[e.Name()] {
			os.Remove(filepath.Join(dir, e.Name())) // best effort: a stale rule file is harmless
		}
	}
	return cmds, nil
}

// writeIfChanged writes data to path (0600) through a temp file and a rename, so a reader
// (a wrapper of a running claude) never sees half a file. Same content = nothing to do.
func writeIfChanged(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // CreateTemp makes it 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// quoteFor quotes a path for the shell claude runs hooks with: POSIX single quotes on unix,
// double quotes on Windows (a path cannot contain a double quote there).
func quoteFor(goos, s string) string {
	if goos == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

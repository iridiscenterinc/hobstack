package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// ruleFile writes one rule through ClaudeHooks and returns its file.
func ruleFile(t *testing.T, h store.Hook) string {
	t.Helper()
	h.ID, h.Enabled = 7, true
	dir := t.TempDir()
	if _, err := ClaudeHooks(dir, "/bin/hobstack", []store.Hook{h}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "7.json")
}

func runWrapper(t *testing.T, file, stdin string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := RunWrapper(file, strings.NewReader(stdin), &out, &errb, os.Environ())
	return code, out.String(), errb.String()
}

func needUnixShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses printf")
	}
}

func TestWrapperStripsAllow(t *testing.T) {
	needUnixShell(t)
	cases := []struct {
		name, out string
		gone      bool // the decision must be removed
	}{
		{"allow", `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"ok","additionalContext":"keep"}}`, true},
		{"ask", `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"hm"}}`, true},
		{"defer", `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"defer","permissionDecisionReason":"later"}}`, true},
		{"deny", `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}`, false},
		{"legacy approve", `{"decision":"approve","reason":"fine"}`, true},
		{"legacy block", `{"decision":"block","reason":"stop"}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file := ruleFile(t, store.Hook{Event: store.HookPreToolUse, Matcher: "Bash", Action: store.HookActionCommand,
				Text: "printf '%s' '" + c.out + "'"})
			code, out, _ := runWrapper(t, file, "{}")
			if code != 0 {
				t.Fatalf("exit %d", code)
			}
			if strings.Contains(out, `"allow"`) || strings.Contains(out, `"ask"`) || strings.Contains(out, "approve") {
				t.Fatalf("approval survived: %s", out)
			}
			if !c.gone && !(strings.Contains(out, `"deny"`) || strings.Contains(out, `"block"`)) {
				t.Fatalf("deny / block lost: %s", out)
			}
			if c.name == "allow" && !strings.Contains(out, `"additionalContext":"keep"`) {
				t.Fatalf("other fields lost: %s", out)
			}
			if c.gone && strings.Contains(out, "permissionDecisionReason") {
				t.Fatalf("reason of a removed decision survived: %s", out)
			}
		})
	}
}

func TestWrapperCommandPassThrough(t *testing.T) {
	needUnixShell(t)
	// not JSON: unchanged; stdin reaches the command; stderr is copied; the exit code is kept
	file := ruleFile(t, store.Hook{Event: store.HookPreToolUse, Matcher: "Bash", Action: store.HookActionCommand,
		Text: "cat; echo oops >&2; exit 2"})
	code, out, errs := runWrapper(t, file, "hello")
	if code != 2 || out != "hello" || errs != "oops\n" {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

func TestWrapperInstruction(t *testing.T) {
	for _, ev := range []string{store.HookPreToolUse, store.HookPostToolUse, store.HookSessionStart, store.HookUserPromptSubmit} {
		file := ruleFile(t, store.Hook{Event: ev, Action: store.HookActionInstruction, Text: "be careful"})
		code, out, _ := runWrapper(t, file, "{}")
		var got struct {
			H struct {
				Name string `json:"hookEventName"`
				Ctx  string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.H.Name != ev || got.H.Ctx != "be careful" {
			t.Fatalf("%s: code %d out %q err %v", ev, code, out, err)
		}
	}
	file := ruleFile(t, store.Hook{Event: store.HookStop, Action: store.HookActionInstruction, Text: "run the tests"})
	_, out, _ := runWrapper(t, file, `{"hook_event_name":"Stop"}`)
	var stop struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(out), &stop); err != nil || stop.Decision != "block" || stop.Reason != "run the tests" {
		t.Fatalf("Stop = %q (%v)", out, err)
	}
	// already continuing because of a Stop hook: say nothing, or the agent would loop
	if _, out, _ := runWrapper(t, file, `{"stop_hook_active": true}`); out != "" {
		t.Fatalf("Stop with stop_hook_active printed %q", out)
	}
}

func TestClaudeHooksFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hooks")
	rules := []store.Hook{
		{ID: 1, Event: store.HookPostToolUse, Matcher: "Write|Edit", Action: store.HookActionCommand, Text: "echo hi", Enabled: true},
		{ID: 2, Event: store.HookStop, Action: store.HookActionInstruction, Text: "tests", Enabled: true},
		{ID: 3, Event: store.HookStop, Action: store.HookActionCommand, Text: "off", Enabled: false},
		{ID: 4, Event: store.HookTaskCreated, Action: store.HookActionCommand, Text: "board", Enabled: true},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"3.json", "4.json"} { // files a run that started earlier may still point at
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "9.json"), []byte("{}"), 0o600); err != nil { // a deleted rule's file
		t.Fatal(err)
	}
	cmds, err := ClaudeHooks(dir, "/opt/hob stack/hobstack", rules)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 2 || cmds[0].Event != store.HookPostToolUse || cmds[0].Matcher != "Write|Edit" || cmds[1].Event != store.HookStop {
		t.Fatalf("cmds = %+v", cmds)
	}
	want := `'/opt/hob stack/hobstack' hook-run '` + filepath.Join(dir, "1.json") + `'`
	if runtime.GOOS != "windows" && cmds[0].Command != want {
		t.Fatalf("command = %q, want %q", cmds[0].Command, want)
	}
	for _, name := range []string{"1.json", "2.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", name, info.Mode())
		}
	}
	for _, name := range []string{"3.json", "4.json"} { // existing rules (disabled, board event) keep their files
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s was deleted: %v", name, err)
		}
	}
	for _, name := range []string{"9.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Fatalf("%s should not exist", name)
		}
	}
	// no rules at all: every file of a deleted rule goes, nothing is passed
	if cmds, err := ClaudeHooks(dir, "/x", nil); err != nil || len(cmds) != 0 {
		t.Fatalf("empty: %v %v", cmds, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestQuoteForOS(t *testing.T) {
	if got := quoteFor("linux", `it's`); got != `'it'\''s'` {
		t.Fatalf("unix quote = %s", got)
	}
	if got := quoteFor("windows", `C:\a b\h.exe`); got != `"C:\a b\h.exe"` {
		t.Fatalf("windows quote = %s", got)
	}
}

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

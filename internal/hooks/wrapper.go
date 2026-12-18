package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"hobstack/internal/store"
)

// RunWrapper is `hobstack hook-run <file>`: what claude runs for a project rule of group A.
// It never lets a hook approve a tool (HobStack's permissions stay the only authority) and
// returns the exit code claude should see.
func RunWrapper(file string, stdin io.Reader, stdout, stderr io.Writer, env []string) int {
	data, err := os.ReadFile(file)
	var rule ruleData
	if err == nil {
		err = json.Unmarshal(data, &rule)
	}
	if errors.Is(err, os.ErrNotExist) {
		return 0 // the rule was deleted while this run was going: stay silent
	}
	if err != nil {
		fmt.Fprintf(stderr, "hobstack hook-run: %v\n", err)
		return 1 // not 2: a broken rule file must not block the agent
	}
	if rule.Action == store.HookActionInstruction {
		return runInstruction(rule, stdin, stdout)
	}
	// a command is reported to HobStack while it runs (best effort, report.go); claude's input is read first
	// for the tool's name, then handed to the command unchanged
	input, _ := io.ReadAll(stdin)
	rep := newReporter(env)
	key := rep.start(rule, toolOf(input))
	tail := &tailBuffer{max: reportTail}
	started := time.Now()
	code := runCommand(rule.Text, bytes.NewReader(input), stdout, io.MultiWriter(stderr, tail), env)
	rep.end(key, code, time.Since(started), tail.String())
	return code
}

// runInstruction prints the rule's text in the form claude reads for the event.
func runInstruction(rule ruleData, stdin io.Reader, stdout io.Writer) int {
	var out any
	switch rule.Event {
	case store.HookStop:
		var in struct {
			Active bool `json:"stop_hook_active"`
		}
		raw, _ := io.ReadAll(stdin)
		json.Unmarshal(raw, &in)
		if in.Active {
			return 0 // the agent already continued because of a Stop hook: no loop
		}
		out = map[string]string{"decision": "block", "reason": rule.Text}
	case store.HookPreToolUse, store.HookPostToolUse, store.HookSessionStart, store.HookUserPromptSubmit:
		out = map[string]any{"hookSpecificOutput": map[string]string{
			"hookEventName": rule.Event, "additionalContext": rule.Text}}
	default:
		return 0 // PreCompact has no instruction
	}
	b, _ := json.Marshal(out)
	stdout.Write(b)
	return 0
}

// runCommand runs the rule's command through the shell with claude's stdin and environment
// (which already carries the HOBSTACK_* variables), copies stderr and filters stdout.
func runCommand(command string, stdin io.Reader, stdout, stderr io.Writer, env []string) int {
	cmd := wrapperCommand(command) // in claude's process group: it dies with the run
	cmd.Env = env
	cmd.Stdin = stdin
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = stderr
	err := cmd.Run()
	stdout.Write(filterOutput(out.Bytes()))
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exitErr):
		if code := exitErr.ExitCode(); code >= 0 {
			return code
		}
		return 1 // killed by a signal
	}
	fmt.Fprintf(stderr, "hobstack hook-run: %v\n", err)
	return 1
}

// filterOutput removes what would approve a tool from a hook's JSON output: a
// permissionDecision other than deny (with its reason) and the legacy "decision": "approve".
// deny and block stay. Anything that is not a single JSON object is passed through.
func filterOutput(out []byte) []byte {
	var obj map[string]any
	if json.Unmarshal(bytes.TrimSpace(out), &obj) != nil || obj == nil {
		return out
	}
	changed := false
	if h, ok := obj["hookSpecificOutput"].(map[string]any); ok {
		if d, has := h["permissionDecision"]; has && d != "deny" { // allow, ask, defer, anything else
			delete(h, "permissionDecision")
			delete(h, "permissionDecisionReason")
			delete(h, "updatedInput") // an input rewrite only makes sense with an approval
			changed = true
		}
	}
	if d, _ := obj["decision"].(string); d == "approve" {
		delete(obj, "decision")
		delete(obj, "reason")
		changed = true
	}
	if !changed {
		return out // nothing stripped: the original bytes
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return out
	}
	return b
}

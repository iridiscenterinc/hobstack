package team

import (
	"strings"
	"testing"
	"time"

	"hobstack/internal/hooks"
	"hobstack/internal/store"
)

// A reported hook command shows after liveShowAfter, goes away at its end, and a non-zero exit lands in the
// task's history (exit 2 worded as what the hook did, not as a failure).
func TestLiveClaudeHooks(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Lint the code", f.rook, store.StatusInProgress)
	if !f.tm.HookReportSecretOK(f.tm.live.secret) || f.tm.HookReportSecretOK("nope") {
		t.Fatal("secret check")
	}
	if _, err := f.tm.HookStarted(hooks.ReportStart{ProjectID: f.p.ID + 99, AgentID: f.rook.ID}); err == nil {
		t.Fatal("an agent of another project was accepted")
	}
	key, err := f.tm.HookStarted(hooks.ReportStart{RuleID: 1, Name: "Lint", Event: store.HookPostToolUse, Tool: "Edit",
		ProjectID: f.p.ID, AgentID: f.rook.ID, TaskID: task.ID})
	if err != nil || key == "" {
		t.Fatalf("%q %v", key, err)
	}
	if got := f.tm.LiveHooks(f.p.ID); len(got) != 0 {
		t.Fatalf("shown before %s: %+v", liveShowAfter, got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(f.tm.LiveHooks(f.p.ID)) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got := f.tm.LiveHooks(f.p.ID)
	if len(got) != 1 || got[0].Name != "Lint" || got[0].TaskID != task.ID || got[0].Tool != "Edit" {
		t.Fatalf("live: %+v", got)
	}
	f.tm.HookEnded(hooks.ReportEnd{Key: key, Exit: 1, Millis: 3200, Stderr: "src/a.js\nlint: 2 errors\n"})
	if got := f.tm.LiveHooks(f.p.ID); len(got) != 0 {
		t.Fatalf("still live: %+v", got)
	}
	events, _ := f.st.ListTaskEvents(task.ID)
	want := "Hook Lint failed (PostToolUse Edit) · exit 1 · 3.2s: lint: 2 errors"
	found := false
	for _, e := range events {
		if e.Kind == "hook" && e.Text == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %q in %+v", want, events)
	}
}

func TestHookEndText(t *testing.T) {
	h := LiveHook{Name: "Guard", Event: store.HookPreToolUse, Tool: "Bash"}
	if got := hookEndText(h, hooks.ReportEnd{Exit: 2, Stderr: "no rm here"}); got != "Hook Guard blocked Bash: no rm here" {
		t.Errorf("%q", got)
	}
	h.Event = store.HookStop
	if got := hookEndText(h, hooks.ReportEnd{Exit: 2}); !strings.HasPrefix(got, "Hook Guard kept the agent going") {
		t.Errorf("%q", got)
	}
}

package team

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"hobstack/internal/hooks"
	"hobstack/internal/store"
)

// Live Claude Code hooks: `hobstack hook-run` reports each project hook command it runs inside an agent's run
// (hooks/report.go -> POST /api/hook-report/<secret>/start|end). HobStack keeps the running ones in memory only,
// shows those that run longer than liveShowAfter (so instant hooks do not flicker) on the task's card and in the
// agent's chat, and writes a non-zero exit in the task's history (or as a chat row for a run with no task).

const (
	liveShowAfter = 500 * time.Millisecond
	liveMaxAge    = 30 * time.Minute // an end that never came (the run was killed): dropped after this
	maxLiveHooks  = 200              // per process, against a runaway reporter
)

// LiveHook is one Claude Code hook command running now (the SSE event "hook_live" and GET /api/projects/{id}).
type LiveHook struct {
	Key       string    `json:"key"`
	ProjectID int64     `json:"projectId"`
	AgentID   int64     `json:"agentId"`
	TaskID    int64     `json:"taskId"` // 0 = a run with no task
	RuleID    int64     `json:"ruleId"`
	Name      string    `json:"name"`
	Event     string    `json:"event"`
	Tool      string    `json:"tool"`
	StartedAt time.Time `json:"startedAt"`
	shown     bool      // published (it ran longer than liveShowAfter)
}

type liveHooks struct {
	mu     sync.Mutex
	secret string
	items  map[string]*LiveHook
}

func newLiveHooks() *liveHooks {
	b := make([]byte, 16)
	rand.Read(b)
	return &liveHooks{secret: hex.EncodeToString(b), items: map[string]*LiveHook{}}
}

// HookReportURL: what the wrapper posts to (the HOBSTACK_HOOK_REPORT variable of the runs).
func (t *Team) HookReportURL() string {
	return strings.TrimRight(t.baseURL, "/") + "/api/hook-report/" + t.live.secret
}

// HookReportSecretOK: the secret in a report's URL is this process's.
func (t *Team) HookReportSecretOK(s string) bool {
	return subtle.ConstantTimeCompare([]byte(s), []byte(t.live.secret)) == 1
}

// HookStarted records a running command and returns its key; it is published after liveShowAfter if still running.
func (t *Team) HookStarted(in hooks.ReportStart) (string, error) {
	if in.ProjectID == 0 || in.AgentID == 0 {
		return "", fmt.Errorf("projectId and agentId are required")
	}
	a, err := t.st.GetAgent(in.AgentID)
	if err != nil || a.ProjectID != in.ProjectID {
		return "", fmt.Errorf("unknown agent")
	}
	b := make([]byte, 8)
	rand.Read(b)
	h := &LiveHook{Key: hex.EncodeToString(b), ProjectID: in.ProjectID, AgentID: in.AgentID, TaskID: in.TaskID, RuleID: in.RuleID,
		Name: clipRunes(in.Name, store.MaxHookName), Event: in.Event, Tool: clipRunes(in.Tool, 80), StartedAt: t.now()}
	if h.Name == "" {
		h.Name = "hook"
	}
	l := t.live
	l.mu.Lock()
	for k, x := range l.items { // ends that never came
		if t.now().Sub(x.StartedAt) > liveMaxAge {
			delete(l.items, k)
		}
	}
	if len(l.items) >= maxLiveHooks {
		l.mu.Unlock()
		return "", fmt.Errorf("too many running hooks")
	}
	l.items[h.Key] = h
	l.mu.Unlock()
	time.AfterFunc(liveShowAfter, func() {
		l.mu.Lock()
		cur, ok := l.items[h.Key]
		if ok {
			cur.shown = true
		}
		l.mu.Unlock()
		if ok {
			t.publishLive(h.ProjectID)
		}
	})
	return h.Key, nil
}

// HookEnded drops the running command and writes a non-zero exit where the user sees it.
func (t *Team) HookEnded(in hooks.ReportEnd) {
	l := t.live
	l.mu.Lock()
	h, ok := l.items[in.Key]
	delete(l.items, in.Key)
	l.mu.Unlock()
	if !ok {
		return
	}
	if h.shown {
		t.publishLive(h.ProjectID)
	}
	if in.Exit == 0 {
		return
	}
	text := hookEndText(*h, in)
	t.work.Lock()
	defer t.work.Unlock()
	if h.TaskID != 0 {
		if task, err := t.st.GetTask(h.TaskID); err == nil && task.ProjectID == h.ProjectID {
			t.taskEvent(task, "hook", actorHobStack, text)
			t.emit(task.ProjectID, "task", task)
			return
		}
	}
	t.note(h.ProjectID, h.AgentID, text, true) // a row in the agent's chat; delivered: not sent to the agent
}

// hookEndText: the history line of a command that did not exit 0. Exit 2 is how a Claude Code hook speaks
// (PreToolUse: blocks the tool; Stop: keeps the agent going; others: feedback to the agent), not a failure.
func hookEndText(h LiveHook, in hooks.ReportEnd) string {
	after := ""
	if h.Tool != "" {
		after = " " + h.Tool
	}
	took := (time.Duration(in.Millis) * time.Millisecond).Round(100 * time.Millisecond)
	var text string
	switch {
	case in.Exit == 2 && h.Event == store.HookPreToolUse:
		text = fmt.Sprintf("Hook %s blocked%s", h.Name, after)
	case in.Exit == 2 && h.Event == store.HookStop:
		text = fmt.Sprintf("Hook %s kept %s going", h.Name, "the agent")
	case in.Exit == 2:
		text = fmt.Sprintf("Hook %s gave the agent feedback (%s%s)", h.Name, h.Event, after)
	default:
		text = fmt.Sprintf("Hook %s failed (%s%s) · exit %d · %s", h.Name, h.Event, after, in.Exit, took)
	}
	if line := lastLine(in.Stderr); line != "" {
		text += ": " + line
	}
	return text
}

// LiveHooks: the project's running Claude Code hook commands that are shown (longer than liveShowAfter).
func (t *Team) LiveHooks(projectID int64) []LiveHook {
	l := t.live
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []LiveHook{}
	for _, h := range l.items {
		if h.ProjectID == projectID && h.shown {
			out = append(out, *h)
		}
	}
	// oldest first, stable for the UI
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].StartedAt.Before(out[j-1].StartedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func (t *Team) publishLive(projectID int64) {
	t.emit(projectID, "hook_live", map[string]any{"projectId": projectID, "live": t.LiveHooks(projectID)})
}

// lastLine: the last non-empty line of a text, at most 160 characters.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return clipRunes(strings.TrimSpace(lines[len(lines)-1]), 160)
}

func clipRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

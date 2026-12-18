package hooks

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The wrapper's live report: while a project's Claude Code hook command runs, `hobstack hook-run` tells HobStack
// (POST <HOBSTACK_HOOK_REPORT>/start and /end), so the board and the chat can show it. Best effort: without the
// variable, or when HobStack does not answer within reportTimeout, the hook runs exactly as before.

const (
	reportTimeout = 300 * time.Millisecond
	reportTail    = 2 << 10 // the end of the command's stderr kept for a failure note
)

// ReportStart is the body of POST .../start; the answer is {"key": "..."} for the matching /end.
type ReportStart struct {
	RuleID    int64  `json:"ruleId"`
	Name      string `json:"name"`
	Event     string `json:"event"`
	Tool      string `json:"tool"` // PreToolUse / PostToolUse: the tool's name from claude's input; "" otherwise
	ProjectID int64  `json:"projectId"`
	AgentID   int64  `json:"agentId"`
	TaskID    int64  `json:"taskId"` // 0 = a run with no task (chat)
}

// ReportEnd is the body of POST .../end.
type ReportEnd struct {
	Key    string `json:"key"`
	Exit   int    `json:"exit"`
	Millis int64  `json:"ms"`
	Stderr string `json:"stderr"` // the end of stderr (reportTail)
}

type reporter struct {
	url                  string // "" = no report
	project, agent, task int64
	client               *http.Client
}

func newReporter(env []string) reporter {
	r := reporter{client: &http.Client{Timeout: reportTimeout}}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "HOBSTACK_HOOK_REPORT":
			r.url = strings.TrimRight(v, "/")
		case "HOBSTACK_PROJECT":
			r.project, _ = strconv.ParseInt(v, 10, 64)
		case "HOBSTACK_AGENT_ID":
			r.agent, _ = strconv.ParseInt(v, 10, 64)
		case "HOBSTACK_TASK_ID":
			r.task, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	return r
}

// start reports the command's start and returns the key for end; "" when not reported.
func (r reporter) start(rule ruleData, tool string) string {
	if r.url == "" || r.project == 0 || r.agent == 0 {
		return ""
	}
	body := ReportStart{RuleID: rule.ID, Name: rule.Name, Event: rule.Event, Tool: tool, ProjectID: r.project, AgentID: r.agent, TaskID: r.task}
	var out struct {
		Key string `json:"key"`
	}
	if !r.post("/start", body, &out) {
		return ""
	}
	return out.Key
}

func (r reporter) end(key string, code int, took time.Duration, stderr string) {
	if key == "" {
		return
	}
	r.post("/end", ReportEnd{Key: key, Exit: code, Millis: took.Milliseconds(), Stderr: stderr}, nil)
}

// post sends JSON and decodes the answer into out (nil = ignored); false on any failure.
func (r reporter) post(path string, body, out any) bool {
	b, err := json.Marshal(body)
	if err != nil {
		return false
	}
	resp, err := r.client.Post(r.url+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return false
	}
	if out == nil {
		return true
	}
	return json.NewDecoder(resp.Body).Decode(out) == nil
}

// toolOf: the tool's name in claude's hook input (PreToolUse / PostToolUse); "" when there is none.
func toolOf(input []byte) string {
	var in struct {
		Tool string `json:"tool_name"`
	}
	json.Unmarshal(input, &in)
	return in.Tool
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return strings.ToValidUTF8(string(t.buf), "") }

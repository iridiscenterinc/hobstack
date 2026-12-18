package hooks

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/store"
)

// The wrapper reports a command's start (rule, tool, run) and end (exit, stderr tail), and hands claude's
// input to the command unchanged.
func TestWrapperReportsToHobStack(t *testing.T) {
	needUnixShell(t)
	var mu sync.Mutex
	var start ReportStart
	var end ReportEnd
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/hook-report/s3/start":
			json.NewDecoder(r.Body).Decode(&start)
			w.Write([]byte(`{"key":"k1"}`))
		case "/api/hook-report/s3/end":
			json.NewDecoder(r.Body).Decode(&end)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	file := ruleFile(t, store.Hook{Name: "Lint", Event: store.HookPostToolUse, Action: store.HookActionCommand,
		Text: `cat; echo "lint: 2 errors" >&2; exit 1`})
	env := append(os.Environ(), "HOBSTACK_HOOK_REPORT="+srv.URL+"/api/hook-report/s3", "HOBSTACK_PROJECT=4",
		"HOBSTACK_AGENT_ID=9", "HOBSTACK_TASK_ID=12")
	var out, errb bytes.Buffer
	input := `{"tool_name":"Edit","tool_input":{}}`
	code := RunWrapper(file, strings.NewReader(input), &out, &errb, env)
	if code != 1 || out.String() != input || !strings.Contains(errb.String(), "lint: 2 errors") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errb.String())
	}
	mu.Lock()
	defer mu.Unlock()
	want := ReportStart{RuleID: 7, Name: "Lint", Event: store.HookPostToolUse, Tool: "Edit", ProjectID: 4, AgentID: 9, TaskID: 12}
	if start != want {
		t.Fatalf("start: %+v", start)
	}
	if end.Key != "k1" || end.Exit != 1 || !strings.Contains(end.Stderr, "lint: 2 errors") {
		t.Fatalf("end: %+v", end)
	}
}

// A HobStack that does not answer never holds the hook: each report gives up after reportTimeout.
func TestWrapperReportTimeout(t *testing.T) {
	needUnixShell(t)
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer func() { close(block); srv.Close() }()
	file := ruleFile(t, store.Hook{Name: "x", Event: store.HookStop, Action: store.HookActionCommand, Text: "true"})
	env := append(os.Environ(), "HOBSTACK_HOOK_REPORT="+srv.URL, "HOBSTACK_PROJECT=4", "HOBSTACK_AGENT_ID=9")
	began := time.Now()
	var out, errb bytes.Buffer
	if code := RunWrapper(file, strings.NewReader("{}"), &out, &errb, env); code != 0 {
		t.Fatalf("code %d", code)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the hook waited %s for HobStack", took)
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 5}
	b.Write([]byte("abc"))
	b.Write([]byte("defg"))
	if b.String() != "cdefg" {
		t.Fatalf("%q", b.String())
	}
}

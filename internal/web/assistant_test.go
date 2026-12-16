package web

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/appprefs"
	"hobstack/internal/assistant"
	"hobstack/internal/runner"
)

type asstStarter struct {
	mu    sync.Mutex
	count int
}

func (f *asstStarter) Start(runner.Spec, func(runner.Outcome)) (*runner.Run, error) {
	f.mu.Lock()
	f.count++
	f.mu.Unlock()
	return nil, nil
}
func (f *asstStarter) Stop(string) error { return nil }

// asstEnv: a test server with an assistant on a fake starter and an app.json in a temporary folder.
func asstEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := setup(t)
	root := t.TempDir()
	e.srv.SetApp("", t.TempDir(), root, "", func() {})
	am := assistant.New(assistant.Deps{
		Starter: &asstStarter{}, DB: e.st, BaseURL: "http://127.0.0.1:1", Dir: filepath.Join(t.TempDir(), "assistant"),
		Prefs:   func() appprefs.Assistant { return appprefs.Assistant{} },
		Publish: func(ev assistant.Event) { e.srv.hub.PublishApp("assistant", ev) },
	})
	e.srv.SetAssistant(am)
	return e, root
}

func TestAssistantUnavailable(t *testing.T) {
	e := setup(t)
	for _, c := range [][2]string{{"GET", "/api/assistant"}, {"POST", "/api/assistant/messages"}, {"POST", "/api/assistant/stop"},
		{"POST", "/api/assistant/new-chat"}, {"PUT", "/api/assistant/settings"}} {
		if code, _ := e.do(t, c[0], c[1], map[string]any{"text": "x"}); code != 503 {
			t.Fatalf("%s %s = %d, want 503", c[0], c[1], code)
		}
	}
}

func TestAssistantAPIRoundTrip(t *testing.T) {
	e, _ := asstEnv(t)
	code, raw := e.do(t, "POST", "/api/assistant/messages", map[string]any{"text": "  hello  ", "page": map[string]any{"route": "#/", "clientId": "c1"}})
	if code != 200 {
		t.Fatalf("post = %d %s", code, raw)
	}
	var out struct {
		Status   struct{ Working bool } `json:"status"`
		Messages []struct{ Role, Text string }
	}
	code, raw = e.do(t, "GET", "/api/assistant", nil)
	if code != 200 {
		t.Fatalf("get = %d %s", code, raw)
	}
	json.Unmarshal(raw, &out)
	if !out.Status.Working || len(out.Messages) == 0 || out.Messages[0].Text != "hello" || out.Messages[0].Role != "user" {
		t.Fatalf("got %s", raw)
	}
	for _, bad := range []string{"   ", strings.Repeat("x", 8001)} {
		if code, _ := e.do(t, "POST", "/api/assistant/messages", map[string]any{"text": bad}); code != 400 {
			t.Fatalf("bad text = %d", code)
		}
	}
}

func TestAssistantNewChatConflict(t *testing.T) {
	e, _ := asstEnv(t)
	if code, _ := e.do(t, "POST", "/api/assistant/new-chat", nil); code != 204 {
		t.Fatalf("idle new chat = %d", code)
	}
	e.do(t, "POST", "/api/assistant/messages", map[string]any{"text": "hi"})
	if code, _ := e.do(t, "POST", "/api/assistant/new-chat", nil); code != 409 {
		t.Fatalf("working new chat = %d, want 409", code)
	}
}

func TestAssistantSettingsValidation(t *testing.T) {
	e, root := asstEnv(t)
	for _, body := range []map[string]any{
		{"mode": "bogus"}, {"model": "nope-9"}, {"effort": "extreme"}, {"accountId": 999},
	} {
		if code, raw := e.do(t, "PUT", "/api/assistant/settings", body); code != 400 {
			t.Fatalf("%v = %d %s, want 400", body, code, raw)
		}
	}
	// another app.json field survives
	yes := true
	appprefs.Update(root, func(p *appprefs.Prefs) { p.NotifyDone = &yes })
	code, raw := e.do(t, "PUT", "/api/assistant/settings", map[string]any{"mode": "mixed", "effort": "high"})
	if code != 200 {
		t.Fatalf("good = %d %s", code, raw)
	}
	code, _ = e.do(t, "PUT", "/api/assistant/settings", map[string]any{"hidden": true})
	p := appprefs.Load(root)
	if code != 200 || p.Assistant == nil || p.Assistant.Mode != "mixed" || p.Assistant.Effort != "high" || !p.Assistant.Hidden {
		t.Fatalf("saved = %+v", p.Assistant)
	}
	if p.NotifyDone == nil || !*p.NotifyDone {
		t.Fatal("another app.json field was lost")
	}
	if _, err := os.Stat(filepath.Join(root, "app.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAssistantEventOnAppStream(t *testing.T) {
	e, _ := asstEnv(t)
	res, err := http.Get(e.ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rd := bufio.NewReader(res.Body)
	if line, _ := rd.ReadString('\n'); !strings.HasPrefix(line, ": connected") {
		t.Fatalf("first line %q", line)
	}
	found := make(chan string, 1)
	go func() {
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"type":"assistant"`) {
				found <- line
				return
			}
		}
	}()
	e.do(t, "POST", "/api/assistant/messages", map[string]any{"text": "hi"})
	select {
	case <-found:
	case <-time.After(2 * time.Second):
		t.Fatal("no assistant event on /api/events")
	}
}

func TestInternalGet(t *testing.T) {
	e := setup(t)
	code, body := e.srv.InternalGet("/api/projects")
	if code != 200 || !strings.HasPrefix(strings.TrimSpace(string(body)), "[") {
		t.Fatalf("got %d %s", code, body)
	}
	if code, _ := e.srv.InternalGet("/api/nothing-here"); code != 404 && code != 200 {
		t.Fatalf("unknown = %d", code)
	}
}

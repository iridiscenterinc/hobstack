package assistant

import (
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// call runs one tool of the current run
func (e *env) call(t *testing.T, name string, args map[string]any) (string, error) {
	t.Helper()
	if !e.m.Status().Working {
		e.m.Send("hi", Page{ClientID: "tab-1"})
	}
	b, c := e.caller(t)
	return b.(mcp.AssistantBackend).AssistantTool(c, name, args)
}

func TestAPIGetAllowlist(t *testing.T) {
	e := newEnv(t)
	var asked []string
	e.api = func(path string) (int, []byte) {
		asked = append(asked, path)
		switch path {
		case "/api/accounts":
			return 200, []byte(`[{"id":1,"name":"Work","tokenHint":"abcd","token":"zzz"}]`)
		case "/api/projects/3":
			return 200, []byte(`{"name":"x","note":"auth \"token\":\"sk-ant-oat01-SECRETVALUE\" at /mcp/0123456789abcdef0"}`)
		case "/api/projects/4":
			return 200, []byte(`{"big":"` + strings.Repeat("a", 30<<10) + `"}`)
		}
		return 404, []byte(`{"error":"not found"}`)
	}
	out, err := e.call(t, "api_get", map[string]any{"path": "/api/projects/3"})
	if err != nil || strings.Contains(out, "SECRETVALUE") || strings.Contains(out, "0123456789abcdef0") || !strings.Contains(out, `"name":"x"`) {
		t.Fatalf("redacted: %q %v", out, err)
	}
	for _, bad := range []string{"/api/projects/../x", "http://x/api/projects", "/api/app/quit", "/api/projects/3/token", "/api/library/secrets",
		"/api/feedback/log", "api/projects", "/api/projectsx", "/api/projects/%2e%2e/x", "//evil/api/projects",
		// streams never end; file contents and network searches are not for the model
		"/api/projects/3/events", "/api/events", "/api/projects/3/raw/main/.env", "/api/projects/3/code-file?folder=1&path=a.go",
		"/api/projects/3/avatar/x.png", "/api/tasks/9/file?path=a.go", "/api/tasks/9/changes", "/api/library/4/files/SKILL.md", "/api/library/registry?search=x",
		"/api/library/skills/search?q=x", "/api/library/skills/prepare/abc/file?path=x",
		// secrets in the query
		"/api/projects?token=x", "/api/projects/3?Secret=1", "/api/projects?x=TOKEN"} {
		if _, err := e.call(t, "api_get", map[string]any{"path": bad}); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	for _, p := range asked {
		if p != "/api/projects/3" {
			t.Fatalf("refused path reached the API: %s", p)
		}
	}
	out, err = e.call(t, "api_get", map[string]any{"path": "/api/accounts"})
	if err != nil || strings.Contains(out, "abcd") || strings.Contains(out, "zzz") || !strings.Contains(out, "Work") {
		t.Fatalf("accounts: %q %v", out, err)
	}
	out, err = e.call(t, "api_get", map[string]any{"path": "/api/projects/4"})
	if err != nil || len(out) > 21<<10 || !strings.Contains(out, "… cut (") {
		t.Fatalf("big body: %d %v", len(out), err)
	}
	out, err = e.call(t, "api_get", map[string]any{"path": "/api/tasks/99"})
	if err != nil || !strings.Contains(out, "404") {
		t.Fatalf("404: %q %v", out, err)
	}
	for _, ok := range []string{"/api/projects?x=1", "/api/library/registry/status", "/api/tasks/9/files", "/api/tasks/9/modified", "/api/projects/3/memory"} {
		if _, err := e.call(t, "api_get", map[string]any{"path": ok}); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
}

func TestOpenPagePublishesForSender(t *testing.T) {
	e := newEnv(t)
	out, err := e.call(t, "open_page", map[string]any{"route": "#/p/3/hooks"})
	if err != nil || !strings.Contains(out, "#/p/3/hooks") {
		t.Fatalf("open: %q %v", out, err)
	}
	nav := e.eventsOf("navigate")
	if len(nav) != 1 {
		t.Fatalf("events: %+v", e.events)
	}
	d := nav[0].Data.(map[string]any)
	if d["route"] != "#/p/3/hooks" || d["clientId"] != "tab-1" {
		t.Fatalf("navigate: %+v", d)
	}
}

func TestOpenPageRefusesUnknownRoute(t *testing.T) {
	e := newEnv(t)
	for _, r := range []string{"#/nowhere", "https://example.com", "#/p/x/hooks", ""} {
		if _, err := e.call(t, "open_page", map[string]any{"route": r}); err == nil {
			t.Errorf("%q accepted", r)
		}
	}
	if len(e.eventsOf("navigate")) != 0 {
		t.Fatal("navigated")
	}
}

func TestGetProjectByName(t *testing.T) {
	e := newEnv(t)
	p := store.Project{Name: "SelfAWB", Goal: "Ship AWBs", Workdir: t.TempDir()}
	root, err := e.st.CreateProject(&p)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.call(t, "get_project", map[string]any{"project": "selfawb"})
	if err != nil || !strings.Contains(out, "SelfAWB") || !strings.Contains(out, root.Name) || !strings.Contains(out, "Ship AWBs") {
		t.Fatalf("by name: %q %v", out, err)
	}
	out2, err := e.call(t, "get_project", map[string]any{"project": float64(p.ID)})
	if err != nil || out2 != out {
		t.Fatalf("by id: %q %v", out2, err)
	}
	if _, err := e.call(t, "get_project", map[string]any{"project": "nope"}); err == nil {
		t.Fatal("unknown project accepted")
	}
	ov, err := e.call(t, "get_overview", nil)
	if err != nil || !strings.Contains(ov, "SelfAWB") || !strings.Contains(ov, "version") {
		t.Fatalf("overview: %q %v", ov, err)
	}
}

func TestReadAppLogCapped(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 300; i++ {
		e.log = append(e.log, "line")
	}
	e.log[299] = "auth sk-ant-oat01-SECRET"
	out, err := e.call(t, "read_app_log", nil)
	if err != nil || strings.Count(out, "\n")+1 != 100 || strings.Contains(out, "SECRET") {
		t.Fatalf("default: %d %v", strings.Count(out, "\n")+1, err)
	}
	out, _ = e.call(t, "read_app_log", map[string]any{"lines": float64(5000)})
	if strings.Count(out, "\n")+1 != 200 {
		t.Fatalf("max: %d", strings.Count(out, "\n")+1)
	}
}

func TestHelpTools(t *testing.T) {
	e := newEnv(t)
	out, err := e.call(t, "read_help", map[string]any{"topic": "hooks"})
	if err != nil || !strings.Contains(out, "#/p/{project}/hooks") {
		t.Fatalf("read_help: %v", err)
	}
	if _, err := e.call(t, "read_help", map[string]any{"topic": "nope"}); err == nil {
		t.Fatal("unknown topic accepted")
	}
	out, err = e.call(t, "search_help", map[string]any{"query": "hook"})
	if err != nil || !strings.Contains(out, "hooks") {
		t.Fatalf("search_help: %q %v", out, err)
	}
}

func TestDraftBugReport(t *testing.T) {
	e := newEnv(t)
	out, err := e.call(t, "draft_bug_report", map[string]any{"title": "Crash", "body": "It broke", "include_log": true})
	if err != nil || out != "The form is open for the user" {
		t.Fatalf("%q %v", out, err)
	}
	ev := e.eventsOf("bug_report")
	if len(ev) != 1 {
		t.Fatal("no event")
	}
	d := ev[0].Data.(map[string]any)
	if d["title"] != "Crash" || d["includeLog"] != true || d["clientId"] != "tab-1" {
		t.Fatalf("%+v", d)
	}
	if _, err := e.call(t, "nope", nil); err == nil {
		t.Fatal("unknown tool accepted")
	}
}

package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeBackend struct {
	callers    map[string]Caller
	calls      []string
	err        error
	lastBrief  TaskBrief // the brief of the last create_task / start_task
	lastReport Report    // the last report_done
}

func (f *fakeBackend) Resolve(tok string) (Caller, bool) { c, ok := f.callers[tok]; return c, ok }
func (f *fakeBackend) CreateTask(c Caller, title, desc, assignee, continues, stage string, b TaskBrief) (string, error) {
	f.lastBrief = b
	f.calls = append(f.calls, "create_task|"+title+"|"+desc+"|"+assignee+"|"+continues)
	return "Created T-1 for " + assignee, f.err
}
func (f *fakeBackend) TakeTask(c Caller, task string) (string, error) { return "took " + task, nil }

func (f *fakeBackend) StartTask(c Caller, title, desc, continues string, b TaskBrief) (string, error) {
	f.lastBrief = b
	f.calls = append(f.calls, "start_task|"+title+"|"+desc+"|"+continues)
	return "Started T-1", f.err
}
func (f *fakeBackend) ListTasks(c Caller, status string) (string, error) {
	f.calls = append(f.calls, "list_tasks|"+status)
	return "No tasks.", f.err
}
func (f *fakeBackend) AcceptTask(c Caller, task, note string) (string, error) {
	f.calls = append(f.calls, "accept_task|"+task+"|"+note)
	return "ok", f.err
}
func (f *fakeBackend) SendBack(c Caller, task, feedback string) (string, error) {
	f.calls = append(f.calls, "send_back|"+task+"|"+feedback)
	return "ok", f.err
}
func (f *fakeBackend) ReportDone(c Caller, task string, r Report) (string, error) {
	f.lastReport = r
	f.calls = append(f.calls, "report_done|"+task+"|"+r.Summary)
	return "ok", f.err
}
func (f *fakeBackend) LeaveForUser(c Caller, task string, items []string) (string, error) {
	f.calls = append(f.calls, "leave|"+task+"|"+strings.Join(items, ";"))
	return "2 items left for the user", f.err
}
func (f *fakeBackend) LeaveSteps(c Caller, task string, steps []string) (string, error) {
	f.calls = append(f.calls, "steps|"+task+"|"+strings.Join(steps, ";"))
	return "2 steps left for the user.", f.err
}
func (f *fakeBackend) AskDecisions(c Caller, task string, qs []DecisionInput) (string, error) {
	var parts []string
	for _, q := range qs {
		parts = append(parts, fmt.Sprintf("%s?%s?%v", q.Question, strings.Join(q.Options, "/"), q.Multi))
	}
	f.calls = append(f.calls, "decisions|"+task+"|"+strings.Join(parts, ";"))
	return fmt.Sprintf("%d decisions waiting for the user.", len(qs)), f.err
}
func (f *fakeBackend) AttachFiles(c Caller, task string, paths []string) (string, error) {
	f.calls = append(f.calls, "attach|"+task+"|"+strings.Join(paths, ";"))
	return "Attached 2 files.", f.err
}
func (f *fakeBackend) RequestMCP(c Caller, in MCPRequestInput) (string, error) {
	return "requested " + in.Name, nil
}

func (f *fakeBackend) ProposeMod(c Caller, path, note string) (string, error) {
	f.calls = append(f.calls, "mod|"+path+"|"+note)
	return "proposed " + path, nil
}

func (f *fakeBackend) AttachToChat(c Caller, paths []string, note string) (string, error) {
	return "attached to chat", nil
}

func (f *fakeBackend) NeedCommand(c Caller, command, why string) (string, error) {
	return "need|" + command + "|" + why, nil
}

func (f *fakeBackend) DeleteFiles(c Caller, paths []string) (string, error) {
	return "deleted " + strings.Join(paths, ","), nil
}

func (f *fakeBackend) TickLeftForUser(c Caller, task string, items []int) (string, error) {
	f.calls = append(f.calls, fmt.Sprint("tick|", task, "|", items))
	return "ok", f.err
}
func (f *fakeBackend) CommentTask(c Caller, task, text string) (string, error) {
	f.calls = append(f.calls, "comment|"+task+"|"+text)
	return "ok", f.err
}
func (f *fakeBackend) ReviewApprove(c Caller, task, note string) (string, error) {
	f.calls = append(f.calls, "review_approve|"+task+"|"+note)
	return "ok", f.err
}
func (f *fakeBackend) ReviewReject(c Caller, task, feedback string) (string, error) {
	f.calls = append(f.calls, "review_reject|"+task+"|"+feedback)
	return "ok", f.err
}

func (f *fakeBackend) ProposeSetup(c Caller, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, "propose_setup|"+c.SetupID+"|"+string(args))
	return "Proposal received.", f.err
}

func (f *fakeBackend) ProposeAgent(c Caller, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, "propose_agent|"+string(args))
	return "ok", f.err
}

func (f *fakeBackend) SaveDiagram(c Caller, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, "save_diagram|"+c.MapRunID+"|"+string(args))
	return "Saved.", f.err
}

func (f *fakeBackend) DeleteDiagram(c Caller, key string) (string, error) {
	f.calls = append(f.calls, "delete_diagram|"+c.MapRunID+"|"+key)
	return "Deleted.", f.err
}

func (f *fakeBackend) BrainstormAnswer(c Caller, in BrainstormAnswerInput) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("brainstorm_answer|%d|%+v", c.BrainstormCardID, in))
	return "ok", f.err
}

func (f *fakeBackend) BrainstormReact(c Caller, in BrainstormReactInput) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("brainstorm_react|%d|%+v", c.BrainstormCardID, in))
	return "ok", f.err
}

func (f *fakeBackend) BrainstormSignoff(c Caller, in BrainstormSignoffInput) (string, error) {
	task := "-"
	if in.Task != nil {
		task = in.Task.Title
	}
	f.calls = append(f.calls, fmt.Sprintf("brainstorm_signoff|%d|%s|%s|%s", c.BrainstormCardID, in.Status, in.Note, task))
	return "ok", f.err
}

func (f *fakeBackend) BrainstormVerdict(c Caller, in BrainstormVerdictInput) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("brainstorm_verdict|%d|%+v", c.BrainstormCardID, in))
	return "ok", f.err
}

func (f *fakeBackend) BrainstormModerate(c Caller, in ModerateInput) (string, error) {
	// the dispute is printed by value, not as a pointer
	var dispute DisputeIn
	if in.Dispute != nil {
		dispute = *in.Dispute
	}
	in.Dispute = nil
	f.calls = append(f.calls, fmt.Sprintf("brainstorm_moderate|%d|%+v|%+v", c.ModerationID, in, dispute))
	return "ok", f.err
}

func (f *fakeBackend) Remember(c Caller, in RememberInput) (string, error) {
	f.calls = append(f.calls, "remember|"+in.Key+"|"+in.Summary+"|"+in.Text+"|"+in.Task+"|"+in.Kind+"|"+strings.Join(in.Paths, ",")+fmt.Sprint(in.Paths == nil))
	return "ok", f.err
}
func (f *fakeBackend) Recall(c Caller, key string) (string, error) {
	f.calls = append(f.calls, "recall|"+key)
	return "ok", f.err
}
func (f *fakeBackend) SearchMemory(c Caller, query string) (string, error) {
	f.calls = append(f.calls, "search_memory|"+query)
	return "ok", f.err
}
func (f *fakeBackend) Forget(c Caller, key, reason string) (string, error) {
	f.calls = append(f.calls, "forget|"+key+"|"+reason)
	return "ok", f.err
}

func (f *fakeBackend) AskUser(c Caller, question string, options []string) (string, error) {
	f.calls = append(f.calls, "ask_user|"+question+"|"+strings.Join(options, ","))
	return "ok", f.err
}

func (f *fakeBackend) AddAgent(c Caller, in AddAgentInput) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("add_agent|%s|%s|%s|%v|%v|%s", in.Name, in.Role, in.Model, in.Tools, in.ToolsSet, in.Reason))
	return "ok", f.err
}

func (f *fakeBackend) RemoveAgent(c Caller, name string) (string, error) {
	f.calls = append(f.calls, "remove_agent|"+name)
	return "ok", f.err
}

func (f *fakeBackend) ListRecurringFor(c Caller) (string, error) {
	f.calls = append(f.calls, "list_recurring")
	return "No recurring tasks in this project.", f.err
}

func (f *fakeBackend) CreateRecurringFor(c Caller, in RecurringArgs) (string, error) {
	s := in.Schedule
	f.calls = append(f.calls, fmt.Sprintf("create_recurring|%s|%s|%s|%s|%d|%s|%s|%v",
		in.Title, in.Description, in.Assignee, s.Kind, s.EveryHours, s.At, strings.Join(s.Weekdays, ","), in.AutoAccept))
	return "ok", f.err
}

func (f *fakeBackend) UpdateRecurringFor(c Caller, ch RecurringChange) (string, error) {
	show := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	showB := func(p *bool) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	sched := "-"
	if ch.Schedule != nil {
		sched = fmt.Sprintf("%s/%d", ch.Schedule.Kind, ch.Schedule.EveryHours)
	}
	f.calls = append(f.calls, fmt.Sprintf("update_recurring|%s|%s|%s|%s|%s|%s|%s",
		ch.ID, show(ch.Title), show(ch.Description), show(ch.Assignee), sched, showB(ch.AutoAccept), showB(ch.Enabled)))
	return "ok", f.err
}

func (f *fakeBackend) DeleteRecurringFor(c Caller, ref string) (string, error) {
	f.calls = append(f.calls, "delete_recurring|"+ref)
	return "ok", f.err
}

func (f *fakeBackend) ListHooksFor(c Caller) (string, error) {
	f.calls = append(f.calls, "list_hooks")
	return "No hooks in this project.", f.err
}

func (f *fakeBackend) CreateHookFor(c Caller, in HookFields) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("create_hook|%s|%s|%s|%s|%s|%s", *in.Name, *in.Event, *in.Action, *in.Text, hookOpt(in.To), hookOpt(in.Matcher)))
	return "ok", f.err
}

func (f *fakeBackend) UpdateHookFor(c Caller, ref string, in HookFields) (string, error) {
	en := "-"
	if in.Enabled != nil {
		en = fmt.Sprint(*in.Enabled)
	}
	f.calls = append(f.calls, fmt.Sprintf("update_hook|%s|%s|%s|%s", ref, hookOpt(in.Name), hookOpt(in.To), en))
	return "ok", f.err
}

func (f *fakeBackend) DeleteHookFor(c Caller, ref string) (string, error) {
	f.calls = append(f.calls, "delete_hook|"+ref)
	return "ok", f.err
}

func hookOpt(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

func (f *fakeBackend) ListLinkedProjects(c Caller) (string, error) {
	f.calls = append(f.calls, "list_linked_projects")
	return "Linked projects: Backend", f.err
}

func (f *fakeBackend) AskProject(c Caller, project, question string) (string, error) {
	f.calls = append(f.calls, "ask_project|"+project+"|"+question)
	return "ok", f.err
}

func (f *fakeBackend) ReplyToProject(c Caller, request, answer string) (string, error) {
	f.calls = append(f.calls, "reply_to_project|"+request+"|"+answer)
	return "ok", f.err
}

func (f *fakeBackend) RequestProjectWork(c Caller, project, title, description string) (string, error) {
	f.calls = append(f.calls, "request_project_work|"+project+"|"+title+"|"+description)
	return "ok", f.err
}

func (f *fakeBackend) ProposeLibraryItem(c Caller, in LibraryInput) (string, error) {
	f.calls = append(f.calls, "propose_library_item|"+in.Kind+"|"+in.Name+"|"+strings.Join(in.Files, ","))
	return "ok", f.err
}

func setup(t *testing.T) (*fakeBackend, *httptest.Server) {
	t.Helper()
	fb := &fakeBackend{callers: map[string]Caller{
		"lead":         {ProjectID: 1, AgentID: 1, IsLead: true},
		"worker":       {ProjectID: 1, AgentID: 2, TaskID: 5, HasParent: true},
		"sublead":      {ProjectID: 1, AgentID: 3, IsLead: true, HasParent: true},
		"reviewer":     {ProjectID: 1, AgentID: 4, HasParent: true, IsReviewer: true},
		"solo":         {ProjectID: 1, AgentID: 5},
		"setup":        {SetupID: "s1"},
		"map":          {ProjectID: 1, MapRunID: "m1"},
		"assistant":    {AssistantRunID: "a1"},
		"brainstorm":   {ProjectID: 1, AgentID: 40, BrainstormCardID: 5, BrainstormKind: "answer", IsLead: true, CanAddAgents: true},
		"bs-react":     {ProjectID: 1, AgentID: 40, BrainstormCardID: 6, BrainstormKind: "reaction"},
		"bs-verdict":   {ProjectID: 1, AgentID: 40, BrainstormCardID: 7, BrainstormKind: "verdict"},
		"bs-signoff":   {ProjectID: 1, AgentID: 40, BrainstormCardID: 8, BrainstormKind: "signoff"},
		"moderator":    {ProjectID: 1, ModerationID: 9},
		"writer":       {ProjectID: 1, AgentID: 30, HasParent: true, CanWrite: true},
		"stagework":    {ProjectID: 1, AgentID: 6, TaskID: 9, StageKind: "work"},
		"stagelead":    {ProjectID: 1, AgentID: 8, IsLead: true, HasStages: true},
		"stagecheck":   {ProjectID: 1, AgentID: 7, TaskID: 9, StageKind: "check"},
		"leadadd":      {ProjectID: 1, AgentID: 10, IsLead: true, CanAddAgents: true},
		"rootsolo":     {ProjectID: 1, AgentID: 11, CanAddAgents: true},
		"linkedworker": {ProjectID: 1, AgentID: 20, HasParent: true, HasLinks: true},
		"linkedlead":   {ProjectID: 1, AgentID: 21, IsLead: true, CanAddAgents: true, IsRoot: true, HasLinks: true},
		"rootfromreq":  {ProjectID: 1, AgentID: 22, IsRoot: true, CanAddAgents: true, TaskID: 9, FromRequest: true},
	}}
	mux := http.NewServeMux()
	srv := NewServer(fb)
	mux.Handle("POST /mcp/{token}", srv)
	mux.Handle("GET /mcp/{token}", srv)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return fb, ts
}

// rpc sends a JSON-RPC request and returns the HTTP status and the decoded response.
func rpc(t *testing.T, ts *httptest.Server, token, body string) (int, map[string]any) {
	t.Helper()
	res, err := http.Post(ts.URL+"/mcp/"+token, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if len(raw) > 0 && res.Header.Get("Content-Type") == "application/json" {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("invalid response %s: %v", raw, err)
		}
	}
	return res.StatusCode, out
}

func result(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	r, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", resp)
	}
	return r
}

// toolText returns the text and isError from a tools/call response.
func toolText(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	r := result(t, resp)
	content := r["content"].([]any)
	return content[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

func TestInitializeEchoesProtocolVersion(t *testing.T) {
	_, ts := setup(t)
	code, resp := rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	r := result(t, resp)
	if code != 200 || r["protocolVersion"] != "2025-11-25" || resp["id"].(float64) != 1 {
		t.Fatalf("%d %v", code, resp)
	}
	if _, ok := r["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("capabilities.tools is missing: %v", r)
	}
}

func TestNotificationAccepted(t *testing.T) {
	_, ts := setup(t)
	if code, _ := rpc(t, ts, "lead", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Fatalf("notification: %d", code)
	}
}

func TestUnknownTokenAndGet(t *testing.T) {
	_, ts := setup(t)
	if code, _ := rpc(t, ts, "nobody", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", code)
	}
	res, err := http.Get(ts.URL + "/mcp/lead")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", res.StatusCode)
	}
}

func TestUnknownMethod(t *testing.T) {
	_, ts := setup(t)
	_, resp := rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":"server-discover-probe-1","method":"server/discover"}`)
	e, ok := resp["error"].(map[string]any)
	if !ok || e["code"].(float64) != -32601 || resp["id"] != "server-discover-probe-1" {
		t.Fatalf("server/discover: %v", resp)
	}
}

func TestToolsListByRole(t *testing.T) {
	_, ts := setup(t)
	names := func(token string) []string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			m := tool.(map[string]any)
			if _, ok := m["inputSchema"].(map[string]any); !ok {
				t.Fatalf("tool without inputSchema: %v", m)
			}
			out = append(out, m["name"].(string))
		}
		return out
	}
	if got := strings.Join(names("lead"), ","); got != "create_task,list_tasks,accept_task,send_back,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("lead: %s", got)
	}
	if got := strings.Join(names("worker"), ","); got != "report_done,tick_left_for_user,comment_task,need_command,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("worker: %s", got)
	}
	if got := strings.Join(names("sublead"), ","); got != "create_task,list_tasks,accept_task,send_back,report_done,tick_left_for_user,comment_task,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("sublead: %s", got)
	}
	if got := strings.Join(names("reviewer"), ","); got != "report_done,review_approve,review_reject,tick_left_for_user,comment_task,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("reviewer: %s", got)
	}
	if got := strings.Join(names("solo"), ","); got != "start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("solo: %s", got)
	}
}

func TestCallReportDoneWithTask(t *testing.T) {
	fb, ts := setup(t)
	rpc(t, ts, "sublead", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"report_done","arguments":{"task":"T-4","outcome":"o","summary":"gata"}}}`)
	if len(fb.calls) != 1 || fb.calls[0] != "report_done|T-4|gata" {
		t.Fatalf("calls: %v", fb.calls)
	}
}

func TestCallReviewTools(t *testing.T) {
	fb, ts := setup(t)
	rpc(t, ts, "reviewer", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"review_approve","arguments":{"task":3,"note":"ok"}}}`)
	rpc(t, ts, "reviewer", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"review_reject","arguments":{"task":"T-3","feedback":"tests are missing"}}}`)
	if len(fb.calls) != 2 || fb.calls[0] != "review_approve|3|ok" || fb.calls[1] != "review_reject|T-3|tests are missing" {
		t.Fatalf("calls: %v", fb.calls)
	}
}

func TestWorkerCannotReview(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"review_approve","arguments":{"task":"T-3"}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "is not available") {
		t.Fatalf("%q %v", text, isErr)
	}
	if len(fb.calls) != 0 {
		t.Fatalf("the backend should not have been called: %v", fb.calls)
	}
}

func TestCallCreateTask(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_task","arguments":{"goal":"g","done_when":["d"],"title":"Parser","description":"d","assignee":"Rook"}}}`)
	text, isErr := toolText(t, resp)
	if isErr || text != "Created T-1 for Rook" {
		t.Fatalf("%q %v", text, isErr)
	}
	if len(fb.calls) != 1 || fb.calls[0] != "create_task|Parser|d|Rook|" {
		t.Fatalf("calls: %v", fb.calls)
	}
	// continues reaches the backend as the agent wrote it
	rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"create_task","arguments":{"goal":"g","done_when":["d"],"title":"Fix","assignee":"Rook","continues":"T-85"}}}`)
	if len(fb.calls) != 2 || fb.calls[1] != "create_task|Fix||Rook|T-85" {
		t.Fatalf("calls with continues: %v", fb.calls)
	}
}

func TestWorkerCannotCallLeadTool(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"create_task","arguments":{"goal":"g","done_when":["d"],"title":"x","assignee":"Rook"}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "is not available") {
		t.Fatalf("%q %v", text, isErr)
	}
	if len(fb.calls) != 0 {
		t.Fatalf("the backend should not have been called: %v", fb.calls)
	}
}

func TestBackendErrorBecomesToolError(t *testing.T) {
	fb, ts := setup(t)
	fb.err = errors.New("task T-9 does not exist")
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"gata"}}}`)
	if text, isErr := toolText(t, resp); !isErr || text != "task T-9 does not exist" {
		t.Fatalf("%q %v", text, isErr)
	}
}

func TestNumericTaskArgument(t *testing.T) {
	fb, ts := setup(t)
	rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"accept_task","arguments":{"task":3}}}`)
	if len(fb.calls) != 1 || fb.calls[0] != "accept_task|3|" {
		t.Fatalf("calls: %v", fb.calls)
	}
}

func TestInvalidJSON(t *testing.T) {
	_, ts := setup(t)
	_, resp := rpc(t, ts, "lead", `{not json`)
	if e, ok := resp["error"].(map[string]any); !ok || e["code"].(float64) != -32700 {
		t.Fatalf("JSON invalid: %v", resp)
	}
}

func TestSetupCallerSeesOnlyProposeSetup(t *testing.T) {
	fb, ts := setup(t)
	names := func(token string) []string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			out = append(out, tool.(map[string]any)["name"].(string))
		}
		return out
	}
	if got := names("setup"); len(got) != 1 || got[0] != "propose_setup" {
		t.Fatalf("tools for setup: %v", got)
	}
	for _, n := range names("lead") {
		if n == "propose_setup" {
			t.Fatal("the lead must not see propose_setup")
		}
	}
	_, resp := rpc(t, ts, "setup", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"propose_setup","arguments":{"name":"Shop","agents":[]}}}`)
	if _, isErr := toolText(t, resp); isErr || len(fb.calls) != 1 || !strings.HasPrefix(fb.calls[0], `propose_setup|s1|{`) {
		t.Fatalf("call: %v %v", resp, fb.calls)
	}
	// a lead cannot call propose_setup
	_, resp = rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"propose_setup","arguments":{}}}`)
	if _, isErr := toolText(t, resp); !isErr {
		t.Fatal("the lead should not be able to call propose_setup")
	}
}

func TestDraftCallerSeesOnlyProposeAgent(t *testing.T) {
	tools := toolsFor(Caller{DraftID: "d1"})
	if len(tools) != 1 || tools[0].Name != "propose_agent" {
		t.Fatalf("draft tools = %+v", tools)
	}
	if allowed(Caller{AgentID: 1, HasParent: true}, "propose_agent") {
		t.Fatal("a team agent does not have propose_agent")
	}
}

func TestToolsForMapRun(t *testing.T) {
	tools := toolsFor(Caller{ProjectID: 1, MapRunID: "m1"})
	if len(tools) != 2 || tools[0].Name != "save_diagram" || tools[1].Name != "delete_diagram" {
		t.Fatalf("map tools = %+v", tools)
	}
	lead := Caller{ProjectID: 1, AgentID: 1, IsLead: true, CanAddAgents: true}
	if allowed(lead, "save_diagram") || allowed(lead, "delete_diagram") {
		t.Fatal("a lead does not have the map tools")
	}
}

func TestSaveDiagramDispatch(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "map", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"save_diagram","arguments":{"key":"overview","title":"Overview","mermaid":"flowchart TD"}}}`)
	if _, isErr := toolText(t, resp); isErr || len(fb.calls) != 1 || !strings.HasPrefix(fb.calls[0], `save_diagram|m1|{`) {
		t.Fatalf("save: %v %v", resp, fb.calls)
	}
	_, resp = rpc(t, ts, "map", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"delete_diagram","arguments":{"key":"old"}}}`)
	if _, isErr := toolText(t, resp); isErr || fb.calls[1] != "delete_diagram|m1|old" {
		t.Fatalf("delete: %v %v", resp, fb.calls)
	}
	_, resp = rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"save_diagram","arguments":{}}}`)
	if _, isErr := toolText(t, resp); !isErr {
		t.Fatal("the lead should not be able to call save_diagram")
	}
}

func TestStageTools(t *testing.T) {
	_, ts := setup(t)
	names := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			out = append(out, tool.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if got := names("stagework"); got != "report_done,tick_left_for_user,comment_task,need_command,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("work: %s", got)
	}
	if got := names("stagecheck"); got != "report_done,review_approve,review_reject,tick_left_for_user,comment_task,need_command,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("check: %s", got)
	}
}

// in a project with stages, assignee is optional at create_task
func TestCreateTaskSchemaWithStages(t *testing.T) {
	_, ts := setup(t)
	required := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		for _, tool := range result(t, resp)["tools"].([]any) {
			m := tool.(map[string]any)
			if m["name"] == "create_task" {
				b, _ := json.Marshal(m["inputSchema"].(map[string]any)["required"])
				return string(b)
			}
		}
		return ""
	}
	// one schema with and without stages: Claude Code keeps a tool's schema for the whole session (--resume),
	// so a stage column added later must not need a different schema
	if got := required("lead"); got != `["title","goal","done_when"]` {
		t.Fatalf("without stages: %s", got)
	}
	if got := required("stagelead"); got != `["title","goal","done_when"]` {
		t.Fatalf("with stages: %s", got)
	}
	schemaOf := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`)
		for _, tool := range result(t, resp)["tools"].([]any) {
			if m := tool.(map[string]any); m["name"] == "create_task" {
				b, _ := json.Marshal(m)
				return string(b)
			}
		}
		return ""
	}
	if a, b := schemaOf("lead"), schemaOf("stagelead"); a != b || !strings.Contains(a, `"stage"`) {
		t.Fatalf("create_task differs with stages:\n%s\n%s", a, b)
	}
	// both variants have the optional continues argument
	for _, token := range []string{"lead", "stagelead"} {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
		found := false
		for _, tool := range result(t, resp)["tools"].([]any) {
			m := tool.(map[string]any)
			if m["name"] != "create_task" {
				continue
			}
			props := m["inputSchema"].(map[string]any)["properties"].(map[string]any)
			c, ok := props["continues"].(map[string]any)
			found = ok && c["description"] == "Optional: the task this continues (e.g. T-85), so it is grouped with it on the board"
		}
		if !found {
			t.Fatalf("%s: create_task without continues", token)
		}
	}
}

func TestAskUserTool(t *testing.T) {
	fb, ts := setup(t)
	for _, token := range []string{"worker", "lead", "solo"} {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		found := false
		for _, tool := range result(t, resp)["tools"].([]any) {
			if tool.(map[string]any)["name"] == "ask_user" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: ask_user is missing", token)
		}
	}
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ask_user","arguments":{"question":"Q?","options":["a","b",3]}}}`)
	if _, isErr := toolText(t, resp); isErr || len(fb.calls) != 1 || fb.calls[0] != "ask_user|Q?|a,b" {
		t.Fatalf("call: %v %v", resp, fb.calls)
	}
	_, resp = rpc(t, ts, "setup", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ask_user","arguments":{"question":"Q?"}}}`)
	if _, isErr := toolText(t, resp); !isErr {
		t.Fatal("setup is not allowed ask_user")
	}
}

func TestAddAgentTools(t *testing.T) {
	_, ts := setup(t)
	names := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			out = append(out, tool.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if got := names("leadadd"); got != "create_task,list_tasks,accept_task,send_back,add_agent,remove_agent,list_recurring,create_recurring,update_recurring,delete_recurring,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("leadadd: %s", got)
	}
	// root without a team: create_task + list_tasks so it can give work to the new agent, without accept/send_back
	if got := names("rootsolo"); got != "create_task,list_tasks,add_agent,remove_agent,list_recurring,create_recurring,update_recurring,delete_recurring,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("rootsolo: %s", got)
	}
	for _, token := range []string{"worker", "sublead", "setup"} {
		if got := names(token); strings.Contains(got, "add_agent") {
			t.Fatalf("%s is not allowed add_agent: %s", token, got)
		}
	}
}

func TestCallAddAgent(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "leadadd", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_agent","arguments":{"name":"Quinn","role":"QA","model":"haiku","tools":["write","git"],"reason":"tests"}}}`)
	if _, isErr := toolText(t, resp); isErr || fb.calls[0] != "add_agent|Quinn|QA|haiku|[write git]|true|tests" {
		t.Fatalf("%v %v", resp, fb.calls)
	}
	// without tools: ToolsSet false (the backend chooses the default)
	rpc(t, ts, "rootsolo", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"add_agent","arguments":{"name":"Ivo","role":"Dev","reason":"x"}}}`)
	if fb.calls[1] != "add_agent|Ivo|Dev||[]|false|x" {
		t.Fatalf("%v", fb.calls)
	}
	rpc(t, ts, "leadadd", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"remove_agent","arguments":{"name":"Quinn"}}}`)
	if fb.calls[2] != "remove_agent|Quinn" {
		t.Fatalf("%v", fb.calls)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"add_agent","arguments":{"name":"X"}}}`)
	if _, isErr := toolText(t, resp); !isErr || len(fb.calls) != 3 {
		t.Fatal("a worker cannot call add_agent")
	}
}

func TestLinkedProjectTools(t *testing.T) {
	_, ts := setup(t)
	names := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			out = append(out, tool.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if got := names("linkedworker"); got != "report_done,list_linked_projects,ask_project,tick_left_for_user,comment_task,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("linkedworker: %s", got)
	}
	if got := names("linkedlead"); got != "create_task,list_tasks,accept_task,send_back,add_agent,remove_agent,list_recurring,create_recurring,update_recurring,delete_recurring,list_linked_projects,ask_project,reply_to_project,request_project_work,start_task,take_task,ask_user,attach_files,install_mcp,propose_mod,list_hooks,create_hook,update_hook,delete_hook,remember,recall,search_memory,forget" {
		t.Fatalf("linkedlead: %s", got)
	}
	// root in a run on a task coming from another project: report_done even without a boss
	if got := names("rootfromreq"); !strings.Contains(got, "report_done") || strings.Contains(got, "ask_project") {
		t.Fatalf("rootfromreq: %s", got)
	}
	for _, token := range []string{"lead", "worker", "setup"} {
		if got := names(token); strings.Contains(got, "ask_project") {
			t.Fatalf("%s without links does not have ask_project: %s", token, got)
		}
	}
}

func TestCallLinkedProjectTools(t *testing.T) {
	fb, ts := setup(t)
	calls := []string{
		`{"name":"list_linked_projects","arguments":{}}`,
		`{"name":"ask_project","arguments":{"project":"Backend","question":"Which format?"}}`,
		`{"name":"reply_to_project","arguments":{"request":"Q-7","answer":"JSON"}}`,
		`{"name":"request_project_work","arguments":{"project":"Backend","title":"Add /export","description":"CSV"}}`,
	}
	for i, c := range calls {
		_, resp := rpc(t, ts, "linkedlead", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, i+3, c))
		if _, isErr := toolText(t, resp); isErr {
			t.Fatalf("%s: %v", c, resp)
		}
	}
	want := "list_linked_projects,ask_project|Backend|Which format?,reply_to_project|Q-7|JSON,request_project_work|Backend|Add /export|CSV"
	if got := strings.Join(fb.calls, ","); got != want {
		t.Fatalf("%s", got)
	}
	// a worker cannot request work and does not answer on behalf of the project
	for _, c := range calls[2:] {
		_, resp := rpc(t, ts, "linkedworker", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":`+c+`}`)
		if _, isErr := toolText(t, resp); !isErr {
			t.Fatalf("worker: %s", c)
		}
	}
}

func reportBody(left string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"done","left_for_user":` + left + `}}}`
}

func TestReportDoneLeftForUser(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", reportBody(`["Company name","VAT number"]`))
	text, isErr := toolText(t, resp)
	if isErr || !strings.Contains(text, "items left for the user") {
		t.Fatalf("%q %v", text, isErr)
	}
	if got := fb.calls[len(fb.calls)-1]; got != "leave||Company name;VAT number" {
		t.Fatalf("call = %q", got)
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprint("item ", i))
	}
	before := len(fb.calls)
	_, resp = rpc(t, ts, "worker", reportBody("["+strings.Join(many, ",")+"]"))
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "at most 10") {
		t.Fatalf("%q %v", text, isErr)
	}
	if len(fb.calls) != before {
		t.Fatal("report_done ran although left_for_user was invalid")
	}
	_, resp = rpc(t, ts, "worker", reportBody(`[" "]`))
	if _, isErr := toolText(t, resp); !isErr {
		t.Fatal("empty item accepted")
	}
}

func TestReportDoneFiles(t *testing.T) {
	fb, ts := setup(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"done","files":["docs/a.md","b.png"]}}}`
	_, resp := rpc(t, ts, "worker", body)
	text, isErr := toolText(t, resp)
	if isErr || !strings.Contains(text, "Attached 2 files.") {
		t.Fatalf("%q %v", text, isErr)
	}
	if got := fb.calls[len(fb.calls)-1]; got != "attach||docs/a.md;b.png" {
		t.Fatalf("call = %q", got)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprint("f", i, ".md"))
	}
	before := len(fb.calls)
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"done","files":[`+strings.Join(many, ",")+`]}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "at most 20") {
		t.Fatalf("%q %v", text, isErr)
	}
	if len(fb.calls) != before {
		t.Fatal("report_done ran although files was invalid")
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"done","files":[" "]}}}`)
	if _, isErr := toolText(t, resp); !isErr {
		t.Fatal("empty path accepted")
	}
}

func TestCallTickAndCommentTools(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"tick_left_for_user","arguments":{"task":"T-5","items":[1,"3",2.0,"x"]}}}`)
	if _, isErr := toolText(t, resp); isErr {
		t.Fatal("tick gave an error")
	}
	if got := fb.calls[len(fb.calls)-1]; got != "tick|T-5|[1 3 2]" {
		t.Fatalf("call = %q", got)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"comment_task","arguments":{"task":5,"text":"VAT filled in"}}}`)
	if _, isErr := toolText(t, resp); isErr {
		t.Fatal("comment gave an error")
	}
	if got := fb.calls[len(fb.calls)-1]; got != "comment|5|VAT filled in" {
		t.Fatalf("call = %q", got)
	}
}

func TestProposeLibraryTool(t *testing.T) {
	fb, ts := setup(t)
	names := func(token string) string {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var out []string
		for _, tool := range result(t, resp)["tools"].([]any) {
			out = append(out, tool.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if !strings.Contains(names("writer"), "propose_library_item") {
		t.Fatalf("writer: %s", names("writer"))
	}
	for _, token := range []string{"worker", "lead", "setup"} {
		if strings.Contains(names(token), "propose_library_item") {
			t.Fatalf("%s is not allowed: %s", token, names(token))
		}
	}
	_, resp := rpc(t, ts, "writer", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"propose_library_item","arguments":{"kind":"skill","name":"tone","description":"d","files":["SKILL.md"]}}}`)
	if _, isErr := toolText(t, resp); isErr || len(fb.calls) != 1 || fb.calls[0] != "propose_library_item|skill|tone|SKILL.md" {
		t.Fatalf("%v %v", resp, fb.calls)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"propose_library_item","arguments":{"kind":"skill","name":"tone","description":"d","files":["SKILL.md"]}}}`)
	if _, isErr := toolText(t, resp); !isErr || len(fb.calls) != 1 {
		t.Fatal("a worker without write should have been refused")
	}
}

func TestCallStartTask(t *testing.T) {
	fb, ts := setup(t)
	rpc(t, ts, "solo", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"start_task","arguments":{"goal":"g","done_when":["d"],"title":"Fix","description":"d","continues":"T-2"}}}`)
	if len(fb.calls) != 1 || fb.calls[0] != "start_task|Fix|d|T-2" {
		t.Fatalf("%v", fb.calls)
	}
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"start_task","arguments":{"goal":"g","done_when":["d"],"title":"x"}}}`)
	if raw, _ := json.Marshal(resp); !strings.Contains(string(raw), "not available") {
		t.Fatalf("worker on a task: %s", raw)
	}
}

func reportArgs(extra string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report_done","arguments":{"outcome":"o","summary":"done",` + extra + `}}}`
}

func TestReportDoneDecisionsAndSteps(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", reportArgs(`"decisions":[{"question":"Open a follow-up?","options":["Yes","No"]},{"question":"Which?","options":["A","B","C"],"multi":true}],"user_steps":["Set .env","Restart"]`))
	text, isErr := toolText(t, resp)
	if isErr || !strings.Contains(text, "2 decisions waiting for the user.") || !strings.Contains(text, "2 steps left for the user.") {
		t.Fatalf("%q %v", text, isErr)
	}
	want := []string{"report_done||done", "steps||Set .env;Restart", "decisions||Open a follow-up??Yes/No?false;Which??A/B/C?true"}
	if got := strings.Join(fb.calls[len(fb.calls)-3:], " | "); got != strings.Join(want, " | ") {
		t.Fatalf("order = %q", got)
	}
}

func TestReportDoneDecisionsInvalid(t *testing.T) {
	long := strings.Repeat("x", 121)
	six := strings.TrimSuffix(strings.Repeat(`{"question":"Q?","options":["a","b"]},`, 6), ",")
	steps11 := strings.TrimSuffix(strings.Repeat(`"s",`, 11), ",")
	cases := map[string]struct{ args, want string }{
		"6 questions":    {`"decisions":[` + six + `]`, "at most 5"},
		"one option":     {`"decisions":[{"question":"Q?","options":["a"]}]`, "2-5"},
		"6 options":      {`"decisions":[{"question":"Q?","options":["a","b","c","d","e","f"]}]`, "2-5"},
		"long option":    {`"decisions":[{"question":"Q?","options":["a","` + long + `"]}]`, "1-120"},
		"empty question": {`"decisions":[{"question":" ","options":["a","b"]}]`, "1-300"},
		"long question":  {`"decisions":[{"question":"` + strings.Repeat("q", 301) + `","options":["a","b"]}]`, "1-300"},
		"11 steps":       {`"user_steps":[` + steps11 + `]`, "at most 10"},
		"empty step":     {`"user_steps":[" "]`, "1-300"},
		"long step":      {`"user_steps":["` + strings.Repeat("s", 301) + `"]`, "1-300"},
	}
	for name, c := range cases {
		fb, ts := setup(t)
		_, resp := rpc(t, ts, "worker", reportArgs(c.args))
		text, isErr := toolText(t, resp)
		if !isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: %q %v", name, text, isErr)
		}
		if len(fb.calls) != 0 {
			t.Errorf("%s: report_done ran although it was invalid: %v", name, fb.calls)
		}
	}
}

func TestRecurringTools(t *testing.T) {
	fb, ts := setup(t)
	for _, token := range []string{"worker", "sublead", "reviewer", "setup", "stagework"} {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		raw, _ := json.Marshal(resp)
		if strings.Contains(string(raw), "_recurring") {
			t.Fatalf("%s must not get recurring tools", token)
		}
	}
	calls := []string{
		`{"name":"list_recurring","arguments":{}}`,
		`{"name":"create_recurring","arguments":{"title":"Tests","description":"run","assignee":"Rook","schedule":{"kind":"weekly","at":"09:00","weekdays":["mon","fri"]},"auto_accept":true}}`,
		`{"name":"create_recurring","arguments":{"title":"Ping","schedule":{"kind":"every_hours","every_hours":"3"}}}`,
		`{"name":"update_recurring","arguments":{"id":"R-3","enabled":false}}`,
		`{"name":"update_recurring","arguments":{"id":3,"title":"New","schedule":{"kind":"every_hours","every_hours":2},"auto_accept":false}}`,
		`{"name":"delete_recurring","arguments":{"id":"R-3"}}`,
		`{"name":"update_recurring","arguments":{"id":"R-4","title":null,"description":null,"assignee":null,"schedule":null,"auto_accept":null,"enabled":true}}`,
	}
	for i, call := range calls {
		_, resp := rpc(t, ts, "leadadd", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, i+2, call))
		if text, isErr := toolText(t, resp); isErr {
			t.Fatalf("%s: %s", call, text)
		}
	}
	want := []string{
		"list_recurring",
		"create_recurring|Tests|run|Rook|weekly|0|09:00|mon,fri|true",
		"create_recurring|Ping|||every_hours|3|||false",
		"update_recurring|R-3|-|-|-|-|-|false",
		"update_recurring|3|New|-|-|every_hours/2|false|-",
		"delete_recurring|R-3",
		"update_recurring|R-4|-|-|-|-|-|true", // null = the field does not change
	}
	if strings.Join(fb.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(fb.calls, "\n"))
	}
}

func TestHookTools(t *testing.T) {
	fb, ts := setup(t)
	// every agent of the project gets them; the special runs do not
	for token, want := range map[string]bool{"worker": true, "leadadd": true, "reviewer": true, "setup": false, "brainstorm": false} {
		_, resp := rpc(t, ts, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		raw, _ := json.Marshal(resp)
		if got := strings.Contains(string(raw), "create_hook"); got != want {
			t.Fatalf("%s: create_hook listed = %v", token, got)
		}
	}
	calls := []string{
		`{"name":"list_hooks","arguments":{}}`,
		`{"name":"create_hook","arguments":{"name":"Lint","event":"PostToolUse","matcher":"Edit|Write","action":"command","text":"npm run lint"}}`,
		`{"name":"update_hook","arguments":{"id":3,"to":"Review","enabled":false,"name":null}}`,
		`{"name":"delete_hook","arguments":{"id":"H-3"}}`,
	}
	for i, call := range calls {
		_, resp := rpc(t, ts, "worker", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, i+2, call))
		if text, isErr := toolText(t, resp); isErr {
			t.Fatalf("%s: %s", call, text)
		}
	}
	want := []string{"list_hooks", "create_hook|Lint|PostToolUse|command|npm run lint|-|Edit|Write", "update_hook|3|-|Review|false", "delete_hook|H-3"}
	want[1] = "create_hook|Lint|PostToolUse|command|npm run lint|-|Edit|Write"
	if strings.Join(fb.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(fb.calls, "\n"))
	}
}

// create_task / start_task need goal and done_when (the user's summary); the error names the missing field
func TestCreateTaskRequiresBrief(t *testing.T) {
	fb, ts := setup(t)
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"P","assignee":"Rook","done_when":["x"]}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"start_task","arguments":{"title":"P","done_when":["x"]}}}`,
	} {
		token := "lead"
		if strings.Contains(body, "start_task") {
			token = "solo"
		}
		_, resp := rpc(t, ts, token, body)
		if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "goal") {
			t.Fatalf("%q %v", text, isErr)
		}
	}
	_, resp := rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"P","assignee":"Rook","goal":"g"}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "done_when") {
		t.Fatalf("no done_when: %q %v", text, isErr)
	}
	if len(fb.calls) != 0 {
		t.Fatalf("the backend should not have been called: %v", fb.calls)
	}
	rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"P","assignee":"Rook","goal":" Save the lead ","done_when":["a"," ","b"]}}}`)
	if fb.lastBrief.Goal != "Save the lead" || strings.Join(fb.lastBrief.DoneWhen, ";") != "a;b" {
		t.Fatalf("brief: %+v", fb.lastBrief)
	}
	rpc(t, ts, "solo", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"start_task","arguments":{"title":"P","goal":"G2","done_when":["c"]}}}`)
	if fb.lastBrief.Goal != "G2" || strings.Join(fb.lastBrief.DoneWhen, ";") != "c" {
		t.Fatalf("start brief: %+v", fb.lastBrief)
	}
}

// report_done needs outcome; verified / not_done / met reach the backend
func TestReportDoneSummaryFields(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"long"}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "outcome") {
		t.Fatalf("%q %v", text, isErr)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"long","outcome":"Saved","verified":["tinker"],"not_done":["HTTP POST"],"met":[2,1]}}}`)
	if _, isErr := toolText(t, resp); isErr {
		t.Fatalf("%v", resp)
	}
	r := fb.lastReport
	if r.Summary != "long" || r.Outcome != "Saved" || strings.Join(r.Verified, ";") != "tinker" || strings.Join(r.NotDone, ";") != "HTTP POST" || fmt.Sprint(r.Met) != "[2 1]" {
		t.Fatalf("report: %+v", r)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"s","outcome":"two\nlines"}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "outcome") {
		t.Fatalf("newline: %q %v", text, isErr)
	}
}

// a list field sent in another shape is refused with a clear message, never dropped silently
func TestSummaryListsMustBeArrays(t *testing.T) {
	fb, ts := setup(t)
	cases := []struct{ token, args, field string }{
		{"lead", `{"name":"create_task","arguments":{"title":"P","assignee":"Rook","goal":"g","done_when":"a"}}`, "done_when must be an array of strings"},
		{"lead", `{"name":"create_task","arguments":{"title":"P","assignee":"Rook","goal":"g","done_when":"[\"a\"]"}}`, "done_when must be an array of strings"},
		{"lead", `{"name":"create_task","arguments":{"title":"P","assignee":"Rook","goal":"g","done_when":["a",3]}}`, "done_when must be an array of strings"},
		{"worker", `{"name":"report_done","arguments":{"summary":"s","outcome":"o","verified":"ran tinker"}}`, "verified must be an array of strings"},
		{"worker", `{"name":"report_done","arguments":{"summary":"s","outcome":"o","not_done":{"a":1}}}`, "not_done must be an array of strings"},
		{"worker", `{"name":"report_done","arguments":{"summary":"s","outcome":"o","met":[1.7]}}`, "met must be an array of whole numbers"},
		{"worker", `{"name":"report_done","arguments":{"summary":"s","outcome":"o","met":"1,2"}}`, "met must be an array of whole numbers"},
	}
	for i, c := range cases {
		_, resp := rpc(t, ts, c.token, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, i+1, c.args))
		if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, c.field) {
			t.Fatalf("case %d: %q %v", i, text, isErr)
		}
	}
	_, resp := rpc(t, ts, "lead", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"P","assignee":"Rook","done_when":"a"}}}`)
	if text, _ := toolText(t, resp); !strings.Contains(text, "goal is required") || !strings.Contains(text, "done_when must be an array") {
		t.Fatalf("both problems at once: %q", text)
	}
	if len(fb.calls) != 0 {
		t.Fatalf("the backend should not have been called: %v", fb.calls)
	}
	// still accepted: met as numeric strings, missing optional lists, null
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"s","outcome":"o","met":["2"],"verified":null}}}`)
	if _, isErr := toolText(t, resp); isErr || fmt.Sprint(fb.lastReport.Met) != "[2]" {
		t.Fatalf("%v %+v", resp, fb.lastReport)
	}
}

func TestToolsForNotesRun(t *testing.T) {
	var names []string
	for _, tl := range toolsFor(Caller{ProjectID: 1, NotesRunID: "n1"}) {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "remember,recall,search_memory,forget" {
		t.Fatalf("notes tools = %v", names)
	}
}

// report_done's how_it_works: a valid one reaches the backend cleaned; wrong shapes, too many parts and long fields
// are refused with every problem in one answer, and the backend is not called
func TestReportDoneHowItWorks(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"s","outcome":"o","how_it_works":{"flow":" Cart totals the lines. ","parts":[{"name":"Cart::total","file":"src/Cart.php","role":"sums the lines"},{"name":"tax()","role":"adds VAT"}]}}}}`)
	if _, isErr := toolText(t, resp); isErr {
		t.Fatalf("%v", resp)
	}
	h := fb.lastReport.HowItWorks
	if h == nil || h.Flow != "Cart totals the lines." || len(h.Parts) != 2 || h.Parts[0].File != "src/Cart.php" || h.Parts[1].Name != "tax()" || h.Parts[1].File != "" {
		t.Fatalf("how: %+v", h)
	}
	_, resp = rpc(t, ts, "worker", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"s","outcome":"o"}}}`)
	if _, isErr := toolText(t, resp); isErr || fb.lastReport.HowItWorks != nil {
		t.Fatalf("missing = nil: %v %+v", resp, fb.lastReport.HowItWorks)
	}
	calls := len(fb.calls)

	part := `{"name":"f","role":"r"}`
	many := strings.TrimSuffix(strings.Repeat(part+",", 13), ",")
	cases := []struct {
		how  string
		want []string
	}{
		{`"flow and parts"`, []string{"how_it_works must be an object"}},
		{`[]`, []string{"how_it_works must be an object"}},
		{`{"flow":3,"parts":{"a":1}}`, []string{"how_it_works.flow must be a string", "how_it_works.parts must be an array"}},
		{`{"flow":"f","parts":["Cart"]}`, []string{"how_it_works.parts[1] must be an object"}},
		{`{"flow":"f","parts":[{"name":1,"role":["r"]}]}`, []string{"parts[1].name must be a string", "parts[1].role must be a string"}},
		{`{"flow":"f","parts":[` + part + `],"extra":1}`, []string{"how_it_works.extra is not a known field"}},
		{`{"flow":"","parts":[]}`, []string{"how_it_works.flow is required", "how_it_works.parts is required"}},
		{`{"flow":"f","parts":[` + many + `]}`, []string{"parts has 13 items; the limit is 12"}},
		{`{"flow":"` + strings.Repeat("a", 601) + `","parts":[{"name":"` + strings.Repeat("n", 81) + `","file":"` + strings.Repeat("p", 201) + `","role":"` + strings.Repeat("r", 161) + `"}]}`,
			[]string{"flow is 601 characters", "parts[1].name is 81 characters", "parts[1].file is 201 characters", "parts[1].role is 161 characters"}},
		{`{"flow":"f","parts":[{"name":"a\nb","role":""}]}`, []string{"parts[1].name must be one line", "parts[1].role is required"}},
	}
	for i, c := range cases {
		_, resp := rpc(t, ts, "worker", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"report_done","arguments":{"summary":"s","outcome":"o","how_it_works":%s}}}`, i+10, c.how))
		text, isErr := toolText(t, resp)
		if !isErr {
			t.Fatalf("case %d accepted", i)
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Fatalf("case %d: missing %q in %q", i, w, text)
			}
		}
	}
	if len(fb.calls) != calls {
		t.Fatalf("the backend should not have been called: %v", fb.calls[calls:])
	}
}

// report_done keeps one schema for every caller, with how_it_works in it
func TestReportDoneSchemaHasHowItWorks(t *testing.T) {
	props := reportTool.InputSchema["properties"].(map[string]any)
	how, ok := props["how_it_works"].(map[string]any)
	if !ok || how["type"] != "object" {
		t.Fatalf("how_it_works: %v", props["how_it_works"])
	}
}

// a root on a task reports it with report_done (to the user's Review); take_task only in runs without a task
func TestRootTaskToolsHaveReport(t *testing.T) {
	names := func(c Caller) string {
		var out []string
		for _, tl := range toolsFor(c) {
			out = append(out, tl.Name)
		}
		return "," + strings.Join(out, ",") + ","
	}
	onTask := names(Caller{ProjectID: 1, AgentID: 1, TaskID: 9, IsRoot: true, CanAddAgents: true})
	if !strings.Contains(onTask, ",report_done,") || strings.Contains(onTask, ",take_task,") {
		t.Fatalf("root on a task: %s", onTask)
	}
	chat := names(Caller{ProjectID: 1, AgentID: 1, IsRoot: true, CanAddAgents: true})
	if strings.Contains(chat, ",report_done,") || !strings.Contains(chat, ",take_task,") {
		t.Fatalf("root in chat: %s", chat)
	}
}

// AssistantTool records what the assistant's tools received
func (f *fakeBackend) AssistantTool(c Caller, name string, args map[string]any) (string, error) {
	b, _ := json.Marshal(args)
	f.calls = append(f.calls, "assistant|"+c.AssistantRunID+"|"+name+"|"+string(b))
	return "ok", nil
}

func TestAssistantToolsOnly(t *testing.T) {
	var names []string
	for _, tl := range toolsFor(Caller{AssistantRunID: "r"}) {
		names = append(names, tl.Name)
	}
	want := "get_overview,get_project,api_get,read_help,search_help,read_app_log,open_page,draft_bug_report," +
		"update_project,add_agent,update_agent,remove_agent,set_library_item,create_task,start_team,stop_team," +
		"set_stages,create_recurring,update_recurring,delete_recurring,add_folder,update_folder,remove_folder,install_mcp,install_skill"
	if strings.Join(names, ",") != want {
		t.Fatalf("assistant tools = %v", names)
	}
	// its create_task is its own (answered by AssistantTool), and it has none of the agents' team tools
	for _, team := range []string{"report_done", "ask_user", "start_task", "remember"} {
		if allowed(Caller{AssistantRunID: "r"}, team) {
			t.Fatalf("the assistant has the team tool %s", team)
		}
	}
	if allowed(Caller{AgentID: 1, IsLead: true}, "api_get") {
		t.Fatal("a lead does not have the assistant's tools")
	}
}

func TestAssistantDispatch(t *testing.T) {
	fb, ts := setup(t)
	calls := map[string]string{
		"get_overview":     `{}`,
		"get_project":      `{"project":"Acme"}`,
		"api_get":          `{"path":"/api/projects"}`,
		"read_help":        `{"topic":"tasks"}`,
		"search_help":      `{"query":"hooks"}`,
		"read_app_log":     `{"lines":50}`,
		"open_page":        `{"route":"#/library"}`,
		"draft_bug_report": `{"body":"b","include_log":true,"title":"t"}`,
	}
	i := 0
	for name, args := range calls {
		i++
		_, resp := rpc(t, ts, "assistant", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"%s","arguments":%s}}`, i, name, args))
		if _, isErr := toolText(t, resp); isErr {
			t.Fatalf("%s: %v", name, resp)
		}
		got := fb.calls[len(fb.calls)-1]
		if got != "assistant|a1|"+name+"|"+args {
			t.Fatalf("%s: backend got %q", name, got)
		}
	}
	// a backend that is not an AssistantBackend answers an error
	plain := struct{ Backend }{fb}
	mux := http.NewServeMux()
	mux.Handle("POST /mcp/{token}", NewServer(plain))
	ts2 := httptest.NewServer(mux)
	defer ts2.Close()
	_, resp := rpc(t, ts2, "assistant", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_overview","arguments":{}}}`)
	if text, isErr := toolText(t, resp); !isErr || !strings.Contains(text, "not available") {
		t.Fatalf("plain backend: %q %v", text, isErr)
	}
}

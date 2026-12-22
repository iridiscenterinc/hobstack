package mcp

import (
	"strings"
	"testing"
)

func TestNeedCommandOnlyOnTask(t *testing.T) {
	if !allowed(Caller{HasParent: true, TaskID: 3}, "need_command") || !allowed(Caller{IsRoot: true, IsLead: true, TaskID: 3}, "need_command") {
		t.Fatal("an agent on a task has need_command")
	}
	for _, c := range []Caller{{HasParent: true}, {IsLead: true, CanAddAgents: true}, {BrainstormCardID: 1}, {DraftID: "d"}} {
		if allowed(c, "need_command") {
			t.Errorf("%+v: has need_command", c)
		}
	}
}

func TestCallNeedCommand(t *testing.T) {
	f, ts := setup(t)
	f.callers["w"] = Caller{ProjectID: 1, AgentID: 2, TaskID: 5, HasParent: true}
	_, resp := rpc(t, ts, "w", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"need_command","arguments":{"command":"docker compose up","why":"the db"}}}`)
	if text, isErr := toolText(t, resp); isErr || text != "need|docker compose up|the db" {
		t.Fatalf("%q %v", text, isErr)
	}
	if !strings.Contains(needCommandTool.Description, "end your run without report_done") {
		t.Fatal(needCommandTool.Description)
	}
}

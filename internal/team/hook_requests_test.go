package team

import (
	"errors"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

func openHookRequests(t *testing.T, f *fixture) []store.HookRequest {
	t.Helper()
	list, err := f.st.ListOpenHookRequests(f.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestCommandHookGoesToApproval(t *testing.T) {
	f := setup(t)
	autonomous(t, f) // Full autonomy does not skip the approval
	c := chatCaller(f, f.rook)
	text, err := f.tm.CreateHookFor(c, hookFields("Lint", "PostToolUse", "command", "npm run lint"))
	if err != nil || !strings.HasPrefix(text, "Sent to the user for approval in Needs you:") || !strings.Contains(text, "npm run lint") ||
		!strings.Contains(text, "not active until they approve") {
		t.Fatalf("%q %v", text, err)
	}
	if list, _ := f.st.ListHooks(f.p.ID); len(list) != 0 {
		t.Fatalf("not active yet: %+v", list)
	}
	reqs := openHookRequests(t, f)
	if len(reqs) != 1 || reqs[0].AgentID != f.rook.ID || reqs[0].Hook.Text != "npm run lint" || reqs[0].Hook.ID != 0 {
		t.Fatalf("%+v", reqs)
	}

	// approve: the rule exists, made by the agent; the agent is told and the pages refresh
	events, cancel := f.tm.hub.Subscribe(f.p.ID)
	defer cancel()
	h, err := f.tm.ApproveHookRequest(reqs[0].ID)
	if err != nil || h.ID == 0 || h.CreatedBy == nil || *h.CreatedBy != f.rook.ID || !h.Enabled {
		t.Fatalf("%+v %v", h, err)
	}
	if got, _ := f.st.ListHooks(f.p.ID); len(got) != 1 || got[0].Text != "npm run lint" {
		t.Fatalf("%+v", got)
	}
	sawHooks := false
	for len(events) > 0 {
		if strings.Contains(string(<-events), `"type":"hooks"`) {
			sawHooks = true
		}
	}
	if !sawHooks || len(openHookRequests(t, f)) != 0 {
		t.Fatal("hooks event / request still open")
	}
	if !lastNoteHas(t, f, f.rook.ID, `approved your hook "Lint"`) {
		t.Fatal("no note to the agent")
	}
	if _, err := f.tm.ApproveHookRequest(reqs[0].ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second approve: %v", err)
	}
}

func lastNoteHas(t *testing.T, f *fixture, agentID int64, part string) bool {
	t.Helper()
	msgs, err := f.st.ListMessages(agentID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if strings.Contains(m.Text, part) {
			return true
		}
	}
	return false
}

func TestHookRequestDecline(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	f.tm.CreateHookFor(c, hookFields("Lint", "Stop", "command", "make lint"))
	reqs := openHookRequests(t, f)
	if err := f.tm.DeclineHookRequest(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.st.ListHooks(f.p.ID); len(list) != 0 || len(openHookRequests(t, f)) != 0 {
		t.Fatal("declined must create nothing")
	}
	if !lastNoteHas(t, f, f.rook.ID, `declined your hook "Lint"`) {
		t.Fatal("no note to the agent")
	}
	if err := f.tm.DeclineHookRequest(reqs[0].ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("%v", err)
	}
}

func TestHookUpdateApprovalRules(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	user := store.Hook{ProjectID: f.p.ID, Name: "Lint", Event: "PostToolUse", Action: "command", Text: "npm run lint", Enabled: true}
	instr := store.Hook{ProjectID: f.p.ID, Name: "Note", Event: "task_created", Action: "instruction", Text: "be careful", Enabled: true}
	off := store.Hook{ProjectID: f.p.ID, Name: "Off", Event: "Stop", Action: "command", Text: "make x", Enabled: false}
	for _, h := range []*store.Hook{&user, &instr, &off} {
		if err := f.st.CreateHook(h); err != nil {
			t.Fatal(err)
		}
	}
	id := func(h store.Hook) string { return itoa(h.ID) }

	// direct: rename only, disable, instruction text
	for _, ch := range []struct {
		h  store.Hook
		in mcp.HookFields
	}{
		{user, mcp.HookFields{Name: sp("Linter")}},
		{instr, mcp.HookFields{Text: sp("be very careful")}},
		{user, mcp.HookFields{Enabled: ptrOf(false)}},
	} {
		text, err := f.tm.UpdateHookFor(c, id(ch.h), ch.in)
		if err != nil || strings.Contains(text, "approval") {
			t.Fatalf("%+v: %q %v", ch.in, text, err)
		}
	}
	if len(openHookRequests(t, f)) != 0 {
		t.Fatal("no request expected")
	}
	// the disabled command rule enabled again, and a changed command: both need approval
	for _, in := range []mcp.HookFields{{Enabled: ptrOf(true)}} {
		if text, err := f.tm.UpdateHookFor(c, id(user), in); err != nil || !strings.Contains(text, "approval") {
			t.Fatalf("%q %v", text, err)
		}
	}
	if got, _ := f.st.GetHook(user.ID); got.Enabled {
		t.Fatal("still disabled until approved")
	}
	// a new request for the same rule replaces the agent's open one
	if _, err := f.tm.UpdateHookFor(c, id(user), mcp.HookFields{Enabled: ptrOf(true), Text: sp("npm run lint:fix")}); err != nil {
		t.Fatal(err)
	}
	reqs := openHookRequests(t, f)
	if len(reqs) != 1 || reqs[0].Hook.Text != "npm run lint:fix" || reqs[0].Hook.ID != user.ID {
		t.Fatalf("%+v", reqs)
	}
	// instruction turned into a command, a disabled command rule enabled
	if text, _ := f.tm.UpdateHookFor(c, id(instr), mcp.HookFields{Action: sp("command"), Text: sp("echo hi")}); !strings.Contains(text, "approval") {
		t.Fatal(text)
	}
	if text, _ := f.tm.UpdateHookFor(c, id(off), mcp.HookFields{Enabled: ptrOf(true)}); !strings.Contains(text, "approval") {
		t.Fatal(text)
	}
	if len(openHookRequests(t, f)) != 3 {
		t.Fatalf("%d", len(openHookRequests(t, f)))
	}
	// delete is direct
	if _, err := f.tm.DeleteHookFor(c, id(off)); err != nil {
		t.Fatal(err)
	}
	// approve a change: the stored rule is updated, its author stays
	req := openHookRequests(t, f)[0]
	if _, err := f.tm.ApproveHookRequest(req.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetHook(user.ID)
	if got.Text != "npm run lint:fix" || !got.Enabled || got.CreatedBy != nil || got.Name != "Linter" {
		t.Fatalf("%+v", got)
	}
	// the hook behind a request was deleted meanwhile: 409-style error, the request stays open
	gone := openHookRequests(t, f)[0] // instr
	f.st.DeleteHook(gone.Hook.ID)
	_, err := f.tm.ApproveHookRequest(gone.ID)
	var he *HookRequestError
	if !errors.As(err, &he) || !he.Conflict {
		t.Fatalf("%v", err)
	}
	if len(openHookRequests(t, f)) != 2 {
		t.Fatal("the request stays open until declined")
	}
}

func TestHookRequestLimit(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	for i := 0; i < store.MaxOpenHookRequests; i++ {
		if _, err := f.tm.CreateHookFor(c, hookFields("r"+itoa(int64(i)), "Stop", "command", "ls")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.tm.CreateHookFor(c, hookFields("one more", "Stop", "command", "ls")); !errors.Is(err, store.ErrHookRequestsFull) {
		t.Fatalf("%v", err)
	}
	// an instruction is not limited by it
	if _, err := f.tm.CreateHookFor(c, hookFields("note", "Stop", "instruction", "ls")); err != nil {
		t.Fatal(err)
	}
}

func TestHookColumnsAndEventChange(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	stages, err := f.st.SaveStages(f.p.ID, []store.Stage{{Name: "Done", Kind: store.KindWork, AgentIDs: []int64{f.vera.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	// a stage named like a standard column wins; an unknown name mentions stage:<id>
	if k, err := columnKeyOf("done", stages); err != nil || k != "stage:"+itoa(stages[0].ID) {
		t.Fatalf("%q %v", k, err)
	}
	if _, err := columnKeyOf("nowhere", stages); err == nil || !strings.Contains(err.Error(), "stage:<id>") {
		t.Fatalf("%v", err)
	}
	// changing the event drops the filters the new event does not use
	h := store.Hook{ProjectID: f.p.ID, Name: "g", Event: "before_move", FromCol: "queued", ToCol: "review", Action: "instruction", Text: "x", Enabled: true}
	f.st.CreateHook(&h)
	if _, err := f.tm.UpdateHookFor(c, itoa(h.ID), mcp.HookFields{Event: sp("Stop")}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetHook(h.ID)
	if got.Event != "Stop" || got.FromCol != "" || got.ToCol != "" {
		t.Fatalf("%+v", got)
	}
}

func TestHookRequestStaleAndDedupe(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	user := store.Hook{ProjectID: f.p.ID, Name: "Lint", Event: "PostToolUse", Action: "command", Text: "npm run lint", Enabled: true}
	if err := f.st.CreateHook(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tm.UpdateHookFor(c, itoa(user.ID), mcp.HookFields{Text: sp("npm run lint:fix")}); err != nil {
		t.Fatal(err)
	}
	req := openHookRequests(t, f)[0]
	// the user turns the hook off after the request: approving must not bring the old snapshot back
	cur, _ := f.st.GetHook(user.ID)
	cur.Enabled = false
	f.st.UpdateHook(&cur)
	_, err := f.tm.ApproveHookRequest(req.ID)
	var he *HookRequestError
	if !errors.As(err, &he) || !he.Conflict || !strings.Contains(he.Msg, "changed after the request") {
		t.Fatalf("%v", err)
	}
	if got, _ := f.st.GetHook(user.ID); got.Enabled || got.Text != "npm run lint" {
		t.Fatalf("hook overwritten: %+v", got)
	}
	if len(openHookRequests(t, f)) != 1 {
		t.Fatal("the request stays open")
	}

	// the same agent asking again for a new rule with the same name replaces its open request
	f.tm.CreateHookFor(c, hookFields("Fmt", "Stop", "command", "gofmt -l ."))
	f.tm.CreateHookFor(c, hookFields("fmt", "Stop", "command", "gofmt -w ."))
	n := 0
	for _, r := range openHookRequests(t, f) {
		if r.Hook.ID == 0 {
			n++
			if r.Hook.Text != "gofmt -w ." {
				t.Fatalf("%+v", r)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d create requests", n)
	}
}

func TestDisabledCommandChangesNeedApproval(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	off := store.Hook{ProjectID: f.p.ID, Name: "Off", Event: "Stop", Action: "command", Text: "make x", Enabled: false}
	f.st.CreateHook(&off)
	for _, in := range []mcp.HookFields{{Text: sp("make y")}, {Event: sp("PostToolUse")}} {
		if text, err := f.tm.UpdateHookFor(c, itoa(off.ID), in); err != nil || !strings.Contains(text, "approval") {
			t.Fatalf("%+v: %q %v", in, text, err)
		}
	}
	if text, err := f.tm.UpdateHookFor(c, itoa(off.ID), mcp.HookFields{Name: sp("Renamed")}); err != nil || strings.Contains(text, "approval") {
		t.Fatalf("rename: %q %v", text, err)
	}
	if got, _ := f.st.GetHook(off.ID); got.Text != "make x" || got.Name != "Renamed" {
		t.Fatalf("%+v", got)
	}
}

func TestDeleteAgentClosesItsRequests(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	f.tm.CreateHookFor(c, hookFields("Lint", "Stop", "command", "ls"))
	// a finished task keeps the agent as history (soft delete)
	f.task(t, "Done work", f.rook, store.StatusDone)
	if err := f.st.DeleteAgent(f.rook.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(openHookRequests(t, f)); n != 0 {
		t.Fatalf("%d open", n)
	}
}

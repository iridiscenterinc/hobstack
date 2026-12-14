package team

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

func sp(s string) *string { return &s }

func hookFields(name, event, action, text string) mcp.HookFields {
	return mcp.HookFields{Name: sp(name), Event: sp(event), Action: sp(action), Text: sp(text)}
}

func TestHookToolsNeedChat(t *testing.T) {
	f := setup(t)
	autonomous(t, f) // Full autonomy is not enough
	c := mcp.Caller{ProjectID: f.p.ID, AgentID: f.rook.ID, RunID: "notification"}
	if _, err := f.tm.CreateHookFor(c, hookFields("Lint", "PostToolUse", "command", "npm run lint")); !errors.Is(err, errNotAsked) {
		t.Fatalf("create: %v", err)
	}
	if _, err := f.tm.UpdateHookFor(c, "H-1", mcp.HookFields{Name: sp("x")}); !errors.Is(err, errNotAsked) {
		t.Fatalf("update: %v", err)
	}
	if _, err := f.tm.DeleteHookFor(c, "H-1"); !errors.Is(err, errNotAsked) {
		t.Fatalf("delete: %v", err)
	}
	if text, err := f.tm.ListHooksFor(c); err != nil || text != "No hooks in this project." {
		t.Fatalf("list: %q %v", text, err)
	}
	if list, _ := f.st.ListHooks(f.p.ID); len(list) != 0 {
		t.Fatalf("nothing may be created: %+v", list)
	}
}

func TestHookToolsFromChat(t *testing.T) {
	f := setup(t)
	// a worker (not a lead) can do it
	c := chatCaller(f, f.rook)
	stages, err := f.st.SaveStages(f.p.ID, []store.Stage{{Name: "QA Check", Kind: store.KindCheck, AgentIDs: []int64{f.vera.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := f.tm.hub.Subscribe(f.p.ID)
	defer cancel()

	text, err := f.tm.CreateHookFor(c, hookFields("Lint", "PostToolUse", "instruction", "run npm run lint"))
	if err != nil || !strings.Contains(text, "run npm run lint") || !strings.Contains(text, "Tell the user") {
		t.Fatalf("%q %v", text, err)
	}
	list, _ := f.st.ListHooks(f.p.ID)
	if len(list) != 1 || list[0].CreatedBy == nil || *list[0].CreatedBy != f.rook.ID || !list[0].Enabled {
		t.Fatalf("%+v", list)
	}
	var got bool
	for len(events) > 0 {
		var ev struct{ Type string }
		json.Unmarshal(<-events, &ev)
		got = got || ev.Type == "hooks"
	}
	if !got {
		t.Fatal("the hooks event was not published")
	}

	// column names: a stage by name, a standard one, "any"
	in := hookFields("Gate", "before_move", "instruction", "make test first")
	in.From, in.To = sp("in progress"), sp("qa check")
	text, err = f.tm.CreateHookFor(c, in)
	if err != nil || !strings.Contains(text, "from In progress to QA Check") {
		t.Fatalf("%q %v", text, err)
	}
	list, _ = f.st.ListHooks(f.p.ID)
	if list[1].FromCol != "in_progress" || list[1].ToCol != "stage:"+itoa(stages[0].ID) {
		t.Fatalf("%+v", list[1])
	}
	if !strings.Contains(text, "instruction") {
		t.Fatal(text)
	}
	in = hookFields("Entered", "entered_column", "instruction", "Tell the user")
	in.Column = sp("Done")
	if _, err := f.tm.CreateHookFor(c, in); err != nil {
		t.Fatal(err)
	}

	// validation errors come back
	if _, err := f.tm.CreateHookFor(c, hookFields("X", "Nope", "command", "ls")); err == nil || !strings.Contains(err.Error(), "event") {
		t.Fatalf("%v", err)
	}
	bad := hookFields("X", "before_move", "command", "ls")
	bad.To = sp("Nowhere")
	if _, err := f.tm.CreateHookFor(c, bad); err == nil || !strings.Contains(err.Error(), "not a column") {
		t.Fatalf("%v", err)
	}

	// update merges only the given fields
	text, err = f.tm.UpdateHookFor(c, "H-"+itoa(list[1].ID), mcp.HookFields{To: sp("review"), Enabled: ptrOf(false)})
	if err != nil || !strings.Contains(text, "off") {
		t.Fatalf("%q %v", text, err)
	}
	h, _ := f.st.GetHook(list[1].ID)
	if h.ToCol != "review" || h.FromCol != "in_progress" || h.Text != "make test first" || h.Enabled || h.CreatedBy == nil || *h.CreatedBy != f.rook.ID {
		t.Fatalf("%+v", h)
	}
	if _, err := f.tm.UpdateHookFor(c, itoa(h.ID), mcp.HookFields{}); err == nil {
		t.Fatal("nothing to change")
	}
	if _, err := f.tm.UpdateHookFor(c, "H-9999", mcp.HookFields{Name: sp("x")}); err == nil {
		t.Fatal("unknown id")
	}

	// list shows the rules and who made them
	text, _ = f.tm.ListHooksFor(c)
	if !strings.Contains(text, "created by Rook") || !strings.Contains(text, "npm run lint") {
		t.Fatal(text)
	}

	// a hook of another project is not reachable
	other := store.Project{Name: "Other", Workdir: t.TempDir(), MaxParallel: 1}
	if _, err := f.st.CreateProject(&other); err != nil {
		t.Fatal(err)
	}
	oh := store.Hook{ProjectID: other.ID, Name: "o", Event: "Stop", Action: "command", Text: "ls", Enabled: true}
	f.st.CreateHook(&oh)
	if _, err := f.tm.DeleteHookFor(c, itoa(oh.ID)); err == nil {
		t.Fatal("another project's hook")
	}

	if _, err := f.tm.DeleteHookFor(c, "H-"+itoa(h.ID)); err != nil {
		t.Fatal(err)
	}
	if list, _ = f.st.ListHooks(f.p.ID); len(list) != 2 {
		t.Fatalf("%+v", list)
	}
}

func TestHookToolsLimit(t *testing.T) {
	f := setup(t)
	c := chatCaller(f, f.rook)
	for i := 0; i < store.MaxHooks; i++ {
		h := store.Hook{ProjectID: f.p.ID, Name: "r", Event: "Stop", Action: "command", Text: "ls", Enabled: true}
		if err := f.st.CreateHook(&h); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.tm.CreateHookFor(c, hookFields("One more", "Stop", "instruction", "ls")); !errors.Is(err, store.ErrHooksFull) {
		t.Fatalf("%v", err)
	}
}

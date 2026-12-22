package team

import (
	"strings"
	"testing"

	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// need_command: a task that cannot go on without a blocked command waits for the user, who allows it on the
// task (the Block is lifted only there), in the project, or keeps it blocked.
func TestNeedCommandAllowOnTask(t *testing.T) {
	f := setup(t)
	f.st.SetCommandRules(f.p.ID, []store.CommandRule{{Prefix: "docker", Mode: store.CmdBlock}})
	task := f.task(t, "Start the db", f.rook, store.StatusInProgress)
	c := f.workerCaller(f.rook, task.ID)

	// not on a task / not blocked / no reason
	if _, err := f.tm.NeedCommand(f.workerCaller(f.rook, 0), "docker compose up", "db"); err == nil {
		t.Fatal("chat run accepted")
	}
	if txt, err := f.tm.NeedCommand(c, "go test ./...", "tests"); err != nil || !strings.Contains(txt, "not blocked") {
		t.Fatalf("%q %v", txt, err)
	}
	if _, err := f.tm.NeedCommand(c, "docker compose up", " "); err == nil {
		t.Fatal("empty reason accepted")
	}

	txt, err := f.tm.NeedCommand(c, "docker compose up -d db", "the migrations need the database")
	if err != nil || !strings.Contains(txt, "without report_done") {
		t.Fatalf("%q %v", txt, err)
	}
	reqs, _ := f.st.ListOpenAccessRequests(f.p.ID)
	if len(reqs) != 1 || reqs[0].Kind != store.AccessBlocked || reqs[0].Prefix != "docker" ||
		reqs[0].Detail != "docker compose up -d db" || reqs[0].Reason != "the migrations need the database" || *reqs[0].TaskID != task.ID {
		t.Fatalf("%+v", reqs)
	}
	if ok, _ := f.st.HasOpenAccessRequest(f.rook.ID, task.ID); !ok {
		t.Fatal("the task should wait on the request")
	}
	evs, _ := f.st.ListTaskEvents(task.ID)
	if last := evs[len(evs)-1]; last.Kind != "needs_command" || !strings.Contains(last.Text, `"docker"`) {
		t.Fatalf("%+v", last)
	}

	if err := f.tm.AllowCommandForTask(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.st.UnblockGrants(f.rook.ID, task.ID); len(g) != 1 || g[0] != "docker" {
		t.Fatalf("unblock grants = %v", g)
	}
	if g, _ := f.st.UnblockGrants(f.rook.ID, 0); len(g) != 0 {
		t.Fatalf("chat unblock grants = %v", g)
	}
	pending, _ := f.st.Undelivered(f.rook.ID)
	if len(pending) == 0 || !strings.Contains(pending[len(pending)-1].Text, `"docker" (allowed on T-1 by the user`) {
		t.Fatalf("%+v", pending)
	}
	f.wantStatus(t, task.Number, store.StatusQueued)
	// the project's rule is unchanged
	if rules, _ := f.st.CommandRules(f.p.ID); len(rules) != 1 || rules[0].Mode != store.CmdBlock {
		t.Fatalf("%+v", rules)
	}
}

func TestNeedCommandAllowInProject(t *testing.T) {
	f := setup(t)
	f.rook.Tools = []string{"shell"}
	f.st.UpdateAgent(f.rook)
	f.st.SetCommandRules(0, []store.CommandRule{{Prefix: "docker", Mode: store.CmdBlock}})
	task := f.task(t, "Start the db", f.rook, store.StatusInProgress)
	if _, err := f.tm.NeedCommand(f.workerCaller(f.rook, task.ID), "docker compose up", "db"); err != nil {
		t.Fatal(err)
	}
	reqs, _ := f.st.ListOpenAccessRequests(f.p.ID)
	if err := f.tm.AllowCommandInProject(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	rules, _ := f.tm.EffectiveCommandRules(f.p.ID)
	if mode, _ := prompt.EffectiveMode(rules, "docker compose up"); mode != store.CmdAllow {
		t.Fatalf("mode = %q", mode)
	}
	f.wantStatus(t, task.Number, store.StatusQueued)
}

func TestNeedCommandKeepBlocked(t *testing.T) {
	f := setup(t)
	f.st.SetCommandRules(f.p.ID, []store.CommandRule{{Prefix: "docker", Mode: store.CmdBlock}})
	task := f.task(t, "Start the db", f.rook, store.StatusInProgress)
	f.tm.NeedCommand(f.workerCaller(f.rook, task.ID), "docker compose up", "db")
	reqs, _ := f.st.ListOpenAccessRequests(f.p.ID)
	if err := f.tm.KeepBlocked(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if open, _ := f.st.ListOpenAccessRequests(f.p.ID); len(open) != 0 {
		t.Fatalf("%+v", open)
	}
	pending, _ := f.st.Undelivered(f.rook.ID)
	if len(pending) == 0 || !strings.Contains(pending[len(pending)-1].Text, `keeps "docker" blocked`) {
		t.Fatalf("%+v", pending)
	}
	f.wantStatus(t, task.Number, store.StatusQueued)
	if g, _ := f.st.CommandGrants(f.rook.ID, task.ID); len(g) != 0 {
		t.Fatalf("grants = %v", g)
	}
}

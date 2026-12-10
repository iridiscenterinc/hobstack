package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// needsResp: the part of GET /api/needs the tests read
type needsResp struct {
	Total    int `json:"total"`
	Projects []struct {
		ID           int64             `json:"id"`
		Name         string            `json:"name"`
		Needs        int               `json:"needs"`
		Questions    []json.RawMessage `json:"questions"`
		FillIns      []store.FillIn    `json:"fillIns"`
		WorkRequests []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"workRequests"`
	} `json:"projects"`
}

func (e *env) needs(t *testing.T) (needsResp, string) {
	t.Helper()
	code, raw := e.do(t, "GET", "/api/needs", nil)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	var n needsResp
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatal(err)
	}
	return n, string(raw)
}

func TestNeedsAPI(t *testing.T) {
	e := setup(t)
	a := e.createProject(t, t.TempDir())
	_, raw := e.do(t, "POST", "/api/projects", map[string]any{"name": "Backend", "goal": "API", "workdir": t.TempDir()})
	var b struct{ ID int64 }
	json.Unmarshal(raw, &b)
	e.do(t, "POST", "/api/projects/"+itoa(a.ID)+"/links", map[string]any{"projectId": b.ID})
	lead := e.root(t, a.ID)
	c := mcp.Caller{ProjectID: a.ID, AgentID: lead.ID, IsRoot: true, CanAddAgents: true, HasLinks: true}
	if _, err := e.tm.RequestProjectWork(c, "Backend", "Add /export", "CSV"); err != nil {
		t.Fatal(err)
	}
	n, s := e.needs(t)
	if n.Total != 1 || len(n.Projects) != 1 || n.Projects[0].ID != b.ID || n.Projects[0].Name != "Backend" || n.Projects[0].Needs != 1 {
		t.Fatalf("%s", s)
	}
	p := n.Projects[0]
	if len(p.WorkRequests) != 1 || p.WorkRequests[0].Title != "Add /export" || p.Questions == nil || !strings.Contains(s, `"questions":[]`) {
		t.Fatalf("%s", s)
	}
	if code, raw := e.do(t, "POST", "/api/project-requests/"+itoa(p.WorkRequests[0].ID)+"/approve", nil); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, raw)
	}
	n, s = e.needs(t)
	if n.Total != 0 || !strings.Contains(s, `"projects":[]`) {
		t.Fatalf("after approve: %s", s)
	}
}

// with Full autonomy the steps left to the user do not count (as on the board and in "N need you")
func TestNeedsAutonomyHidesSteps(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	w := e.addWorker(t, p.ID, "Canvas")
	task := store.Task{ProjectID: p.ID, Title: "Check", AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddTodos(task.ID, []string{"Look at the page on a phone"}, "step"); err != nil {
		t.Fatal(err)
	}
	n, s := e.needs(t)
	if n.Total != 1 || len(n.Projects) != 1 || len(n.Projects[0].FillIns) != 1 {
		t.Fatalf("%s", s)
	}
	pr, err := e.st.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	pr.Autonomy = true
	if err := e.st.UpdateProject(pr); err != nil {
		t.Fatal(err)
	}
	if n, s = e.needs(t); n.Total != 0 || len(n.Projects) != 0 {
		t.Fatalf("with autonomy: %s", s)
	}
}

// a failed Claude account counts as one item, with its name and error
func TestNeedsAccountError(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	id := e.addAccount(t, "Work", "sk-ant-oat01-token-1234")
	if _, err := e.st.SetProjectAccount(p.ID, &id, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetAccountCheck(id, "401 invalid token"); err != nil {
		t.Fatal(err)
	}
	n, s := e.needs(t)
	if n.Total != 1 || len(n.Projects) != 1 || n.Projects[0].Needs != 1 ||
		!strings.Contains(s, `"accountName":"Work"`) || !strings.Contains(s, `"accountError":"401 invalid token"`) {
		t.Fatalf("%s", s)
	}
}

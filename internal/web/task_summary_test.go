package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// the board's New task form: Done when is optional, one item per line (multipart) or a list (JSON)
func TestCreateUserTaskDoneWhen(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	w := e.addWorker(t, p.ID, "Beacon")
	path := "/api/projects/" + itoa(p.ID) + "/tasks"

	code, raw := e.do(t, "POST", path, map[string]any{"title": "A", "assigneeId": w.ID, "doneWhen": []string{"a", " ", "b"}})
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, raw)
	}
	var task store.Task
	json.Unmarshal(raw, &task)
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	var got struct {
		Task store.Task `json:"task"`
	}
	json.Unmarshal(raw, &got)
	if !reflect.DeepEqual(got.Task.DoneWhen, []string{"a", "b"}) {
		t.Fatalf("doneWhen: %s", raw)
	}

	code, raw = e.do(t, "POST", path, map[string]any{"title": "B", "assigneeId": w.ID, "doneWhen": []string{"1", "2", "3", "4", "5", "6"}})
	if code != http.StatusBadRequest || !strings.Contains(string(raw), "Done when has 6 items; the limit is 5") || strings.Contains(string(raw), "done_when") {
		t.Fatalf("6 items: %d %s", code, raw)
	}

	code, raw = upload(t, e, path, map[string]string{"title": "C", "assigneeId": itoa(w.ID), "doneWhen": "a\n\nb\n"},
		map[string][]byte{"n.txt": []byte("x")}, true)
	if code != http.StatusCreated {
		t.Fatalf("multipart: %d %s", code, raw)
	}
	json.Unmarshal(raw, &task)
	if stored, _ := e.st.GetTask(task.ID); !reflect.DeepEqual(stored.DoneWhen, []string{"a", "b"}) {
		t.Fatalf("multipart doneWhen: %+v", stored.DoneWhen)
	}
}

// GET /api/tasks/{id} carries the computed status line
func TestGetTaskStatusLine(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	w := e.addWorker(t, p.ID, "Beacon")
	_, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/tasks", map[string]any{"title": "A", "assigneeId": w.ID})
	var task store.Task
	json.Unmarshal(raw, &task)
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	var got struct {
		StatusLine struct {
			Tone string `json:"tone"`
			Text string `json:"text"`
		} `json:"statusLine"`
	}
	json.Unmarshal(raw, &got)
	if got.StatusLine.Text != "Queued for Beacon" || got.StatusLine.Tone != "neutral" {
		t.Fatalf("%s", raw)
	}
}

// how_it_works: in GET /api/tasks/{id} (null when missing), not in the project's light task list
func TestTaskHowItWorksAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	w := e.addWorker(t, p.ID, "Beacon")
	_, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/tasks", map[string]any{"title": "A", "assigneeId": w.ID})
	var task store.Task
	json.Unmarshal(raw, &task)
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	if !strings.Contains(string(raw), `"howItWorks":null`) {
		t.Fatalf("missing = null: %s", raw)
	}
	stored, _ := e.st.GetTask(task.ID)
	stored.HowItWorks = &store.HowItWorks{Flow: "A calls B.", Parts: []store.HowPart{{Name: "A::run", File: "a.go", Role: "starts it"}}}
	if err := e.st.SaveTask(&stored); err != nil {
		t.Fatal(err)
	}
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	if !strings.Contains(string(raw), `"howItWorks":{"flow":"A calls B.","parts":[{"name":"A::run","file":"a.go","role":"starts it"}]}`) {
		t.Fatalf("task: %s", raw)
	}
	_, raw = e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	if strings.Contains(string(raw), "A calls B.") {
		t.Fatalf("the light list carries how_it_works: %s", raw)
	}
}

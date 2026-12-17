package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"hobstack/internal/store"
)

// DELETE /api/brainstorm/{id} removes the topic and its files folder; a second delete is 404.
func TestDeleteTopicAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	a := e.addWorker(t, p.ID, "Ana")
	code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/brainstorm",
		map[string]any{"name": "Pricing", "participants": []int64{a.ID}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, raw)
	}
	var tp store.BrainstormTopic
	json.Unmarshal(raw, &tp)
	dir := e.srv.topicDir(p.ID, tp.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, raw := e.do(t, "DELETE", "/api/brainstorm/"+itoa(tp.ID), nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, raw)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("files folder still there: %v", err)
	}
	if code, _ := e.do(t, "GET", "/api/brainstorm/"+itoa(tp.ID), nil); code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/brainstorm/"+itoa(tp.ID), nil); code != http.StatusNotFound {
		t.Fatalf("second delete: %d", code)
	}
}

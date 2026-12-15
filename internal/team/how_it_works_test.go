package team

import (
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

var sampleHow = &store.HowItWorks{Flow: "The form posts to Save, which stores the lead.",
	Parts: []store.HowPart{{Name: "LeadController::store", File: "app/Http/LeadController.php", Role: "validates and saves"}}}

// report_done needs how_it_works when the run changed code; docs-only changes and unknown activity do not
func TestReportDoneRequiresHowForCode(t *testing.T) {
	f := setup(t)
	task := f.summaryTask(t, f.rook)
	c := f.workerCaller(f.rook, task.ID)
	c.RunID = "r1"
	f.fs.setChanged("r1", "/p/README.md", "/p/app/Http/LeadController.php", "/p/app/Lead.php")
	_, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s", Outcome: "o"})
	if err == nil || !strings.Contains(err.Error(), "how_it_works") || !strings.Contains(err.Error(), "LeadController.php") || strings.Contains(err.Error(), "README") {
		t.Fatalf("want how_it_works required, got %v", err)
	}
	if got, _ := f.st.GetTask(task.ID); got.Status != store.StatusInProgress {
		t.Fatalf("refused report moved the task: %s", got.Status)
	}
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s", Outcome: "o", HowItWorks: sampleHow}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetTask(task.ID)
	if got.HowItWorks == nil || got.HowItWorks.Flow != sampleHow.Flow || got.HowItWorks.Parts[0].Name != "LeadController::store" {
		t.Fatalf("stored: %+v", got.HowItWorks)
	}
	// the reviewer / lead reads it next to the report
	evs, _ := f.st.ListTaskEvents(task.ID)
	var body string
	for _, e := range evs {
		if e.Kind == "reported" {
			body = e.Body
		}
	}
	if !strings.Contains(body, "How it works: The form posts") || !strings.Contains(body, "- LeadController::store (app/Http/LeadController.php): validates and saves") {
		t.Fatalf("report body: %q", body)
	}
}

func TestReportDoneHowOptional(t *testing.T) {
	for name, files := range map[string][]string{"docs only": {"/p/README.md", "/p/docs/a.txt", "/p/data.json", "/p/shot.png"}, "nothing": {}, "unknown": nil} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			task := f.summaryTask(t, f.rook)
			c := f.workerCaller(f.rook, task.ID)
			c.RunID = "r1"
			if files != nil {
				f.fs.setChanged("r1", files...)
			}
			if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s", Outcome: "o"}); err != nil {
				t.Fatal(err)
			}
			if got, _ := f.st.GetTask(task.ID); got.HowItWorks != nil {
				t.Fatalf("%+v", got.HowItWorks)
			}
		})
	}
}

// a later report without how_it_works keeps the previous one; a new one replaces it
func TestReportDoneKeepsHow(t *testing.T) {
	f := setup(t)
	task := f.summaryTask(t, f.rook)
	c := f.workerCaller(f.rook, task.ID)
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s", Outcome: "o", HowItWorks: sampleHow}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tm.SendBack(f.leadCaller(), task.Ref(), "typo"); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetTask(task.ID)
	got.Status = store.StatusInProgress
	f.st.SaveTask(&got)
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s2", Outcome: "o2"}); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.st.GetTask(task.ID); got.HowItWorks == nil || got.HowItWorks.Flow != sampleHow.Flow {
		t.Fatalf("kept: %+v", got.HowItWorks)
	}
	got.Status = store.StatusInProgress
	got.ReviewStage = store.StageNone
	f.st.SaveTask(&got)
	newer := &store.HowItWorks{Flow: "New flow.", Parts: []store.HowPart{{Name: "x", Role: "y"}}}
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "s3", Outcome: "o3", HowItWorks: newer}); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.st.GetTask(task.ID); got.HowItWorks.Flow != "New flow." {
		t.Fatalf("replaced: %+v", got.HowItWorks)
	}
}

// the lead's turn on the parent lists each subtask with its how_it_works, so it can compose its own
func TestSubtaskLinesCarryHow(t *testing.T) {
	parent := int64(1)
	sub := store.Task{ID: 2, Number: 2, Title: "Save", Status: store.StatusDone, ParentTaskID: &parent, AssigneeID: 7, HowItWorks: sampleHow}
	other := store.Task{ID: 3, Number: 3, Title: "Plain", Status: store.StatusDone, ParentTaskID: &parent, AssigneeID: 7}
	lines := subtaskLines(1, []store.Task{sub, other}, map[int64]store.Agent{7: {Name: "Rook"}})
	if len(lines) != 2 {
		t.Fatalf("%q", lines)
	}
	want := "T-2 [done] Save -> Rook\n  How it works: The form posts to Save, which stores the lead.\n  - LeadController::store (app/Http/LeadController.php): validates and saves"
	if lines[0] != want || lines[1] != "T-3 [done] Plain -> Rook" {
		t.Fatalf("%q", lines)
	}
}

func TestIsCodeFile(t *testing.T) {
	for p, want := range map[string]bool{"a.go": true, "b.PHP": true, "Makefile": true, "x.css": true, "README.md": false, "n.TXT": false, "c.yaml": false, "i.svg": false} {
		if isCodeFile(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}

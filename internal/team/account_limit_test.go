package team

import (
	"strings"
	"testing"
	"time"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// limitMsg: claude's message for a used-up account, resetting at 21:50 local time on the fixture's day.
func limitMsg(f *fixture) (string, time.Time) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.Local)
	f.tm.now = func() time.Time { return now }
	return "You've hit your 5-hour limit · resets 9:50pm", time.Date(2026, 12, 21, 21, 50, 0, 0, time.Local)
}

func TestLimitPausesAndResumesAtReset(t *testing.T) {
	f := setup(t)
	msg, reset := limitMsg(f)
	f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	f.fs.finish(f.fs.last(t, f.rook).ID, runner.Outcome{Status: store.RunFailed, Error: msg})

	p, _ := f.st.GetProject(f.p.ID)
	if !p.Paused || !strings.Contains(p.PauseReason, "usage limit on Default") || !strings.Contains(p.PauseReason, "21:50") {
		t.Fatalf("paused %v, reason %q", p.Paused, p.PauseReason)
	}
	f.wantStatus(t, 1, store.StatusQueued) // not Review with "Run failed"
	if limits, _ := f.st.AccountLimits(f.tm.now()); !limits[0].Equal(reset) {
		t.Fatalf("limits: %v", limits)
	}
	before := f.fs.count()
	f.tm.CheckLimits(reset.Add(-time.Minute))
	mustReconcile(t, f)
	if f.fs.count() != before {
		t.Fatal("started before the reset")
	}
	f.tm.CheckLimits(reset.Add(time.Minute))
	if p, _ := f.st.GetProject(f.p.ID); p.Paused {
		t.Fatal("not started again at the reset")
	}
	mustReconcile(t, f)
	if f.fs.count() == before {
		t.Fatal("the task did not start after the reset")
	}
}

func TestLimitSwitchAndBack(t *testing.T) {
	f := setup(t)
	msg, reset := limitMsg(f)
	work, err := f.st.AddAccount("Work", "sk-ant-oat01-work-1234")
	if err != nil {
		t.Fatal(err)
	}
	f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	f.fs.finish(f.fs.last(t, f.rook).ID, runner.Outcome{Status: store.RunFailed, Error: msg})

	if later, err := f.tm.SwitchAccount(f.p.ID, work.ID); err != nil || later {
		t.Fatalf("switch: later %v, %v", later, err)
	}
	p, _ := f.st.GetProject(f.p.ID)
	if p.Paused || p.AccountID == nil || *p.AccountID != work.ID {
		t.Fatalf("after the switch: paused %v, account %v", p.Paused, p.AccountID)
	}
	if home, moved, _ := f.st.HomeAccount(f.p.ID); !moved || home != 0 {
		t.Fatalf("home %d %v", home, moved)
	}
	if !f.hasMessage(f.rook.ID, "while Default is used up; back on Default when it resets (at 21:50)") {
		t.Fatal("the switch note is missing")
	}
	mustReconcile(t, f)
	spec := f.fs.last(t, f.rook)
	if len(spec.Env) != 1 || spec.Env[0] != "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-work-1234" {
		t.Fatalf("the task did not restart on Work: %v", spec.Env)
	}

	// the reset comes while the run on Work works: the switch back waits for it
	f.tm.CheckLimits(reset.Add(time.Minute))
	if p, _ := f.st.GetProject(f.p.ID); p.AccountID == nil {
		t.Fatal("switched back under a running run")
	}
	before := f.fs.count()
	f.fs.finish(spec.ID, runner.Outcome{Status: store.RunStopped})
	mustReconcile(t, f)
	p, _ = f.st.GetProject(f.p.ID)
	if p.AccountID != nil {
		t.Fatalf("not back on Default: %v", *p.AccountID)
	}
	if _, moved, _ := f.st.HomeAccount(f.p.ID); moved {
		t.Fatal("the way back should be gone")
	}
	if !f.hasMessage(f.rook.ID, "Claude account Default reset its usage limit: back on it") {
		t.Fatal("the switch-back note is missing")
	}
	mustReconcile(t, f)
	if f.fs.count() == before {
		t.Fatal("nothing started on Default after switching back")
	}
}

// a run that fails with the limit after the project moved: the task waits, the project is not paused again
func TestLimitAfterSwitchDoesNotPause(t *testing.T) {
	f := setup(t)
	msg, _ := limitMsg(f)
	work, _ := f.st.AddAccount("Work", "sk-ant-oat01-work-1234")
	f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	spec := f.fs.last(t, f.rook)
	if later, err := f.tm.SwitchAccount(f.p.ID, work.ID); err != nil || !later {
		t.Fatalf("a running run: the switch waits (later %v, %v)", later, err)
	}
	f.fs.finish(spec.ID, runner.Outcome{Status: store.RunFailed, Error: msg})
	mustReconcile(t, f)
	p, _ := f.st.GetProject(f.p.ID)
	if p.Paused || p.AccountID == nil || *p.AccountID != work.ID {
		t.Fatalf("paused %v, account %v", p.Paused, p.AccountID)
	}
}

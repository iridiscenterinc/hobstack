package web

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestUsageLimitSwitch(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	work, err := e.st.AddAccount("Work", "sk-ant-oat01-work-1234")
	if err != nil {
		t.Fatal(err)
	}
	// Default hit its limit and the team waits for the reset
	if err := e.st.SetAccountLimit(0, time.Now().Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := e.st.PauseForLimit(p.ID, "Claude usage limit on Default · resets at 21:50"); err != nil {
		t.Fatal(err)
	}
	var view struct {
		Usage *usageView `json:"usage"`
	}
	code, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	json.Unmarshal(raw, &view)
	u := view.Usage
	if u == nil || !u.Waiting || u.AccountName != "Default" || u.Until == nil || len(u.SwitchTo) != 1 || u.SwitchTo[0].ID != work.ID {
		t.Fatalf("usage: %+v", u)
	}
	var needs struct{ Total int }
	_, raw = e.do(t, "GET", "/api/needs", nil)
	json.Unmarshal(raw, &needs)
	if needs.Total != 1 {
		t.Fatalf("needs total %d", needs.Total)
	}

	if code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/switch-account", map[string]int64{"accountId": 99}); code != http.StatusBadRequest {
		t.Fatalf("unknown account: %d %s", code, raw)
	}
	code, raw = e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/switch-account", map[string]int64{"accountId": work.ID})
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	got, _ := e.st.GetProject(p.ID)
	if got.Paused || got.AccountID == nil || *got.AccountID != work.ID || got.HomeAccount == nil || *got.HomeAccount != 0 {
		t.Fatalf("after the switch: %+v", got)
	}
	_, raw = e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	view.Usage = nil
	json.Unmarshal(raw, &view)
	if u := view.Usage; u == nil || u.Waiting || u.Home == nil || u.Home.Name != "Default" || u.Home.Until == nil {
		t.Fatalf("moved: %+v", u)
	}

	// choosing the account in Settings forgets the way back
	code, raw = e.do(t, "PUT", "/api/projects/"+itoa(p.ID), map[string]any{"name": got.Name, "accountId": 0})
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	if got, _ := e.st.GetProject(p.ID); got.HomeAccount != nil {
		t.Fatal("the way back should be gone after a manual choice")
	}
}

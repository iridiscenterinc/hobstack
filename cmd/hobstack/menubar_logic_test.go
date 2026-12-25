package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hobstack/internal/notify"
)

func TestBuildMenu(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	base := "http://127.0.0.1:7777/"
	snaps := []notify.Snapshot{
		{ProjectID: 1, Name: "Storefront",
			Running: []notify.Run{
				{Agent: "Mara", TaskID: 57, Ref: "T-26", Title: "Fix the\ncheckout total", Kind: "task", Since: now.Add(-5 * time.Minute)},
				{Agent: "Kai", Kind: "chat", Since: now.Add(-20 * time.Second)},
			},
			Needs: []notify.Item{
				{Key: "q:1", Line: "Mara asks: Which provider?", TaskID: 57, At: now.Add(-9 * time.Hour)},
				{Key: "f:3", Line: "T-3 has steps for you", TaskID: 3},
			}},
		{ProjectID: 2, Name: "Billing", Running: []notify.Run{{Agent: "Ada", Kind: "brainstorm", Since: now.Add(-2 * time.Hour)}},
			Needs: []notify.Item{{Key: "u:2", Line: "Claude usage limit on Work", At: now.Add(-time.Hour), Urgent: true}}},
		{ProjectID: 3, Name: "Quiet"},
	}
	m := buildMenu(snaps, base, now)
	if m.Running != 3 || m.Needs != 3 {
		t.Fatalf("counts: %+v", m)
	}
	// runs: oldest first
	want := []menuRow{
		{Text: "Billing  Ada · brainstorm", Right: "2h", URL: base + "#/p/2"},
		{Text: "Storefront  T-26  Fix the checkout total", Right: "5m", URL: base + "#/p/1/tasks/57"},
		{Text: "Storefront  Kai · chat", Right: "<1m", URL: base + "#/p/1"},
	}
	if fmt.Sprint(m.Run) != fmt.Sprint(want) {
		t.Fatalf("run rows:\n%v\nwant\n%v", m.Run, want)
	}
	// needs: newest first, no time last; urgent is red
	wantW := []menuRow{
		{Text: "Billing  Claude usage limit on Work", Right: "1h", URL: base + "#/p/2", Red: true},
		{Text: "Storefront  Mara asks: Which provider?", Right: "9h", URL: base + "#/p/1/tasks/57"},
		{Text: "Storefront  T-3 has steps for you", URL: base + "#/p/1/tasks/3"},
	}
	if fmt.Sprint(m.Wait) != fmt.Sprint(wantW) {
		t.Fatalf("wait rows:\n%v\nwant\n%v", m.Wait, wantW)
	}
	if m.MoreRun != 0 || m.MoreWait != 0 {
		t.Fatalf("more: %+v", m)
	}
}

func TestBuildMenuLimitsAndClips(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	s := notify.Snapshot{ProjectID: 1, Name: "P"}
	for i := 0; i < 11; i++ {
		s.Needs = append(s.Needs, notify.Item{Key: fmt.Sprint(i), Line: strings.Repeat("x", 80), At: now.Add(-time.Duration(i) * time.Minute)})
	}
	m := buildMenu([]notify.Snapshot{s}, "b/", now)
	if len(m.Wait) != menuMaxRows || m.MoreWait != 3 || m.Needs != 11 {
		t.Fatalf("limit: %d rows, %d more, %d", len(m.Wait), m.MoreWait, m.Needs)
	}
	if n := len([]rune(m.Wait[0].Text)); n != len("P  ")+menuClip {
		t.Fatalf("clip: %d %q", n, m.Wait[0].Text)
	}
	if m.Run != nil || m.Running != 0 {
		t.Fatal("no runs = no rows")
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "<1m", 59 * time.Second: "<1m", 5 * time.Minute: "5m",
		59 * time.Minute: "59m", 9 * time.Hour: "9h", 50 * time.Hour: "2d", -time.Minute: "<1m"} {
		if got := ago(d); got != want {
			t.Errorf("ago(%v) = %q, want %q", d, got, want)
		}
	}
}

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"hobstack/internal/notify"
)

// menuMaxRows: the rows a menu bar section shows; the rest is "+N more".
const menuMaxRows = 8

// menuClip: the most characters of a row's text after the project's name.
const menuClip = 48

// menuRow: one line of the menu bar's menu. URL is what a click opens.
type menuRow struct {
	Text  string `json:"text"`
	Right string `json:"right"` // the age ("5m"); "" = none
	URL   string `json:"url"`
	Red   bool   `json:"red"` // blocked / stuck / an account problem
}

// menuState: what the menu bar shows, built from the notification snapshots.
type menuState struct {
	Running  int       `json:"running"` // agents working now (⚡N)
	Needs    int       `json:"needs"`   // items waiting on the user (!N)
	Run      []menuRow `json:"run"`
	Wait     []menuRow `json:"wait"`
	MoreRun  int       `json:"moreRun"`
	MoreWait int       `json:"moreWait"`
	OpenURL  string    `json:"openUrl"` // "+N more" opens HobStack
}

// buildMenu turns the projects' snapshots into the menu: the runs oldest first, the needs newest first (the ones
// with no time last), each section cut at menuMaxRows.
func buildMenu(snaps []notify.Snapshot, base string, now time.Time) menuState {
	m := menuState{OpenURL: base}
	type timed struct {
		row menuRow
		at  time.Time
	}
	var runs, waits []timed
	url := func(pid, task int64) string {
		if task != 0 {
			return fmt.Sprintf("%s#/p/%d/tasks/%d", base, pid, task)
		}
		return fmt.Sprintf("%s#/p/%d", base, pid)
	}
	for _, s := range snaps {
		for _, r := range s.Running {
			text := clipLine(r.Agent + " · " + r.Kind)
			task := int64(0)
			if r.Kind == "task" {
				text, task = strings.TrimSpace(r.Ref+"  "+clipLine(r.Title)), r.TaskID
			}
			runs = append(runs, timed{menuRow{Text: s.Name + "  " + text, Right: ago(now.Sub(r.Since)), URL: url(s.ProjectID, task)}, r.Since})
		}
		for _, it := range s.Needs {
			row := menuRow{Text: s.Name + "  " + clipLine(it.Line), URL: url(s.ProjectID, it.TaskID), Red: it.Urgent}
			if !it.At.IsZero() {
				row.Right = ago(now.Sub(it.At))
			}
			waits = append(waits, timed{row, it.At})
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].at.Before(runs[j].at) })
	sort.SliceStable(waits, func(i, j int) bool {
		a, b := waits[i].at, waits[j].at
		if a.IsZero() != b.IsZero() {
			return b.IsZero()
		}
		return a.After(b)
	})
	m.Running, m.Needs = len(runs), len(waits)
	for i, r := range runs {
		if i == menuMaxRows {
			m.MoreRun = len(runs) - i
			break
		}
		m.Run = append(m.Run, r.row)
	}
	for i, w := range waits {
		if i == menuMaxRows {
			m.MoreWait = len(waits) - i
			break
		}
		m.Wait = append(m.Wait, w.row)
	}
	return m
}

// clipLine puts the text on one line and cuts it at menuClip characters, with "…".
func clipLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= menuClip {
		return s
	}
	return string(r[:menuClip-1]) + "…"
}

// ago: a short age, "<1m", "5m", "9h", "2d".
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

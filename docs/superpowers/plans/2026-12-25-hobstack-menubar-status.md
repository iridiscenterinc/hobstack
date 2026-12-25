# Menu bar status Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the macOS status item shows ⚡N / !N and a native menu with RUNNING and WAITING ON YOU rows that open HobStack.

**Architecture:** the notification loop's snapshots (web.NotifySnapshots, every 5 s) gain the active runs and per-item
task / time / urgency; a pure Go function turns them into a menu model; on darwin the model goes as JSON to Objective-C,
which sets the button title and rebuilds the NSMenu.

**Tech Stack:** Go, cgo + Cocoa (existing menubar_darwin.go).

**Spec:** docs/superpowers/specs/2026-12-25-hobstack-menubar-status-design.md

## Global Constraints
- English in code, UI and docs; at most 8 rows per section, then "+N more"; zero counts hidden.
- Other platforms compile unchanged (`GOOS=windows go build ./cmd/hobstack`, linux, darwin without cgo).
- CLAUDE.md and internal/assistant/help are updated.

## Review Focus
- A project paused / no runs: RUNNING section absent, not an empty header — test in Task 2.
- Items with no time (fill-ins) sort after timed ones, stable — test in Task 2.
- Titles with newlines / very long titles: one line, clipped to 48 runes — test in Task 2.
- The menu clicked while being rebuilt: rebuild only on the main queue, and a row keeps its own URL (representedObject).
- HobStack's server not ready: the H with "Open" / "Quit" only (startTray's menu stays until the first model).

---

### Task 1: snapshots carry runs and item details
**Files:** internal/team/team.go (activeRun.started, `ActiveRuns(projectID int64) []RunInfo`), internal/team/run.go:263
(started: t.Now()), internal/notify/notify.go (Item gets `TaskID int64; At time.Time; Urgent bool`; Snapshot gets
`Running []Run`, `type Run struct{ Agent string; TaskID int64; Ref, Title, Kind string; Since time.Time }`, Kind
"task" | "chat" | "brainstorm"), internal/web/notify_source.go (fill them: q -> q.TaskID / CreatedAt; stuck urgent;
blocked access urgent; account failed and usage limit urgent).
`type RunInfo struct{ AgentID, TaskID, CardID int64; Since time.Time }`.
- [ ] Test `TestNotifySnapshotRunning` (web): an active run on a task appears in Running with Ref and Title; a stuck task item is Urgent.
- [ ] Implement, `go test ./internal/web ./internal/notify ./internal/team`, commit.

### Task 2: the menu model
**Files:** cmd/hobstack/menubar_logic.go, cmd/hobstack/menubar_logic_test.go.
`type menuRow struct{ Text, Right, URL string; Red bool }`,
`type menuState struct{ Running, Needs int; Run, Wait []menuRow; MoreRun, MoreWait int }`,
`func buildMenu(snaps []notify.Snapshot, base string, now time.Time) menuState`, `func ago(d time.Duration) string`
("<1m", "5m", "9h", "2d").
- [ ] Tests: counts; rows sorted (runs oldest first, needs newest first, zero times last); 8 + more; clip 48; URLs
  `#/p/<pid>/tasks/<id>` or `#/p/<pid>`; chat row "<project> <agent> · chat".
- [ ] Implement, `go test ./cmd/hobstack`, commit.

### Task 3: draw it
**Files:** cmd/hobstack/menubar_darwin.go (`hsSetMenu(const char *json)`: title "⚡N !N" next to the image, variable
length item; menu rebuilt on the main queue; row click calls goMenuOpenURL), menubar_exports_darwin.go (goMenuOpenURL),
`setMenuState(m menuState)` per platform (tray_other.go / tray_windows.go / tray_linux.go no-op), notify_loop.go calls it
after each snapshot; menuHooks gets openURL.
- [ ] Build (all cross-compiles), run, screenshot of the menu, docs (CLAUDE.md, help), commit.

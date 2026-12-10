# Task Summary Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A short, fixed summary at the top of the task modal (Goal, Done when, Outcome, Verified, Not done, For you) filled by agents through MCP fields, plus a status line computed by HobStack.

**Architecture:** Six new columns on `tasks` (migration 054). Length checks live in `store` (importable by mcp, team and web). The MCP server parses and checks the new arguments and calls new Backend methods that take structs; team stores them and adds them to the worker's turn and to the report the reviewer reads. A pure `team.StatusLine(StatusFacts)` decides the status line; `getTask` gathers the facts. The modal draws the summary from a tested pure module and moves the existing Left-for-you box into it.

**Tech Stack:** Go (net/http, modernc sqlite), vanilla JS modules with `el()`, `node --test`.

**Spec:** docs/superpowers/specs/2026-12-10-hobstack-task-summary-design.md

## Global Constraints

- Limits (runes, after trimming; empty bullets dropped before counting): goal max 120, one line; done_when 0-5 items, max 120 each (create_task / start_task require 1-5); outcome max 160, one line; verified 0-5 x 120; not_done 0-5 x 120; met = 1-based indexes into done_when.
- "One line" = no `\n` after trimming.
- Over a limit / missing required / met out of range = an error naming the field and the limit. Never truncate.
- Everything in English (code, UI labels, prompts, comments, commits).
- No new dependencies. `go vet ./...`, `go build -race ./...`, `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack`, `GOOS=windows go build ./cmd/hobstack` pass; each touched static JS file passes `node --check` as a `.mjs` copy.
- JSON slices in API responses are never `null` (empty = `[]`).
- Old rows keep working: every new column has a default.

## Review Focus

1. An agent in an old session calls create_task / start_task without `goal` / `done_when` → a tool error naming the missing field and the limits (not a crash, not a silent task without a summary).
2. report_done with `met` on a task that has no done_when, or a number out of range → an error; report_done without `met` → fine, all items ○.
3. A goal / outcome with a newline, or whitespace-only bullets → newline refused; blank bullets dropped, not counted.
4. An old task (no summary columns set) → the modal looks as today plus the status line; saving it (SaveTask) keeps the `'[]'` defaults valid.
5. A second report_done overwrites outcome / verified / not_done / met; a send-back keeps them, and the status line says "sent back N×".
6. A Blocked task whose latest run failed on the usage limit → "Run stopped: You've hit your 5-hour limit · resets 7pm · your call", not the plain "Blocked — your call".

---

### Task 1: Store — columns, checks, lookups

**Files:**
- Create: `internal/store/migrations/054_task_summary.sql`
- Create: `internal/store/task_summary.go`
- Modify: `internal/store/tasks.go` (Task struct, `taskCols`, `scanTaskWith`, `CreateTask`, `SaveTask`)
- Modify: `internal/web/api_projects.go:458` (light list also blanks the new fields)
- Test: `internal/store/task_summary_test.go`

**Interfaces:**
- Produces:
  - `store.Task` fields `Goal string \`json:"goal"\``, `DoneWhen []string \`json:"doneWhen"\``, `Outcome string \`json:"outcome"\``, `Verified []string \`json:"verified"\``, `NotDone []string \`json:"notDone"\``, `DoneMet []int \`json:"doneMet"\``; scan always yields non-nil slices.
  - `store.CleanBrief(goal string, doneWhen []string, required bool) (string, []string, error)` — trims, drops blank bullets, enforces the limits; `required` = goal non-empty and 1-5 items.
  - `store.CleanReport(outcome string, verified, notDone []string, met []int, doneWhen int) (string, []string, []string, []int, error)` — outcome required; met deduplicated and sorted, each in 1..doneWhen (doneWhen 0 + any met = error).
  - `store.LastTaskRun(taskID int64) (Run, error)` — the newest run on the task by started_at; `ErrNotFound` when none.
  - `store.OpenWorkRequestsFromTask(taskID int64) ([]ProjectRequest, error)` — kind 'work', from_task = taskID, status pending or approved, with the target project's name filled in (field the builder adds or reuses on ProjectRequest).
  - `CreateTask` inserts goal / done_when; `SaveTask` writes outcome / verified / not_done / done_met (goal / done_when only at create).

- [ ] **Step 1: Write the failing tests** in `task_summary_test.go`:
  - `TestCleanBrief`: `("  Ship it ", ["a"," ","b"], true)` → `"Ship it", ["a","b"]`; goal with `"\n"` → error containing `"goal"`; 121-rune goal → error containing `"120"`; 6 items → error containing `"5"`; `("", nil, true)` → error containing `"goal"`; `("", nil, false)` → ok, empty.
  - `TestCleanReport`: outcome `""` → error containing `"outcome"`; met `[3,1,1]` with doneWhen 3 → `[1,3]`; met `[4]` with 3 → error; met `[1]` with 0 → error; 161-rune outcome → error containing `"160"`.
  - `TestTaskSummaryRoundTrip`: CreateTask with Goal + DoneWhen, GetTask returns them; set Outcome / Verified / NotDone / DoneMet, SaveTask, GetTask returns them; a task created without them returns `[]` (non-nil) slices.
  - `TestLastTaskRun` (two runs, newest returned; none → ErrNotFound) and `TestOpenWorkRequestsFromTask` (a pending work request from the task is returned with the target project name; a done one is not).
- [ ] **Step 2: Run** `go test ./internal/store -run 'TestCleanBrief|TestCleanReport|TestTaskSummaryRoundTrip|TestLastTaskRun|TestOpenWorkRequestsFromTask'` — Expected: FAIL (undefined).
- [ ] **Step 3: Implement** the migration (`ALTER TABLE tasks ADD COLUMN goal TEXT NOT NULL DEFAULT ''`, `done_when ... DEFAULT '[]'`, `outcome ... ''`, `verified ... '[]'`, `not_done ... '[]'`, `done_met ... '[]'`), the struct fields, scan (JSON decode, nil → empty), insert, save, the two Clean functions and the two lookups. In `api_projects.go:458` (the board's light list) also set Goal / Outcome to "" and the four slices to empty non-nil slices.
- [ ] **Step 4: Run** `go test ./internal/store/... ./internal/web/...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "store: task summary columns, checks and lookups"`

### Task 2: MCP tools, team, prompt

**Files:**
- Modify: `internal/mcp/tools.go` (create_task both variants, start_task, report_done schemas)
- Modify: `internal/mcp/server.go` (Backend interface, dispatch, arg parsing)
- Modify: `internal/mcp/server_test.go` (fakeBackend)
- Modify: `internal/team/tools.go` (CreateTask, ReportDone, reportedNote), `internal/team/start_task.go`
- Modify: `internal/prompt/prompt.go` (TaskTurn, new rule `howSummary` appended wherever `howLeftForUser` is)
- Test: `internal/mcp/server_test.go`, `internal/team/task_summary_test.go`, `internal/prompt/prompt_test.go`

**Interfaces:**
- Consumes: `store.CleanBrief`, `store.CleanReport`, Task summary fields (Task 1).
- Produces:
  - `mcp.TaskBrief{Goal string; DoneWhen []string}`, `mcp.Report{Summary, Outcome string; Verified, NotDone []string; Met []int}`.
  - Backend methods replacing the old three: `CreateTask(c Caller, title, description, assignee, continues, stage string, b TaskBrief) (string, error)`, `StartTask(c Caller, title, description, continues string, b TaskBrief) (string, error)`, `ReportDone(c Caller, task string, r Report) (string, error)`.
  - No old-shaped wrappers: the ~70 test call sites in internal/team are updated mechanically (`, mcp.TaskBrief{}` appended / `mcp.Report{Summary: s, Outcome: "ok"}`). Team itself does not require goal (tests and internal callers may pass an empty brief); the MCP server enforces `required`.
  - `prompt.TaskTurn` adds, after the description, `"Done when (report which are met with report_done met: [numbers]):\n1. ...\n2. ..."` when the task has DoneWhen.
  - `reportedNote(worker, summary, task)` body = the summary, then `"Done when:\n✓ 1. ...\n○ 2. ..."` and `"Not done:\n- ..."` when present.

- [ ] **Step 1: Write the failing tests:**
  - mcp `TestCreateTaskRequiresBrief`: a create_task call without goal → error result whose text contains `goal`; with goal and `done_when: ["a"]` → the fake receives `TaskBrief{Goal:..., DoneWhen:["a"]}`. Same for start_task.
  - mcp `TestReportDoneSummaryFields`: missing outcome → error containing `outcome`; with outcome / verified / not_done / met → fake receives them (met parsed from JSON numbers).
  - team `TestReportDoneStoresSummary`: create a task with DoneWhen `["x","y"]`, report with Met `[2]`, Outcome "done" → task has DoneMet `[2]`, Outcome "done"; a second report overwrites; Met `[3]` → error; send_back keeps the fields.
  - team `TestReportedNoteHasDoneWhen`: the reviewer's notification body contains `"✓ 2. y"` and `"○ 1. x"` and the Not done items.
  - prompt `TestTaskTurnDoneWhen`: TaskTurn of a task with DoneWhen lists `"1. x"` and `"2. y"` under "Done when".
- [ ] **Step 2: Run** `go test ./internal/mcp ./internal/team ./internal/prompt -run 'Brief|SummaryFields|StoresSummary|HasDoneWhen|TaskTurnDoneWhen'` — Expected: FAIL.
- [ ] **Step 3: Implement.** Schemas: create_task / start_task `required` adds `goal`, `done_when`; descriptions as in the spec ("One line: what this task achieves, for the user reading the board (max 120)"; "1-5 short checkable statements that are true when the task is done (max 120 each)"). report_done `required` adds `outcome`; `verified`, `not_done` (string arrays, max 5 x 120), `met` (integer array). Server: parse with `argList`, a new `argInts`, call `store.CleanBrief(..., true)` before the backend (errors → `toolResult(err.Error(), true)`); for report_done check everything except `met`'s range there, team checks the range against the task with `store.CleanReport`. `howSummary`: goal and outcome are one plain line for the user, no file paths unless they are the point; done_when items are checkable facts, not steps; verified only what you really ran or looked at; not_done is honest (skipped, could not run, not checked by eye/ear); details stay in description / summary.
- [ ] **Step 4: Run** `go test ./... && go vet ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "mcp/team: goal, done when and report summary fields"`

### Task 3: Board form Done when

**Files:**
- Modify: `internal/team/stages.go`, `internal/team/user_files.go` (taskOrigin gets `doneWhen []string`; new `UserCreateTaskFull`)
- Modify: `internal/web/api_stages.go` (createUserTask parses `doneWhen`)
- Modify: `internal/web/static/js/workspace.js` (toggleTaskForm: "Done when" textarea)
- Test: `internal/web/task_summary_test.go`

**Interfaces:**
- Consumes: `store.CleanBrief(goal "", doneWhen, false)`.
- Produces: `team.UserTaskInput{Title, Description string; AgentID, StageID int64; DoneWhen []string; Files []StagedFile}` and `(t *Team) UserCreateTaskFull(projectID int64, in UserTaskInput) (store.Task, error)`; `UserCreateTask` / `UserCreateTaskWithFiles` become one-line wrappers of it. API: JSON `doneWhen: [string]`, multipart `doneWhen` = one text field split on newlines.

- [ ] **Step 1: Write the failing test** `TestCreateUserTaskDoneWhen`: POST JSON with `doneWhen: ["a", " ", "b"]` → GET /api/tasks/{id} has `doneWhen ["a","b"]`; 6 items → 400 mentioning `5`; multipart with `doneWhen` "a\nb" → `["a","b"]`.
- [ ] **Step 2: Run** `go test ./internal/web -run TestCreateUserTaskDoneWhen` — Expected: FAIL.
- [ ] **Step 3: Implement**; the form field: label "Done when", textarea rows 3, placeholder "Optional: one checkable item per line (max 5)", placed after Description, sent as an array of lines (JSON) or the raw text (multipart).
- [ ] **Step 4: Run** `go test ./internal/web ./internal/team` and `node --check` on a `.mjs` copy of workspace.js — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "board: optional Done when on new tasks"`

### Task 4: Status line

**Files:**
- Modify: `internal/runner/env.go` (IsAccountError)
- Create: `internal/team/status_line.go`
- Modify: `internal/web/api_tasks.go` (getTask returns `statusLine`)
- Test: `internal/runner/env_test.go`, `internal/team/status_line_test.go`, `internal/web/task_summary_test.go`

**Interfaces:**
- Consumes: `store.LastTaskRun`, `store.OpenWorkRequestsFromTask` (Task 1); `store.HasOpenQuestionForTask`, `store.HasOpenAccessRequest(agentID, taskID)`, `store.Subtasks`, `Team.WorkingOn`.
- Produces:
  - `runner.IsAccountError(msg string) bool` — IsAuthError, or contains (case-insensitive) one of `"hit your 5-hour limit"`, `"hit your weekly limit"`, `"can't use your claude subscription"`, `"can't reach the api server"`.
  - `team.StatusFacts{Status, ReviewStage string; Stopped, Archived bool; SendBacks int; Assignee, Reviewer, Lead string; Working, QuestionOpen, AccessOpen, UserDecides bool; RunError string; OpenSubtasks []string; WaitingProjects []string; BusyOn string; AcceptedBy string}`.
  - `team.StatusLine{Tone, Text string}` (json `tone`, `text`; tones neutral | working | waiting | you | warn | done) and pure `func Status(f StatusFacts) StatusLine` applying the spec's rules in order: 1 archived → zero value; 2 not done and IsAccountError(RunError) → warn "Run stopped: <first sentence of RunError>" + " · your call" when blocked or user decides / question / access open; 3 question → you "Waiting for your answer", access → you "Waiting for your approval", user decides → you "Waiting for your decision", blocked → you "Blocked — your call"; 4 stopped → neutral "Stopped by you"; 5 open subtasks → waiting "Waiting for T-12, T-14" (max 3, then " +N"), else waiting projects → waiting "Waiting for <Project>"; 6 in progress → working "<Agent> is working" if Working else neutral "<Agent>'s turn"; 7 queued → neutral "Queued for <Agent>" + " after <BusyOn>" when set; 8 review → waiting "With <Reviewer> for review" (stage reviewer) or "Waiting for <Lead>"; 9 done → done "Done · accepted by <AcceptedBy>" (or "Done"). Append " · sent back N×" when SendBacks > 0 and not done. "First sentence" = text up to the first ". " / newline, max 120 runes.
  - `(t *Team) TaskStatus(task store.Task) (StatusLine, error)` gathers the facts (UserDecides with the same rule the board uses to hand a Review / blocked task to the user — port task-modal.js `userDecides` if no server equivalent exists; AcceptedBy from the last accepted / user_accepted / auto-accept event's actor, "you" for the user).
  - GET /api/tasks/{id} adds `statusLine`.

- [ ] **Step 1: Write the failing tests:** `TestIsAccountError` with the four real texts ("You've hit your 5-hour limit · resets 7pm (Europe/Bucharest)", "You've hit your weekly limit · resets Nov 23 at 9am", "Claude Code can't use your Claude subscription, usually because a payment is past due", "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)") true and "signal: segmentation fault" false. `TestStatusRules`: one table case per rule 1-9 plus Review Focus 5 and 6 (blocked + limit error → `"Run stopped: You've hit your 5-hour limit · resets 7pm (Europe/Bucharest) · your call"`; subtasks `[T-1..T-5]` → `"Waiting for T-1, T-2, T-3 +2"`; queued, SendBacks 2 → ends `" · sent back 2×"`). `TestGetTaskStatusLine` (web): a queued task returns `statusLine.text` "Queued for <agent>".
- [ ] **Step 2: Run** `go test ./internal/runner ./internal/team ./internal/web -run 'IsAccountError|StatusRules|GetTaskStatusLine'` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "team: computed status line on a task"`

### Task 5: Task modal summary

**Files:**
- Create: `internal/web/static/js/task-summary-logic.js`, `internal/web/static/js/task-summary.js`
- Modify: `internal/web/static/js/task-modal.js` (summary on top; renderTodos draws into the summary; folding of Description / Report)
- Modify: `internal/web/static/app.css`, `docs/themes.md`, `CLAUDE.md` (Status entry)
- Test: `scripts/jstest/task-summary.test.mjs`

**Interfaces:**
- Consumes: task JSON fields `goal, doneWhen, doneMet, outcome, verified, notDone` and `statusLine` (Tasks 1, 4); `data.todos`.
- Produces:
  - `hasSummary(task) -> boolean` (goal or outcome non-empty).
  - `summaryRows(task) -> [{key, label, kind: "line"|"checks"|"bullets", value}]` in the order Goal, Done when, Outcome, Verified, Not done; rows with no content omitted; Done when value = `[{text, met}]` from doneMet (1-based).
  - `statusClass(tone) -> string` (`"ts-status ts-" + tone`, unknown tone → neutral).
  - `taskSummary(task, statusLine, forYouNode) -> Node` (`.task-summary` with `.ts-status`, `.ts-row`, `.ts-label`, `.ts-check.met`), forYouNode placed as the last row labelled "For you".

- [ ] **Step 1: Write the failing test** `task-summary.test.mjs`: `summaryRows` of a full task returns the 5 keys in order and Done when `[{text:"x",met:false},{text:"y",met:true}]` for doneMet `[2]`; empty verified / notDone rows omitted; an old task (all empty) → `[]` and `hasSummary` false; `statusClass("bogus")` → `"ts-status ts-neutral"`.
- [ ] **Step 2: Run** `node --test scripts/jstest/task-summary.test.mjs` — Expected: FAIL (module not found).
- [ ] **Step 3: Implement.** In task-modal.js: the summary node is the first child of the content column; the existing `todoBox` (and its `todoKey` redraw) becomes the "For you" row instead of its own section (when there are no todos the row is absent); with `hasSummary`, Description and the report are under `<details>` "Full description" / "Full report", closed by default, open state kept in variables for the modal's life (like `descOpen`); without it, as today. The Decide box, the question box and the Accept / Send back area stay outside the folds. Agent names via md.js `agentText`. CSS in app.css; add `.task-summary`, `.ts-status`, `.ts-row` to docs/themes.md hooks; CLAUDE.md Status: "Done (task summary, spec in docs/superpowers/specs/2026-12-10-hobstack-task-summary-design.md): …" (one paragraph).
- [ ] **Step 4: Verify.** `node --test scripts/jstest/*.test.mjs`, `node --check` on `.mjs` copies of the three JS files, `go test ./...`, the cross-compiles. Then a Chrome headless (CDP) screenshot on a test instance (never port 7777) of: a task with a full summary, an old task (status line only), a task with Left-for-you items, at 1440 px in Default and Neon night.
  Expected: all pass; screenshots show the layout of the spec's sketch.
- [ ] **Step 5: Commit** `git commit -m "ui: task summary at the top of the task modal"`

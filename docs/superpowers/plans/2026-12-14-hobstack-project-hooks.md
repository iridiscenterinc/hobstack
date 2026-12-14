# Project hooks Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Per-project rules "on event X, run a command or give the agent an instruction", for Claude Code events (in runs) and HobStack task events (including before a move between columns and on arriving in a column), with the running hook visible on the task and a Stop hook button.

**Architecture:** Rules live in SQLite per project (`project_hooks`). A events become the `hooks` key of the inline `--settings` every run gets, each pointing at `hobstack hook-run <file>` (a wrapper that runs the user's command or prints the instruction and strips any `allow`). B events are fired by `internal/team` through a `HookSink` interface implemented by the new package `internal/hooks`, which runs commands in the background (max 4 per project), records them in `hook_runs`, streams their output over SSE, and **holds** a task during its before-move hooks: the task's state is already saved, but the board draws it in the column it came from and Reconcile does nothing on it until the hooks end.

**Tech Stack:** Go (stdlib, modernc SQLite), vanilla JS modules, `node --test` for pure JS logic.

**Spec:** `docs/superpowers/specs/2026-12-14-hobstack-project-hooks-design.md`

## Global Constraints

- Everything in English: UI text, errors, prompts, comments, docs, commit messages.
- No new dependencies. Pure Go (CGO stays optional as today).
- `go vet ./...`, `go build -race ./...`, `go test ./...` pass; `GOOS=windows go build ./cmd/hobstack` and `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack` build.
- Static JS: copy to `.mjs` and `node --check`; pure logic tested with `node --test scripts/jstest/*.test.mjs`.
- Migration number: **056** (`internal/store/migrations/056_hooks.sql`); bump the `user_version` expectation in `store_test.go`.
- Limits: rule text (command or instruction) max **4000** characters, non-empty; rule name 1–60 characters; max **50** rules per project; max **4** B command hooks running at once per project (the rest wait in order); hook run output kept: the last **256 KB**; B commands have **no time limit**.
- Column keys (Go and JS): `queued`, `in_progress`, `review`, `done`, `stage:<id>`; `""` in a rule's from / to = any column.
- Event keys: A = `PreToolUse`, `PostToolUse`, `Stop`, `SessionStart`, `UserPromptSubmit`, `PreCompact` (command only); B = `task_created`, `report_sent`, `sent_back`, `needs_you`, `run_failed`, `before_move`, `entered_column`.
- B command environment: `HOBSTACK_PROJECT`, `HOBSTACK_PROJECT_NAME`, `HOBSTACK_TASK` (T-N), `HOBSTACK_TASK_ID`, `HOBSTACK_TASK_TITLE`, `HOBSTACK_AGENT`, `HOBSTACK_EVENT`, `HOBSTACK_FROM`, `HOBSTACK_TO` (column display names, move events only). A wrapper environment: `HOBSTACK_PROJECT`, `HOBSTACK_PROJECT_NAME`, `HOBSTACK_AGENT`, and on a run on a task `HOBSTACK_TASK`, `HOBSTACK_TASK_ID`.
- Refusal text for a new move on a held task: `a hook is running on T-N`.
- A hook output must never approve a tool: the wrapper removes `permissionDecision` values `allow` and `ask` (keeps `deny`).
- `runner.Spec.Env` non-empty strips the inherited account variables (`procEnv`): the HOBSTACK_* variables must NOT go through `Env`.
- No MCP tool reads or writes hooks; hooks are not part of packages / Share as template.
- Don't touch the user's instance on :7777 or `~/.hobstack`; UI checks on an isolated instance (own HOME, another port).

## Review Focus

1. **report_done → Review while a before-move hook runs**: the reviewer (or lead) must not start on the task, and its note must not be delivered by a chat run, until the hold ends — then it starts normally. (Task 5 test.)
2. **A hook command that never exits, with children**: Stop hook kills the whole process group, the run becomes `stopped`, the hold ends and the entered-column hooks start. (Task 4 test with a `sleep` child.)
3. **HobStack restarts while a hook runs**: at start the run becomes `interrupted`, nothing stays held, no hook fires at Recover, the failed label shows. (Task 4/5 tests.)
4. **A project on the Default account**: adding the HOBSTACK_* variables to runs must not remove the inherited Claude login variables. (Task 6 test.)
5. **Two transitions in one operation** (report accepted at once: In progress → Review → Done): the second transition's before-move hooks run after the first's, the board shows each column in turn, entered-column hooks fire per column reached. (Task 4 test.)

---

### Task 1: Store — rules, runs, board column

**Files:**
- Create: `internal/store/migrations/056_hooks.sql`, `internal/store/hooks.go`, `internal/store/hooks_test.go`
- Modify: `internal/store/store_test.go` (user_version 56), `internal/store/tasks.go` (scan `hook_failed`)

**Interfaces:**
- Produces:
  - `type Hook struct { ID, ProjectID int64; Name, Event, Matcher, FromCol, ToCol, Column, Action, Text string; Enabled bool; Position int; CreatedAt, UpdatedAt time.Time }` with json tags camelCase.
  - Constants: `HookActionCommand = "command"`, `HookActionInstruction = "instruction"`; event constants for every key in Global Constraints (`HookPreToolUse` … `HookEnteredColumn`); `MaxHooks = 50`, `MaxHookText = 4000`, `MaxHookOutput = 256 << 10`.
  - `func IsClaudeHookEvent(event string) bool`
  - `func CheckHook(h Hook, stages []Stage) error` — one error listing every problem: name length, event known, action known, instruction not on `PreCompact`, text 1–4000 after trim, matcher only on Pre/PostToolUse, from/to only on `before_move`, `column` required on `entered_column` and only there, stage keys must name a stage of `stages`.
  - `ListHooks(projectID) ([]Hook, error)` (by position, id), `GetHook(id)`, `CreateHook(*Hook) error` (position = last; `ErrHooksFull` over 50), `UpdateHook(*Hook) error`, `DeleteHook(id) error`, `ReorderHooks(projectID int64, ids []int64) error`.
  - `type HookRun struct { ID, ProjectID, TaskID, HookID int64; HookName, Event, FromCol, ToCol, Status string; ExitCode *int; Output string; StartedAt time.Time; EndedAt *time.Time }`; statuses `waiting`, `running`, `done`, `failed`, `stopped`, `interrupted`.
  - `CreateHookRun(*HookRun) error`, `SetHookRunRunning(id) error`, `FinishHookRun(id int64, status string, exit *int, output string) error` (keeps the last 256 KB), `ListHookRuns(taskID) ([]HookRun, error)` (newest first), `InterruptHookRuns() ([]HookRun, error)` (waiting / running → interrupted, returns them).
  - `tasks.hook_failed TEXT NOT NULL DEFAULT ''` + `Task.HookFailed string` (json `hookFailed`), `SetTaskHookFailed(taskID int64, name string) error` (does not touch updated_at).
  - `func BoardColumn(t Task, stages []Stage) string` — the board's column key, same rule as workspace.js `colKey`: a `StageID` that names an existing stage and status not review / done → `stage:<id>`; otherwise `queued`, `in_progress`, `review` (also `blocked`), `done`; archived → `""`.
  - `func ColumnLabel(key string, stages []Stage) string` — "Queued", "In progress", the stage name, "Review", "Done".

- [ ] **Step 1: Write failing tests** in `hooks_test.go`: `TestCheckHook` (table: each invalid case names its field in the error; valid command / instruction / before_move with stage keys pass), `TestHooksCRUDAndOrder` (create 3, reorder, update, delete; 51st create → `ErrHooksFull`), `TestHookRunsFinishAndInterrupt` (output over 256 KB keeps the tail; InterruptHookRuns flips waiting and running only), `TestBoardColumn` (queued / in_progress / review / blocked → review / done / stage task / stage task in review → review / unknown stage → status column / archived → ""), `TestTaskHookFailed`.
- [ ] **Step 2:** `go test ./internal/store -run 'Hook|BoardColumn'` → FAIL (undefined).
- [ ] **Step 3:** Write the migration (two tables + the tasks column; `project_hooks` cascades on project delete, `hook_runs` on project delete) and `hooks.go`.
- [ ] **Step 4:** `go test ./internal/store` → PASS.
- [ ] **Step 5:** Commit `hooks: store rules, runs and the board column (migration 056)`.

### Task 2: Team — one `saveTask` and the HookSink

**Files:**
- Create: `internal/team/hooks.go`, `internal/team/hooks_test.go`
- Modify: every file in `internal/team` that calls `t.st.SaveTask` (account.go, commands.go, links.go, move.go, reconcile.go, run.go, stages.go, stop.go, stuck.go, tools.go), `internal/team/team.go`

**Interfaces:**
- Produces:
  ```go
  // HookSink receives the task events project hooks react to (internal/hooks); nil = no hooks.
  type HookSink interface {
      Moved(task store.Task, from, to string) // board column keys; called after the save, under t.work
      Event(task store.Task, event string)    // task_created, report_sent, sent_back, needs_you, run_failed
      Held(taskID int64) bool                 // a before-move hook is holding the task
  }
  func (t *Team) SetHooks(h HookSink)
  func (t *Team) saveTask(task *store.Task) error // reads the stored row, saves, calls Moved when BoardColumn changed
  ```
- Consumes: `store.BoardColumn`, `store.ListStages` (existing).

- [ ] **Step 1: Write failing tests** with a recording sink: `TestSaveTaskReportsColumnChanges` — drag Queued → stage (MoveTask), report_done In progress → Review, user Accept → Done, Send back → In progress / stage, Resume; each records exactly one `Moved` with the right keys; a save that keeps the column (review → blocked, a result edit) records none. `TestNoSaveTaskBypass` — a test that reads the team package's non-test `.go` files and fails if `t.st.SaveTask(` appears outside `hooks.go`.
- [ ] **Step 2:** run → FAIL.
- [ ] **Step 3:** Implement `saveTask` and replace the 33 calls. `RequeueInProgress` / `RequeueAllInProgress` stay as they are (system re-queues are not moves).
- [ ] **Step 4:** `go test ./internal/team` → PASS (all existing tests too).
- [ ] **Step 5:** Commit `team: every task save goes through saveTask, which reports column changes`.

### Task 3: Team — the other B events

**Files:**
- Modify: `internal/team/hooks.go`, the call sites below; `internal/team/hooks_test.go`

**Interfaces:**
- Consumes: `HookSink.Event` (Task 2).
- Fires (after the state is saved, under t.work):
  - `task_created`: after every `st.CreateTask` in team (start_task.go, tools.go ×2, stages.go, question_task.go) — recurring occurrences come through these.
  - `report_sent`: after report_done is recorded (tools.go).
  - `sent_back`: where `SendBacks++` (tools.go) and the user's Send back (stages.go decideAsUser).
  - `needs_you`: an ask_user question tied to a task opened, an access request tied to a task opened, a task set to `blocked`, a report routed to the user to decide (`UserDecides` true at routing). Once per opening.
  - `run_failed`: a run on a task ended with an error in `finish` (account errors included), not a user Stop, not interrupted runs at Recover, not the unverified-command re-queue.

- [ ] **Step 1: Failing tests** with the recording sink: one test per event (`TestHookEventTaskCreated` covering board create + lead create_task + start_task, `TestHookEventReportAndSentBack`, `TestHookEventNeedsYou` (question, blocked, user decides), `TestHookEventRunFailed` (error fires; user Stop does not)).
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** `go test ./internal/team` PASS.
- [ ] **Step 5:** Commit `team: task events for project hooks`.

### Task 4: `internal/hooks` — running B hooks and holding tasks

**Files:**
- Create: `internal/hooks/manager.go`, `internal/hooks/exec.go`, `internal/hooks/exec_unix.go`, `internal/hooks/exec_windows.go`, `internal/hooks/manager_test.go`

**Interfaces:**
- Consumes: store (Task 1), `team.HookSink` shape (implemented here, without importing team).
- Produces:
  ```go
  type Notifier interface {
      NoteOnTask(task store.Task, text string) error // a note to the task's assignee on the task (team), wakes it
      Kick(projectID int64)
  }
  type Execer interface { // tests use a fake
      Start(dir string, env []string, command string, out io.Writer) (Proc, error)
  }
  type Proc interface { Wait() (exit int, err error); Kill() error } // Kill = the whole process group
  func New(st *store.Store, n Notifier, emit func(projectID int64, typ string, data any), ex Execer) *Manager
  func (m *Manager) Moved(task store.Task, from, to string)
  func (m *Manager) Event(task store.Task, event string)
  func (m *Manager) Held(taskID int64) bool
  func (m *Manager) View(taskID int64) TaskHooks // {HeldColumn string; Running *store.HookRun; Waiting []string}
  func (m *Manager) Stop(runID int64) error
  func (m *Manager) StopTask(taskID int64)   // Stop task / Delete: stops the task's hooks, ends the hold
  func (m *Manager) Busy() int               // running B command hooks (the automatic update waits for 0)
  func (m *Manager) KillAll()                // quit / manual update: kill, mark interrupted
  func (m *Manager) Recover() error          // at start: InterruptHookRuns, set hook_failed on their tasks
  func DefaultExec() Execer                  // sh -c / cmd /C, own process group, like the runner
  ```
- Behavior (from the spec): per task a FIFO of transitions; `Moved` appends one (from, to); the first transition with matching enabled `before_move` command rules sets the hold (held column = its `from`); its commands run one after another; when they end (any exit, stop) the transition completes: `hook_failed` cleared then set to the name of the last failed one (exit ≠ 0, stopped, interrupted), the before-move instructions and the entered-column instructions of `to` go as one `NoteOnTask` each (skipped with a history note when no assignee), entered-column commands start (they hold nothing), the next queued transition starts; when the queue is empty the hold ends and `Kick`. A transition with no matching command holds nothing. Instruction-only `before_move` never holds. Other events run their commands and send their instructions at once. At most 4 commands per project run at once; extra ones are `waiting` runs. Output goes to the run row (last 256 KB) and as SSE `hook` events `{taskId, runId, chunk}` throttled (≤ 4 per second per run) plus `{taskId}` on every status change. Each finished run adds a task event `hook` ("Hook <name> · exit N · <duration>"). Rule names + texts are read when the event fires (later edits do not change a running one).

- [ ] **Step 1: Failing tests** with a fake Execer (controllable exit, blocking until released): `TestBeforeMoveHoldsUntilCommandsEnd` (held column = from; Held true; release → not held, entered-column command started, Kick called, instruction notes sent after the move), `TestStopHookKillsAndReleases`, `TestHookFailedLabelSetAndCleared`, `TestTwoTransitionsQueue` (Review Focus 5), `TestConcurrencyCapFour` (5th is `waiting` until one ends), `TestInstructionOnlyDoesNotHold`, `TestNoAssigneeInstructionSkipped`, `TestRecoverInterrupts`, `TestEnvVariables` (exact names and values). Plus `TestDefaultExecKillsGroup` (unix build tag: `sh -c 'sleep 60 & sleep 60'`, Kill → both gone).
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** `go test -race ./internal/hooks` PASS.
- [ ] **Step 5:** Commit `hooks: run project hook commands, hold moving tasks`.

### Task 5: Team and main — wiring the hold

**Files:**
- Modify: `internal/team/reconcile.go`, `internal/team/stuck.go`, `internal/team/move.go`, `internal/team/stages.go`, `internal/team/tools.go`, `internal/team/stop.go`, archive path in team, `internal/team/team.go` (NoteOnTask adapter), `cmd/hobstack/main.go` (create Manager with `hooks.DefaultExec()`, `t.SetHooks`, `Recover` before `team.Recover`, `KillAll` on quit / before a manual update restart, `Busy()` counted by the auto-update idle check), `internal/team/hooks_test.go`

**Interfaces:**
- Consumes: `hooks.Manager` (Task 4) through `HookSink` plus `StopTask` (add `StopTask(taskID int64)` to `HookSink`).
- Behavior: Reconcile starts no run on a held task and delivers no note whose `TaskID` is held (they stay undelivered, not turned into chat notes); the stuck detector skips held tasks; new move requests on a held task are refused with `MoveError("a hook is running on T-N")`: MoveTask, UserDecide, and the agents' task tools that move a task (report_done, review / accept / send_back and the stage tools) — the agent gets the text as the tool result; moves made later inside the same operation are not refused. Stop task and Delete call `StopTask`.

- [ ] **Step 1: Failing tests**: `TestHeldTaskNotStarted` (Review Focus 1: report_done with a holding fake sink → reviewer not started, its note undelivered; sink releases → Kick → reviewer starts), `TestHeldTaskRefusesNewMove`, `TestStopTaskStopsHooks`, `TestStuckSkipsHeld`.
- [ ] **Step 2–4:** FAIL → implement → `go test ./...` PASS.
- [ ] **Step 5:** Commit `team: held tasks wait for their before-move hooks`.

### Task 6: A hooks — settings, rule files and `hobstack hook-run`

**Files:**
- Create: `internal/hooks/claude.go`, `internal/hooks/wrapper.go`, `internal/hooks/wrapper_test.go`, `cmd/hobstack/hookrun.go`
- Modify: `internal/prompt/settings.go` (+test), `internal/team/run.go`, `internal/runner/runner.go` + `env.go` (new `Spec.HookEnv []string`, appended to the process env without stripping anything), `cmd/hobstack/main.go` (subcommand `hook-run`)

**Interfaces:**
- Produces:
  - `type HookCmd struct { Event, Matcher, Command string }` in prompt; `Settings(...)` gains a final `hooks []HookCmd` parameter and writes `"hooks": {Event: [{"matcher": m, "hooks": [{"type": "command", "command": c}]}]}` only when non-empty (no `timeout` key).
  - `func ClaudeHooks(dir, exe string, rules []store.Hook) ([]prompt.HookCmd, error)` — writes one JSON file per enabled A rule under `dir` (`<projects root>/<pid>/hooks/`, 0600, the folder rewritten as a whole), command = `"<exe>" hook-run "<file>"` quoted for the OS.
  - `func RunWrapper(file string, stdin io.Reader, stdout, stderr io.Writer, env []string) int` — command rules: run the text via the shell with stdin passed, copy stderr, filter stdout: when it parses as JSON, remove `hookSpecificOutput.permissionDecision` values `allow` / `ask` (and their reason), else pass through; return the command's exit code. Instruction rules: print the event's JSON (`additionalContext` for PreToolUse / PostToolUse / SessionStart / UserPromptSubmit; Stop: `{"decision":"block","reason":text}` unless stdin has `"stop_hook_active": true`, then nothing), exit 0.
  - team.args passes `ClaudeHooks(...)` for task and chat runs of agents only (not brainstorming); the run's `HookEnv` carries the A environment from Global Constraints.
- [ ] **Step 1: Failing tests**: `TestSettingsHooks` (JSON shape, absent when empty), `TestWrapperStripsAllow` (command printing allow / ask / deny JSON), `TestWrapperInstruction` (per event; Stop with stop_hook_active prints nothing), `TestClaudeHooksFiles`, `TestRunEnvKeepsAccount` (Review Focus 4: a Default-account run's Spec.Env stays empty and HookEnv has the variables).
- [ ] **Step 2–4:** FAIL → implement → PASS.
- [ ] **Step 5: Verify with the real claude CLI** (controller, haiku, a scratch folder, never the user's projects): a run with inline `--settings` hooks under `--setting-sources user --permission-mode dontAsk -p` — PostToolUse command fires after a Write; PreToolUse `exit 2` denies a Bash command; a PreToolUse command printing `allow` for a denied command stays denied; Stop instruction makes the agent continue once; SessionStart / UserPromptSubmit context reaches the model. Remove from `IsClaudeHookEvent` (and the UI picker) any event that does not work; record the results in the commit message.
- [ ] **Step 6:** Commit `hooks: Claude Code hooks per project through hobstack hook-run`.

### Task 7: Web API and the task view

**Files:**
- Create: `internal/web/api_hooks.go`, `internal/web/hooks_test.go`
- Modify: `internal/web/server.go` (routes, `SetHooks(*hooks.Manager)`), the task / project views (held column, running hook, failed label), `internal/team/status_line.go` (`StatusFacts.HookFailed` → " · hook <name> failed"), `internal/web/api_packages.go` (nothing exported — add a test that Share output has no hooks)

**Interfaces:**
- Routes: `GET/POST /api/projects/{id}/hooks`, `PUT/DELETE /api/hooks/{id}`, `PUT /api/projects/{id}/hooks/order` `{ids}`, `GET /api/tasks/{id}/hooks` (runs, newest first, with output), `POST /api/hook-runs/{id}/stop`. Validation through `store.CheckHook` → 400 with its message; 50 rules → 400.
- Views: each task in `GET /api/projects/{id}` gains `hook: {heldColumn, running: {runId, name}, waiting: [names]} | null` and `hookFailed`; `GET /api/tasks/{id}` the same plus `statusLine` with the failed mention.
- [ ] **Step 1–4:** tests for each route (validation errors, order, stop), the project view fields with a held task, the status line mention → FAIL → implement → PASS.
- [ ] **Step 5:** Commit `web: project hooks API and hook state on tasks`.

### Task 8: UI — Instructions > Hooks

**Files:**
- Create: `internal/web/static/js/hooks.js`, `internal/web/static/js/hooks-logic.js`, `scripts/jstest/hooks.test.mjs`
- Modify: `internal/web/static/js/projects.js` (FORM_TABS + a library-style tab that saves on its own, `?tab=hooks`), `internal/web/static/app.css`

**Interfaces:**
- `hooks-logic.js`: `EVENTS` (key, label, group "While an agent works (Claude Code)" / "On tasks (HobStack)", which filters apply, whether instruction is allowed), `columnOptions(stages)` (keys and labels as Global Constraints), `ruleSummary(rule, stages)` ("Before move · In progress → Review · command"), `validate(rule)` (mirrors CheckHook limits; returns field → message).
- UI: the list grouped by event in order, on / off toggle, edit inline form (name, event select, matcher field for Pre/PostToolUse, from / to selects for Before move, column select for Entered column, Command / Instruction switch, textarea with a counter to 4000), Add hook, delete with confirm, drag to reorder within an event. A note under the A group: "Runs inside every agent run of this project. A hook can block a tool, never approve one."
- [ ] **Steps:** jstest for the logic (FAIL → PASS), implement the tab, node --check, screenshot on an isolated instance at 1440 and 1000 px.
- [ ] **Commit** `ui: Hooks tab in Instructions`.

### Task 9: UI — hooks on the board and in the task modal

**Files:**
- Modify: `internal/web/static/js/workspace.js` (colKey uses `t.hook.heldColumn` when set; card label "Hook: <name> running…" with spinner / "Hook: <name> waiting…" / red "Hook failed: <name>"; Stop hook on the card), the task modal files (running block under the summary with event, command and live output from SSE `hook`; finished runs in history with expandable output), `internal/web/static/js/hooks-logic.js` (`heldKey(task, stages)` mapping `stage:<id>` → `s<id>` etc., tested), `internal/web/static/app.css`
- [ ] **Steps:** jstest for `heldKey` and the label text; implement; isolated instance with a fake `claude` and a rule `sleep 20` before Review: screenshot the held card, the modal with live output, and after Stop hook; node --check.
- [ ] **Commit** `ui: running hooks on cards and in the task modal`.

### Task 10: Docs

**Files:** `CLAUDE.md` (a "Done (project hooks, spec in …)" paragraph: events, wrapper, the hold, limits, verified claude version), `docs/superpowers/specs/2026-12-14-hobstack-project-hooks-design.md` (A rows dropped in Task 6, if any).
- [ ] **Commit** `docs: project hooks`.

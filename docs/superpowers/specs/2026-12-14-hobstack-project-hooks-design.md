# Project hooks — design

## Intent

Per project, the user sets rules of the form "on event X, do Y". Two kinds of events:

- **A — Claude Code events**, inside an agent's run (after an Edit, before a Bash command, when the agent stops...).
- **B — HobStack events**, on the task's life (created, report sent, sent back, before a move between columns,
  arrived in a column...).

Each rule does one of two things:

- **Command** ("what to do"): a shell command the user wrote, run without asking.
- **Instruction** ("what the agent should do"): a text the agent receives at that event.

Why: each project has its own checks and routines (tests before Review, a formatter after edits, a deploy when a task
reaches Done, a reminder to the agent at a given step). Today the only way is a global hook in `~/.claude/settings.json`,
which hits every project and the user's own terminal sessions.

## Goals

- Rules per project, managed only from HobStack (Instructions > Hooks). Agents cannot read or change them through tools.
- Both event kinds, both action kinds, on any event.
- Two column events asked for explicitly:
  - **Before move**: fires right before a task goes from column X to column Y; the move **waits** for the commands to finish.
    **No time limit.** The move happens whatever the exit code (it is not a gate).
  - **Entered column**: fires after the task arrived in column X.
- While a hook runs on a task, the user **sees it**: which hook, its live output, and a **Stop hook** button.
- Every hook run on a task stays in the task's history with its exit code, duration and output.

## Non-goals

- Gates: no hook blocks a move or a task (an A `PreToolUse` command can still deny a tool call, as in Claude Code).
- Hooks from the repo (`.claude/settings.json`, a `.hobstack/` file): not loaded; agents write in those folders.
- Sharing hooks: no Library item, not in packages / Share as template (local commands). Possible later (export / Library kind).
- Global (all projects) hooks in HobStack: `~/.claude/settings.json` keeps doing that for A events.

## Anti-goals

- A hook must never widen an agent's permissions: an A hook's output cannot approve a tool call.
- A slow or stuck hook must never freeze the team: the scheduler, other tasks and other agents keep working while a hook waits.
- No silent failures: a hook that fails or is stopped is visible on the task.

## Approaches

1. **Rules in HobStack per project (chosen).** A events compiled into the `hooks` key of the inline `--settings` every run already
   gets; Claude Code runs them. B events run by HobStack (new package `internal/hooks`), called where tasks change state.
   Fits "permissions only from the app"; agents cannot touch the rules. Not versioned with the code.
2. Rules in a repo file (`.hobstack/hooks.json`). Versioned and shared, but agents write in the repo, so an agent could add a
   command HobStack then runs outside the command rules; unclear with several folders. Rejected.
3. Only Claude Code hooks. B events (a task the user drags on the board, with no run) have nobody to fire them. Rejected.

## Events

### A — Claude Code (in runs)

| Event | Filter | Command | Instruction |
|---|---|---|---|
| `PreToolUse` | tool matcher (e.g. `Edit\|Write`, `Bash`) | runs; may deny (exit 2 / `permissionDecision: deny`) | text as context before the tool |
| `PostToolUse` | tool matcher | runs (formatter, lint); its output reaches the agent as Claude Code does | `additionalContext` |
| `Stop` | — | runs; exit 2 / `decision: block` makes the agent continue | `decision: block` + the text as reason, once per stop (`stop_hook_active` true = nothing) |
| `SessionStart` | — | runs; stdout becomes context | `additionalContext` |
| `UserPromptSubmit` | — | runs; stdout becomes context | `additionalContext` |
| `PreCompact` | — | runs | — (not offered) |

All A rules of the project go into **every** run of the project's agents (tasks and chat), and into nothing else (wizard,
draft, cartographer, code notes run, brainstorming: no hooks).

**Every A rule goes through a wrapper**: the hook command in `--settings` is `"<hobstack exe>" hook-run <file>`, where `<file>` is
the rule written by HobStack under `<data>/projects/<pid>/hooks/` (regenerated when the rules change). The wrapper:

- command rules: runs the user's command through the shell (`sh -c` / `cmd /C`) in the run's cwd, passes stdin (Claude Code's
  JSON) through, returns its exit code and output, **except** that it removes a `permissionDecision` of `allow` / `ask` from the
  output (deny stays). That keeps the anti-goal: a hook cannot approve what HobStack's rules deny.
- instruction rules: prints the JSON for the event (above).

### B — HobStack (on tasks)

| Event | Filter | Fires |
|---|---|---|
| Task created | — | after a task is created (board, lead, start_task, recurring, question answer) |
| Report sent | — | after `report_done` was recorded |
| Sent back | — | after Send back (user, reviewer or lead) |
| Needs you | — | a task starts waiting for the user (question, approval, decision, blocked) |
| Run failed | — | a run on the task ended with an error |
| Before move | from column (any / one), to column (any / one) | right before the column changes; the move waits |
| Entered column | column (one) | after the task arrived in that column |

Columns are the board's: Queued, In progress, each own column (stage), Review, Done. "Started" = entered In progress,
"accepted" = entered Done: no separate events (builder may add aliases in the UI picker).

A move is any change of the task's board column, from any path: drag on the board, the agents' tools (report_done → Review,
accept → Done...), Reconcile (Queued → In progress), stages, Stop / Resume, Restore. Status changes inside the same column
are not moves.

### B actions

- **Command**: runs in the folder of the agent the task is assigned to (the project's first folder when unassigned), through
  the shell, with the environment: `HOBSTACK_PROJECT` (id), `HOBSTACK_PROJECT_NAME`, `HOBSTACK_TASK` (T-N),
  `HOBSTACK_TASK_ID`, `HOBSTACK_TASK_TITLE`, `HOBSTACK_AGENT` (assignee name, "" if none), `HOBSTACK_EVENT`,
  `HOBSTACK_FROM`, `HOBSTACK_TO` (column names; move events only). No time limit. Exit code ≠ 0 = failed, recorded, nothing else.
  Not subject to the command rules (the user wrote it).
- **Instruction**: a note to the task's assignee on that task (`messages.task_id`, like the other notes that belong to a task),
  so it wakes the agent like any note. On "Before move" it is delivered together with the move. No assignee = the instruction is
  recorded on the task as skipped.

Several rules on the same event run in the list's order, one after the other.

## Before move: the waiting move

The move must wait for the hooks without holding the team's lock and without blocking the caller (a drag request, an agent's
tool call, Reconcile). Required behavior:

- The task stays in its old column while the hooks run; the card shows "Hook: <name> running…" with a spinner.
- When the last before-move hook ends (any exit code, or Stop hook), the move is applied with **all** the side effects the
  original path would have had (events, notes, Kick, review routing...), then the "entered column" hooks of the new column start.
- A second move of the same task while one is waiting: the builder decides (proposal: refused with a clear message, "a hook is
  running on T-N").
- Restart while a before-move hook runs: at Recover the hook counts as interrupted and nothing is held any more (the state
  was already saved); no hooks fire at Recover.
- The agent's tool call that triggered the move (e.g. report_done) returns normally ("sent; hooks run before it moves to Review").

**Mechanism (decided while planning):** the task's state is saved at once, as today, so every code path keeps reading the truth;
what waits is everything that acts on the new column. While a task is *held*: the board draws it in the column it came from
(the held column), Reconcile starts no run on it and delivers no note tied to it, the stuck detector skips it, and the user's /
agents' new move requests on it are refused. When its before-move hooks end, the hold is lifted, the entered-column hooks
start, the instruction notes are sent and the project is kicked. All 33 `SaveTask` calls in internal/team go through one
`saveTask` that compares the board column before and after. Further moves of a held task made by the same operation (e.g. a
report that is accepted at once) queue their own transition after the current one. The system re-queues (Stop team, server
start) are not moves and fire no hooks.

## Seeing hooks on a task

- Table `hook_runs` (migration 056, with `project_hooks`): project, task (nullable for A runs, which are not recorded), rule,
  event, from / to, status (running / done / failed / stopped / interrupted), exit code, output (last 256 KB), started, ended.
- Card: "Hook: <name> running…" label + spinner, Stop hook.
- Task modal: under the summary, "Running hook <name>" with the event, the command and the live output (SSE event `hook`),
  Stop hook. Finished runs in the history as "Hook <name> · exit 0 · 3m 12s" (task_events `hook`), output expandable.
- Stop hook kills the command's process group (like run Stop); it counts as finished for the waiting move.

A hooks are not shown on the task (they run inside Claude Code; their effects are in the run's output as today).

## A failed hook (decided by the user)

A B command that ends with exit ≠ 0 (or is stopped / interrupted) changes nothing in the task's flow, but it is **visible on the
board**: the card gets a red "Hook failed: <name>" label and the task modal's status line mentions it ("· hook <name> failed"),
until the task's next move (a new move clears it; a hook that fails again sets it again). The failed run is in the history with
its output. No Needs you card, no system notification.

## Decisions made while writing (the writer's calls, to check)

1. **A move** = a change of the task's **board column** as the board draws it (Queued, In progress, an own column, Review,
   Done), compared before and after, from any path (drag, agents' tools including report_done routing and Accept, ownRootTask
   auto-accept, Reconcile, stages, Stop / Resume). Delete (archive) and Restore are not moves and fire no column hooks; Needs you
   / Blocked is not a column (the "Needs you" event covers it).
2. **While a before-move waits**, the task is "moving": Reconcile does not start a run on it and does not count its agent as busy
   because of it; a second move request is refused with "a hook is running on T-N" (user: toast; an agent's tool: that message
   as the tool result, which is not an error loop because the agent gets a clear reason); Stop task / Delete stop the hook (the
   state was already saved, so nothing is undone); comments and edits work as usual.
3. **Entered-column hooks never make anything wait.** Hooks do not fire hooks directly; an instruction note wakes the agent like
   any note, and what the agent then does may fire hooks again (no extra limit, as for any note today).
4. **Instruction delivery**: a note on the task to the assignee **after** the move (for Before move: the assignee once the task
   is in the new column), waiting for the end of an active run like every note. A Before-move rule with only an instruction does
   not make the move wait.
5. **A rules**: the wrapper runs with `HOBSTACK_PROJECT`, `HOBSTACK_PROJECT_NAME`, `HOBSTACK_AGENT`, and on a run on a task
   `HOBSTACK_TASK` / `HOBSTACK_TASK_ID` (set through the run's env). Stop is Claude Code's Stop hook (per turn of the run); the
   Stop instruction fires once per run (`stop_hook_active`). A rows that do not work in `-p` with `dontAsk` when verified are
   dropped from the picker, not shipped half-working.
6. **"Needs you" and "Run failed"** fire on each entry into the state (once per question / approval / decision / block opened;
   once per run that ends with an error). Run failed counts account errors and run errors; not a user Stop, not an interrupted
   run at restart, not the unverified-command re-queue.
7. **Updates and quit**: running B hooks count as work for the automatic update (it waits until none runs, like for agents).
   A manual update, Quit or a restart kills them: they become interrupted and nothing stays held.
   Stop team does not stop hooks.
8. **Concurrency**: at most 4 B command hooks run at once per project; more wait in order (their tasks show "Hook: <name>
   waiting…"). No validation of the command text beyond non-empty and a length cap (4000 characters).

## Managing rules

- Instructions > **Hooks** tab: a list of the project's rules (name, event + filter, command / instruction, on / off), Add,
  edit, delete, reorder within an event. The form groups events as "While an agent works (Claude Code)" and "On tasks (HobStack)".
- API under `/api/projects/{id}/hooks` (list, create, update, delete, order) and `/api/hook-runs/{id}/stop`.
- Changing A rules changes `--settings`, not the system prompt: sessions continue.
- No MCP tool reads or writes the rules.

## Constraints

- Everything in English (UI, docs, comments). Pure Go, no new dependencies.
- Windows: the shell is `cmd /C`; process group kill like the runner.
- Must be verified with the real claude CLI: inline `--settings` hooks fire in `-p` with `--permission-mode dontAsk` and
  `--setting-sources user`, and the wrapper's deny / allow filtering behaves as expected.

## Left to the builder

- The waiting-move mechanism (above).
- Exact names of tables / columns, the rules file format for the wrapper, the hook run output size.
- Whether a before-move instruction alone (no command) makes the move wait (proposal: no, nothing to wait for).

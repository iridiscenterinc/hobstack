# Task summary (short template for the reader) — design

## Intent

When the user opens a task in HobStack, they should see at once **what has to be done**, **what happened** and
**where it stands now**, without reading the agent's brief or report. Today the brief written by a lead is ~1800
characters of free text (each lead structures it differently, the acceptance criteria are sometimes last, sometimes
missing), the report is free text with the important lines buried ("I did not listen to the music", "not pushed"),
and the reason a task is sitting where it is (waiting for another task, stopped at the account limit, sent back 3
times) has to be pieced together from the history.

The reader is only the user, inside HobStack. They want it as short and to the point as possible.

## Goals

- A fixed, short summary at the top of the task modal: Goal, Done when, Outcome, Verified, Not done, For you, plus a
  status line.
- The agents fill the summary through fields of the MCP tools (short, length-checked by HobStack), not through
  free text.
- The status line is computed by HobStack from what it knows for certain, never written by an agent.
- The full brief and the full report stay (the agents need the detail) but sit folded under the summary.

## Non-goals

- Templates per task type (bug / feature / ...): one template for every task.
- A summary on the board card (the card stays as it is).
- A summary for recurring task definitions, project work requests and tasks made from chat questions
  (taskFromQuestion): their tasks simply have no Goal / Done when.
- Generating summaries for old tasks (no AI pass, no backfill): old tasks show only the status line.
- Export / sharing outside HobStack.

## Anti-goals

- Long summaries. Each field is one short line or up to 5 short bullets; anything longer is refused.
- A status line that guesses. If HobStack does not know why a task waits, it says the plain status.
- Extra runs or cost to produce the summary.

## Approaches considered

- **A. Agents fill short fields in the MCP tools (picked).** create_task / start_task take goal + done_when,
  report_done takes outcome / verified / not_done / met; HobStack checks the lengths and computes the status line.
  No extra runs; enforceable.
- B. Only a prompt rule with a fixed markdown format. Cannot be enforced, and the brief stays one text, so the part
  for the user cannot be separated from the part for the agent.
- C. A small model summarizes after each report. Works for old tasks too, but costs a run per report, arrives late
  and can summarize wrongly.

The user picked A.

## Design

### Data

Migration 054 adds to `tasks` (all with defaults, so old rows are valid):

- `goal TEXT NOT NULL DEFAULT ''` — one line, max 120 characters.
- `done_when TEXT NOT NULL DEFAULT '[]'` — JSON array of strings, 0-5 items, each max 120 characters.
- `outcome TEXT NOT NULL DEFAULT ''` — one line, max 160 characters.
- `verified TEXT NOT NULL DEFAULT '[]'` — JSON array, 0-5 items, max 120 each.
- `not_done TEXT NOT NULL DEFAULT '[]'` — JSON array, 0-5 items, max 120 each.
- `done_met TEXT NOT NULL DEFAULT '[]'` — JSON array of 1-based indexes into done_when that the last report says are
  met.

store.Task gets Goal, DoneWhen []string, Outcome, Verified []string, NotDone []string, DoneMet []int. The light task
list of GET /api/projects/{id} leaves them out, like description / result (the card does not use them).

"One line" = no newline after trimming; lengths are in characters (runes), after trimming. Empty bullets are
dropped before counting.

### MCP tools

- **create_task** (both variants) and **start_task**: new arguments `goal` (required) and `done_when` (required, 1-5
  items). Descriptions: goal = "One line: what this task achieves, for the user reading the board (max 120)";
  done_when = "1-5 short checkable statements that are true when the task is done (max 120 each), e.g. 'POST
  /vinde-ti-masina writes a contact lead'". `description` stays and keeps carrying everything the worker needs.
- **report_done**: new `outcome` (required: one line, what the result is, or what blocks you), `verified` (optional,
  0-5: what you actually ran or checked), `not_done` (optional, 0-5: what you did not do or could not check), `met`
  (optional array of integers: the numbers of the task's Done when items that are now true; only offered when the
  task has done_when). `summary` stays as the full report.
- A value over a limit, a missing required field or a `met` number outside the list = a tool error that names the
  field and the limit, so the agent fixes it and calls again. Nothing is truncated silently.
- The turn that shows a task to its worker (prompt.TaskTurn) lists its Done when items numbered, so `met` has
  something to refer to.

Each report_done overwrites outcome / verified / not_done / done_met (the summary shows the latest report). Send back
and reject leave them as they are (the status line says it was sent back).

### Other ways tasks are created

- The New task form on the board gets an optional "Done when" textarea (one item per line, max 5, max 120 each; the
  same server-side check). No Goal field: for the user's own tasks the title is the goal.
- Recurring occurrences, project work requests, taskFromQuestion, packages: no goal / done_when (empty).

### Prompt

A short rule in the system prompt (next to howLeftForUser): goal and outcome are one plain line for the user, no
file paths unless they are the point; done_when items are checkable facts, not steps; verified lists only what you
really ran or looked at; not_done is honest (what you skipped, could not run, or did not check by eye/ear). The
details stay in description / summary.

The notification that hands a report to the reviewer / lead includes the Done when list with the met marks and the
Not done items, so the reviewer checks against them.

### Status line

Computed on the server for GET /api/tasks/{id} (`statusLine: {tone, text}`; tone = neutral | working | waiting |
you | warn | done) from facts HobStack already has. The first matching rule wins:

1. Archived: no line (the modal already shows Deleted).
2. Not Done and the latest run on this task failed with an account error → "Run stopped: <the error's first
   sentence>", e.g. "Run stopped: You've hit your 5-hour limit · resets 7pm" (tone warn), whatever the status (today
   such a task goes to Review for the lead or becomes Blocked; this line only labels what happens now, it changes no
   scheduling). Account errors are recognized by the texts claude writes, taken from real runs: "hit your 5-hour
   limit", "hit your weekly limit", "can't use your Claude subscription", "Can't reach the API server", plus
   runner.IsAuthError. When the task is also Blocked or waiting for the user, " · your call" is appended.
3. Needs the user: an open question on the task → "Waiting for your answer"; an open access request on the task →
   "Waiting for your approval"; review where the user decides → "Waiting for your decision"; blocked →
   "Blocked — your call" (tone you).
4. Stopped by the user → "Stopped by you".
5. Waiting for its open subtasks → "Waiting for T-12, T-14" (max 3 numbers, then "+N"); waiting for a work request in
   another project → "Waiting for <Project>".
6. In progress with a running run → "<Agent> is working"; In progress without → "<Agent>'s turn".
7. Queued → "Queued for <Agent>", plus "after T-N" when the agent is busy on another task.
8. Review → "With <reviewer> for review" or "Waiting for <lead>" (the user case is rule 2).
9. Done → "Done · accepted by <who>" (you / agent name / automatically).

When send_backs > 0 and the task is not Done, " · sent back N×" is appended.

The exact wording above is the intended copy; the builder may shorten it to fit.

### UI (task modal)

At the top of the content column, above everything else:

```
● In progress · Waiting for T-273
Goal        The "Vinde-ți mașina" form saves a lead
Done when   ✓ POST /vinde-ti-masina writes a contact lead
            ✓ validation + Romanian messages
            ○ commit on development
Outcome     The lead is saved; verified in tinker
Verified    • tinker, rolled-back transaction
Not done    • a real HTTP POST (would write to the shared DB)
For you     ☐ listen to the music loop        (the existing To fill in / Your steps items)

▸ Full description   ▸ Full report
```

- Rows with no content are not shown; with nothing but the status line, only that line shows.
- ✓ = in done_met, ○ = not (before any report: all ○).
- "For you" is the existing "Left for you" / "Your steps" box (task_todos, with its tick boxes and key-based redraw)
  moved into the summary: the box no longer appears separately, there is one list. The side column's "Waiting on
  you · N of M" line stays.
- When the task has a summary (goal or outcome set), Description and Report are folded under "Full description" /
  "Full report" (closed by default, the choice kept per modal session); without a summary they show as today.
- What the user acts on is never folded: the Decide box, the question box and the Accept / Send back area stay
  visible under the summary (above the folded sections) when the report is folded.
- Agent names in the summary are bold like elsewhere (md.js agentText).
- The theme contract (docs/themes.md) gets the summary's hook classes.

## Constraints

- Everything in English in code, UI labels and prompts (the agents write the values in whatever language they work in).
- No new dependencies; `go vet`, `go build -race`, the JS module check and the cross-compiles pass.
- Old tasks and old app versions' databases keep working (defaults on every column).

## Calls made without the user (check these)

- The status line only labels how failed runs are handled today; retrying a task automatically after the usage limit
  resets is a separate project (it came out of the send-back analysis, not chosen yet).
- "For you" moves the existing box into the summary instead of showing a second copy.
- The Decide / question / Accept-Send back areas stay unfolded.

## Left to the builder

- Column vs JSON layout details beyond the above, the exact tone colors, the folding markup, and where in team the
  status line is computed (one function, tested per rule).

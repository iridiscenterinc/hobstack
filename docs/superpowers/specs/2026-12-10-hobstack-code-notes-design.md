# Code notes in project memory: design

## Why

Agents spend a large part of a task's tokens rediscovering how the code works: Grep, Glob and Read across many files
to learn a flow another agent (or the same one, in an earlier session) already worked out. The goal is to **lower the
token cost per task**: an agent that needs to know how an area works asks the project memory and gets the answer in a
few hundred tokens instead of 10-20 tool calls through the code.

Success = a lower average context / cost per task on projects that use it (Stats already shows "Avg context" per task
and the spend). The memory must never add a fixed cost to every run.

## Goals

- A second kind of project memory entry, the **code note**: how a part of the code works, a non-obvious decision behind
  it, a trap, a cross-module flow. Tied to the files / folders it describes.
- Code notes are **not** in the per-turn memory index. They reach the agent only when it asks (search / recall) or, on
  a task, as a few key + summary lines that match the task.
- Agents write code notes **as they work**, when they have already paid for the exploration.
- The user can start, from the Memory tab, a **dedicated read-only "init" run** that reads the whole project and writes
  as many code notes as it finds. Optional, never automatic, no fields to fill in.
- Each note knows when it may be **stale**: files it covers were changed by tasks after the note was last confirmed.

## Non-goals

- Semantic / embedding search. The search stays local text matching (made more forgiving, see below).
- Seeing changes made outside HobStack (the user editing in an IDE, git pulls). Staleness only counts `task_changes`.
- Measuring the saving per note (a "tokens saved" metric). The existing Stats cards are the measure for now.
- Code notes in brainstorming, the wizard, the AI draft or the cartographer.

## Anti-goals (a failure even if it works)

- Any run getting more expensive by default: no note bodies pushed into turns, and the index of rules must not grow.
- Notes that lie: an agent trusting an outdated note over the code. Hence staleness, shown wherever a note is read.
- A wiki of trivia: descriptions of single functions or file lists that one Read gives for less.
- Code notes pushing rules / decisions out of the per-turn index.

## Approaches considered

- **A. Extend `project_memory` with a kind and paths (chosen).** One table, the same MCP tools with two new optional
  arguments; history, TTL, lock, the Memory tab, the API and the SSE event are reused. Cost: one table with two
  meanings, so limits, ordering and the index have to filter by kind.
- **B. A separate `code_notes` table and tools.** Cleaner separation, but duplicates history / API / UI, and the agent
  has two places to search (and would sometimes search both, which costs tokens).
- **C. Notes as `CLAUDE.md` files in the project folders** (Claude Code loads them by itself when it reads a folder).
  Rejected: writes into the user's repo and git, no staleness, and every read in that folder pays for the note.

The user chose A. The user chose that agents write notes as they work, plus an optional init run started from a button
in the Memory tab; the init run covers the whole project with no input and no limit set by the user.

## Data (migration 055)

(Built as 055_code_notes.sql: 054_task_summary.sql already existed.)

`project_memory`:
- `kind TEXT NOT NULL DEFAULT 'rule'`: `rule` (every existing entry) or `code`.
- `paths TEXT NOT NULL DEFAULT ''`: JSON `[{"folder": <project_folders.id>, "path": "<relative path>"}]`, only for
  code notes; a path is a file or a folder (a folder covers everything under it). Max 20 per note.
- `confirmed_at TEXT`: when the note was last written or confirmed (see below); NULL for rules.

`project_memory_versions` gets `paths TEXT NOT NULL DEFAULT ''`, so the history shows what the note covered.

Keys share the one key space (`UNIQUE (project_id, key)`), same format (`area.topic`). The kind is fixed when an entry
is created: writing a code note on a rule's key (or the reverse) is an error that names the existing kind. A deleted
entry revived with another kind takes the new kind.

Limits: `MaxMemoryEntries` (200) counts only rules; code notes have their own `MaxCodeNotes = 300` active per project.
Internal, not shown as a setting; the error at the cap tells the agent to update or forget notes instead.

Paths are stored as (folder id, path relative to that folder, `/` separators, no `..`). Accepted input forms:
- absolute, inside one of the project's folders;
- `<folder name>/<relative path>` (the form recall and the UI display on projects with several folders);
- a plain relative path: relative to the writer's folder for an agent; for writers with no folder (the init run, the
  user in the Memory tab) relative to the project's first folder. On a project with several folders the init run's
  turn tells it to always use the `<folder name>/` form, and the Memory tab form has a folder select per path.

As built (internal/store/code_notes.go): with one folder a folder-name prefix is never stripped (the path is taken as
written); with several folders the `<folder name>/` prefix wins, unless that target is missing on disk and the
home-relative path exists. A duplicate key (including a kind conflict) through the API is a 409.

A **new** path (one the note did not already have) that does not exist on disk at write time is refused (a cheap guard
against invented paths); the error lists which. Paths the note already had are kept even if they no longer exist, so
an unchanged re-save still confirms the note. At least one path is required for a code note. (Builder-check calls.)

## Staleness

`store.CodeNoteStaleness(projectID) map[memoryID]int`: for each active code note, the number of distinct **Done**
tasks with a `task_changes` file row (`create` / `update` / `edit` / `delete`, including the Shell and Commit rows from
gitsnap) whose file falls under one of the note's paths, and whose accept time (the latest `accepted` /
`user_accepted` event, else `updated_at`, as in `store.DiagramStaleness`) is after the note's `confirmed_at`.
The note's own task (`task_id`) never counts: its agent is expected to keep the note right while it works.
Queued / In progress / Review work does not count (it may still be sent back or thrown away); archived tasks do not count.
A `task_changes.path` is relative to the folder of the agent that made the change (`agents.folder_id`, NULL = the
project's first folder) or absolute; it is resolved to (folder id, relative path) before matching.

Separately, a path of the note that no longer exists on disk (checked when the note is read: recall, search results,
the task block, the Memory tab) is reported as "path no longer exists: <path>" and also makes the note possibly stale.
(Builder-check calls: Done only with accept time, own task excluded, deletes count, missing paths flagged.)

A note with a count above 0 is **possibly stale**. That is shown:
- in `recall`: "Possibly stale: files it covers changed in 3 tasks since <date> (T-41, T-44, T-50). Verify against the
  code before relying on it; then save it again (same text = confirmed) or fix it.";
- in `search_memory` results and the task lines: a short "(possibly stale)" tag;
- in the Memory tab: an amber "N changes since" badge on the row.

**Confirming:** `remember` on a code note with the same summary, text and paths (today a no-op) sets `confirmed_at = now`
and records a `confirm` version (no other change). Any real update also sets `confirmed_at`. The user's Edit in the
Memory tab sets it too, and the inspector has a "Mark as checked" action that only confirms.

## MCP tools (internal/mcp/tools.go, team/memory.go)

- `remember` gets two optional arguments: `kind` (`rule` default, or `code`) and `paths` (array of strings, required
  when kind is code). Its description gains one sentence on code notes. The reply for a code note says how many paths.
- `recall` works for both kinds; for a code note it adds the paths (as `folder name/relative path` when the project has
  several folders) and the staleness line.
- `search_memory` searches both kinds and becomes forgiving and ranked:
  - the query is folded (`FoldText`) and split into words; an entry scores one point per word found in its key,
    summary, body or paths (a word that is a whole key part or a path segment counts double); entries with zero score
    are dropped; ties go to the more recently updated;
  - a query that looks like a path (contains `/` or a file extension) also matches code notes whose paths contain it or
    are a prefix of it;
  - returns at most 10 lines `- [code] key: summary (possibly stale)` / `- key: summary`; with no match it says so and
    suggests exploring the code (and saving a note after).
- `forget` unchanged (works for both kinds).

## What goes into the turn (team/run.go, prompt/memory.go)

1. **The rules index** (`prompt.MemoryIndex`) lists only `kind = rule`; its limits and order do not change.
2. **One line of code-note areas** after it, in every run that has the memory tools (tasks and chat): `Code notes (how
   the code works; search with mcp__team__search_memory, by words or a file path): billing (6), auth (3), import (2),
   +4 more areas`. Area = the part of the key before the first `.`; ordered by count; at most ~300 characters. No line
   when the project has no code notes. Not in brainstorming.
3. **On a task only**, a block `Code notes that may help with this task (read with mcp__team__recall):` with at most
   5 lines `- key: summary` (+ "(possibly stale)"), chosen by score:
   - paths overlap (strongest): the note covers files in `task_changes` of this task (earlier attempts / send-backs),
     of its parent, and of the other tasks in its thread (`thread_id`);
   - text match: words of the task's title and description (folded, words of 4+ letters, a small stop-word list)
     found in the note's key / summary / paths;
   - a note needs a path overlap or at least two matched words to be listed. No block when nothing qualifies.
   Bodies are never included.

All of this is in the turn, not the system prompt, so sessions keep working.

## Prompt rule (prompt.howCodeNotes, next to howMemory in the system prompt)

For all agents with memory tools, in short:
- Before exploring an area of the code to understand how it works, search the memory first (by words or by a path).
  If a note answers it and is not marked possibly stale, rely on it instead of re-reading the code.
- After you had to explore to understand something that one Read would not tell (a flow across modules, where a value
  really comes from, a trap, why it is done this way), save a code note: `remember` with `kind: "code"`, the files /
  folders it covers in `paths`, the answer in the summary, the flow and the key files in the text. One note per flow or
  area; update the existing note instead of adding a near duplicate.
- Do not save descriptions of single functions, file lists, or task progress.
- If you rely on a note marked possibly stale, check it; then save it again unchanged (confirms it) or fix it. If you
  changed files a note covers and the note is now wrong, update it in the same task.

Code notes are permanent by default (no `expires_in_days`), like rules.

## Init run ("Map the code into memory")

A short-lived, read-only Claude run that reads the project and writes code notes. Modeled on `internal/cartograph`
(one run per project, state in memory, works with the team stopped, Stop, timeout, its own runner spec): a new package
`internal/codenotes`, or a new mode in cartograph if that turns out simpler (builder's call; the behavior below is what
matters).

- **Started only by the user**, from the Memory tab button. No fields, no options. Model: sonnet (like the cartographer's
  default), no picker.
- Reads the project's folders (`--add-dir` for the others), not the linked projects. Tools: Read / Glob / Grep / LS and
  the MCP tools `remember` (forced to kind code; rules refused), `forget` (code notes only), `search_memory`, `recall`.
- The turn lists the folders with ids and **the existing code notes** (key, summary, paths, staleness). The rule: write
  as many notes as the project deserves, one per flow / area, following the same rules as howCodeNotes; update stale
  notes that changed (same key), confirm the ones it checked and that are still right, forget the ones that no longer
  match the code; do not duplicate existing keys. It must not touch rules or locked notes.
- Author name on the notes: "HobStack" (like the TTL sweep); the versions record it.
- Timeout: 30 minutes (reading a whole codebase); hitting it keeps the notes already saved. The note cap is the only
  limit on the number of notes.
- Running it again later is the same button: it refreshes (stale first) and fills gaps.
- Its cost is shown in the Memory tab (last run: when, cost, notes added / updated / forgotten, error if any) and,
  like the cartographer, does not go into the agents' Total cost. Stored like the map's state (a small
  `project_memory_runs` row or columns next to it, builder's call).
- API: `POST /api/projects/{id}/memory/map` (409 when running), `POST .../memory/map/stop`, the state in
  `GET /api/projects/{id}/memory/map` (as built: `{status, last}`, not inside `GET .../memory`); progress through the existing SSE event `memory`.

## Memory tab (memory.js)

- A **Rules | Code** switch above the table (the choice kept in localStorage like the area filter). The area filter and
  search work within the chosen kind. Counts on the switch.
- Code rows show the paths compactly (first path + "+N") and the amber stale badge. In the inspector: the paths, each
  opening the code explorer at that file (a folder opens the explorer on it), the staleness line with the task refs
  (clickable), "Mark as checked", Edit (summary, text, paths), Lock, Delete, the history (with paths).
- The user can add a code note with + Add (kind chosen in the form; paths entered as relative paths, validated by the API).
- The init button lives in the Code view's header: "Map the code into memory" when there are no code notes, "Refresh
  code notes" after; while running, a status line with Stop; after, the last run's summary line. Empty Code view: one
  sentence on what code notes are, plus the button.
- The "memory index is full" warning and "Not in turn" labels apply only to rules.

## API changes

- `GET /api/projects/{id}/memory` entries gain `kind`, `paths` (with folder names), `confirmedAt`, `stale` (count) and
  `staleTasks` (refs). The init run's state is not here: it is served by `GET /api/projects/{id}/memory/map`
  (`{status, last}`).
- `POST /api/projects/{id}/memory` and `PUT /api/memory/{id}` accept `kind` (create only) and `paths`.
- `POST /api/memory/{id}/confirm`.

## Tests

Store: migration on existing rows (all become rules), kind conflict errors, separate caps, path normalization /
refusal, confirm on identical write, staleness (file under a folder path, agent folder resolution, archived tasks
ignored, changes before `confirmed_at` ignored). Search ranking and path queries. Prompt: rules index without code notes,
the areas line, the task block (overlap beats words, two-word minimum, max 5, no bodies). The init run's turn and its
tool restrictions (no rules, no locked notes).

## Left to the builder

- Package layout of the init run (new package vs a cartograph mode) and where its state is stored.
- Exact stop-word list and scoring weights, as long as the behavior above holds.
- UI details of the switch, badges and inspector beyond what is described.

## Rollout note

howCodeNotes is part of the system prompt, so each agent starts a new Claude session once after the update.

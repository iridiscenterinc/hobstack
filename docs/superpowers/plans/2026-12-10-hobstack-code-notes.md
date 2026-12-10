# Code notes in project memory: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A second kind of project memory entry (code notes: how the code works, tied to paths, with staleness) that
agents write as they work and read on demand, plus an optional user-started init run that writes them for the whole project.

**Architecture:** `project_memory` gets `kind`, `paths`, `confirmed_at` (migration 054). Path resolution, staleness
and ranked search live in `internal/store`; the turn text in `internal/prompt`; the MCP tools in `internal/team` +
`internal/mcp`; the init run is a new package `internal/codenotes` modeled on `internal/cartograph`; the Memory tab
gets a Rules | Code switch.

**Tech Stack:** Go (stdlib, modernc.org/sqlite), vanilla JS modules, `node --test` for JS logic.

**Spec:** `docs/superpowers/specs/2026-12-10-hobstack-code-notes-design.md` (read it first; this plan does not repeat its rationale).

## Global Constraints

- `go vet ./...` and `go build -race ./...` pass; `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack` and `GOOS=windows go build ./cmd/hobstack` pass.
- JS in `internal/web/static/js` is checked as a module: copy to `.mjs` and `node --check`; JS logic tests run with `node --test scripts/jstest/*.test.mjs`.
- Everything in English (UI text, errors, prompts, comments, commits).
- Limits: `MaxCodeNotes = 300` active code notes per project; `MaxMemoryEntries` (200) counts only rules; max 20 paths per note; task block max 5 lines; areas line max ~300 characters; init run timeout 30 min, model `sonnet`.
- No note body is ever put into a turn automatically. The rules index (`prompt.MemoryIndex`) lists only rules.
- Code notes are not shown to brainstorming, the wizard, the AI draft or the cartographer.
- Minimal dependencies: nothing new in go.mod.

## Review Focus

1. **A project with several folders and a note path without a folder prefix**: an agent's plain relative path resolves against *its own* folder, a user / init-run path against the first folder; `<folder name>/x` always wins when the first segment is a folder name. Test in Task 2.
2. **The agent edits files and then saves the note in the same task, and the task is accepted later**: the note must not be stale (own task excluded). Test in Task 3.
3. **A covered file is deleted (gitsnap `delete` row, or gone from disk)**: the note shows as stale with "path no longer exists", and an unchanged re-save still confirms it (the missing path was already on the note). Tests in Tasks 2 and 3.
4. **`remember` with kind code on an existing rule key (and the reverse)**: a clear error naming the existing kind, nothing written. Test in Task 1.
5. **Old clients / existing data**: existing entries become rules, the rules index output is byte-identical for a project with no code notes, and a `remember` without `kind` behaves exactly as before. Tests in Tasks 1 and 5.

Known effect (accepted): adding `howCodeNotes` to the system prompt changes every agent's prompt hash, so each agent starts a new Claude session once after the update (the existing "instructions changed" path).

---

### Task 1: Migration 054 and the store model

**Files:**
- Create: `internal/store/migrations/054_code_notes.sql`
- Modify: `internal/store/memory.go`
- Test: `internal/store/memory_test.go`

**Interfaces:**
- Produces:
  - `const MemoryKindRule = "rule"`, `MemoryKindCode = "code"`, `MaxCodeNotes = 300`, `MaxNotePaths = 20`
  - `type NotePath struct { Folder int64 \`json:"folder"\`; Path string \`json:"path"\` }` (Path: relative to the folder, `/` separators)
  - `Memory` gains `Kind string \`json:"kind"\``, `Paths []NotePath \`json:"paths"\``, `ConfirmedAt *time.Time \`json:"confirmedAt"\``
  - `MemoryWrite` gains `Kind string` ("" = rule on a new entry, keep on an existing one) and `Paths []NotePath` (nil = keep existing)
  - `MemoryVersion` gains `Paths []NotePath \`json:"paths"\``; new action `"confirm"`
  - `var ErrCodeNotesFull` ("the project has the maximum of 300 code notes: update or forget old ones")
  - `type MemoryKindError struct{ Key, Existing string }` with `Error()` = `<key> is a <existing> entry; use another key` (the API maps it to 400)
  - `func (s *Store) ConfirmMemory(id int64, by MemoryWrite) error` (sets `confirmed_at = now`, adds a `confirm` version; error on a rule or a deleted entry)

- [ ] **Step 1: Write the migration** `054_code_notes.sql`: `ALTER TABLE project_memory ADD COLUMN kind TEXT NOT NULL DEFAULT 'rule'`, `ADD COLUMN paths TEXT NOT NULL DEFAULT ''`, `ADD COLUMN confirmed_at TEXT`; `ALTER TABLE project_memory_versions ADD COLUMN paths TEXT NOT NULL DEFAULT ''`; and the init run's state table:
  ```sql
  CREATE TABLE project_memory_runs (
    project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    ran_at TEXT, model TEXT NOT NULL DEFAULT '', cost_usd REAL NOT NULL DEFAULT 0,
    added INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL DEFAULT 0, forgotten INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '');
  ```
- [ ] **Step 2: Write the failing tests** in `memory_test.go`:
  - `TestExistingEntriesAreRules`: an entry written without Kind has `Kind == "rule"`, `Paths == nil`, `ConfirmedAt == nil`.
  - `TestCodeNoteKindFixed`: create `billing.flow` as code with one path; a rule write on the same key returns `MemoryKindError{Key: "billing.flow", Existing: "code"}`; the reverse too; after `ForgetMemory`, a rule write on the key succeeds and the entry is a rule.
  - `TestCodeNoteRequiresPath`: kind code with no paths -> `MemoryInputError`; 21 paths -> `MemoryInputError`.
  - `TestSeparateCaps`: with 200 rules, a code note still saves; with `MaxCodeNotes` code notes (loop inserts), another code note returns `ErrCodeNotesFull` and a rule still saves (use a lowered test hook only if the loop is slow; otherwise insert directly).
  - `TestCodeNoteConfirmOnIdenticalWrite`: identical code write returns `changed == false`, `ConfirmedAt` moves forward, `MemoryHistory` top action is `confirm`; identical *rule* write adds no version (unchanged behavior).
  - `TestConfirmMemory`: on a code note sets ConfirmedAt and a `confirm` version; on a rule returns an error.
  - `TestVersionsKeepPaths`: the `set` version carries the paths written.
- [ ] **Step 3: Run** `go test ./internal/store -run 'Rules|CodeNote|SeparateCaps|ConfirmMemory|VersionsKeepPaths'` -> FAIL (fields / functions missing).
- [ ] **Step 4: Implement** in `memory.go`: columns in `memoryCols` / `scanMemory` (paths as JSON, `''` = nil), kind check and per-kind count in `setMemoryTx` (count only active entries of the same kind), `confirmed_at = now` on every code write that changes something and on an identical code write (plus the `confirm` version), paths in `addMemoryVersion` / `MemoryHistory`, `ConfirmMemory` via `memoryChange`. `ErrMemoryFull` stays for rules.
- [ ] **Step 5: Run** `go test ./internal/store` -> PASS (old memory tests unchanged).
- [ ] **Step 6: Commit** `git commit -m "Code notes: kind, paths and confirmation in project memory (migration 054)"`

### Task 2: Path resolution

**Files:**
- Create: `internal/store/code_notes.go`
- Test: `internal/store/code_notes_test.go`

**Interfaces:**
- Consumes: `NotePath`, `Folder`, `HomeFolder` (folders.go)
- Produces:
  - `func ResolveNotePath(folders []Folder, home Folder, raw string) (NotePath, error)`: absolute inside a folder -> that folder; first segment equal to a folder's `Name` (case-sensitive) -> that folder; otherwise relative to `home`. Cleans, `/` separators, refuses `..` escapes, absolute paths outside all folders and empty input (`MemoryInputError`). `"."` / the folder itself -> Path `""` (the whole folder).
  - `func NotePathAbs(folders []Folder, p NotePath) (string, bool)`
  - `func NotePathLabel(folders []Folder, p NotePath) string`: `path` with one folder, `<folder name>/<path>` with several.
  - `func MissingNotePaths(folders []Folder, paths []NotePath) []NotePath` (`os.Stat`; unknown folder = missing)
  - `func (s *Store) ResolveNotePaths(projectID int64, home Folder, raw []string, keep []NotePath) ([]NotePath, error)`: resolves, de-duplicates, max `MaxNotePaths`; a resolved path not in `keep` that is missing on disk -> `MemoryInputError` listing the labels of all such paths.
  - `func NoteCovers(note, file NotePath) bool`: same folder and (`note.Path == ""` or equal or `file.Path` has prefix `note.Path + "/"`).

- [ ] **Step 1: Write the failing tests** (`t.TempDir()` folders "api" and "web" with real files):
  - `TestResolveNotePath`: `"src/a.go"` with home=web -> {web, src/a.go}; `"api/src/a.go"` with home=web -> {api, src/a.go}; absolute `<api>/src/a.go` -> {api, src/a.go}; `"../x"` and `/etc/passwd` -> error; `"."` -> {home, ""}.
  - `TestResolveNotePathsMissing`: a new missing path -> error whose message contains its label; the same missing path present in `keep` -> accepted.
  - `TestNoteCovers`: folder note covers files under it, `src/a` does not cover `src/ab.go`, other folder never.
  - `TestNotePathLabel`: one folder -> bare path; two -> `web/src/a.go`.
- [ ] **Step 2: Run** `go test ./internal/store -run 'NotePath|NoteCovers'` -> FAIL.
- [ ] **Step 3: Implement** in `code_notes.go`.
- [ ] **Step 4: Run** the same -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Code notes: path resolution and checks"`

### Task 3: Staleness and the task's touched paths

**Files:**
- Modify: `internal/store/code_notes.go`
- Test: `internal/store/code_notes_test.go`

**Interfaces:**
- Consumes: Task 2's `NoteCovers`, `MissingNotePaths`; `task_changes`, `task_events`, `agents.folder_id`
- Produces:
  - `type NoteStaleness struct { Tasks []string \`json:"tasks"\`; Missing []NotePath \`json:"missing"\` }`, `func (n NoteStaleness) Stale() bool`
  - `func (s *Store) CodeNoteStaleness(projectID int64) (map[int64]NoteStaleness, error)` (keyed by memory id; only code notes with something to report)
  - `func (s *Store) TaskTouchedPaths(taskID int64) ([]NotePath, error)`: file paths from `task_changes` (kinds create / update / edit / delete) of the task, its parent and every task with the same thread (`thread_id` = the task's thread, or the thread root itself), de-duplicated
  - internal `changePath(folders []Folder, agentFolder *int64, path string) (NotePath, bool)` shared by both

- [ ] **Step 1: Write the failing tests**:
  - `TestStalenessDoneOnly`: note confirmed at T0; a Done task accepted after T0 that edited a covered file -> `Tasks == ["T-n"]`; an In progress task with the same change -> not counted; an archived Done task -> not counted.
  - `TestStalenessOwnTaskExcluded`: the note's `task_id` task edits a covered file after the note and is accepted -> not stale.
  - `TestStalenessAcceptTime`: a task whose changes are before T0 but accepted after T0 -> counted (accept time is what matters, as `DiagramStaleness`); accepted before T0 -> not counted.
  - `TestStalenessDeleteAndMissing`: a `delete` row counts; a path removed from disk appears in `Missing` with no task.
  - `TestStalenessAgentFolder`: a change by an agent whose folder is "web" with relative path `src/a.go` matches a note on {web, src/a.go} and not {api, src/a.go}.
  - `TestTaskTouchedPaths`: changes of the task, its parent and a sibling in the thread are returned once each; another thread's are not.
- [ ] **Step 2: Run** `go test ./internal/store -run 'Staleness|TouchedPaths'` -> FAIL.
- [ ] **Step 3: Implement**: one query for Done, non-archived tasks of the project with file changes and their accept time (`COALESCE(MAX accepted/user_accepted event, t.updated_at)`), restricted to accept time after the oldest `confirmed_at`; resolve each change path once, then match notes in Go.
- [ ] **Step 4: Run** -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Code notes: staleness from accepted tasks and missing paths"`

### Task 4: Ranked, forgiving search

**Files:**
- Modify: `internal/store/memory.go` (`SearchMemory`)
- Test: `internal/store/memory_test.go`

**Interfaces:**
- Produces: `SearchMemory(projectID int64, query string, limit int) ([]Memory, error)` (same signature, both kinds) and pure `func memoryScore(m Memory, words []string, folders []Folder) int`.

Scoring (exact): folded words of the query; for each word, +2 if it equals a key part (split on `.`, `_`, `-`) or a path segment (split on `/`, and the file name without extension), else +1 if it is contained in key, summary, body or any path label. A query containing `/` or a `.ext` suffix also adds +5 for each code-note path where the query (folded, as a label or bare path) contains the note path or the note path contains it. Score 0 = dropped; order by score desc, then `updated_at` desc; `limit` as before.

- [ ] **Step 1: Write the failing tests**: `TestSearchAnyWord` (a query with one matching and one unknown word still finds the entry; the old behavior returned nothing); `TestSearchRanksKeyPartHigher`; `TestSearchByPath` (`app/Billing/Invoice.php` finds the note on folder path `app/Billing`); `TestSearchBothKinds`.
- [ ] **Step 2: Run** `go test ./internal/store -run Search` -> FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/store` -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Project memory: ranked search by words and paths"`

### Task 5: Turn text and the prompt rule

**Files:**
- Modify: `internal/prompt/memory.go`, `internal/prompt/prompt.go` (the `how` list, line ~274)
- Test: `internal/prompt/memory_test.go`

**Interfaces:**
- Consumes: `store.Memory` with `Kind` / `Paths`, `store.NoteCovers`, `store.FoldText`
- Produces:
  - `MemoryIndex` / `MemoryIndexShown`: skip entries whose `Kind == "code"` (signatures unchanged)
  - `func CodeNoteAreas(notes []store.Memory) string`: `""` with no code notes, else exactly `Code notes (how the code works; search with mcp__team__search_memory, by words or a file path): billing (6), auth (3), +4 more areas`; areas = key part before the first `.`, ordered by count desc then name, cut before 300 characters with `+N more areas`
  - `func CodeNotesForTask(notes []store.Memory, stale map[int64]bool, touched []store.NotePath, title, description string) string`: header `Code notes that may help with this task (read with mcp__team__recall):`, lines `- key: summary` + ` (possibly stale)`; score = 10 per touched file covered + 1 per matched word (folded words of 4+ letters of title+description, minus a stop-word list of common English words such as "this", "that", "with", "from", "should", "when", "make", "into"); qualify = at least one covered file or 2 matched words; max 5, by score then `updated_at`; `""` when none
  - `const howCodeNotes` (text from the spec's "Prompt rule" section, as one paragraph, naming `mcp__team__search_memory`, `mcp__team__remember` with `kind: "code"` and `paths`, `mcp__team__recall`), appended right after `howMemory`

- [ ] **Step 1: Write the failing tests**: `TestMemoryIndexSkipsCode` (a mix -> code keys absent; a rules-only list produces the same string as before: compare with a golden string from the current implementation); `TestCodeNoteAreas` (ordering, cut-off, empty); `TestCodeNotesForTask` (overlap beats words, one matched word alone does not qualify, max 5, stale tag, no body text in the output).
- [ ] **Step 2: Run** `go test ./internal/prompt -run 'MemoryIndex|CodeNote'` -> FAIL.
- [ ] **Step 3: Implement**; add `howCodeNotes` to `System` and update any golden system-prompt test.
- [ ] **Step 4: Run** `go test ./internal/prompt` -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Prompt: code note areas, task hints and the code notes rule"`

### Task 6: MCP tools and the run turn

**Files:**
- Modify: `internal/mcp/server.go` (Backend interface, `remember` dispatch), `internal/mcp/tools.go` (`remember` schema), `internal/team/memory.go`, `internal/team/run.go` (after line ~118), every `mcp.Backend` implementation / test fake that has `Remember`
- Test: `internal/team/memory_test.go`, `internal/mcp` tests if they list tool schemas

**Interfaces:**
- Consumes: Tasks 1-5
- Produces:
  - `type RememberInput struct { Key, Summary, Text, Task string; ExpiresInDays *int; Kind string; Paths []string }` in `internal/mcp`; `Backend.Remember(c Caller, in RememberInput) (string, error)`
  - `remember` schema adds `kind` (enum `rule`, `code`; description "code = how a part of the code works, with paths") and `paths` (array of strings: "Files or folders the note covers, relative to your folder, `<folder name>/path`, or absolute; required for kind code"); the tool description adds one sentence on code notes
  - `func (t *Team) codeNoteTurn(p store.Project, taskID int64) string` (areas line + task block; logs and returns "" on error)

Replies (exact prefixes): new code note `Saved code note <key> (<n> paths).`; identical code write `Confirmed <key>; it matches the code.`; `recall` on a code note appends `\nCovers: <label>, <label>` and, when stale, `\nPossibly stale: files it covers changed in <n> tasks since <date> (T-1, T-2). Verify against the code before relying on it; then save it again unchanged (confirms it) or fix it.` and/or `\nPath no longer exists: <label>`; `search_memory` lines `- [code] key: summary (possibly stale)` / `- key: summary`; no match: `No memory matches "<q>". Explore the code; if you learn how it works, save a code note.`

- [ ] **Step 1: Write the failing tests** in `team/memory_test.go`: `TestRememberCodeNote` (paths relative to the agent's folder stored with its folder id; the reply text), `TestRememberCodeNoteMissingPath` (error lists the path), `TestRememberConfirm`, `TestRememberWithoutKindUnchanged` (old call shape -> rule, same reply as before), `TestRecallCodeNoteStale`, `TestSearchMemoryTags`, `TestRunTurnCodeNotes` (a task run's turn contains the areas line and the task block; a chat run only the areas line; a brainstorming turn neither; the rules index has no code keys).
- [ ] **Step 2: Run** `go test ./internal/team -run 'Remember|Recall|SearchMemory|RunTurnCodeNotes'` -> FAIL.
- [ ] **Step 3: Implement**: `Remember` resolves paths with `store.HomeFolder(agent, folders)` and `ResolveNotePaths(..., keep = existing note's paths)`; in `run.go`, after the memory index and only when `card == nil`, append `t.codeNoteTurn(p, taskID)`.
- [ ] **Step 4: Run** `go test ./internal/team ./internal/mcp` -> PASS; `go vet ./...`.
- [ ] **Step 5: Commit** `git commit -m "Code notes: remember / recall / search_memory and the turn"`

### Task 7: The init run (internal/codenotes)

**Files:**
- Create: `internal/codenotes/codenotes.go`, `internal/codenotes/prompt.go`, `internal/codenotes/codenotes_test.go`
- Modify: `internal/mcp/server.go` (`Caller.NotesRunID string`), `internal/mcp/tools.go` (tools for `NotesRunID`: `remember`, `recall`, `search_memory`, `forget`), `internal/store/code_notes.go` (run state), `cmd/hobstack/main.go` (wiring), `internal/web/server.go` (`SetCodeNotes`)

**Interfaces:**
- Consumes: Tasks 1-4 (store), the `runner` Starter interface as in cartograph
- Produces:
  - `const Timeout = 30 * time.Minute`, `const Model = "sonnet"`, `const Author = "HobStack"`, `var ErrBusy`
  - `type Input struct { ProjectID int64; Name, Goal string; Folders []store.Folder; Env []string }`
  - `type Status struct { Running bool \`json:"running"\`; StartedAt time.Time \`json:"startedAt,omitzero"\`; Added, Updated, Forgotten int }`
  - `func New(st Starter, db *store.Store, publish func(projectID int64), baseURL, tempRoot string) *Manager`; methods `Start(Input) (Status, error)`, `Stop(projectID int64) error`, `Status(projectID int64) Status`, `Wrap(inner mcp.Backend) mcp.Backend`
  - store: `type NotesRun struct { RanAt *time.Time; Model string; CostUSD float64; Added, Updated, Forgotten int; LastError string }` (json camelCase), `func (s *Store) GetNotesRun(projectID int64) (NotesRun, error)`, `func (s *Store) RecordNotesRun(projectID int64, r NotesRun) error`

Behavior: same structure as `cartograph.Manager` (one run per project, token -> run, `Resolve` returns `mcp.Caller{ProjectID, NotesRunID}`, timeout stops the run and keeps the saved notes, `finish` records the run and publishes). Allowed tools: Read, Glob, Grep, LS and the four memory tools; same deny list as cartograph; `--add-dir` for the project's other folders (not linked projects). The wrapped backend: `Remember` forces kind code, home = first folder, author `Author` (agent id 0), refuses an existing rule key or a locked note; `Forget` refuses rules and locked notes; `Recall` / `SearchMemory` delegate to team (no agent needed: guard `GetAgent` for agent id 0 there if necessary). Errors: timeout -> "Mapping took too long (30 min). The notes saved so far stay; run it again to continue."; done with nothing added / updated / confirmed on a project with no code notes -> "The AI did not save any code note. Try again."
Turn (`prompt.go`): project name and goal; folders as `- <name>: <path>` and, with several folders, "Always write paths as <folder name>/<path>"; the existing code notes (key, summary, path labels, `(possibly stale: ...)`); the task text from the spec's "Init run" section. System prompt: read-only, read before writing, one note per flow / area, the howCodeNotes content rules, never touch rules or locked notes.

- [ ] **Step 1: Write the failing tests** (fake Starter, as in `cartograph_test.go`): `TestStartBusy`, `TestRememberForcedCode`, `TestRememberRefusesRuleKeyAndLocked`, `TestForgetRefusesRules`, `TestTimeoutKeepsNotesAndRecordsError`, `TestFinishRecordsCounts`, `TestTurnListsNotesAndFolderPrefix`, plus `TestNotesRun` in store (record / get round trip).
- [ ] **Step 2: Run** `go test ./internal/codenotes ./internal/store -run 'NotesRun|Start|Remember|Forget|Timeout|Finish|Turn'` -> FAIL.
- [ ] **Step 3: Implement**; wire in `main.go`: `nm := codenotes.New(mgr, st, func(pid int64) { hub.Publish(pid, "memory", nil) }, url, filepath.Join(paths.Root, "setup"))`, `mcp.NewServer(nm.Wrap(cm.Wrap(dm.Wrap(sm.Wrap(tm)))))`, `webSrv.SetCodeNotes(nm)`.
- [ ] **Step 4: Run** `go test ./...`, `go vet ./...`, `go build -race ./...` -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Code notes: the init run (internal/codenotes)"`

### Task 8: Memory API

**Files:**
- Modify: `internal/web/api_memory.go`, `internal/web/server.go` (routes)
- Test: `internal/web/memory_test.go`

**Interfaces:**
- Consumes: Tasks 1-3, 7
- Produces (JSON):
  - `GET /api/projects/{id}/memory` rows add `pathLabels []string`, `stale NoteStaleness|null` (with `missing` as labels in `missingLabels []string`), `inIndex` false for code notes
  - `POST /api/projects/{id}/memory` accepts `kind` and `paths []{folder int64, path string}` (the form's folder select) — resolved with the folder id given, existence checked
  - `PUT /api/memory/{id}` accepts optional `paths` (absent = keep)
  - `POST /api/memory/{id}/confirm` -> 200 with the entry (400 on a rule)
  - `GET /api/projects/{id}/memory/map` -> `{status: codenotes.Status, last: store.NotesRun}`; `POST /api/projects/{id}/memory/map` -> 202 (409 when running, 503 when `codenotes` is nil); `POST /api/projects/{id}/memory/map/stop`
  - `MemoryKindError` and `ErrCodeNotesFull` -> 400

- [ ] **Step 1: Write the failing tests**: create a code note through POST (paths with folder ids), list it with `pathLabels` and `stale` null, PUT new paths, confirm, kind conflict 400, map start 202 then 409 with a fake starter, stop.
- [ ] **Step 2: Run** `go test ./internal/web -run Memory` -> FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/web` -> PASS.
- [ ] **Step 5: Commit** `git commit -m "Memory API: code notes, confirm and the init run"`

### Task 9: Memory tab

**Files:**
- Create: `internal/web/static/js/memory-logic.js`, `scripts/jstest/memory.test.mjs`
- Modify: `internal/web/static/js/memory.js`, the stylesheet that holds the Memory tab's styles

**Interfaces:**
- Consumes: Task 8's JSON
- Produces (memory-logic.js, pure): `byKind(rows, kind)`, `kindCounts(rows) -> {rule, code}`, `pathSummary(labels) -> "a/b.go +2"` (`""` for none), `staleText(stale) -> "3 changes since"` / `"path missing"` / `""`

UI (texts exact): switch `Rules (N) | Code (N)` above the table, kept in localStorage `hobstack-memory-kind-<pid>` (default rules); area filter and search work inside the kind. Code rows: the `pathSummary` under the summary and an amber badge `staleText`. Inspector for a code note: `Covers` list (each label opens the code explorer on that file / folder via the existing `openCodeExplorer`), the staleness line with clickable T-refs, `Mark as checked` (POST confirm), Edit (summary, text, paths as rows of folder select + path input, + Add path), Lock, Delete, history with paths. `+ Add` gets a Kind select; Kind code shows the paths rows. Code view header: button `Map the code into memory` (no code notes) / `Refresh code notes`; while running `Mapping the code… · Stop`; after: `Last mapped <ago> · $<cost> · <added> added, <updated> updated, <forgotten> removed` or the error in amber. Empty Code view text: `Code notes explain how parts of the code work, so agents read a note instead of searching the code again. Agents add them as they work, or map the whole project now.` The "memory index is full" warning and "Not in turn" labels only in the Rules view. Refetch on the SSE `memory` event (already handled).

- [ ] **Step 1: Write the failing JS test** `scripts/jstest/memory.test.mjs` for the four functions (counts, filtering, `pathSummary(["a"])=="a"`, `pathSummary(["a","b","c"])=="a +2"`, `staleText({tasks:["T-1","T-2","T-3"]})=="3 changes since"`, `staleText({tasks:[],missing:["x"]})=="path missing"`).
- [ ] **Step 2: Run** `node --test scripts/jstest/memory.test.mjs` -> FAIL.
- [ ] **Step 3: Implement** memory-logic.js, then memory.js.
- [ ] **Step 4: Run** the JS test -> PASS; `node --check` on `.mjs` copies of both files.
- [ ] **Step 5: Verify in the browser** (memory: verify UI with Chrome headless screenshots): a project with rules and code notes, both views, a stale note, the inspector, the init button state; at 1080 px wide and below (inspector above the table).
- [ ] **Step 6: Commit** `git commit -m "Memory tab: Rules | Code, code notes inspector and the init run"`

### Task 10: Docs

**Files:**
- Modify: `CLAUDE.md` (a "Done (code notes, spec in ...)" paragraph after the project memory paragraphs, in the file's style), `docs/superpowers/specs/2026-12-10-hobstack-code-notes-design.md` only if the implementation had to deviate (e.g. the init run state served by `GET .../memory/map` instead of inside `GET .../memory`: note it there)

- [ ] **Step 1: Write the CLAUDE.md paragraph** (migration 054, store/code_notes.go, the tools' new arguments, the turn lines, internal/codenotes, the API, the Memory tab, the one-time session reset).
- [ ] **Step 2: Run** the full checks: `go vet ./... && go build -race ./... && go test ./... && GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack && GOOS=windows go build ./cmd/hobstack && node --test scripts/jstest/*.test.mjs` -> all pass.
- [ ] **Step 3: Commit** `git commit -m "Docs: code notes"`

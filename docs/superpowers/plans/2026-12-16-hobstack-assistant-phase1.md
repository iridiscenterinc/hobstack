# HobStack Assistant, Phase 1 (panel, guide, troubleshooting) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A global HobStack assistant (floating ✦ button + ⌘K) that answers about any part of the app from a user guide,
reads the app's state and log to explain errors, opens the right page, and prefills a bug report. No change tools yet
(Phase 2 plan, written after this ships).

**Architecture:** A new package `internal/assistant` runs `claude -p` (stream-json, `--resume`) per user message, one run
at a time, with only its own MCP tools (Caller.AssistantRunID). Conversation and state live in SQLite (migration 062);
preferences in app.json. The web server exposes /api/assistant*, pushes live updates on the app-level SSE stream
(`/api/events`, type "assistant"), and the UI is `assistant.js` (panel) + `assistant-logic.js` (tested rules).

**Tech Stack:** Go (stdlib, modernc sqlite), vanilla JS modules, node --test.

**Spec:** docs/superpowers/specs/2026-12-16-hobstack-assistant-design.md (sections "What the user sees", "How it works"
minus "Batches, Apply, Undo" and the change tools, "The user guide", "Troubleshooting", "Data and API", "Phases" step 1).

## Global Constraints

- Everything in the project in English: UI text, prompts, help pages, comments, commit messages. The assistant answers in
  the user's language (system prompt says so).
- An MCP tool keeps one schema whatever the caller or state (CLAUDE.md Conventions).
- The turn goes to `claude -p` on stdin (`runner.Spec.Prompt`), never as an argument.
- The assistant run has no built-in Claude tools: `--permission-mode dontAsk`, a deny list of every built-in tool
  (Read, Glob, Grep, LS, Write, Edit, MultiEdit, NotebookEdit, Bash, WebFetch, WebSearch, Agent, TaskCreate, TaskUpdate,
  TaskList, TaskGet, TodoWrite), allow only `mcp__team__*` names of its tools, `--strict-mcp-config`.
- Mode / model / effort / account / button visibility live in app.json (`appprefs.Prefs.Assistant`); the mode goes in the
  turn, never in the system prompt (changing it must not reset the session).
- Model default `sonnet`; account default Default (no account Env); its cost never counts in a project's Total cost.
- The assistant never sees secrets: api_get uses an allowlist without secret-bearing routes, and every text it reads
  (API responses, log) goes through `web.redactLogLine`-equivalent redaction.
- Tests never touch :7777 or ~/.hobstack; UI checked with headless Chrome screenshots on a test instance (temp HOME,
  another port).
- `go vet ./...`, `go test ./...`, `node --test scripts/jstest/*.test.mjs`, and the cross builds
  (`GOOS=windows go build ./cmd/hobstack`, `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack`) pass after every task.
- Theme hooks `.hs-assistant-button` and `.hs-assistant-panel` are a stable contract (docs/themes.md).

## Review Focus

- A message sent while a run is working: it must wait and go in the next run's turn (not start a second run, not get
  lost). Test in Task 5.
- The run fails to start or fails sign-in (no Claude, Default not logged in, a deleted stored account): the panel shows
  a plain message with a link to Settings → Claude accounts / the setup page, and the next message can retry. Test in
  Task 5 (fake starter error, auth error outcome).
- api_get asked for a route outside the allowlist, a path with `..`, a query string with a token, or a route that
  returns secrets: refused or redacted, never passed through. Test in Task 4.
- ⌘K text that is a project or task name but looks like a sentence ("SelfAWB API tests", "Fix login page"): two to three
  words stay a search; the sentence rule needs 4+ words or a "?". Test in Task 7.
- The page closed or another tab open: `open_page` navigates only the tab that sent the latest message (client id), and
  a tab that was closed just drops it. Test in Task 6 (event carries the client id) and Task 8 (only matching tab acts).

---

### Task 1: Storage (migration 062, store functions)

**Files:**
- Create: `internal/store/migrations/062_assistant.sql`
- Create: `internal/store/assistant.go`
- Modify: `internal/store/runs.go` (add FailedRuns)
- Modify: `internal/store/store_test.go` (user_version expected 62)
- Test: `internal/store/assistant_test.go`

**Interfaces:**
- Produces:
  ```go
  type AssistantMessage struct {
      ID int64; Role string /* "user" | "assistant" | "event" */; Text string; Page string /* JSON, user rows only */
      RunID string; CreatedAt time.Time
  }
  type AssistantState struct {
      SessionID, SystemHash string; ChatFrom int64 /* first visible message id; 0 = all */
      SpendMonth string /* "2026-12" */; SpendMonthUSD, SpendTotalUSD float64
  }
  func (s *Store) AddAssistantMessage(m *AssistantMessage) error          // sets ID, CreatedAt
  func (s *Store) AssistantMessages(fromID int64, limit int) ([]AssistantMessage, error) // id >= fromID, newest `limit`, oldest first
  func (s *Store) AssistantState() (AssistantState, error)                // the single row (created by the migration)
  func (s *Store) SetAssistantSession(sessionID, systemHash string) error
  func (s *Store) AssistantNewChat() error                                // session "" + chat_from = next message id
  func (s *Store) AddAssistantSpend(usd float64, now time.Time) error     // rolls SpendMonth when the month changes
  func (s *Store) FailedRuns(projectID int64, limit int) ([]Run, error)   // status failed, newest first, runs of the project's agents
  ```
- Migration: `assistant_messages(id INTEGER PRIMARY KEY, role TEXT NOT NULL, text TEXT NOT NULL, page TEXT NOT NULL DEFAULT '', run_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`, `assistant_state(id INTEGER PRIMARY KEY CHECK (id = 1), session_id TEXT NOT NULL DEFAULT '', system_hash TEXT NOT NULL DEFAULT '', chat_from INTEGER NOT NULL DEFAULT 0, spend_month TEXT NOT NULL DEFAULT '', spend_month_usd REAL NOT NULL DEFAULT 0, spend_total_usd REAL NOT NULL DEFAULT 0)` + `INSERT INTO assistant_state(id) VALUES (1)`. (Batches come in Phase 2.)

- [ ] **Step 1: Write the failing tests** in `assistant_test.go`:
  - `TestAssistantMessagesRoundTrip`: add user / assistant / event rows; `AssistantMessages(0, 50)` returns them oldest first with Page kept.
  - `TestAssistantNewChatHidesOld`: 2 messages, `AssistantNewChat()`, one more; `AssistantState().ChatFrom` > old ids, `AssistantMessages(st.ChatFrom, 50)` returns only the new one, `SessionID == ""`.
  - `TestAssistantSpendRollsMonth`: spend 0.5 on 2026-12-30, 0.25 on 2026-12-31 → month 0.75; 1.0 on 2027-01-02 → SpendMonth "2027-01", SpendMonthUSD 1.0, SpendTotalUSD 1.75.
  - `TestFailedRuns`: two agents in a project, runs done / failed / failed; returns the 2 failed newest first; another project's failed run not included.
- [ ] **Step 2: Run** `go test ./internal/store -run 'Assistant|FailedRuns'` → FAIL (undefined).
- [ ] **Step 3: Implement** the migration and the functions (bump the expected user_version in `TestOpenAppliesMigrationsOnce` to 62; the migration re-run test drops the two tables like the others do).
- [ ] **Step 4: Run** `go test ./internal/store` → PASS.
- [ ] **Step 5: Commit** `store: assistant messages and state (migration 062), failed runs of a project`.

---

### Task 2: Preferences (app.json `assistant`)

**Files:**
- Modify: `internal/appprefs/appprefs.go`
- Test: `internal/appprefs/appprefs_test.go`

**Interfaces:**
- Produces:
  ```go
  const (AssistantAsk = "ask"; AssistantMixed = "mixed"; AssistantDirect = "direct")
  type Assistant struct {
      Mode      string `json:"mode,omitempty"`      // "" = not chosen yet (first-use card); else one of the three
      Model     string `json:"model,omitempty"`     // "" = sonnet
      Effort    string `json:"effort,omitempty"`
      AccountID int64  `json:"accountId,omitempty"` // 0 = Default
      Hidden    bool   `json:"hidden,omitempty"`    // true = no floating button (⌘K still opens it)
  }
  // Prefs gets: Assistant *Assistant `json:"assistant,omitempty"`
  func (a *Assistant) Clean() error // unknown mode → error "mode must be ask, mixed or direct"; model checked by the caller (models.Valid)
  ```
- [ ] **Step 1: Test** `TestAssistantPrefsRoundTrip` (Save then Load keeps all fields; a Prefs without the key loads Assistant nil) and `TestAssistantClean` ("" and the three modes ok, "auto" refused).
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `appprefs: assistant preferences (mode, model, effort, account, button)`.

---

### Task 3: User guide and route map (`internal/assistant/help`)

**Files:**
- Create: `internal/assistant/help/*.md` — one page per area, each starting with `# <Title>` and a one-line summary:
  `projects.md, board-and-tasks.md, needs-you.md, team-and-agents.md, chat.md, stages.md, recurring.md, library-mcp.md,
  library-skills.md, library-tools.md, hooks.md, memory-and-code-notes.md, map.md, brainstorm.md, stats.md, files.md,
  project-settings.md, app-settings.md, claude-accounts.md, command-rules.md, themes-and-mods.md, updates.md,
  troubleshooting.md, assistant.md`.
- Create: `internal/assistant/help/routes.json` — `[{"route": "#/p/{project}/hooks", "page": "Hooks", "what": "..."}]`;
  placeholders `{project}`, `{task}`, `{item}`, `{agent}`; every route linked from a help page appears here.
- Create: `internal/assistant/help.go`
- Test: `internal/assistant/help_test.go`

**Interfaces:**
- Produces:
  ```go
  type HelpTopic struct{ Key, Title, Summary string }       // Key = file name without .md
  func HelpTopics() []HelpTopic                              // sorted by Key
  func ReadHelp(key string) (string, error)                  // unknown key → error listing the keys
  func SearchHelp(query string, max int) []HelpHit           // HelpHit{Key, Title, Line string}: lines containing every query word (case/diacritics folded), ranked by hits; max default 8
  type Route struct{ Route, Page, What string }
  func Routes() []Route
  func ResolveRoute(route string) (string, bool)            // accepts a concrete route ("#/p/12/hooks") if it matches a Routes() pattern with placeholders as digits; returns it cleaned
  ```
- Content rules: plain user language, the exact on-screen labels (read them from the UI code while writing: settings.js
  SETTINGS_SECTIONS, ui.js MAIN_NAV, workspace.js sections, project form tabs), the route to open, the common errors
  for that area. troubleshooting.md covers: team paused ("Paused: Cannot start <agent>: ..."), Claude sign-in / limits,
  MCP probe failures, a task stuck In progress, "Hook failed", command denials in Needs you, an update that waits.
- [ ] **Step 1: Write the failing tests**:
  - `TestHelpTopicsHaveTitles`: every .md has a `# ` first line and a non-empty summary line; HelpTopics() length = number of files.
  - `TestHelpLinksAreKnownRoutes`: every `#/...` route mentioned in any help page (regexp `#/[a-z0-9/{}?=&._-]+`) equals a Routes() entry.
  - `TestRoutesMatchTheRouter`: read `../web/static/js/app.js`, extract every `pattern: /.../` regex literal, translate to Go regexp (they use only `^ $ (?: ) \d \w [^&]* ? + *`), and assert every Routes() entry with placeholders replaced by `1` matches at least one; for `#/p/1/<section>` routes also assert `<section>` is one of the `id: "..."` values in workspace.js `ALL_TABS` (tasks, team, files, memory, hooks, map, brainstorm, stats today).
  - `TestResolveRoute`: "#/p/12/hooks" ok; "#/p/x/hooks", "#/nope", "javascript:alert(1)" refused.
  - `TestSearchHelp`: "claude account" returns a hit in claude-accounts.md first.
- [ ] **Step 2: Run** `go test ./internal/assistant -run Help|Route` → FAIL.
- [ ] **Step 3: Write** the pages, routes.json and help.go (`//go:embed help/*.md help/routes.json`).
- [ ] **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `assistant: user guide pages and route map, checked against the router`.

---

### Task 4: MCP surface (Caller.AssistantRunID, tools, dispatch)

**Files:**
- Modify: `internal/mcp/server.go` (Caller field, AssistantBackend interface, dispatch)
- Modify: `internal/mcp/tools.go` (assistantTools, toolsFor branch)
- Test: `internal/mcp/server_test.go`

**Interfaces:**
- Produces:
  ```go
  // Caller gets: AssistantRunID string // != "" = the HobStack assistant; sees only assistantTools
  type AssistantBackend interface {
      AssistantTool(c Caller, name string, args map[string]any) (string, error)
  }
  var assistantTools []Tool // get_overview{}, get_project{project (name or id)}, api_get{path}, read_help{topic},
                            // search_help{query}, read_app_log{lines?: integer 1..200}, open_page{route},
                            // draft_bug_report{title, body, include_log: boolean}
  ```
- Server: in `call`, after the `allowed` check, `if c.AssistantRunID != "" { ab, ok := s.backend.(AssistantBackend); if !ok → toolResult("the assistant is not available", true); text, err = ab.AssistantTool(c, p.Name, p.Arguments) }` (the assistant's Wrap is the outermost backend, Task 6).
- Descriptions say what each returns; open_page: "Opens a HobStack page in the user's window; route from read_help / the route map"; draft_bug_report: "Opens the Report a bug form prefilled; the user reviews and sends it. Use only for HobStack bugs, not the user's setup".
- [ ] **Step 1: Tests**: `TestAssistantToolsOnly` (toolsFor(Caller{AssistantRunID:"r"}) names == the 8, in order; no team tool); `TestAssistantDispatch` (a fake backend implementing AssistantBackend gets name + args for each tool; a backend without it → isError result); existing tool-list tests unchanged.
- [ ] **Step 2: Run** `go test ./internal/mcp` → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `mcp: the assistant's tool set (read, help, log, open_page, bug report draft)`.

---

### Task 5: The assistant Manager (runs, turns, tools)

**Files:**
- Create: `internal/assistant/assistant.go` (Manager, Send, Stop, NewChat, Status)
- Create: `internal/assistant/prompt.go` (system prompt, turn)
- Create: `internal/assistant/tools.go` (backend Wrap + the 8 tools)
- Test: `internal/assistant/assistant_test.go`, `internal/assistant/tools_test.go`

**Interfaces:**
- Consumes: Task 1 store functions, Task 2 `appprefs.Assistant`, Task 3 help functions, Task 4 `mcp.AssistantBackend`.
- Produces:
  ```go
  type Starter interface { Start(runner.Spec, func(runner.Outcome)) (*runner.Run, error); Stop(runID string) error }
  type Deps struct {
      Starter Starter; DB *store.Store; BaseURL, Dir string        // Dir = <data>/assistant (created if missing)
      Prefs   func() appprefs.Assistant                          // current prefs (zero value = defaults)
      AccountEnv func(accountID int64) ([]string, error)         // 0 → nil; a deleted account → error
      APIGet  func(path string) (status int, body []byte)         // web's internal GET (Task 6)
      LogTail func(lines int) []string                           // redacted app log tail (web.logTail)
      Publish func(ev Event)                                     // app-level SSE, type "assistant"
  }
  type Event struct { Kind string /* "message" | "status" | "navigate" | "bug_report" */; Data any }
  type Page struct { Route, ProjectName, TaskRef, AgentName, ItemName, Section string; ProjectID int64; ClientID string }
  func New(d Deps) *Manager
  func (m *Manager) Send(text string, page Page) (store.AssistantMessage, error) // saves the user row; starts a run if none, else queues
  func (m *Manager) Stop() error
  func (m *Manager) NewChat() error                                              // refused while a run works ("Stop it first")
  func (m *Manager) Status() Status                                              // {Working bool, StartedAt, Error string, Mode string}
  func (m *Manager) Wrap(inner mcp.Backend) mcp.Backend                         // Resolve(token) → Caller{AssistantRunID}; AssistantTool
  ```
- Run spec: Key "assistant", Dir = Deps.Dir, args as codenotes.args but: `--model` from prefs (default "sonnet"),
  `--effort` when set, `--resume <session>` when the state has one and its SystemHash equals sha256(systemPrompt) (else
  a new session), deny list and allow list per Global Constraints, `--mcp-config prompt.MCPConfig(BaseURL+"/mcp/"+token, nil)`,
  `--strict-mcp-config`, `--append-system-prompt systemPrompt`. Env = AccountEnv(prefs.AccountID).
- Turn (prompt.go `turn(page Page, mode string, msgs []store.AssistantMessage) string`): "The user is on: <route> (<project> › <section> › <task> / <agent> / <item>)", "Mode: <mode or 'not chosen: you may answer and guide; changes are not available yet'>", then the queued user messages in order, each prefixed with its time when more than one.
- System prompt (prompt.go `systemPrompt`): roles (guide, troubleshooter; changes arrive later: when asked to change something, open the page with open_page and say exactly what to press), always read_help/search_help before directing to a part of the app not read in this conversation, never invent labels or routes, troubleshoot by looking first (get_project, read_app_log, api_get) then explaining, offer draft_bug_report only for HobStack bugs, never ask for or repeat tokens / keys, answer in the user's language, short answers with the steps.
- Finish: save the assistant row (Result; "Stopped." if stopped; on failure a plain message: auth → "I can't sign in to Claude (account <name>). Check Settings → Claude accounts." with the route; ErrNoClaude → "Claude Code is not installed or not found." ), save session + hash when Status done, AddAssistantSpend(CostUSD), publish "message" + "status"; if user rows arrived meanwhile, start the next run with them.
- Tools (tools.go): get_overview (projects: name, id, paused + PauseReason, need-you count via OpenQuestions + access requests the board counts if a store helper exists, else questions only, account name, category; accounts; version from config.Version); get_project (by id or case-insensitive name; settings, folders, agents with model/effort/lead/reviewer/tools, stages, recurring, task counts by status, open questions, FailedRuns 5 with first error line, EffectiveInstalls names); api_get (allowlist prefixes: `/api/projects`, `/api/tasks/`, `/api/agents/`, `/api/library`, `/api/needs`, `/api/update`, `/api/info`, `/api/accounts` (names only: strip any token field), `/api/hooks`, `/api/recurring/`, `/api/memory`; refuse `..`, absolute URLs, `secret`/`token` in the path; responses over 20 KB cut with "… cut (N bytes)"; every string redacted with the log redaction); read_help / search_help; read_app_log (default 100, max 200); open_page (ResolveRoute, then Publish navigate {route, clientId of the latest user message}); draft_bug_report (Publish bug_report {title, body, includeLog, clientId}; returns "The form is open for the user").
- [ ] **Step 1: Tests** (fake starter like codenotes_test; temp store; prefs func):
  - `TestSendStartsOneRun`: Send twice quickly → one Start; the second message waits; after finish a second Start whose Prompt has the second text only.
  - `TestRunArgs`: no built-in tool allowed, deny list present, `--strict-mcp-config`, model sonnet by default, `--effort high` when set, `--resume` only when the hash matches.
  - `TestTurnHasPageAndMode`: Page{Route "#/p/3/tasks", ProjectName "SelfAWB", Section "Tasks", TaskRef "T-9"} and mode "" → the two lines in the turn.
  - `TestFinishSavesAnswerSessionSpend`, `TestFinishAuthErrorMessage` (IsAuthError outcome → plain message with the accounts route, no session saved), `TestStartErrorIsAMessage` (starter error → event row + Status.Error, next Send retries).
  - `TestNewChatRefusedWhileWorking`, `TestStop`.
  - tools_test: `TestAPIGetAllowlist` (allowed path passes through a fake APIGet; `/api/projects/../x`, `http://x`, `/api/app/quit`, a path with `token` refused; a body with `"token":"sk-ant-..."` comes back redacted; a 30 KB body is cut), `TestOpenPagePublishesForSender`, `TestOpenPageRefusesUnknownRoute`, `TestGetProjectByName`, `TestReadAppLogCapped`.
- [ ] **Step 2: Run** `go test ./internal/assistant` → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `assistant: the run manager, its turn and system prompt, and its read / help / log / navigation tools`.

---

### Task 6: Web API and wiring

**Files:**
- Create: `internal/web/api_assistant.go`
- Modify: `internal/web/server.go` (field `assistant *assistant.Manager`, `SetAssistant`, routes, `InternalGet`)
- Modify: `cmd/hobstack/main.go` (create the Manager, wrap the MCP backend outermost, SetAssistant)
- Test: `internal/web/assistant_test.go`

**Interfaces:**
- Produces routes: `GET /api/assistant` → `{status, mode, prefs, spend:{month, monthUsd, totalUsd}, messages:[...since ChatFrom, last 200]}`; `POST /api/assistant/messages {text, page}` (400 on empty / over 8000 chars) → the saved row; `POST /api/assistant/stop`; `POST /api/assistant/new-chat` (409 while working); `PUT /api/assistant/settings {mode?, model?, effort?, accountId?, hidden?}` (validated: appprefs Clean, models.Valid, ValidEffort, account exists) → prefs; all 503 when SetAssistant was not called.
- `func (s *Server) InternalGet(path string) (int, []byte)`: runs `s.mux` with an httptest.ResponseRecorder for a GET (used by Deps.APIGet).
- main.go: `am := assistant.New(assistant.Deps{Starter: mgr, DB: st, BaseURL: url, Dir: filepath.Join(paths.Root, "assistant"), Prefs: (from appprefs.Load(paths.Root)), AccountEnv: (0 → nil; else st.Account(id) then Account.Env()), APIGet: webSrv.InternalGet (set after web.New), LogTail: ..., Publish: func(ev) { hub.PublishApp("assistant", ev) }})`; `mcp.NewServer(am.Wrap(nm.Wrap(...)))`. The run uses the shared runner, so `active()` already makes the automatic update wait for it.
- [ ] **Step 1: Tests**: `TestAssistantAPIRoundTrip` (POST a message with a fake starter → GET lists it, status working), `TestAssistantSettingsValidation` (bad mode / model / effort / account → 400; good → saved in app.json), `TestAssistantNewChatConflict`, `TestAssistantEventOnAppStream` (a published event arrives on /api/events as type "assistant"), `TestInternalGet`.
- [ ] **Step 2–4:** FAIL → implement → PASS (`go test ./internal/web ./cmd/hobstack`).
- [ ] **Step 5: Commit** `web: /api/assistant routes and wiring (outermost MCP backend, app stream events)`.

---

### Task 7: UI logic (sentence rule, page context, ⌘K rows)

**Files:**
- Create: `internal/web/static/js/assistant-logic.js`
- Modify: `internal/web/static/js/omnibox-logic.js` (ask row)
- Test: `scripts/jstest/assistant.test.mjs`, `scripts/jstest/omnibox.test.mjs` (extend)

**Interfaces:**
- Produces:
  ```js
  export function looksLikeSentence(text) // true: ends with "?" ; or >= 4 words and the first word (folded) is in ASK_WORDS
  export const ASK_WORDS // en + ro: how, where, why, what, which, can, could, should, install, add, change, set, show, open,
                         // remove, delete, create, make, help, explain, cum, unde, de, ce, care, poti, poți, instaleaza,
                         // adauga, schimba, seteaza, arata, deschide, sterge, creeaza, fa, ajuta, explica (folded forms)
  export function pageContext(hash, { project, task, agent, item }) // → {route, projectId, projectName, taskRef, agentName, itemName, section}
  ```
- omniRows gains `ask: true|false` in its input (true when the assistant is available). Rows: if `ask` and (no matches or
  looksLikeSentence(text)) the first row is `{kind:"ask", text}`; the matches follow; when on a project with a root, a
  `{kind:"send", text, root}` row is last. enterAction: `"ask"` → `{type:"ask", text}`; Cmd/Ctrl+Enter on a send row
  keeps sending to the root.
- [ ] **Step 1: Tests**: looksLikeSentence ("how do I add a hook" true, "unde schimb contul?" true, "SelfAWB API tests" false, "Fix login page" false, "T-9" false, "instalează mcp-ul gitea pe SelfAWB" true); pageContext for `#/p/3/tasks?task=9`, `#/library/item/5`, `#/settings/updates`; omniRows: no match → ask first + send last; a sentence with a matching task → ask first, the task second; one word with a match → no ask row; `ask:false` keeps today's behavior.
- [ ] **Step 2–4:** FAIL → implement → PASS (`node --test scripts/jstest/*.test.mjs`).
- [ ] **Step 5: Commit** `ui: assistant routing rules for ⌘K (sentence rule, ask row) and the page context`.

---

### Task 8: UI panel, first-use card, Settings → Assistant

**Files:**
- Create: `internal/web/static/js/assistant.js`
- Modify: `internal/web/static/js/app.js` (mount after the first route; route "assistant" app events to it)
- Modify: `internal/web/static/js/omnibox.js` (the ask row renders "✦ Ask HobStack: "<text>"" and calls `openAssistant(text)`)
- Modify: `internal/web/static/js/settings.js`, `internal/web/static/js/app-settings.js` (section "assistant", label "Assistant")
- Modify: `internal/web/static/js/feedback.js` (`openFeedback(st, { kind, prefill: {title, body}, includeLog })`)
- Modify: `internal/web/static/app.css`, `docs/themes.md`
- Modify: `internal/assistant/help/assistant.md`, `routes.json` (#/settings/assistant)

**Interfaces:**
- Consumes: Task 6 routes, Task 7 logic.
- Produces: `export function mountAssistant()`, `export function openAssistant(text?)`, `export function assistantEvent(data)`.
- Behavior: the ✦ button `.hs-assistant-button` bottom-right (hidden when prefs.hidden; moves left of the agent drawer when
  it is open); click → `.hs-assistant-panel` (floating, bottom-right) with head (title "HobStack", mode chip, Expand,
  Minimize, ⋯ menu: New chat, Settings), messages (md.js for assistant rows, plain text for user rows, event rows small),
  "working…" + Stop, input (Enter sends, Shift+Enter newline). Open / expanded state in localStorage "hobstack-assistant".
  First use (prefs.mode ""): the card with the three modes above the input (text from the spec), choosing saves via PUT
  and the card goes away; the input works before choosing. A tab-scoped client id (sessionStorage) goes in each page
  context; "navigate" events act only when clientId matches (`location.hash = route`); "bug_report" → openFeedback with
  the prefill. Settings → Assistant: Mode (three radios with their one-line texts), Model + Effort selects (as for
  agents), Claude account select (Default + stored accounts), "Show the floating button" toggle, Spend (this month / all
  time), New chat button.
- [ ] **Step 1:** `node --check` copies of the changed modules (copy to .mjs).
- [ ] **Step 2:** Test instance (temp HOME, port 7791, a fake `claude` on PATH like .demo/fakebin, or a real one with a test account), headless Chrome screenshots: button on the board; panel open with a user message and an answer containing an "Open it" route; expanded; first-use card; ⌘K with "how do I add a hook" showing the ask row first; Settings → Assistant; agent drawer open + button position.
- [ ] **Step 3:** Fix what the screenshots show; re-shoot.
- [ ] **Step 4:** `node --test scripts/jstest/*.test.mjs`, `go test ./internal/web`.
- [ ] **Step 5: Commit** `ui: the HobStack assistant panel, first-use mode card and Settings → Assistant`.

---

### Task 9: Docs and end-to-end check

**Files:**
- Modify: `CLAUDE.md` (a "Done (HobStack assistant, phase 1)" paragraph; Conventions: "A feature that adds or renames a page, tab or label updates internal/assistant/help (TestRoutesMatchTheRouter guards the routes)")

- [ ] **Step 1:** Full checks: `go vet ./...`, `go test ./...`, `node --test scripts/jstest/*.test.mjs`, both cross builds.
- [ ] **Step 2:** One real run on the test instance with the real claude (Default account): ask "where do I change the Claude account of a project?" → the answer names Settings → General → Claude account and opening it navigates; ask "why is the team paused?" on a project paused with a reason → the answer cites the reason. Record the cost.
- [ ] **Step 3:** Commit `docs: HobStack assistant phase 1`.

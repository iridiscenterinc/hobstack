# Needs you bell Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A bell on the top bar's first row that counts and lists everything waiting for the user across all projects, with one-click actions.

**Architecture:** `GET /api/needs` reuses the per-project needs lists that `getProject` builds (moved into one helper). The client has a pure logic module (rows + actions + toast diff, node-tested) and a UI module (button, popover, polling) plugged into ui.js's row 1.

**Tech Stack:** Go stdlib net/http, vanilla JS modules, node --test.

**Spec:** docs/superpowers/specs/2026-12-10-hobstack-needs-bell-design.md

## Global Constraints

- All UI text, comments, docs and commit messages in English.
- `go vet ./...`, `go build -race ./...`, `go test ./internal/web/...` pass; cross-compile `GOOS=darwin GOARCH=arm64` and `GOOS=windows` builds.
- JS checked as modules: copy to .mjs and `node --check`; logic tests: `node --test scripts/jstest/*.test.mjs` (Node 22).
- No new dependencies. Default theme look otherwise pixel-identical.
- Stable theme hook classes: `.needs-bell`, `.needs-bell-panel`.

## Review Focus

- A project with Full autonomy: its steps fill-ins must not appear (same `ListFillIns(p.ID, !p.Autonomy)` rule) — Go test in Task 1.
- An item answered/approved elsewhere between reads: the action returns 404/409; the row must show the toast and the panel re-reads, not get stuck disabled — covered by the shared `act` helper in Task 3 (re-enable + reload on error).
- The question field: typing must not be wiped by the 15 s refresh — Task 3 skips re-rendering while the panel has focus inside an input with text.
- First read after page load must not toast everything — Task 2 test `first read toasts nothing`.
- Items in the project currently on screen must not toast — Task 2 test `current project does not toast`.

---

### Task 1: Server: shared needs lists + GET /api/needs

**Files:**
- Create: `internal/web/api_needs.go`
- Modify: `internal/web/api_projects.go` (`getProject` uses the helper), `internal/web/server.go` (route)
- Test: `internal/web/needs_test.go`

**Interfaces:**
- Produces:
  - `type needsLists struct { Questions []store.Question "questions"; Stuck []team.StuckTask "stuck"; Access []accessView "access"; AgentRequests []agentRequestView "agentRequests"; MCPRequests []mcpRequestView "mcpRequests"; ModRequests []modRequestView "modRequests"; WorkRequests []workRequestView "workRequests"; FillIns []store.FillIn "fillIns"; LibraryProposals []store.LibraryItem "libraryProposals" }` (all non-nil), method `count() int`.
  - `func (s *Server) needsOf(p store.Project, agents []store.Agent, tasks []store.Task, stuck []team.StuckTask, fills []store.FillIn) (needsLists, error)`.
  - `GET /api/needs` -> `{"total": int, "projects": [needsProject]}` where `needsProject` = `{id, name, avatar, color?, accountName, accountError, needs int, agents [{id,name,isLead,isRoot}], latest time, ...needsLists (embedded, same JSON keys)}`. `needs` = `count()` + 1 if accountError != "". Only projects with needs > 0, sorted by `latest` desc (newest item's time among the lists; ties by id).
- `projectDetail` embeds `needsLists` instead of its own fields of the same names (JSON unchanged).

- [ ] **Step 1: Write the failing test** `TestNeedsAPI` in needs_test.go (pattern of `TestWorkRequestsAPI`): two linked projects A, B; A's root calls `RequestProjectWork(..., "Backend", "Add /export", "CSV")`. Assert `GET /api/needs`: `total == 1`, one project with `id == B.ID`, `needs == 1`, `workRequests[0].title == "Add /export"`, `questions` is `[]` not null. Approve via `/api/project-requests/{id}/approve`; then `total == 0` and `projects == []`.
- [ ] **Step 2:** `TestNeedsAutonomyHidesSteps`: a task with a `kind step` todo open (use the store helper the fill-ins tests use); project without autonomy -> listed with `fillIns` length 1; set autonomy on -> not listed.
- [ ] **Step 3:** Run `go test ./internal/web -run 'TestNeeds' -v` — FAIL (404).
- [ ] **Step 4:** Implement `needsLists`, `needsOf` (moves the list calls from `getProject`), refactor `getProject`, add `getNeeds` + route `GET /api/needs` beside `/api/projects`. `getNeeds` calls `s.card(p)` per project for agents/tasks/stuck/fills/account (`c.fills`, `c.AccountName/AccountError`).
- [ ] **Step 5:** Run `go test ./internal/web/... && go vet ./...` — PASS (existing project-detail tests guard the refactor).
- [ ] **Step 6:** Commit `Needs: GET /api/needs lists what waits for the user in every project`.

### Task 2: Client logic: rows, actions, toast diff

**Files:**
- Create: `internal/web/static/js/needs-bell-logic.js`
- Test: `scripts/jstest/needs-bell.test.mjs`

**Interfaces:**
- Consumes: the `/api/needs` project shape from Task 1.
- Produces:
  - `needRows(p) -> [{ key, text, ago?, actions: [{ label, path, body?, primary? }], answer?: { id, options } , open: true }]`. `key`s match notify_source.go (`q:`, `s:`, `a:`, `r:`, `w:`, `m:`, `mod:`, `l:`, `f:`, `c:`). Row order: account, questions, fills, stuck, access, agent requests, MCP, mods, work, library (the board's order).
  - Actions (all POST): work `Approve` `/api/project-requests/{id}/approve` (primary), `Decline` `.../dismiss`; agent request `Approve` / `Dismiss` `/api/agent-requests/{id}/approve|dismiss`; access with `prefix`: `Allow "<prefix>" on <ref>` (or `in chat` without taskId) `/api/access/{id}/allow-task`, `Allow in project` `allow-project` only if `kind==="ask" && hasShell`, `Block` `block-project` only if `kind==="ask"`, `Dismiss`; access with `canEnablePackages`: `Allow package installs` `enable-packages`, `Dismiss`; other access (tool, skill, mcp_auth): no actions (Open only); MCP request with `secrets.length === 0`: `Install` `/api/mcp-requests/{id}/install` body `{}`, `Decline` `.../decline`, with secrets: none; stuck: `Nudge` `/api/tasks/{taskId}/nudge`; question: no actions, `answer: { id, options }`; mod, library, fill-ins, account: none.
  - Texts: same wording as `notifySnapshot` lines (e.g. `"<From> asks for work: <title>"`, `"<Lead> wants to add <name>"`, `"<Agent> wants to run <prefix>"`, `"<Agent> asks: <text>"`, `"T-N is stuck"`, `"T-N has steps for you"`, `"Claude account <name> failed"`); question text clipped at 140 chars.
  - `needKeys(resp) -> Map<projectId, Set<key>>`.
  - `toastFor(prev, resp, currentPid) -> string | null`: null when `prev` is null (first read); new keys only in projects `!== currentPid`; one new item -> `"<Project>: <row text>"`; several in one project -> `"<Project>: N new items"`; several projects -> `"N projects need you"`.

- [ ] **Step 1: Write tests**: `work request row has Approve/Decline`, `ask command row has four actions`, `ask without shell has no Allow in project`, `MCP with secrets has no Install`, `question row carries options`, `first read toasts nothing`, `current project does not toast`, `one new item names it`, `two projects summarize`.
- [ ] **Step 2:** `node --test scripts/jstest/needs-bell.test.mjs` — FAIL (module missing).
- [ ] **Step 3:** Implement the module (pure, no DOM, no imports beyond none).
- [ ] **Step 4:** Tests PASS; `node --check` on an .mjs copy.
- [ ] **Step 5:** Commit `Needs bell: rows, actions and toast diff (tested)`.

### Task 3: Bell UI, wiring, styles, docs

**Files:**
- Create: `internal/web/static/js/needs-bell.js`
- Modify: `internal/web/static/js/ui.js` (a second row-1 slot `setTopbarBell(fn)`, rendered just before `topbarExtra`), `internal/web/static/js/app.js` (call `initNeedsBell()` once at startup, beside `initUpdates()`), `internal/web/static/app.css` (bell + panel), `internal/web/static/layouts.css` only if side/rail need placement tweaks, `docs/themes.md` (stable classes), `CLAUDE.md` (Status entry).

**Interfaces:**
- Consumes: Task 2's `needRows`, `toastFor`, `needKeys`; `projectMark(p, cls)`; `api`, `el`, `toast` from ui.js / api.js.
- Produces: `export function initNeedsBell()`.

- [ ] **Step 1:** `initNeedsBell` registers `setTopbarBell(() => button)` (one shared button element re-attached on each top bar render, like update.js's badge) and starts polling: read `/api/needs` now, every 15 s, on `focus` and `visibilitychange` (visible). Count badge `.needs-bell-count` hidden at 0; `aria-label` "N things need you".
- [ ] **Step 2:** Panel `.needs-bell-panel` (absolute under the button, max-height 70vh, scroll; Esc / outside click / route change close it): per project a header (`projectMark` + name, link `#/p/<id>`), then its rows: text (link to `#/p/<id>`, closes the panel), the action buttons (`btn small`, primary first). `act`: disable the row's buttons, POST, on error `toast(err.message)`; always re-read after. Question rows: option buttons + one-line input + Send -> `/api/questions/{id}/answer` `{text}`. Empty state: "Nothing needs you right now."
- [ ] **Step 3:** Re-render the open panel after each read unless an input inside it has focus and text (keeps typing).
- [ ] **Step 4:** Toast: after each read, `toastFor(prevKeys, resp, currentProjectId())` (current id parsed from `location.hash` `#/p/<id>`); show via `toast(text, { onclick: open panel })` — if ui.js `toast` has no click option, add an optional `{ onClick }` parameter there.
- [ ] **Step 5:** CSS: icon button matching `.tb-plus` size; amber count like the project tabs' needs number; panel uses `--panel`/`--border` vars and `--shadow` when set. Add `.needs-bell`, `.needs-bell-count`, `.needs-bell-panel` to docs/themes.md.
- [ ] **Step 6:** Verify: `node --check` copies, `go build ./...`, run a test instance (not port 7777) with two linked projects and a pending work request; Chrome headless screenshots of the bell closed/open on Default, Neon night (side nav) and Sakura (rail). Approve from the panel -> count drops, the target board shows the task.
- [ ] **Step 7:** CLAUDE.md Status entry ("Done (Needs you bell, spec in …)"); commit `Needs you bell on the top bar: everything waiting across projects, with actions`.

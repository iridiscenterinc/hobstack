# Git and Docker status bar Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A status bar at the bottom of every project page with each folder's git and Docker Compose state, a Git panel,
a Docker panel, a compose profile picker, and git / Docker actions that are refused while an agent works in the same checkout.

**Architecture:** A new package `internal/devstate` reads git and compose state through the user's own `git` / `docker`
CLIs (argv lists, no shell) and builds compose commands; it has no HTTP and no store. `internal/web/devstate*.go` serves it
with a 5 s cache per folder, runs the actions behind a guard (team active runs + running hook commands, compared by repo root
across all projects) and a folder hold that keeps Reconcile from starting runs in the folder while an action runs. Profiles
live in SQLite (migration 068). The UI is `devbar.js` (bar + panels + picker) over `devbar-logic.js` (tested).

**Tech Stack:** Go (stdlib, modernc sqlite), vanilla JS modules, node --test.

**Spec:** docs/superpowers/specs/2026-12-21-hobstack-git-docker-bar-design.md

## Global Constraints

- Everything in the project in English: UI text, errors, prompts, help pages, comments, commit messages.
- No new dependencies. git and docker are exec'd as argv lists with `exec.CommandContext`, never through a shell; the only
  dynamic argv items are branch names from `git for-each-ref`, service names from `docker compose config --services`, compose
  paths found by `devstate.FindComposeFiles` and profile names from `config`. Anything else from a request = 400.
- Every git call: env `GIT_OPTIONAL_LOCKS=0`, `LC_ALL=C`, `-c core.quotepath=off`, 5 s timeout (fetch / pull / push: 60 s).
- Every compose call: `COMPOSE_FILE` and `COMPOSE_PROFILES` removed from the environment, files passed with `-f`, compose
  profiles with `--profile`. `docker info` 2 s timeout; up 2 min; stop / restart / logs / config / ps 1 min.
- Compose v2 only (`docker compose version` works); otherwise the Docker state is `compose_v1` -> "Docker Compose v2 needed".
- Missing git, not a repo, missing docker, daemon down, no compose files: normal states, never a toast or a 5xx.
- Guard sentence, exactly: `An agent is working in <folder name>: wait until it finishes (or Stop it).` (409).
- Dirty switch sentence, exactly: `Commit or stash the N changed files first.` (409; "1 changed file" for one).
- Limits: branches max 30, changed files max 200 (+ total), logs tail default 200 max 1000, profile name 1-40 unique per folder,
  compose search depth 3, action output tail 4 KB.
- Cache 5 s per folder on the server; the UI polls the summary every 20 s while visible, on focus, on the project's "agent"
  SSE events and on "devstate" events.
- Theme hook `.devbar` (+ `.devbar-panel`) documented in docs/themes.md.
- `go vet ./...`, `go test ./...`, `node --test scripts/jstest/*.test.mjs`, `GOOS=windows go build ./cmd/hobstack`,
  `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack` pass after every task. Each changed static JS file passes
  `node --check` as a .mjs copy.
- Do not commit other agents' uncommitted work (the Projects page animation hunks in app.css / projects.js): stage by hunk.

## Review Focus

- A folder that is a subfolder of a repo (the project folder is `repo/backend`): git state is the repo's, the guard key is the
  repo toplevel, compose files are searched only under the folder. Test in Task 2 (`TestStateSubfolder`) and Task 4
  (`TestWorkingInSameRepo`).
- Branch names with slashes, unicode and a leading dash (`-x` must never become a flag): switch passes `--` / validates against
  the branch list. Test in Task 6 (`TestSwitchRejectsUnknownBranch`, `TestSwitchSlashBranch`).
- Docker installed but daemon stopped, or a compose file with a syntax error: the bar reads "Docker not running" / the panel
  shows compose's error line; no 5xx. Test in Task 3 (`TestParseComposeErrorLine`) and Task 5 (`TestDockerDetailDaemonDown`).
- A pull or a branch switch started while a run starts in another project on the same folder: the hold makes Reconcile skip
  that agent until the action ends, then it starts. Test in Task 4 (`TestHoldBlocksReconcile`).
- A detached HEAD, a repo with no commits, a branch with no upstream and no `origin`: no panic, "nothing on remote", push with
  no remote returns git's message. Test in Task 2 (`TestStateDetached`, `TestStateEmptyRepo`, `TestStateNoUpstream`).

---

### Task 1: Storage (migration 068, profiles, run branch)

**Files:**
- Create: `internal/store/migrations/068_devstate.sql`
- Create: `internal/store/compose_profiles.go`, `internal/store/compose_profiles_test.go`
- Modify: `internal/store/runs.go` (Run.GitBranch, CreateRun inserts it, `LatestRunsOnBranches`)
- Modify: `internal/store/folders.go` (Folder.ComposeProfileID scanned), `internal/store/store_test.go` (user_version 68, drops)

**Interfaces:**
- Produces:
  - `type ComposeProfile struct { ID, ProjectID, FolderID int64; Name string; Files, Profiles, Services []string; ForAgents bool; Position int; CreatedAt, UpdatedAt time.Time }` (JSON camelCase: `composeProfiles` for Profiles).
  - `func (s *Store) ListComposeProfiles(projectID int64) ([]ComposeProfile, error)` (by folder, position)
  - `func (s *Store) GetComposeProfile(id int64) (ComposeProfile, error)` (ErrNotFound)
  - `func (s *Store) CreateComposeProfile(p *ComposeProfile) error` / `UpdateComposeProfile(p ComposeProfile) error` / `DeleteComposeProfile(id int64) error` (delete clears the folder pointer)
  - `func (s *Store) SetActiveComposeProfile(folderID int64, profileID *int64) error` (profile must belong to the folder)
  - `var ErrComposeProfileName = errors.New(...)` for name empty / > 40 / duplicate in folder (CheckComposeProfile returns it)
  - `Folder.ComposeProfileID *int64` (json `composeProfileId`)
  - `Run.GitBranch string`; `func (s *Store) LatestRunsOnBranches(folderPath string, branches []string) (map[string]BranchRun, error)` with `type BranchRun struct { AgentName string; TaskID *int64; TaskRef string; EndedAt time.Time }` — latest finished run per branch whose agent's home folder path equals folderPath.

- [ ] **Step 1: Write the migration**

```sql
ALTER TABLE runs ADD COLUMN git_branch TEXT NOT NULL DEFAULT '';
CREATE TABLE compose_profiles (
  id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  folder_id INTEGER NOT NULL REFERENCES project_folders(id) ON DELETE CASCADE,
  name TEXT NOT NULL, files TEXT NOT NULL DEFAULT '[]', compose_profiles TEXT NOT NULL DEFAULT '[]',
  services TEXT NOT NULL DEFAULT '[]', for_agents INTEGER NOT NULL DEFAULT 1, position INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(folder_id, name));
ALTER TABLE project_folders ADD COLUMN compose_profile_id INTEGER;
```

- [ ] **Step 2: Write failing tests** in `compose_profiles_test.go`: `TestComposeProfileCRUD` (create two, list order, update services, delete clears `Folder.ComposeProfileID`), `TestComposeProfileNameRules` (`""`, 41 chars, duplicate in the same folder -> `ErrComposeProfileName`; same name in another folder OK), `TestSetActiveProfileOtherFolder` (profile of folder B on folder A -> error), `TestLatestRunsOnBranches` (two runs on `feat/x`, the later one's agent wins; a run in another folder ignored). Update `store_test.go` to expect 68.
- [ ] **Step 3: Run** `go test ./internal/store/ -run 'Compose|LatestRuns|Migrat'` — FAIL.
- [ ] **Step 4: Implement** the functions above (JSON columns via encoding/json, like `task_summary.go` lists).
- [ ] **Step 5: Run** `go test ./internal/store/` — PASS.
- [ ] **Step 6: Commit** `store: compose profiles and the branch a run starts on (migration 068)`.

### Task 2: devstate git reader

**Files:**
- Create: `internal/devstate/git.go`, `internal/devstate/git_test.go`

**Interfaces:**
- Produces:
  - `type GitState struct { Repo bool; Toplevel, Branch string; Detached bool; Upstream string; Ahead, Behind int; HasUpstream bool; Base string; BaseAhead, BaseBehind int; Worktree string /* "main worktree" | "worktree of <path>" */; Changed int; Added, Deleted int; Err string }`
  - `type Branch struct { Name string; Current bool; Ahead, Behind int; VsUpstream bool; Author string; When time.Time }`
  - `type FileChange struct { Letter, Path string; Added, Deleted int }`
  - `func ReadGit(ctx context.Context, dir string) GitState` (summary; `Repo=false` when not a repo or no git)
  - `func Branches(ctx context.Context, dir string, base string) ([]Branch, error)` (max 30, newest first; the base branch compares to its upstream)
  - `func Changes(ctx context.Context, dir string) (files []FileChange, total int, err error)` (max 200)
  - `func Toplevel(dir string) string` (repo root, else `filepath.Clean(dir)`; used as the guard key)
  - `func Git(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error)` (the one exec helper: env and `-c core.quotepath=off` from Global Constraints; error carries stderr's last line)

- [ ] **Step 1: Write failing tests** with temp repos (helper like `gitsnap_test.go`'s, `git init -b main`, a bare repo as `origin`):
  `TestStateBasic` (branch main, upstream origin/main, ahead 1 after a local commit), `TestStateBaseFromOriginHEAD` (origin/HEAD -> `develop` makes Base `develop`), `TestStateFallbackMaster`, `TestStateNoUpstream` (`HasUpstream=false`), `TestStateDetached` (Branch = short hash, Detached), `TestStateEmptyRepo` (no commits: Repo true, Branch `main`, no panic), `TestStateSubfolder` (dir = repo/sub: Toplevel = repo), `TestStateNotRepo` (Repo false, Err ""), `TestBranchesOrderAndCounts` (feat/a ahead 2 of main), `TestChangesLettersAndNumstat` (M with +3 -1, ?? as `?`, D, R), `TestChangesCap` (250 files -> 200 + total 250), `TestWorktreeLabel` (`git worktree add`: "worktree of <main path>").
- [ ] **Step 2: Run** `go test ./internal/devstate/` — FAIL (package missing).
- [ ] **Step 3: Implement.** Commands: `symbolic-ref --short HEAD` (fail -> `rev-parse --short HEAD`, Detached), `rev-parse --abbrev-ref @{u}`, `rev-list --left-right --count HEAD...@{u}`, base from `symbolic-ref --short refs/remotes/origin/HEAD` (strip `origin/`), else `main`, else `master` (`show-ref --verify`), on the base branch compare with its upstream; `for-each-ref --sort=-committerdate --count=30 --format=%(refname:short)%00%(authorname)%00%(committerdate:iso-strict) refs/heads`; `status --porcelain=v1 -z` + `diff --numstat -z HEAD` (empty repo: no numstat); `rev-parse --git-common-dir` vs `--git-dir` for the worktree label.
- [ ] **Step 4: Run** `go test ./internal/devstate/` — PASS.
- [ ] **Step 5: Commit** `devstate: read a folder's git state, branches and changes`.

### Task 3: devstate compose reader and command builder

**Files:**
- Create: `internal/devstate/compose.go`, `internal/devstate/compose_test.go`, `internal/devstate/testdata/` (ps / config JSON fixtures)

**Interfaces:**
- Produces:
  - `type ComposeFile struct { Path, Kind, Desc string }` Kind `base | override | stack`; Path relative, slash-separated.
  - `func FindComposeFiles(dir string) []ComposeFile` (rules from the spec; depth 3; skips `codefiles` dirs and hidden dirs; Desc = the first `# ` comment line at the top, max 80)
  - `type Selection struct { Files, Profiles, Services []string }`
  - `func DefaultSelection(dir string, files []ComposeFile) Selection` (base + overrides; `.env` COMPOSE_FILE (`:` or `;` separated) / COMPOSE_PROFILES when present)
  - `func BaseArgs(sel Selection) []string` -> `["compose","-f",f1,"-f",f2,"--profile",p...]`; separate stacks: `func StackArgs(stack string) []string`
  - `func UpArgs(sel Selection) []string` (`... up -d [services]`), `StopArgs(sel Selection, services []string)`, `RestartArgs(...)`, `LogsArgs(sel, service string, tail int)`, `func CommandLine(args []string) string` (display: `docker` + args, quoting args with spaces)
  - `type DockerState struct { State string /* running | down | missing | compose_v1 */; Version string }`
  - `type Service struct { Name, File, State, Status, Ports string; ExitCode int; Since time.Time; Image string }`
  - `func Docker(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error)` (exec helper; env per Global Constraints)
  - `func ReadDaemon(ctx context.Context) DockerState`
  - `func ComposeConfig(ctx context.Context, dir string, sel Selection) (services []Service, profiles []string, project string, err error)` (from `config --format json`; File = the selection file that defines it, by scanning each file's `services:` keys with a minimal line reader; profiles = every `profiles:` name)
  - `func ComposePS(ctx context.Context, dir, project string) ([]Service, error)` (`compose -p <project> ps -a --format json`; handles both one JSON array and one object per line)
  - `func ParsePS(out []byte) ([]Service, error)`, `func ParseConfig(out []byte) (...)`, `func LastLine(logs string) string` (pure, tested)
  - `func ValidName(s string) bool` — only names from compose output are used, but argv items are still checked: no leading `-`, no NUL / newline.

- [ ] **Step 1: Write failing tests:** `TestFindComposeFiles` (temp tree: `compose.yaml` base, `docker-compose.dev.yml` override, `tools/mail/compose.yml` stack, `node_modules/x/compose.yml` skipped, depth 4 skipped, Desc from `# Mail catcher`), `TestDefaultSelectionEnv` (`.env` with `COMPOSE_FILE=a.yml:b.yml` and `COMPOSE_PROFILES=dev`), `TestUpArgs` (exact argv `compose -f compose.yaml -f docker-compose.dev.yml --profile dev up -d api db`), `TestStopArgs`, `TestCommandLineQuotes`, `TestParsePSArray` and `TestParsePSLines` (fixtures: running with `0.0.0.0:8080->80/tcp` -> Ports `8080`, exited (1)), `TestParseConfig` (services, profiles, name), `TestLastLine` (trailing blank lines skipped), `TestParseComposeErrorLine` (an error output gives its first `error`/`yaml` line), `TestValidName`.
- [ ] **Step 2: Run** `go test ./internal/devstate/ -run 'Compose|Parse|Args|Last|Valid|Default'` — FAIL.
- [ ] **Step 3: Implement.** No YAML library: file discovery and "which file defines a service" use a line scan of top-level `services:` keys (2-space or tab indented keys right under it); `config --format json` is the source of truth for services / ports / profiles. ReadDaemon: `docker info --format {{.ServerVersion}}` (missing binary -> `missing`, error -> `down`), then `docker compose version --short` fails -> `compose_v1` if `docker-compose` is on PATH, else `missing`.
- [ ] **Step 4: Run** `go test ./internal/devstate/` — PASS.
- [ ] **Step 5: Commit** `devstate: compose files, profiles' commands and service state`.

### Task 4: Guard and folder hold (team + hooks), run branch

**Files:**
- Create: `internal/team/folder_hold.go`, `internal/team/folder_hold_test.go`
- Modify: `internal/team/team.go` (activeRun.dir, Team.folderHolds), `internal/team/run.go` (set `dir`, `Run.GitBranch` from `gitsnap`'s HEAD or `devstate.ReadGit` branch when the run has a folder), `internal/team/reconcile.go` (skip held), `internal/hooks/manager.go` (`RunningDirs`)

**Interfaces:**
- Consumes: `devstate.Toplevel(dir string) string`.
- Produces:
  - `func SameCheckout(a, b string) bool` in `internal/devstate/paths.go` (cleaned, case-insensitive on Windows / macOS: equal, or one contains the other)
  - `func (m *Manager) RunningDirs() []string` (hook B commands in state running)
  - `func (t *Team) WorkingIn(key string) (agent string, ok bool)` — the first active run (any project) whose `dir` overlaps key
  - `func (t *Team) HoldFolder(key string, extraBusy func() bool) (release func(), err error)` — under `t.mu`: `ErrFolderBusy{Agent string}` when `WorkingIn` or `extraBusy()`; else adds key to `t.folderHolds` (counter per key); release removes it and Kicks every project that had a skipped run (`t.pending`).
  - `var ErrFolderBusy` type `FolderBusyError{Agent string}`.
  - Reconcile: before starting any run for agent `a`, `if t.folderHeld(store.HomeFolder(a, p.Folders).Path) { t.pending[p.ID] = true; continue }` (brainstorm cards and decider runs included).

- [ ] **Step 1: Write failing tests:** `TestWorkingInSameRepo` (fake starter keeps a run active in `repo/sub`; `WorkingIn(repo)` -> its agent name; another repo -> false), `TestHoldFolderRefusedWhileWorking`, `TestHoldFolderExtraBusy` (extraBusy true -> `FolderBusyError`), `TestHoldBlocksReconcile` (hold `repo`, queue a task for an agent in `repo`, Reconcile starts nothing; release -> the run starts), `TestRunRecordsBranch` (agent folder = temp repo on `feat/x`: the run row's GitBranch `feat/x`), `TestSameCheckout` (devstate).
- [ ] **Step 2: Run** `go test ./internal/team/ -run 'WorkingIn|HoldFolder|HoldBlocks|RunRecordsBranch' ./internal/devstate/ -run SameCheckout` — FAIL.
- [ ] **Step 3: Implement** as in Interfaces. `activeRun.dir` = the home folder path set where `t.active[a.ID]` is filled in `startRunOpts`. `RunningDirs` reads `liveRun.dir` under the manager's lock.
- [ ] **Step 4: Run** `go test ./internal/team/ ./internal/hooks/ ./internal/devstate/` — PASS.
- [ ] **Step 5: Commit** `team: no run starts in a folder while a git or Docker action runs there`.

### Task 5: Web read API, cache, SSE

**Files:**
- Create: `internal/web/devstate.go`, `internal/web/devstate_test.go`
- Modify: `internal/web/server.go` (routes, `devCache` field)

**Interfaces:**
- Consumes: Task 2 / 3 readers, `store.LatestRunsOnBranches`, `team.WorkingIn`, `hooks.RunningDirs`.
- Produces (JSON):
  - `GET /api/projects/{id}/devstate` -> `{folders: [{id, name, git: GitState|null, docker: {state, profile: {id|null, name, modified}, running, stopped, project}|null, busy: "<guard sentence>"|""}]}`; a folder with no repo and no compose files has both null.
  - `GET /api/projects/{id}/git/{folder}` -> `{state, branches: [{..., agent, taskId, taskRef, when}], changes: {files, total}, lastFetch, busy}`; triggers a background `git fetch` once when `lastFetch` is older than 10 min (per folder, in memory).
  - `GET /api/projects/{id}/docker/{folder}` -> `{daemon, files: [ComposeFile], selection, command, stopCommand, stacks: [{file, command}], services: [Service], profiles: [names], saved: [ComposeProfile], activeId, lastLine: {service, line, exitCode, since}|null, error, busy}`
  - `GET /api/projects/{id}/docker/{folder}/logs?service=&tail=` -> `{service, lines}` (service must be in config's list; tail 1..1000, default 200)
  - `func (s *Server) busyText(folder store.Folder) string` (guard sentence or "")
  - `func (s *Server) devChanged(projectID, folderID int64)` — drops the cache for the folder's checkout in every project and publishes `devstate` {projectId, folderId} to each project that has a folder on it.
  - `{folder}` is the folder id; a folder of another project = 404.

- [ ] **Step 1: Write failing tests** (temp git repo as the project's folder; docker absent on CI: tests that need it use a fake `docker` script on PATH written by the test, a shell script printing fixture JSON, skipped on Windows):
  `TestDevstateSummaryGit`, `TestDevstateNoRepoNoCompose` (both null, 200), `TestDevstateCache` (switch the branch between two calls: the second still shows the old one; after `devChanged` the new one), `TestGitDetailBranchesWithRun` (a run row on `feat/x` gives agent + taskRef), `TestDockerDetailDaemonDown` (fake docker `info` exits 1 -> daemon `down`, 200), `TestDockerDetail` (fake docker: services with running / exited and lastLine), `TestLogsUnknownService` (400), `TestFolderOfOtherProject` (404), `TestBusyText` (an active run in the folder -> sentence).
- [ ] **Step 2: Run** `go test ./internal/web/ -run 'Devstate|GitDetail|DockerDetail|Logs|FolderOfOther|BusyText'` — FAIL.
- [ ] **Step 3: Implement**; folders read in parallel (one goroutine each, the request's context), cache `map[string]entry` keyed by folder path, 5 s.
- [ ] **Step 4: Run** `go test ./internal/web/` — PASS.
- [ ] **Step 5: Commit** `web: devstate summary, git and Docker detail, logs`.

### Task 6: Web actions and profiles API

**Files:**
- Create: `internal/web/devstate_actions.go`, `internal/web/devstate_actions_test.go`
- Modify: `internal/web/server.go` (routes)

**Interfaces:**
- Consumes: `team.HoldFolder`, `devstate.*Args`, store profiles.
- Produces:
  - `POST /api/projects/{id}/git/{folder}/{fetch|pull|push|switch}` (switch body `{branch}`) -> `{ok, output}`; fetch is not guarded and not held; the others hold the checkout. pull = `pull --ff-only`; push = `push`, no upstream -> `push -u origin <branch>`; switch: the name must be in `for-each-ref refs/heads` and must not start with `-` (else 400), then `git switch <branch>`. Dirty -> 409 with the dirty sentence.
  - `POST /api/projects/{id}/docker/{folder}/{up|stop|restart|stop-unchecked}` body `{profileId?, files?, profiles?, services?}` -> `{ok, output, command}`; up with a profileId makes it active; up with files = "modified, unsaved" (the active pointer is set to NULL); separate stacks in the selection run after the main command.
  - `GET|POST /api/projects/{id}/compose-profiles`, `PUT|DELETE /api/compose-profiles/{id}`, `PUT /api/projects/{id}/docker/{folder}/active {profileId|null}`; POST/PUT validate files against `FindComposeFiles`, services / profiles against `ComposeConfig`.
  - Each action logs `devstate: project <id> folder <name>: <command line>` and calls `devChanged`.

- [ ] **Step 1: Write failing tests:** `TestPullRefusedWhileAgentWorks` (409 + exact sentence), `TestFetchAllowedWhileAgentWorks`, `TestSwitchDirty` (409 "Commit or stash the 1 changed file first."), `TestSwitchRejectsUnknownBranch` (`-x`, `nope` -> 400), `TestSwitchSlashBranch` (`feat/a` works), `TestPushNoUpstream` (bare origin: upstream set after), `TestPullFFOnlyFails` (diverged -> 200 `{ok:false, output}` with git's message), `TestDockerUpArgs` (fake docker records argv: exact `compose -f compose.yaml up -d api`; env has no COMPOSE_FILE), `TestDockerRejectsUnknownFile` (`../x.yml` -> 400), `TestProfileCRUDAPI` (create, duplicate name 400, delete), `TestActionPublishesDevstate`.
- [ ] **Step 2: Run** `go test ./internal/web/ -run 'Pull|Fetch|Switch|Push|DockerUp|DockerRejects|ProfileCRUD|PublishesDevstate'` — FAIL.
- [ ] **Step 3: Implement.** Guard: `release, err := s.team.HoldFolder(devstate.Toplevel(f.Path), func() bool { any hooks.RunningDirs() overlaps })`; `FolderBusyError` -> 409 with the guard sentence (folder name = the folder's Name).
- [ ] **Step 4: Run** `go test ./internal/web/` — PASS.
- [ ] **Step 5: Commit** `web: git and Docker actions behind the agent guard; compose profiles API`.

### Task 7: The agents' local-services line

**Files:**
- Modify: `internal/team/run.go` (turn), create `internal/team/devstate_turn.go` + test

**Interfaces:**
- Produces: `func (t *Team) servicesTurn(p store.Project, home store.Folder) string` — "" unless the folder's active profile is saved with ForAgents; else exactly:
  `Local services: start them with ` + "`<up command>`" + `; stop with ` + "`<stop command>`" + `. Do not use other compose files unless the task asks.` Appended after the Library lines (not in the system prompt).

- [ ] **Step 1: Test** `TestServicesTurn` (no active profile -> ""; for_agents off -> ""; on -> the exact line with `docker compose -f compose.yaml up -d api`).
- [ ] **Step 2: Run** — FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./internal/team/` — PASS.
- [ ] **Step 5: Commit** `team: agents get the folder's active compose profile in the turn`.

### Task 8: devbar-logic.js (tested)

**Files:**
- Create: `internal/web/static/js/devbar-logic.js`, `scripts/jstest/devbar-logic.test.mjs`

**Interfaces:**
- Produces:
  - `segments(devstate, {narrow}) -> [{folderId, label|null, branch, vsBase: "↑3 ↓0 vs main"|"", changed: "N files changed"|"", remote: "nothing on remote"|"↓2 on origin"|"↑1 to push"|"", docker: {text: "Docker dev", running, stopped, note: "Docker not running"|"Docker Compose v2 needed"|""}|null}]` (label only with 2+ folders; narrow keeps branch + docker dot)
  - `sinceText(iso, now) -> "20 min ago"`; `askText(service, exitCode, since, lines, now) -> the exact prefill` (`"<service> stopped (exit 1) 20 min ago. Last log lines:\n```\n<last 20 lines>\n```\nFix it."`)
  - `pickerCommand(sel) -> string`, `uncheckedServices(all, sel) -> []`, `startLabel(n) -> "Start 3 services"`, `profileModified(saved, sel) -> bool`
  - `firstStopped(services) -> service|null`

- [ ] **Step 1: Tests** for each function with the exact strings above (singular "1 file changed", "Start 1 service").
- [ ] **Step 2: Run** `node --test scripts/jstest/*.test.mjs` — FAIL. **Step 3: Implement.** **Step 4:** PASS.
- [ ] **Step 5: Commit** `devbar: tested text and selection rules`.

### Task 9: The bar and the Git panel

**Files:**
- Create: `internal/web/static/js/devbar.js`
- Modify: `internal/web/static/js/workspace.js` (mount at the bottom of `.ws-main`, refresh on "agent" / "devstate" SSE), `internal/web/static/app.css` (`.devbar*` styles; stage by hunk)

**Interfaces:**
- Consumes: Task 5 / 6 routes, Task 8 logic, `openCodeExplorer` (via the workspace's existing opener for a file at a path), `confirmDialog`.
- Produces: `export function mountDevbar({ projectId, project, host, openFile, prefillChat, agents }) -> { refresh(), destroy() }`.

- [ ] **Step 1:** Bar per the mockup (`/Users/yzy/Downloads/status-bar-git.html`; copy the three mockups into `docs/superpowers/specs/assets/2026-12-21-git-docker/`): 28-32 px, monospace chips, hidden when every folder has null git and docker; polling every 20 s while `document.visibilityState === "visible"`, on focus.
- [ ] **Step 2:** Git panel: popover above the segment, kept on screen (as `mcp-signin.js`' fixed panel; closes on Esc / outside / scroll), header, LOCAL BRANCHES table, footer Fetch / Pull / Push (icon buttons with tooltips), "Changed files N +a −d" expanding to the list (click = openFile), Switch branch (menu, current disabled). Disabled buttons carry the `busy` sentence as title + the "agent working" note; a 409 shows its text in a toast and refreshes.
- [ ] **Step 3: Verify** with the demo instance (`scripts/build.sh`, `./.demo/run.sh start`, a project whose folder is a temp repo with a branch ahead and a changed file) and `shot2.mjs` screenshots: bar, open panel, narrow 700 px. Clean the demo data after.
- [ ] **Step 4:** `node --check` copies, `go test ./internal/web/`.
- [ ] **Step 5: Commit** `devbar: the status bar and the Git panel`.

### Task 10: Docker panel, logs, Ask to fix

**Files:**
- Modify: `internal/web/static/js/devbar.js`, `internal/web/static/app.css`

- [ ] **Step 1:** Docker panel per `status-bar-docker.html`: daemon line, profile button (opens Task 11's picker), services table (service, port, status, since, Logs), the stopped-service box (`lastLine`), footer Start <first stopped> (primary when something stopped), Restart all, Ask <agent> to fix it (root lead; a menu of the folder's own agents when it has any, first the one working there), Stop all (`confirmDialog`, `ok: "Stop all"`, danger).
- [ ] **Step 2:** Logs modal: last 200 lines, monospace, Refresh, Copy; Esc closes only it.
- [ ] **Step 3:** Ask: fetch logs tail 20, `prefillChat(agentId, askText(...))`, opening that agent's chat.
- [ ] **Step 4: Verify** with a fake `docker` on the demo's PATH (fixture JSON: one running, one exited) and screenshots of the panel, logs modal and the prefilled chat.
- [ ] **Step 5: Commit** `devbar: the Docker panel, logs and Ask to fix`.

### Task 11: Profile picker

**Files:**
- Create: `internal/web/static/js/devbar-picker.js`
- Modify: `internal/web/static/app.css`

- [ ] **Step 1:** Modal per `docker-compose-picker.html`, titled "What starts in <project>": saved profiles as chips (+ the unsaved default), files with base / override / separate stack and their description (checkboxes), compose profile names (checkboxes, only when any), services with source file and state, the exact command (`pickerCommand`, updates live, plus each stack's command), "Agents start this same profile" (the saved profile's for_agents; disabled with a hint for an unsaved selection), Save as profile (name prompt, 40), Stop unchecked, Start N services. "modified, unsaved" tag via `profileModified`.
- [ ] **Step 2: Verify** with the fake docker: screenshots of the picker with two files ticked and a saved profile; check Start sends the exact argv (server log line).
- [ ] **Step 3: Commit** `devbar: the compose profile picker`.

### Task 12: Docs and final checks

**Files:**
- Create: `internal/assistant/help/git-and-docker.md`
- Modify: `internal/assistant/help/board-and-tasks.md` (one line pointing to it), `docs/themes.md` (`.devbar`, `.devbar-panel`), `agentdash/CLAUDE.md` (a "Done (git and Docker bar ...)" entry), routes.json only if a route was added (none expected)

- [ ] **Step 1:** Write the help page with the real labels (bar, Git panel buttons, Docker panel, picker, the guard sentence).
- [ ] **Step 2: Run** `go vet ./...`, `go test ./...`, `node --test scripts/jstest/*.test.mjs`, both cross builds, `go build -race ./cmd/hobstack`.
- [ ] **Step 3: Commit** `docs: git and Docker bar`. Restart HobStack only when `pgrep -f "claude -p"` finds nothing.

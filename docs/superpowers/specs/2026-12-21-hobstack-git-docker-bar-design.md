# Git and Docker status bar

Date: 2026-12-21. Mockups: status-bar-git.html, status-bar-docker.html, docker-compose-picker.html (in the user's Downloads,
copied to docs/superpowers/specs/assets/2026-12-21-git-docker/ when the work starts).

## Intent

The user wants to see the state of a project's code and its local services at a glance, from the project page, without a
terminal: which branch is checked out, which local branches exist, whether the project is up to date or behind (its base
branch and its remote), what changed; and for Docker whether the daemon runs, which services are up, which stopped and why.
Then act on it: fetch / pull / push, switch branch, start / stop / restart services, choose which compose files and services
start (a profile), and hand a crashed service to an agent.

## Goals

- A thin status bar at the bottom of every project page (all sections), one segment per project folder that is a git repo
  and/or has compose files.
- A Git panel (opens from the git segment): local branches with ahead / behind, last activity and the linked task; the changed
  files; Fetch, Pull, Push, Switch branch.
- A Docker panel (opens from the Docker segment): daemon state, the active profile, the services with port, state and since
  when; Logs; Start / Stop / Restart (one service or all); a stopped service shows its last log line and "Ask <agent> to fix it".
- A profile picker ("What starts in <project>"): the compose files found in the folder, each marked base / override / separate
  stack; the services they define; saved profiles; the exact command; Start N services, Stop unchecked, Save as profile; "Agents
  start this same profile".
- Every git and Docker action is refused while an agent works in that folder (see Guard).

## Non-goals

- The right side of the mockup's bar ("Go 1.23 · last test: passed 12 min ago"): not built now (no source for it yet).
- Commit, merge, rebase, stash, branch create / delete, conflict resolution from the UI.
- Remote Docker hosts, Kubernetes, Docker Desktop settings, building images by hand (up uses compose's own build rules).
- Watching git / Docker continuously from the server: the bar refreshes on a timer and on events (see Refresh).

## Anti-goals

- An action that breaks an agent's work: a branch switch, a pull or a stack restart under a running agent.
- A git or Docker action that runs a shell command built from user text: every command is an argv list run without a shell,
  with only names that came from git / compose output (branch names, service names, compose paths found in the folder).
- Hiding what runs: the profile picker always shows the exact command; the Docker panel shows the profile's files.
- Slowing the board: the bar's data never blocks the project page; a slow git or Docker answers late, not the page.

## Constraints

- Single Go binary, vanilla JS, no new dependencies. git and docker are the user's own CLIs (exec, like gitsnap / clipfiles).
- A missing git, a folder that is not a repo, a missing docker, a stopped daemon, a folder with no compose file: each is a
  normal state, shown quietly (the segment is hidden or reads "Docker not running"), never an error toast.
- Projects can have several folders (3 of the user's do); each folder is its own repo / stack.
- Windows, macOS, Linux. docker compose v2 (`docker compose`) only: with only the v1 `docker-compose` binary the Docker segment
  reads "Docker Compose v2 needed" (v1 has no JSON output for ps / config). (Builder check: my call.)
- English UI; the help pages and routes.json updated (TestRoutesMatchTheRouter).

## Approaches

- A. Visibility first with safe actions only (fetch, Docker start / stop), pull / push / switch / agent profiles later.
- B. Everything in the mockups at once.
- C. Git now, Docker later.

The user chose **A and B**: everything in the mockups, with one rule on top: while agents work, the git and Docker actions are
not available. Reason: the user wants the full picture and the controls in one place; the risk of B (an action under a running
agent) is handled by the guard instead of by leaving actions out.

## Design

### Data (server, read-only)

A new package `internal/devstate` (git + compose readers, no HTTP) and web handlers in `internal/web/devstate*.go`.

Git, per folder (all with `GIT_OPTIONAL_LOCKS=0`, a timeout of 5 s each):
- current branch (`git symbolic-ref --short HEAD`; detached = the short hash), upstream (`@{u}`) and ahead / behind it
  (`rev-list --left-right --count`), "nothing on remote" when there is no upstream.
- base branch: `origin/HEAD`'s target, else `main`, else `master`; ahead / behind the base (local base, as the mockup's
  "vs main"). The base branch itself compares to its upstream ("origin/main").
- local branches (`for-each-ref refs/heads`, max 30, most recent commit first): name, ahead / behind its base (the base
  branch compares to its upstream), last commit author and time.
- changed files (`status --porcelain=v1 -z` + `diff --numstat` against HEAD): letter (M / A / D / R / ?), path, + / - lines,
  max 200 (and the total).
- the worktree label ("main worktree" / "worktree of <path>") from `rev-parse --git-common-dir`.

Branch -> agent and task: HobStack records the branch a run starts on (gitsnap already reads HEAD at Take; add
`runs.git_branch`, migration 068, set at run start for runs with a folder). A branch's "who / when / task" is the latest run on
it in that folder (agent name, run end, task ref), else the last commit's author and time with no task.

Docker, per folder:
- daemon: `docker info --format {{.ServerVersion}}` (2 s timeout) -> running / not running / docker missing.
- compose files found in the folder: `compose.y(a)ml`, `docker-compose.y(a)ml` at the root = base; `docker-compose.<x>.yml` /
  `compose.<x>.yml` at the root = override; any `compose.y(a)ml` / `docker-compose.y(a)ml` in a subfolder (max depth 3, the code
  list's ignore rules) = separate stack. The description comes from a top comment line of the file when it has one, else empty.
- services of a profile: `docker compose -f a -f b config --services` (and `config --format json` for ports and image).
- state: `docker compose -p <project> ps -a --format json` -> per service: state (running / exited (code) / restarting /
  created), published ports, since (from Status / CreatedAt). The compose project name is compose's default for the folder
  (or the one from the file), read from `config`.
- logs: `docker compose ... logs --no-color --tail 200 <service>`; for a stopped service the last non-empty line is shown
  under the table.

### Profiles

A profile is a name, an ordered list of compose files (relative paths in the folder), the compose profiles to enable (compose's
own `profiles:` names, passed as `--profile x`; the picker lists the names it finds in the chosen files) and the chosen services
(empty = all). Table `compose_profiles` (migration 068): id, project_id, folder_id, name (1-40, unique per folder), files JSON,
compose_profiles JSON, services JSON, for_agents (bool), position, created_at, updated_at. Every command HobStack builds passes
`-f` / `--profile` explicitly and runs with `COMPOSE_FILE` and `COMPOSE_PROFILES` removed from the environment, so what the
picker shows is what runs; the unsaved "Default" proposal honours a `.env` COMPOSE_FILE / COMPOSE_PROFILES when present (read
once, turned into explicit files / profiles). (Builder check: my call.)

One pointer per folder, `project_folders.compose_profile_id` (NULL = the unsaved proposal): the active profile, what the bar
shows and Start uses. Starting a profile from the picker makes it active (an unsaved selection is started as is and stays
"modified, unsaved"). "Agents start this same profile" is the active profile's for_agents flag; agents get the turn line only
for a saved, active profile with for_agents on; nothing for the proposal. (Builder check: my call.)

The command is built server-side and returned for display: `docker compose -f <f1> -f <f2> up -d <services...>`; a separate
stack is its own command (`docker compose -f <stack file> up -d`), started after the main one. "Stop unchecked" = `docker
compose ... stop <services not ticked>`.

"Agents start this same profile" (on by default with is_default): the turn of every run in that folder gets one line, next to
the Library lines (not the system prompt, so sessions stay): "Local services: start them with `<command>`; stop with `<stop
command>`. Do not use other compose files unless the task asks." Off = no line.

### Guard: no actions while agents work

An action (git fetch / pull / push / switch, Docker start / stop / restart / up / stop unchecked) on a folder is refused with
409 "An agent is working in <folder>: wait until it finishes (or Stop it)." when an agent works in the same checkout. The key is the
repo's worktree root (`git rev-parse --show-toplevel`, else the folder's cleaned path), compared across **all projects**: two
project folders on the same repo (one inside the other, or the same folder in two projects) block each other. What counts as
working: every run in team's active list (tasks, chat, notifications, brainstorm cards, handovers; the agent's folder resolves
the path) and a running project hook B command (hooks Manager, by its cwd). The read-only runs (cartographer, code-notes,
moderator, assistant, the wizard and draft) do not block. (Builder check: my call.) The UI disables the buttons with the
same sentence as a tooltip and re-enables them on the project's SSE run events. Exceptions: Logs and Fetch are read-only for the
working tree and stay allowed (Fetch only updates remote refs). "Ask <agent> to fix it" is always allowed (it only writes a
message). Reading state is always allowed.

A team that is merely started (no active run) does not block. The guard is checked again on the server at the moment the
command starts (the UI state can be stale); while an action runs, the folder is marked busy and Reconcile starts no run in that
folder until it ends (t.folderHold keyed like the guard, checked by Reconcile in every project, like the account switch), so an
agent cannot start in the middle of a pull. Hooks are not held (a hook started by a task move during a pull is rare and the
hook's own command decides what it touches).

### Actions (server)

`POST /api/projects/{id}/git/{folder}/{action}` with action fetch | pull | push | switch {branch}. pull = `git pull --ff-only`
(a pull that cannot fast-forward fails with git's message; no merge commits from the UI). push = `git push` (to the upstream;
with no upstream `git push -u origin <branch>`). switch = `git switch <branch>`, refused with the changed files' count when the
working tree is dirty ("Commit or stash the N changed files first"). Each returns {ok, output (last 4 KB)} and the new state.
These commands do not go through the agents' command rules (they are the user's own clicks); push still runs with the user's
git credentials.

`POST /api/projects/{id}/docker/{folder}/{action}` with up {profileId | files+services}, stop {services?}, restart
{services?}, stop-unchecked {profileId | files+services}; `GET .../logs?service=&tail=`. 2 min timeout for up (images may
build), 1 min for the others; output tail returned. Profiles: GET / POST / PUT / DELETE `/api/projects/{id}/compose-profiles`.

Every action writes a line to the app log (project, folder, the argv) and publishes the SSE event `devstate` {projectId,
folderId}.

### Refresh

`GET /api/projects/{id}/devstate` returns every folder's git + docker summary (no file list, no logs); the panels fetch their
detail (`.../git/{folder}`, `.../docker/{folder}`) when opened. Server-side cache per folder for 5 s. The UI refreshes the
summary every 20 s while the project page is visible, on focus, on the project's run end events and after every action. Fetch
(remote refs) runs only when the user presses it, plus once when the git panel opens if the last fetch is older than 10 min.

### UI

- `static/js/devbar.js` + `devbar-logic.js` (tested): the bar at the bottom of `.ws-main` (all project sections), the
  mockup's look: per folder, branch chip (with the folder name when there are several folders), "↑3 ↓0 vs main", "N files
  changed" (amber), remote state ("nothing on remote" / "↓2 on origin"), then the Docker chip "Docker <profile> ● N ● M" (green
  running, red stopped / exited). Hidden for a folder with neither git nor compose. A theme hook `.devbar` in docs/themes.md.
- Git panel (popover above the bar): header "<branch> from <base>" + worktree label; LOCAL BRANCHES table (name, ↑ ↓ base,
  who / when, task link); footer: Fetch, Pull, Push (icons with tooltips), "Changed files N +a −d" (expands the file list, each
  opens the file in the code explorer), Switch branch (a branch list; the current one disabled).
- Docker panel: "Docker ● daemon running", the profile button (opens the picker), the services table (service, port, status,
  since, Logs), the stopped-service box (last log line), footer: Start <first stopped> (primary when something is stopped),
  Restart all, Ask <agent> to fix it, Stop all (danger, confirmDialog).
- Logs: a modal with the last 200 lines (monospace, colored with the existing log styles), Refresh, Copy.
- "Ask <agent> to fix it": opens the chat with the root lead (or the agent chosen in a small menu when the folder has
  agents of its own: the first agent working in that folder) prefilled with "<service> stopped (exit 1) 20 min ago. Last log
  lines:\n```\n<last 20 lines>\n```\nFix it." (prefillChat), so the user sends it.
- Profile picker: the mockup's modal (profiles as chips, files with base / override / separate stack, services with their
  source file and state, the command, Agents start this same profile, Save as profile (name prompt), Stop unchecked, Start N
  services).
- Disabled actions show the guard sentence as tooltip and a small "agent working" note in the panel's footer.

## Left to the builder

- The exact polling intervals within the ranges above, the popover positioning (keep it on screen, as the Connect menu does).
- How the bar sits with the agent drawer open and on narrow windows (under 760 px: only the branch and the Docker dot).
- Reading compose files' descriptions (a top comment) or leaving them empty.
- The icons (existing menu icons where possible).
- Splitting the work into commits (data + API first, then the bar, then panels, then profiles and agents' line).

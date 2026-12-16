# HobStack assistant: a global helper that guides and operates the app

Status: design approved in conversation (2026-12-16), pending review of this document. Supersedes the saved idea
docs/ideas/2026-10-07-general-assistant.md (its "proposal + Apply, then Undo" decision is kept, as one of three modes).

## Intent and why

HobStack has grown many features (projects, agents, stages, Library with MCP servers and skills, hooks, memory, mods,
themes, accounts, command rules). The user does not always know where something is or how to do it, and when something
breaks ("Cannot start Carmen") the cause is in a log the user never opens. The assistant is one helper for the whole app,
not tied to a project:

- **Guide**: "where do I change the Claude account of a project?" → a short answer and a button that opens the right
  page / tab.
- **Operator**: "install the gitea MCP on SelfAWB, read-only" → it does it (or proposes it, depending on the mode).
- **Troubleshooter**: "why did the team stop?" → it reads the app log, the project's pause reason and the latest failed
  runs, explains the probable cause and the fix, and when it is an app bug it prepares the bug report (the user sends it).

## Goals
- One conversation for the whole app, available on every page, that knows which page the user is on.
- The user chooses how freely it acts (three modes), at first use and later in Settings.
- Every change it makes can be seen as a readable card and undone.
- It can explain any part of the app from a user guide it reads, not from guesses.

## Non-goals
- It does not read or write project code / files (agents do that). It works on HobStack's own state only.
- It does not replace the project agents' chat (the root lead stays the one that plans work inside a project).
- It does not send anything outside the machine by itself (bug reports open GitHub's page; the user submits).
- No voice, no proactive popups (it speaks only when asked).

## Anti-goals (a failure even if it works)
- A way around HobStack's safety rules: anything the app always asks the user for (an MCP server that runs a command,
  a command hook, a mod, any key / token value) must still be confirmed by the user, in every mode.
- Silent changes to a project the user is not looking at, with no trace and no Undo.
- Confident wrong guidance ("click X" where X does not exist).

## Approaches considered (decided: 3)

1. **A dedicated tool per action** (update_agent, set_stages, install_mcp...), each gated by the mode. Safe, precise
   Undo, readable cards; many tools up front and every new feature needs a tool.
2. **One generic "call the HobStack API" tool** over the UI's HTTP routes, with an allowlist. Covers everything with
   little code; Undo is guesswork per route, cards read like `PUT /api/agents/12 {...}`, the model must know the API
   shapes and gets them wrong more often.
3. **Hybrid (chosen)**: dedicated, gated tools for the frequent, important changes (agents, MCP servers, skills, tasks,
   team start / stop, stages, project settings, recurring tasks, navigation, log and bug report), plus one generic
   **read-only** tool over the API so it can answer about any state. A change it has no tool for is never improvised:
   it opens the right page and tells the user what to press. Chosen because it can touch every project, so not breaking
   things and a real Undo matter more than covering everything on day one; the guide covers the rest, and the tool list
   grows over time.

## What the user sees

### Opening it (decided: floating button + ⌘K)
- **Floating button**: a round ✦ button in the bottom-right corner of every HobStack page (not the macOS desktop
  "Floating button", which opens the app; this one lives inside the page). Click = a floating chat panel above the page
  (bottom right). The panel has **Expand** (wider and taller, for Proposed cards with several changes) and **Minimize**
  (back to the button; the conversation stays). It never covers the button row of a modal: when a modal is open the
  button stays but the panel opens above the modal's overlay only on click. Its open / expanded state is kept in
  localStorage.
- **⌘K field** (omnibox): typing still searches tasks and projects. Enter sends the text to the assistant (and opens the
  panel with the question already sent) when:
  - nothing matches, or
  - the text looks like a sentence: it ends with "?", or it has at least 4 words and starts with a question word or a
    verb (a short word list in English and Romanian: how, where, why, what, can, install, add, change, show, open, cum,
    unde, de ce, ce, poți, instalează, adaugă, schimbă, arată, deschide ...). Then the first row is "✦ Ask HobStack",
    and the matches stay below it, reachable with the arrows.
  - One or two words ("SelfAWB", "T-9") search as today.
  - Sending to the project's root lead (today's no-match behavior) becomes a separate row "Send to <root>" (⌘↵ /
    Ctrl+↵ when the field is on a project page). The rule lives in omnibox-logic.js and is tested.

### The conversation
- One global conversation, kept across days (SQLite), with **New chat** (starts a new Claude session and hides the
  earlier messages, which stay saved, like an agent's New chat).
- Each user message carries the page context: the route, the open project (id, name), the open task (ref), the open
  agent, the open Library item, the Settings section. The turn says "The user is on: SelfAWB › Tasks › T-9". "This" /
  "it" resolve against it.
- Assistant answers are markdown (md.js), with action buttons for navigation ("Open it →") and Proposed / Done cards
  for changes. While it works the panel shows "working…" and a Stop button; a message sent meanwhile waits in order.
- Agent names and T-N refs are linked like in the agents' chat where it makes sense (T-N opens the task modal).

### First use: choosing the mode
The first time the panel opens, before the input, a short card asks how it should work:
- **Ask me every time**: every change becomes a Proposed card (what will change, per item); nothing changes until
  **Apply**; **Drop** discards it.
- **Mixed**: navigation, reading, new tasks and Start / Stop team happen directly; configuration changes (agents,
  stages, project settings, Library installs, recurring tasks) are Proposed.
- **Direct**: everything it is asked to do happens directly.

The choice is saved and changeable any time in **Settings → Assistant**. Until chosen, the assistant can answer and
guide but every change is Proposed.

**Always confirmed, in every mode** (the same rules HobStack applies to agents, no exceptions): installing an MCP server
that runs a local command, and turning one on in a project from the Library (agents' install_mcp with a Library name
always goes to Needs you too); installing a skill; turning on a project's **Full autonomy** (it changes how the agents
act without the user; my call); and any key / token value (the assistant never sees or sets values: the card has the
input, the user types the value). For these the tool always returns a Proposed card. A remote MCP server with no keys
may apply directly in Direct mode (as a root does today when the user asks in chat). Command hooks and mods have no tool
in v1 (see Phases), so they stay with the user by construction.

**Undo in every mode**: every applied batch (Applied by the user or done directly) shows a Done card with what changed
and **Undo** (available while the state it changed is unchanged; see Undo below).

### Settings → Assistant (new section)
- Mode (the three above).
- Model (models list as for agents; default Sonnet) and effort (as for agents; default empty).
- Claude account (Default or a stored account).
- Show the floating button (on by default; off = only ⌘K opens it).
- Spend: this month / all time (the assistant's cost does not count in any project's Total cost).
- New chat.

## How it works

### The run
- Package `internal/assistant` (Manager), modeled on internal/setup's chat and internal/codenotes: a `claude -p`
  stream-json run per user message (or per batch of queued messages), `--resume` of the assistant's session, one run at
  a time. Cwd = `<data>/assistant/` (an empty folder it owns). Account: Default (the logged-in CLI, no account env).
- Built-in Claude tools: none (no Read / Bash / Edit / Web); `--permission-mode dontAsk`, the same fixed deny as agents.
  Only its MCP tools. So it cannot touch files or run commands.
- System prompt: who it is (HobStack's assistant: guide, operator, troubleshooter), the mode rules (written so changing
  the mode does NOT change the system prompt: the mode goes in the turn), always use read_help before giving directions
  for a part of the app it has not read in this conversation, never invent UI labels, never ask for key values in chat.
  Changing the system prompt starts a new session (like agents).
- Account (my call): Default by default; Settings → Assistant can pick a stored Claude account instead (its token goes
  in the run's Env, as for projects). If the run cannot start or fails sign-in (runner.IsAuthError / ErrNoClaude), the
  panel says so in plain words with a link to Settings → Claude accounts (or the Claude setup page); the error does not
  pause anything else.
- Turn: page context, mode, "since your last turn" notes (cards Applied / Dropped / Undone by the user, with their
  result), then the user's message(s).
- The run counts as "working" for the automatic update (it waits) and is stopped on Quit; a manual update kills it
  (the message stays; the user can resend).
- Output streams to the panel through the app-level SSE stream (`/api/events`, events.Hub PublishApp, type
  "assistant"); messages are saved as they finish.

### MCP tools (Caller.AssistantRunID != "" sees only these)
One schema per tool, whatever the mode (the backend decides Proposed vs direct, never the schema).

Read (always direct):
- `get_overview`: projects (name, status, paused + reason, need-you count, account, category), Claude accounts, app
  version / update state, the Library counts.
- `get_project {project}`: settings, folders, agents (model, effort, lead, reviewer, tools), stages, recurring tasks,
  open tasks summary, needs-you items, latest failed runs (agent, time, first error line), installed Library items.
- `api_get {path}`: GET over an allowlist of the UI's read routes (projects, tasks, agents, library, settings,
  stats, memory, hooks, update, needs). Routes that return secrets are not on the list; responses go through the same
  redaction as the log. Large responses are cut with a note.
- `read_help {topic}` / `search_help {query}`: the user guide (below).
- `read_app_log {lines?}`: the redacted tail of hobstack.log (web.redactLogLine / logTail, max 200 lines).

Navigation (always direct): `open_page {route}`: the UI navigates (an app-level SSE event to the open page(s) that sent
the latest message); allowed routes come from the help's route map, so it cannot open garbage.

Changes (gated by the mode; each returns either "Done: <summary> (batch #N, Undo in the chat)" or "Proposed to the user
as #N: <summary>. Wait for their decision; you will be told in your next turn."):
- `update_project {project, fields}`: name, goal, autonomy, max parallel, category, agent sessions settings.
- `add_agent`, `update_agent {agent, fields}` (model, effort, role, instructions, lead, reviewer, tools, folder),
  `remove_agent` (detach, like the canvas).
- `set_stages {project, stages}`.
- `create_task {project, title, description, assignee?, stage?}` (as the board's New task: ByUser).
- `start_team {project}` / `stop_team {project}`.
- `create_recurring` / `update_recurring` / `delete_recurring`.
- `install_mcp {project?, name, command | url, args, secrets}`: through the same path as Library > Add server (+ install
  in the project); always Proposed when it runs a command; the card has the key inputs and the exact command.
- `enable_library_item {project, item, on}` (skills and MCP servers already in the Library; keys again only in the card).
- `install_skill {query | source}`: through the existing skill install flow (Official / skills.sh / from Claude); the
  card shows the source and the files' warnings; always Proposed.
- `draft_bug_report {title, body, include_log}`: opens the existing Report a bug popup (feedback.js, kind bug)
  prefilled; the user reviews and presses Send on GitHub. Not a change; no batch.

A tool call may carry several operations of the same kind in one batch (e.g. three agents to Sonnet); a turn may create
several batches. Cards show the effect per item in words ("Forge: model Opus → Sonnet"), computed by the server from
the current state, not written by the model.

### Batches, Apply, Undo
- Table `assistant_batches`: id, created_at, status (proposed / applied / dropped / undone / failed), kind, project_id
  (nullable), ops (JSON: the validated operations), before (JSON: the state each op will change, captured at apply time),
  after (JSON, at apply), summary lines, error.
- Validation happens when the tool is called (the same checks as the HTTP routes, so a Proposed card is applicable when
  shown); Apply re-validates against the current state (409-like refusal shown on the card if it changed).
- Apply runs the ops through the same store / team functions as the HTTP handlers, in one store transaction where those
  functions allow it; otherwise op by op, stopping at the first error (the card shows what applied and what did not; the
  applied part is undoable).
- Undo restores `before` per op only if the current value still equals `after` (nobody changed it since); otherwise that
  op is refused with the reason and the rest are undone. Ops that cannot be undone are marked on the card before Apply
  ("can't be undone": e.g. a task already started by an agent can only be archived, Start team when runs already
  happened). Undo of an install removes the project install (and the Library item only if the batch created it and
  nothing else uses it).
- The user's Apply / Drop / Undo is recorded as an event row in the conversation and goes into the next turn's "since
  your last turn" notes. It does not start a run by itself.

### The user guide (for the Guide part)
- Hand-written, user-facing pages in `internal/assistant/help/*.md` (embedded), one per area: projects, board and tasks,
  Needs you, team and agents, stages, recurring tasks, Library (MCP, skills, tools), hooks, memory and code notes, map,
  brainstorm, stats, settings sections, accounts, themes and mods, updates, troubleshooting (common errors and fixes).
  Each page names the exact labels on screen and the routes.
- A route map (route pattern → page name → what is there) used by `open_page` and by the guide's "Open it" buttons.
- A test fails when a help page names a route that the router (app.js) does not know, so the guide cannot drift into
  dead links. Keeping the texts current is part of each feature's work from now on (a line in CLAUDE.md Conventions).

### Trace inside the projects (decided: A)
A change the assistant makes is recorded as the user's, marked as made through the assistant: the actor is the user
("You") and the history text adds "(via assistant)", e.g. a task's "Created by you (via assistant)", "You (via
assistant) changed Forge's model to Sonnet". Recurring tasks and hooks keep created_by NULL (= the user). No schema
change: the store / team functions that record events take an optional "via" note. The chat's Done card stays the
detailed record (with Undo).

### Troubleshooting
The system prompt says: for "it doesn't work" questions, look first (get_project, read_app_log, api_get on the failing
thing), then explain the cause in plain words, then either fix it (if a tool covers it and the mode allows) or give the
steps; if it looks like a HobStack bug (an error in the log that is not the user's setup), offer draft_bug_report.

### Data and API
- Migration (next free number): `assistant_messages` (id, role user / assistant / event, text, page JSON, batch_id,
  run_id, created_at), `assistant_batches` (above), `assistant_state` (single row: session_id, system_hash, chat_from,
  spend totals). Mode / model / effort / button visibility in app.json (appprefs `assistant`).
- API: GET /api/assistant (state, messages since chat_from, pending batches, mode), POST /api/assistant/messages {text,
  page}, POST /api/assistant/stop, POST /api/assistant/new-chat, POST /api/assistant/batches/{id}/apply {secrets?}
  / drop / undo, PUT /api/assistant/settings.
- UI: static/js/assistant.js (button, panel, cards, first-use card), assistant-logic.js (tested: the ⌘K sentence rule,
  card texts, page-context builder), Settings → Assistant in app-settings / settings.js, CSS in app.css; stable theme
  hooks (.hs-assistant-button, .hs-assistant-panel) added to docs/themes.md.

## Phases (my call)
Most change logic lives in the HTTP handlers today (e.g. updateProject's folder merge in web/api_projects.go, the stage
checks in api_stages.go), so each change tool starts by moving that logic into a shared function the handler and the
tool both call (no behavior change for the handler). Order:
1. **Panel and guide**: the floating button and panel, ⌘K routing, conversation storage and runs, page context, mode
   choice and Settings → Assistant, the read tools (get_overview, get_project, api_get, read_app_log), the help pages
   + route map + its test, open_page, draft_bug_report. Useful on its own: it guides and troubleshoots.
2. **Changes**: batches, Proposed / Apply / Drop / Undo and the mode gate, then the change tools one area at a time:
   tasks and Start / Stop team; agents; project settings and stages; recurring tasks; Library (enable, install_mcp,
   install_skill). Each area ships with its shared-function refactor, its cards' texts and its Undo.
Hooks and mods get no change tools in v1: the assistant opens their page and explains what to press.

## Constraints
- Everything in English in the project (UI, prompts, docs); the assistant answers in the user's language.
- MCP tools keep one schema whatever the caller or state.
- Never restart a running HobStack in tests; tests use temp data dirs.
- Verify the UI with headless Chrome screenshots.

## Left to the builder
- Exact panel sizes, animations and the position when the agent drawer is open (it must not cover the drawer's input).
- The exact verb / question-word list for the sentence rule (keep it short, tested).
- Which allowlisted GET routes go into api_get beyond the list above, and the response size cap.
- Wording of the system prompt and the help pages (they must name real labels).
- Whether Apply of several ops uses one transaction or op by op, per op kind, as the existing functions allow.

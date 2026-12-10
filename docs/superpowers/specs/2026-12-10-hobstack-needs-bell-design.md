# Needs you bell (all projects)

## Why

A project's Needs you lives only on its own board. When an agent in project A asks project B for work
(request_project_work), or anything else waits in a project the user does not have open, nothing visible says so:
the system notification can be off, does not fire for a project on screen, and goes away; the amber number on a
project tab shows only if B is among the tabs. The user wants one place, visible from every page, with everything
that waits for them across all projects, and wants to approve straight from it.

## Goals

- A bell on the top bar's first row, on every page, with an amber count of everything that waits, across all projects
  (open, closed, never tabbed).
- A panel on click, grouped by project, one short row per item, with the item's actions inline where they are
  one click.
- An in-app toast when something new arrives in a project that is not the one on screen.

## Non-goals

- No new kinds of requests, no change in what counts as "needs you": the bell shows exactly what each project's
  Needs you column shows (and what "N need you" counts).
- No review screens in the panel (mod review, Library proposal, fill-in steps, account fix): those keep "Open".
- No change to system notifications.

## Approaches

- **A. Bell with compact rows, data from the project view builders (picked).** A new `GET /api/needs` reuses the
  builders `getProject` already uses (accessViews, mcpRequestViews, agentRequestViews, workRequestViews, the
  stuck list from `card`, ListOpenQuestions, ListFillIns, ListOpenProposals, OpenModRequests, the account error),
  so every row has the ids and fields its action needs, and the bell cannot disagree with the board. The panel
  draws its own small rows and calls the existing POST endpoints.
- **B. Reuse the big Needs you cards in a side drawer.** Less new UI code, but the cards are tall (a panel with
  five requests is a long scroll) and several live inside workspace.js closures.
- **C. Add the project's tab automatically when something arrives.** Cheapest, but fills the tab bar and still does
  not say what waits.

Approved in conversation: the bell, with approval directly from the list (A).
My call: the data comes from the same builders as the project page rather than from `notifySnapshot`'s text lines,
because the lines carry no ids / prefixes / options for the actions. Both read the same store lists.

## Design

### Server

`GET /api/needs` -> `{ total, projects: [ { id, name, avatar, color fields as in project cards, needs: <n>,
questions, stuck, access, agentRequests, workRequests, mcpRequests, modRequests, fillIns, libraryProposals,
accountName, accountError, agents: [{id, name, kind fields used by avatar()}] } ] }`.
Only projects with at least one item are listed, ordered by their newest item first. The per-project part is a
helper shared with `getProject` (one function that returns the needs lists), so the two cannot drift.
Fill-ins follow the project's autonomy rule (`ListFillIns(p.ID, !p.Autonomy)`), as everywhere else.

### Panel rows and actions (existing endpoints)

| Item | Row | Actions |
|---|---|---|
| Work request from a linked project | "<From> asks for work: <title>" | Approve / Decline (`/api/project-requests/{id}/approve|dismiss`) |
| Agent request | "<Lead> wants to add <name>" | Approve / Dismiss (`/api/agent-requests/{id}/...`) |
| Command on Ask / computed prefix | "<Agent> wants to run `<prefix>`" + the full command | Allow on T-N / Allow in project (ask + shell) / Block (ask) / Dismiss |
| Package install denial | "<Agent> was denied …" | Allow package installs (`enable-packages`) / Dismiss |
| Other access / skill / MCP sign-in | the same text as the card | Open |
| MCP request | "<Agent> wants the MCP server <name>" + the exact command / URL | Install / Decline when it needs no keys and there is a command or URL to show; Open otherwise |
| Question | "<Agent> asks: <text>" | the options as buttons + a one-line field with Send (`/api/questions/{id}/answer`) |
| Stuck task | "T-N is stuck" | Nudge (`/api/tasks/{id}/nudge`) |
| Mod request, Library proposal, fill-ins, Claude account failed | the same text | Open |

Clicking a row's text goes to `#/p/<id>` (the board, where Needs you is the first column) and closes the panel.
"Open" does the same. A failed action shows the server's error as a toast and re-enables the buttons. After any
action the panel re-reads `/api/needs`.

### Client

- `static/js/needs-bell.js`: the button (bell icon + amber count, hidden count at 0) placed on the top bar's first
  row next to the update badge, and in the sidebar for nav side / rail; the popover panel (max-height with scroll,
  Esc / outside click close it), grouped by project with `projectMark` and the project name.
- `static/js/needs-bell-logic.js` (tested with node --test): building the rows and actions from the response,
  diffing keys between reads for the toast.
- Refresh: every 15 s, on window focus / visibilitychange, and after every action. On the first read all items
  count as seen.
- Toast: a key that was not there in the previous read, in a project that is not the current route's project,
  shows "<Project>: <short line>"; clicking it opens the panel. At most one toast per read (several new items =
  "<Project>: N new items" or "N projects need you").
- The bell has the stable class `.needs-bell` (and `.needs-bell-panel`), added to docs/themes.md's contract.
  With Default it is a plain icon button like the other row-1 controls.

## Left to the builder

- Exact markup / CSS of the rows, within the existing `.btn small` vocabulary.
- Whether `/api/needs` gets a short in-memory cache (only if it turns out slow with many projects).

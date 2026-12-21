# Team and agents
Each project has a team of Claude agents arranged as a tree: leads split the work, workers do it, reviewers check it.

Open it: the project's **Settings → Team** (`#/p/{project}/edit?tab=team`): the team canvas, full width. The **⚙** at the
bottom right of an agent (or a double click on it) opens its settings in a window (Name, Role, Model, Effort, Takes, Reports
to, Reviewed by, Tools, Background...; Save / Delete). One agent: `#/p/{project}/team/{agent}` (opens its settings there). New agent: `#/p/{project}/agents/new`.
On the project page the team is a dropdown: the root lead's chip on the top bar, then **Team ▾** with every agent (click =
chat) and **Manage team…**; the chat panel's head has the same dropdown to pick who you talk to.

## How the team works
- A **root lead** has no lead above it and talks to you; it breaks your goals into tasks for its team.
- Every other agent **Reports to** a lead. An agent with its own team is a sub-lead.
- An agent may be **Reviewed by** another agent: finished work goes to the reviewer first, then to the lead.
- A **detached** agent (no lead, not linked to You) does not work and gets no messages until you link it on the canvas (Settings → Team).
- The canvas panel "How a task travels" shows the path for the selected agent.

## The canvas
- **+ Agent** opens the New agent page. Double-click empty space = a new detached agent.
- Drag the ● of an agent onto another agent to link it (Delegate to / Review work of), or onto empty space for a new
  agent under it. Select a link and press Delete (or "Delete link") to remove it.
- Zoom in / Zoom out / Fit / Full screen. Click an agent to open its panel (Chat and Details).

## New agent page
Name (🎲 picks another name), Role, Model ("Sonnet: balanced. Opus for leads and reviewers. Haiku: fast and cheap."),
Effort, Extra instructions, Folder (with several folders), "Place in the team" (Reports to, Reviewed by), Tools,
and "Let AI draft this agent" (Draft) which fills in the rest from the role. **Add to team** saves it.

## Editing an agent (the Details tab of its panel)
Name, Role, Model, Effort, Takes (responsibilities), Reports to, Reviewed by, Folder, Tools,
"Background: who it is and what it knows", "Instructions: how it works and what it never does", the
Definition of done, and "Compiled prompt" (what the agent actually receives). Save; **Delete** removes it.
- Tools you can choose: Install packages (npm, composer, pip, go get), Git: status, diff, commit, branch, Web search.
  Every agent can read files, write in its own folder and run shell commands; commands go through the command rules.
- Effort: how hard the agent thinks. Empty = Claude Code's default. It applies from the next run.
- Changing the model or the instructions does not need New chat.

## Leads adding agents
A lead can ask to add an agent (max 6 added); you approve it in Needs you, unless you asked for it in chat or the
project has Full autonomy.

## Common problems
- "Delete" refused with task numbers: the agent still has open tasks; finish, reassign or delete them first.
  An agent with only finished tasks is kept as history and disappears from the team.
- An agent never works: it may be detached ("Detached: not working. Link it to You or to a lead in Settings → Team.").
- The name "You" is reserved.

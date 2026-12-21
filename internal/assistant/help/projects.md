# Projects
A project is one or more folders plus a team of Claude agents; the Projects page lists them all.

Open it: `#/` (Projects in the main menu).

## The Projects page
- Each project shows its name, Lead, Team, Progress, Activity · 7d, Links (linked projects) and Total cost.
- Badges next to the name: "N need you" (amber: things waiting for you), "autonomous" (Full autonomy is on) and
  the Claude account the project uses (when it is not Default).
- The star adds a project to the favorites. Category filters (All / a category / Uncategorized) sit above the list
  when projects have categories. The search box appears with more than 5 projects or with categories.
- How the list looks (Table / Cards / List) is chosen in Settings → Appearance → Layout ("Projects page").

## Creating a project
The **New project** button at the top right (`#/setup`): pick the project folders, write "What do you want to do?",
choose the model and the Claude account, then **Analyze**. An AI analyst reads the folders (read-only) and proposes the
project, its context and the team. While it works a card shows on Projects (Analyzing… / Ready to review / Failed) with
Watch, Stop, Review proposal, Retry or Dismiss. On the proposal you can change every agent (Include, Role, Model,
Effort, Reports to, Reviewed by, Folder, Tools); the HobStack panel on that page changes the proposal on request.
Under Category, **Linked projects** shows the chosen category's projects as toggles (click to link, ✓ = linked) and
"Link another project…" for any other; the links are made when you click Create project.
The old hand-filled form (`#/new`) is no longer linked from Projects, but its address still opens it.

A project just created starts mapping its code into memory by itself (see Memory and code notes).

## Opening and switching projects
- Click a row. Each opened project gets a tab on the top bar (up to 8; Cmd/Ctrl+1..9 switch). Turn tabs off in
  Settings → Interface.
- ⌘K / Ctrl+K focuses the search field on the top bar: type a project name or a task (title or T-number).
  Its last row, **+ New project** (also when you type "new" or "new project"), opens the AI wizard like the New project button.
- The bell on the top bar shows everything waiting for you in all projects (see Needs you).

## Changing or deleting a project
The project's **Settings** button (top right on the project page) opens `#/p/{project}/edit` (see Project settings).
**Delete project** is at the top of that page.

## Common problems
- "The project needs a name." / "Choose the repository first.": fill in the name / pick a folder.
- The analysis failed: Retry on its card, or check the Claude account (see Claude accounts and Troubleshooting).
- "At most 6 folders.": a project holds at most 6 folders.
- "This folder is already in the project X" (amber, under a folder path): another project uses that folder (or one
  inside it). Only a warning: two teams on the same files undo each other's work; open X with the link.

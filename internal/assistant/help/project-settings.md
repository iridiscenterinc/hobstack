# Project settings
A project's own Settings page: its brief and folders, how the team works, linked projects, command rules and what it takes from the Library.

Open it: the **Settings** button at the top right of a project page (`#/p/{project}/edit`). Tabs:
General (`#/p/{project}/edit`), Team (`#/p/{project}/edit?tab=team`), Linked projects (`#/p/{project}/edit?tab=links`),
Commands (`#/p/{project}/edit?tab=commands`), Skills (`#/p/{project}/edit?tab=skills`), MCP servers (`#/p/{project}/edit?tab=mcp`),
Tools (`#/p/{project}/edit?tab=tools`, only when the project has tools).
General, Team and Linked projects are one form: **Save** sends them all (Cancel drops changes). The Avatar, Notifications,
Linked projects, Commands and the Library tabs save at once.

## General
- **Brief**: Avatar (Upload image…, Remove), Name, "Category · filters projects in the list", "Goal · what done looks
  like", "Shared context · every agent reads it".
- **Folders** (+ Add folder): Name, Path (Browse...), "Context for this folder" (Load CLAUDE.md), Remove folder, and
  **Set up agents with AI** (an AI reads that folder and proposes new agents; save your changes first). Each agent
  works and writes in its own folder and reads the others; the first folder is the default. When another project already
  uses the path (the same folder, or one inside the other), an amber note under it names that project with a link; it
  is only a warning, nothing is refused.

## Team
- **How the team works**: Parallel workers, Budget per run (USD) (both optional; the budget matters only with an API key),
  **Claude account** (Default · the logged-in CLI, or an account from Settings → Claude accounts), **Full autonomy**
  ("Agents don't ask you questions; the root lead decides what you would decide. You still get access requests."),
  **Notifications** for this project.
- **Agent sessions**: "Fresh session per task" and "Clear an agent's session after" (tokens; the agent saves its lessons
  to memory first).
- Changing the Claude account: agents start new sessions on the new account; stop the team first if it is working.

## Linked projects
"Link a project..." + Link, Remove. Linked projects' agents can ask each other questions and request work (you approve
work requests in Needs you; a task that asked for work waits In progress, "Waiting on <project>", until it is delivered).
With a Category, the list shows only projects in the same category.

## Commands, Skills, MCP servers, Tools
See Command rules, Library: skills, Library: MCP servers and Library: tools.

## Common problems
- Save fails on a field: the form switches to the tab with the invalid field.
- **Delete project** (top of the page) deletes its tasks and conversations; the working folder is left untouched.

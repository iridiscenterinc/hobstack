# Board and tasks
The Tasks section of a project is a board where tasks move from Queued to Done; click a card for the whole story.

Open it: `#/p/{project}/tasks` (the Tasks section; it is also what `#/p/{project}` opens). One task: `#/p/{project}/tasks/{task}`
(the task's id, not its T-number).

## Columns
Needs you (things waiting for you, see Needs you) | Queued | In progress | your own columns (see Stages) | Review | Done.
- Blocked tasks sit in Review with a red "Blocked" line.
- Done shows the latest 12; "Show N more" brings the rest. The search box (title or T-number) filters every column.
- Filter by assignee: the "Filter" control (Everyone or one agent).
- The buttons above the board: **Columns** (your own columns), **↻ Recurring** (recurring tasks), **Deleted (N)**
  (deleted tasks, with Restore).
- The bar at the bottom of the page shows the folders' git branch and Docker services (see Git and Docker bar).

## Creating a task
**+ Task** (top right), "+ Add a task" under Queued or under one of your columns, or **Give a task** in an agent's chat.
The New task form has Title, Description, Done when (one item per line, at most 5, 120 characters each), the
assignee or "Column (first free agent)", and Attach files (or paste / drop files). The agent picks it up by itself
while the team is running.

## Moving tasks (drag and drop)
Dropping a card does the column's action:
- onto Done: Accept (from Review / Blocked) or Close (from Queued);
- onto Queued: Send back (from Review, asks for a reason), Unblock (from Blocked), Reopen (from Done, asks for a reason),
  Resume (a task you stopped);
- onto one of your columns: Move, Send back or Reopen into that column.
In progress and Review take no drops ("Tasks get here only through the agents' work."). A task an agent is working
on cannot be moved ("An agent is working on T-N; wait for it to finish."). The card's ⋯ menu has Stop / Resume,
Move to… and Delete.

## The task window
Opens with the summary: the state and a status line (who works on it or what it waits for), Goal, Done when,
Outcome, Verified, Not done, How it works and Left for you. Then "Full description" / "Full report", the Changes
list (files the task changed; click one to see the file and its diff) and the tabs Activity, Conversation,
Commands (when commands ran), Files, Hooks (when hooks ran), Flow (the delegation tree).
Actions, depending on the state: Accept / Send back (when you decide; with Decide questions and quick reasons),
Accept / Unblock (Blocked), Stop / Resume, Nudge (nobody is moving it), Restore (deleted), Delete, and the
Comment box (reply to the agent). Copy link copies the task's address.

## Deleting
Delete archives the task (its run stops); the toast has Undo, and Deleted (N) above the board lists them with Restore.

## Common problems
- "Stopped by you" on a card: you stopped it; Resume from ⋯ or drag it to Queued.
- "No one is moving this task": see Troubleshooting (a task stuck In progress).
- "Team paused" / tasks do not start: the team is stopped; press Start team on the top bar.
- "Hook failed: <name>": a project hook's command failed on this task (see Hooks).
- "Waiting on <project>" (blue) with "⇢ <project> · T-N" tags: the task asked a linked project for work and stays In
  progress until that project delivers it (then it goes back to Queued with the report). A tag reading "approval" waits
  for you to approve the request in that project's Needs you; a click on a tag opens that project's task (or board).

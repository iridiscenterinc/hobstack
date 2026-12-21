# Needs you
Everything the agents are waiting on you for: questions, approvals, decisions, blocked tasks and access requests.

Where: the first column of the board (`#/p/{project}/tasks`), the "N need you" badge on projects and tabs, and the bell on
the top bar, which gathers every project (one-click actions or Open).

On the board, a task card that waits on you has an amber band at its top saying what to do ("<agent> asks you",
"Approve a request", "Your call: accept or send back", "N steps left for you", "Waiting for your review"), and these
cards come first in their column.

## What can appear
- **A question** from an agent (ask_user): pick an option or write "Your answer", then Send, or Dismiss. A question
  on a task is answered in the task window; a question asked in chat becomes a Queued task when you answer it.
- **A task to decide** (Review): "Your call: accept or send back". Open it and use Accept or Send back.
- **A blocked task**: open it; Accept or Unblock.
- **A task nobody moves** (after about 5 minutes): "in progress but nothing is running" or "waiting for <agent> to
  decide", with Nudge again and Open <agent>.
- **To fill in**: a finished task with steps left for you; tick them. With several, "N tasks to fill in" has
  Mark all done.
- **A command** an agent wanted to run (COMMAND or COMMAND · ASK): Allow "<prefix>" on T-N (or in this chat),
  Allow "<prefix>" in this project, Block, Dismiss. See Command rules.
- **Package installs**: Allow package installs for <agent>, Open <agent>, Dismiss.
- **A skill** the agent wanted: Add "<skill>" to this project.
- **An MCP server** an agent asked for: the exact command or URL, optional keys, Install / Install without test / Decline.
  These always need you, even with Full autonomy.
- **MCP sign-in**: a server that needs signing in shows Connect.
- **A new agent** a lead wants to add, or **work** a linked project requests: Approve / Dismiss.
- **A hook** an agent wants to add that runs a command: the exact command, Approve / Decline.
- **A mod** an agent proposed: review and install, or decline.
- **CLAUDE ACCOUNT**: "Claude account <name> failed": Open Settings to replace the token or check it, then Start team.

## Notes
- Full autonomy (project Settings → Team) makes agents stop asking questions; access, MCP, hook and mod requests
  still come to you.
- System notifications for new items: Settings → Notifications ("When something needs me").

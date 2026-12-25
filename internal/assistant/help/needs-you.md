# Needs you
Everything the agents are waiting on you for: questions, approvals, decisions, blocked tasks and access requests.

Where: the first column of the board (`#/p/{project}/tasks`), the "N need you" badge on projects and tabs, and the bell on
the top bar, which gathers every project: one-click actions for small things (Nudge, Allow, Approve, a short chat
question); a question on a task, a long question and a task's steps have **Open task**, which opens the project and that
task's window.

On the board, a task card that waits on you has an amber band at its top saying what to do ("<agent> asks you",
"Your call: accept or send back", "N steps left for you", "Waiting for your review", "Approve a request"). A task with
a question, a decision or steps for you moves its card into Needs you (out of In progress or Review): click it and act
in the task window (the question box, Accept / Send back, the steps). A task with an access request stays in its column,
first, and the request's card is in Needs you.

## What can appear
- **A question** from an agent (ask_user) asked in chat: pick an option or write "Your answer", then Send, or Dismiss;
  answering it makes a Queued task. A question on a task shows as that task's card ("<agent> asks you"); open it and
  answer in the task window.
- **A task to decide** (Review): "Your call: accept or send back". Open it and use Accept or Send back.
- **A blocked task**: open it; Accept or Unblock.
- **A task nobody moves** (after about 5 minutes): "in progress but nothing is running" or "waiting for <agent> to
  decide", with Nudge again and Open <agent>.
- **To fill in**: a task with steps left for you shows as its card; tick them in the task window. With several,
  "N tasks to fill in" has Mark all done.
- **A command** an agent wanted to run (COMMAND or COMMAND · ASK): Allow "<prefix>" on T-N (or in this chat),
  Allow "<prefix>" in this project, Block, Dismiss. See Command rules.
- **A blocked command a task needs** (BLOCKED COMMAND, "<agent> can't go on without "<prefix>""): the agent says its
  task cannot be finished without a command that is on Block, and why. The task waits (its card reads "Needs "<prefix>" ·
  blocked", the task window shows the same card under the summary). Allow "<prefix>" on T-N lifts the block for that task
  only; Allow "<prefix>" in this project changes the rule; Keep blocked tells the agent to finish without it.
- **Package installs**: Allow package installs for <agent>, Open <agent>, Dismiss.
- **Web access** ("<agent> was denied WebFetch" or WebSearch, for an agent without the web tool): Allow web on T-N gives
  WebFetch and WebSearch only for that task (in chat: Allow web in this chat, until New chat); Allow web for <agent> ticks
  the web tool on the agent for good. Either one wakes the agent; Open <agent>, Dismiss.
- Every approval tied to a task (web, commands, blocked commands, skills) also shows in that task's window, under the
  summary, with the same buttons.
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
- On macOS the H in the menu bar shows ⚡N (agents working now) and !N (items waiting on you, every project). Its menu
  lists RUNNING (project, T-N, title, how long) and WAITING ON YOU (newest first, red = blocked, stuck or a usage
  limit); a click opens that task or project, "+N more" opens HobStack.

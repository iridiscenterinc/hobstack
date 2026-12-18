# Hooks
Per-project rules: when something happens (an agent uses a tool, a task moves), run a command or give the agent an instruction.

Open it: the project's **Hooks** section (`#/p/{project}/hooks`).

Every new project starts with one rule, turned off: **Document new endpoints on Done** (When a task enters Done, an instruction to
its agent: if the task added or changed HTTP endpoints, write or update one Markdown file per route in `documentation/`,
with the flow, parameters, responses and curl examples). It is a normal rule: turn it on with its switch, edit it or delete it.
Projects created before it existed do not get it.

## Adding a hook
**+ Add hook** (at most 50 per project). The form: Name, Event, the event's filters, "What it does": **Command** (a shell
command on this machine) or **Instruction** (a text the agent receives), then **Add hook** / Save. Rules are saved as
you change them; the switch turns one on or off, Delete removes it, drag reorders within an event.

## Events
While an agent works (Claude Code), in every agent run of the project, chat included:
- **Before a tool**: a command can deny the call (exit 2). "Tools · optional" ticks which tools (nothing ticked: every tool).
- **After a tool**: e.g. a formatter or linter after an edit.
- **Agent stops**: can make the agent continue. **Session start**. **Message to the agent**.
- **Before compaction**: command only.
On tasks (HobStack):
- **Task created**, **Report sent**, **Sent back**, **Needs you** (a task starts waiting for you), **Run failed**.
- **Before move**: From / To column (or Any column); the move waits for the command.
- **Entered column**: one Column; runs after the task arrived.

## What to expect
- A command runs with your user's permissions, without asking. A hook can block a tool, never approve one.
- On tasks a command runs in the assignee's folder; the card shows "Hook: <name> running…" (with Stop), "Hook waiting"
  (more than 4 at once), or a red "Hook failed: <name>" until the task's next move. Output is in the task's Hooks tab.
- A command on a Claude Code event (Before / After a tool, Agent stops...) that runs longer than half a second shows in
  the agent's chat ("Hook Lint running after Edit", in the "is working" block) and on its task's card ("Hook: Lint
  running…", no Stop: it ends with the agent's run). A non-zero exit goes into the task's history ("Hook Lint failed
  (PostToolUse Edit) · exit 1 · 3.2s: <last stderr line>"; exit 2 reads as what the hook did: blocked the tool, kept the
  agent going, gave it feedback), or as a row in the agent's chat for a run with no task.
- While a Before move command runs, the task stays drawn in its old column and other moves are refused
  ("A hook is running on T-N").
- An instruction on a task is a note to the assignee; with no assignee it is skipped.
- Commands get HOBSTACK_PROJECT, HOBSTACK_TASK, HOBSTACK_AGENT and similar variables.

## Agents and hooks
Agents can list hooks, and change them when you ask in chat. A hook an agent wants that runs a command always comes to
Needs you with the exact command (Approve / Decline), even with Full autonomy.

## Common problems
- "Hook failed: <name>": open the task → Hooks tab to read the output; fix the command on the Hooks page; the label
  clears on the next move.
- A move seems stuck: a Before move command is still running; Stop it from the card or the task's Hooks tab.
- "This column was removed. Choose another.": the rule points to a column you deleted.

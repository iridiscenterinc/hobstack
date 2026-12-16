# Troubleshooting
Common problems, what they mean and how to fix them: a paused team, Claude sign-in and limits, MCP tests, stuck tasks, hooks, commands, updates.

Before guessing, look: the project's board (paused line, Needs you), the task's status line and Activity tab, and the
app log (Settings → General shows its path; Report a bug can include its recent lines).

## The team is paused
- "Paused: agents answer messages but don't pick up tasks." (grey): someone pressed Stop team. Press **Start team** on
  the top bar or in that line.
- "Paused: Cannot start <agent>: <cause>. Fix it, then Start team" (red): HobStack could not start that agent's run and
  paused the project so it does not retry in a loop. Common causes:
  - the agent's folder no longer exists or moved: fix the folder's Path in the project's Settings → General
    (`#/p/{project}/edit`), then Start team;
  - "Claude Code (claude) is not installed": install it from HobStack's start page, then Start team;
  - the Claude account failed (see below).

## Claude sign-in and limits
- "Claude account <name> failed" (CLAUDE ACCOUNT card in Needs you): the token expired or was revoked, the subscription
  ended, or a limit was hit. The project is paused. Go to Settings → Claude accounts (`#/settings/accounts`): Check or
  Replace token; then Start team.
- Default "Not logged in": run `claude auth login` in a terminal, or use the start page's Log in.
- 5-hour or weekly limit reached: runs fail until the reset; the Stats section (`#/p/{project}/stats`) shows "% left" and
  when it resets. Wait, or move the project to another Claude account (project Settings → Team).

## An MCP server's test fails
When installing (Run test and install) or publishing, HobStack starts the server once. "The test failed." usually means:
the command is missing on this machine (npx, uvx, docker), a key is wrong or missing, or the server needs signing in.
Fix and **Try again**, or **Install without test** if you trust it. A server that needs signing in shows "Sign in
needed" with **Connect** in project Settings → MCP servers (`#/p/{project}/edit?tab=mcp`).

## A task stuck In progress
- "No one is moving this task" / "in progress but nothing is running": press **Nudge** in the task window (or Nudge
  again in Needs you). HobStack nudges once by itself after about 5 minutes.
- "Waiting for your permission": an access request in Needs you blocks it; answer it.
- "Team paused": press Start team.
- "Stopped by you": Resume it from the card's ⋯ menu or drag it to Queued.
- An agent working too long: open its chat and press Stop in the "is working" block, then give it clearer instructions.

## "Hook failed: <name>"
A project hook's command failed on this task. Open the task → **Hooks** tab to read the output, fix the rule on the
project's Hooks page (`#/p/{project}/hooks`). The red label clears at the task's next move. A move that seems stuck may be a
Before move command still running: Stop it from the card.

## Command denials in Needs you
A COMMAND card means an agent ran a command an Ask rule stops. Allow it on the task, allow it in the project, Block it,
or Dismiss. Package installs need the agent's "Install packages" tool or Allow package installs. Rules live in
Settings → Commands (`#/settings/commands`) and the project's Settings → Commands (`#/p/{project}/edit?tab=commands`).

## An update that waits
"Waiting for N agents" or "vX installs when idle": the new version is installed and HobStack restarts when no agent (and
no hook command) is running. Let them finish or stop them. See Updates (`#/settings/updates`).

## Still stuck
Settings → General → **Report a bug…** opens a GitHub issue with the HobStack version and, if you keep "Include the
recent HobStack log" on, the redacted log. You review it and send it yourself.

# Claude accounts
Which Claude subscription the agents run on: the Default (the logged-in Claude CLI) or another Claude account per project.

Open it: Settings → Claude accounts (`#/settings/accounts`). Choose a project's Claude account in its Settings → Team
(`#/p/{project}/edit?tab=team`).

## The accounts page
- **Default** · the logged-in Claude CLI, with its email and plan, or "Not logged in: run claude in a terminal and log in".
- Each extra Claude account: "Used by N projects" / "Not used", **Check** (a tiny test run), **Replace token**,
  **Delete** (only when no project uses it: "Move its projects to another account first").
- **+ Add account**: in a terminal run `claude setup-token`, sign in with the other account in the browser, paste the
  token it prints, give the account a name (e.g. Work), then **Add and check**. The token is stored on this machine and
  never shown again.

## Using an account on a project
Project Settings → Team → **Claude account**. Changing it starts new Claude sessions (earlier messages stay saved);
stop the team first if it is working. A project with its own Claude account shows the account name as a badge.

## Limits
Stats shows the "Claude usage · <account>" card: the 5-hour and weekly limits, % left and when they reset.

## Common problems
- "Claude account <name> failed" in Needs you (CLAUDE ACCOUNT): the token expired or was revoked, or the account hit a
  limit. The project is paused. Replace token (or Check), then **Start team** on the project.
- Default "Not logged in": run `claude auth login` in a terminal (or use the Log in step of the Claude setup page).
- A run fails with a limit message: wait for the reset shown on Stats, or move the project to another Claude account.

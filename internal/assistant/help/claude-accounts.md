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

When a project's account hits its 5-hour, session or weekly limit, the team pauses (the task goes back to Queued) and
the board reads "Paused: Claude usage limit on <account> · resets at 21:50. The team starts again by itself then."
Needs you has a USAGE LIMIT card (also in the bell) with **Switch to <other account>**: the team goes on at once on that
account and, when its own account resets, goes back to it by itself; meanwhile the board reads "On <other> while
<account> is used up · back on <account> by itself at 21:50", with **Switch back now** once it has reset. With no other
account the card offers **Add a Claude account**, and the team simply starts again at the reset. Each switch starts new
Claude sessions. While moved, the project keeps the MCP sign-ins (Atlassian...) of its own account. Choosing the account by hand in the project's Settings ends the automatic way back.

## Common problems
- "Claude account <name> failed" in Needs you (CLAUDE ACCOUNT): the token expired or was revoked. The project is paused. Replace token (or Check), then **Start team** on the project.
- Default "Not logged in": run `claude auth login` in a terminal (or use the Log in step of the Claude setup page).
- "Claude usage limit on <account>" (USAGE LIMIT): see Limits above: wait (it starts by itself) or Switch to another account.

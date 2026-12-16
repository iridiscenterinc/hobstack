# Updates
New HobStack versions come from GitHub Releases; HobStack checks once an hour and can update itself.

Open it: Settings → Updates (`#/settings/updates`). The badge on the top bar (e.g. "vX available") opens the update window.

## Updating
- The update window shows the version and its notes: **Update and restart**, **Later** (until the next session),
  **Skip this version**.
- HobStack downloads the new version, checks it, keeps the old binary, backs up the database, then waits for running
  agents to finish before restarting. The page reloads by itself.
- Settings → Updates: the running version, **Check now**, **Release notes**, **Update automatically**, and a
  Skipped version with **Don't skip**.
- **Update automatically**: when a new version is out and no agent has worked for 5 minutes, HobStack installs it and
  restarts. The badge reads "vX installs when idle".

## What the badge means
- "vX available": a new version; click to update.
- "Waiting for N agents": installed, waiting for running agents to finish; no new runs start meanwhile.
- "vX installs when idle": automatic update, waiting for a quiet moment; agents keep working.
- "Restart to update", "Restarting…", "Update failed".

## Common problems
- An update that waits: agents are still running (or a project hook command is running). Let them finish, or stop
  the team / the agent.
- "Only release versions update themselves; this is a local build.": a development build does not update itself.
- "Update failed": open the window to read the error and try again; the old version keeps running.

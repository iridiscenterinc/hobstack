# Menu bar status (macOS) — short design

**Why:** see at a glance, without opening HobStack, which agents are working and what waits for the user.

**Approaches:** (1) a native NSMenu on the existing status item, rows open HobStack (picked: simple, looks like every
macOS menu); (2) a WKWebView popover with the bell's inline actions (more work, not native). Rejected: (2).

**Design**
- The status item shows the H plus `⚡N` (agents working now) and `!N` (items waiting on the user, the bell's total);
  a zero count is hidden, nothing = only the H.
- The menu: RUNNING (one row per active run: `<project> T-N  <title>` or `<project> <agent> · chat` / `· brainstorm`,
  with the run's age on the right), WAITING ON YOU (the notification lines of every project, newest first; a red dot for
  blocked / stuck / usage limit / failed account, amber for the rest), at most 8 rows per section then `+N more`
  (opens HobStack), then Open HobStack and Quit HobStack ⌘Q.
- Click on a row: the task (`#/p/<pid>/tasks/<id>`) or the project (`#/p/<pid>`).
- Refreshed by the notification loop (every 5 s) from the same snapshots (web.NotifySnapshots), so the counts match the
  notifications; the snapshot items gain TaskID / At / Urgent, the snapshot gains Running.
- Calls (builder's): queued tasks are not listed; no New task item; no setting; macOS only (Windows / Linux later).

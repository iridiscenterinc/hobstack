# Recurring tasks
Tasks HobStack creates by itself on a schedule (every few hours, every day, on weekdays or on selected days).

Open them: on the board (`#/p/{project}/tasks`) press **↻ Recurring** above the board.

## Creating one
**New recurring task**: Title, "What the agent should do each time", Assignee (an agent, or "First free agent in"
your first column), Repeat: "Every [day | weekday | selected days | few hours] at [time]", and
"Accept automatically when done". Times are local.

## On the panel
Each recurring task shows its schedule, the assignee, "Next: <when>" (or Off), "N runs", the last task
("last T-N · <state>"), "auto-accept", "Created by <agent>" when a lead made it, and the last note (e.g. Skipped).
On the right: the Enabled tick, **Run now** (toast "Created T-N"), **Edit**, **Delete** (tasks it already created stay).
"N runs" opens Run history: Schedule, Assignee, Next run, Auto-accept, and the tabs Files and Runs.

## Rules
- A new occurrence is skipped while the previous one is still open ("Skipped").
- After HobStack was off, missed occurrences run once at startup.
- Leads can list and change recurring tasks too, but only when you ask them in chat.

## Common problems
- Nothing was created: check that it is Enabled, that the team is running (Start team), and whether the previous
  occurrence is still open.

# Your own columns (stages)
Optional board columns between In progress and Review, each with its own agents, for work that passes through steps.

Open them: on the board (`#/p/{project}/tasks`) press **Columns** above the board.

## How they work
- The board always has Queued | In progress | your columns | Review | Done.
- A task enters a column only when you put it there (drag it, "+ Add a task" on the column, or "Column (first free
  agent)" in the New task form) or when a lead creates it there.
- The first free agent of the column picks it up; the task moves through the next columns, and after the last one
  the lead decides (or you, for tasks you created).
- Each column is **Work** or **Check** and has its agents (tick them).

## Editing
The panel "Columns (work stages)": **+ Stage**, a name per column (e.g. Dev), Work / Check, the agents, ↑ / ↓ to
reorder, × to delete, then **Save** ("Columns saved."). You can also reorder by dragging a column's header on the board
onto another of your columns. The standard columns do not move.

## Common problems
- × is disabled ("has tasks"): a column with tasks cannot be deleted; move its tasks first.
- "No columns of your own: the board has only Queued, In progress, Review and Done.": none defined yet.
- A task waits in a column with no agents until you assign it.
- Send back returns a task to a column only if it went through columns; dragged to Queued, it leaves them.

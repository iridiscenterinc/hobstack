# Memory and code notes
Project memory keeps facts, decisions and short maps of the code that agents save, so a new session does not start from zero.

Open it: the project's **Memory** section (`#/p/{project}/memory`).

## Rules and Code
The switch at the top: **Rules (N)** are facts and decisions (key like area.topic, a one-line fact, optional text);
**Code (N)** are code notes: how a flow or area of the code works, with the files or folders it covers.
- The table: Key, Fact, Agent, Task, When; Search and "Filter by key". Click a row: the inspector shows the entry,
  its history, and Edit, Lock / Unlock, Delete.
- **+ Add** writes an entry yourself.
- **Lock** ("Locked: agents cannot change it"): agents cannot change or delete it.
- "Not in turn": the memory index is full, so agents find that entry only by searching ("The memory index is full.").
- Deleted entries can be restored from the deleted list.
- Temporary entries expire by themselves.

## Code notes
- **Map the code into memory** (or **Refresh code notes** when notes exist) starts an AI run that reads the code and
  writes notes for every area; "Mapping the code…" with Stop while it runs. A new project with code starts it by itself.
- An amber mark means "The code changed since this note was written or checked"; **Mark as checked** confirms it.
- Paths in a note open the code explorer.

## Common problems
- Agents ignore a fact: make sure it is in the index (no "Not in turn"), or Lock it so it stays as you wrote it.
- An agent says it cannot change an entry: it is locked; change it yourself or unlock it.

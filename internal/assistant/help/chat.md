# Chat with an agent
Each agent has its own chat thread; you talk to a root lead to give goals and to any agent to ask or steer.

Open it: the root lead's chip on the top bar; the panel on the right has **Chat** and **Details**, and its head is a
dropdown to switch to another agent. Pressing Enter on ⌘K with no match sends the text to the root lead.

## What you can do
- Write a message; Attach files, paste images or files. **Ask for status** sends a short status question;
  **Give a task** opens the New task form for this agent; **Open T-N** opens its current task.
- **Reply** (on hover over an agent's message) answers that message: a bar above the field shows what you reply to (×
  or Esc drops it); your message shows the quote above it (click it to jump to the original) and the agent gets the quote
  with your text.
- `@` opens the project's code files: choosing one writes its path, and the agent reads the file.
- `/` as the first character lists the skills turned on in the project; choosing one makes the agent load it.
- **New chat** starts a fresh Claude session; earlier messages stay saved and come back with "Earlier messages".
- While the agent works, the "is working" block shows its live output and a **Stop** button (stops only this agent;
  the team keeps working).
- The CONTEXT chip shows how many tokens the agent's session carries; past the project's limit the agent saves its
  lessons to memory and starts a new session (project Settings → Team → Agent sessions).

## What chat can and cannot do
- A chat run is read-only: the agent can look, check and answer, but changes are made on a task. When you ask for a
  change, the agent starts a task (it appears in Queued) and works there.
- Short event rows (reports, approvals, send-backs) appear in chat; the full text is in the task's Conversation tab.
- Paths in messages become links when the file exists; code files open in the code explorer. A file an agent attached
  (the project's files, a task's files: named by its name, e.g. handoff.md) opens with its app (Markdown in your editor);
  ⌘-click shows it in Finder.
- The name of another HobStack project in a message (written exactly, e.g. Billing Service) is a link: click it to open
  that project. The project you are in is not linked. This also works in reports, descriptions and Kai's answers.
- Questions an agent asks you are in Needs you, not in the chat.

## Common problems
- "The team is paused: agents answer your messages but don't pick up tasks until you start it.": press Start team.
- "Link the agent to message it": the agent is detached; link it on the canvas in Settings → Team.
- The agent does not answer: look for a failed run note ("Cannot start <agent>: ...") and see Troubleshooting.

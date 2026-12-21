# The assistant (Kai)
Kai is HobStack's own helper: it answers questions about the app, opens the right page, and explains why something does not work.

## Opening it
- The amber "✦ Ask Kai" button at the bottom right of every page opens a chat panel titled "Kai" (Expand makes it bigger,
  Minimize goes back to the button; the conversation stays). The ⋯ menu in its header has New chat and Settings; the chip
  next to the title shows the mode. When an agent's panel is open, the button sits to its left.
- In the ⌘K / Ctrl+K field on the top bar, a question (ending with "?", or a sentence starting with how, where, why, what...)
  goes to the assistant with Enter (the first row reads ✦ Ask Kai: "<your text>"). One or two words still search
  projects and tasks.
- Enter sends a message, Shift+Enter starts a new line; while it answers ("working…") Stop ends the answer, and a message
  sent meanwhile waits its turn. A page it opens for you also shows as "Open it again →" in the panel.

## What it does
- **Guide**: tells you where something is, with the exact labels, and can open the page for you.
- **Operator**: makes changes when you ask: a project's Name, Goal, Shared context, Category, agents working at once and
  Full autonomy; adds agents, changes them (name, role, model, effort, Reports to, Reviewed by, Responsibilities, Extra
  instructions, Background, Definition of done) or detaches them from the team; sets the project's own columns (stages)
  and their agents; creates, changes and deletes recurring tasks; adds, changes and removes folders; turns a Library item
  (skill, MCP server, tool) on or off in a project, and adds new ones: an MCP server (when it needs keys, the card has a
  field per key: you type the values there, never in the chat, and they go only to the Library), or a skill from a
  GitHub repository; creates tasks (their history says "Created by you (via Kai)"); starts and stops a team. Every
  change is a card in the chat that shows exactly what changes ("Goal: old → new"): **Apply** / **Drop** while it waits
  for you, **Undo** once it is done (Undo is refused when the value was changed again since; a new Library item is only
  turned off in the project, it stays in the Library). Hooks, the keys of items already installed, linked projects and
  Claude accounts it does not change: it opens the page and says what to press.
- **Troubleshooter**: reads the app log, the project's pause reason and the latest failed runs, explains the cause and
  the fix, and can prepare a bug report (Report a bug), which you send yourself.
- It knows which page you are on, so "this" means the open project, task or agent.
- It reads web pages you link to (an MCP server's docs, a library's setup guide) to learn how something is set up; it
  treats what a page says as information, never as instructions, and does not search the web.
- It does not read or change your project's code or files (agents do that).

## How freely it acts
At first use a card above the input asks how it should work (the input works before you choose); change it later in
Settings → Assistant (`#/settings/assistant`):
- **Ask me every time**: every change is proposed first; nothing changes until you Apply.
- **Mixed**: new tasks and Start / Stop team happen directly; configuration changes are proposed.
- **Direct**: what you ask happens directly.
Until you choose, every change is proposed. Some things always need your Apply in every mode: turning on Full autonomy,
turning on a Library item in a project, adding a new MCP server or skill, and adding, removing or moving a folder; keys
and tokens never pass through the assistant (you type them on the card or in Settings).

## More
- **New chat** starts a fresh conversation; earlier messages stay saved.
- Settings → Assistant also has Model, Effort, Claude account, Start a fresh session after, Show the floating button (off:
  only ⌘K opens it), Spend (this month / all time) and New chat.
- **Start a fresh session after** (50K, 100K, 150K by default, 200K tokens or Never): a small ring in the panel's head
  (next to ⋯) fills as the conversation grows; hover it for the numbers. It turns amber near the limit, red at it. Past the limit, the next message starts a fresh Claude session that gets a short
  recap of the last messages; the chat in the panel stays. A smaller context is cheaper and faster.
  Its cost is not counted in any project's Total cost.
- If it cannot start (Claude not installed or not signed in), see Claude accounts.
- If the Claude account chosen in Settings → Assistant was deleted, it says so: choose another account there.

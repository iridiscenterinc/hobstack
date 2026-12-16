# The assistant
HobStack's own helper: it answers questions about the app, opens the right page, and explains why something does not work.

## Opening it
- The amber "✦ Ask HobStack" button at the bottom right of every page opens a chat panel titled "HobStack" (Expand makes it bigger,
  Minimize goes back to the button; the conversation stays). The ⋯ menu in its header has New chat and Settings; the chip
  next to the title shows the mode. When an agent's panel is open, the button sits to its left.
- In the ⌘K / Ctrl+K field on the top bar, a question (ending with "?", or a sentence starting with how, where, why, what...)
  goes to the assistant with Enter (the first row reads ✦ Ask HobStack: "<your text>"). One or two words still search
  projects and tasks.
- Enter sends a message, Shift+Enter starts a new line; while it answers ("working…") Stop ends the answer, and a message
  sent meanwhile waits its turn. A page it opens for you also shows as "Open it again →" in the panel.

## What it does
- **Guide**: tells you where something is, with the exact labels, and can open the page for you.
- **Troubleshooter**: reads the app log, the project's pause reason and the latest failed runs, explains the cause and
  the fix, and can prepare a bug report (Report a bug), which you send yourself.
- It knows which page you are on, so "this" means the open project, task or agent.
- It does not read or change your project's code or files (agents do that).

## How freely it acts
At first use a card above the input asks how it should work (the input works before you choose); change it later in
Settings → Assistant (`#/settings/assistant`):
- **Ask me every time**: every change is proposed first; nothing changes until you Apply.
- **Mixed**: opening pages and reading happen directly; configuration changes are proposed.
- **Direct**: what you ask happens directly.
For now it guides you and opens pages; making changes for you comes in a later version (the mode takes effect then).
Some things always need your confirmation in every mode: anything with a key or token (you type the value, never the
assistant), installing an MCP server that runs a command, installing a skill, and turning on Full autonomy.

## More
- **New chat** starts a fresh conversation; earlier messages stay saved.
- Settings → Assistant also has Model, Effort, Claude account, Start a fresh session after, Show the floating button (off:
  only ⌘K opens it), Spend (this month / all time) and New chat.
- **Start a fresh session after** (25K, 50K by default, 100K, 200K tokens or Never): the CONTEXT chip above the message
  field shows how big the conversation is. Past the limit, the next message starts a fresh Claude session that gets a short
  recap of the last messages; the chat in the panel stays. A smaller context is cheaper and faster.
  Its cost is not counted in any project's Total cost.
- If it cannot start (Claude not installed or not signed in), see Claude accounts.
- If the Claude account chosen in Settings → Assistant was deleted, it says so: choose another account there.

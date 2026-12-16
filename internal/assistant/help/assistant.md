# The assistant
HobStack's own helper: it answers questions about the app, opens the right page, and explains why something does not work.

## Opening it
- The round ✦ button at the bottom right of every page opens a chat panel (Expand makes it bigger, Minimize goes back to
  the button; the conversation stays).
- In the ⌘K / Ctrl+K field on the top bar, a question (ending with "?", or a sentence starting with how, where, why, what...)
  goes to the assistant with Enter ("✦ Ask HobStack"). One or two words still search projects and tasks.

## What it does
- **Guide**: tells you where something is, with the exact labels, and can open the page for you.
- **Troubleshooter**: reads the app log, the project's pause reason and the latest failed runs, explains the cause and
  the fix, and can prepare a bug report (Report a bug), which you send yourself.
- It knows which page you are on, so "this" means the open project, task or agent.
- It does not read or change your project's code or files (agents do that).

## How freely it acts
At first use it asks how it should work; change it later in Settings → Assistant:
- **Ask me every time**: every change is proposed first; nothing changes until you Apply.
- **Mixed**: opening pages and reading happen directly; configuration changes are proposed.
- **Direct**: what you ask happens directly.
Some things always need your confirmation in every mode: anything with a key or token (you type the value, never the
assistant), installing an MCP server that runs a command, installing a skill, and turning on Full autonomy.

## More
- **New chat** starts a fresh conversation; earlier messages stay saved.
- Settings → Assistant also has the model, effort, the Claude account it uses, the floating button switch and its spend.
  Its cost is not counted in any project's Total cost.
- If it cannot start (Claude not installed or not signed in), see Claude accounts.

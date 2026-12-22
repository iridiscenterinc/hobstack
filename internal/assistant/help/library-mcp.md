# Library: MCP servers
MCP servers give agents extra tools (Jira, GitHub, a database, a browser...); add one to the Library once, then turn it on per project.

Open: Library → MCP (`#/library/mcp`). Add a server: **+ Add server** (`#/library/mcp/add`; from a project:
`#/library/mcp/add?project={project}`). Per project: project Settings → MCP servers (`#/p/{project}/edit?tab=mcp`).
One server's page: `#/library/item/{item}`.

## Adding a server
On "Add MCP server":
- Search the MCP registry (postgres, github, notion…). The local copy of the registry shows its state with
  **Update now**; the first search without it can take up to a minute.
- **From your Claude**: servers already in your Claude Code or Claude Desktop config.
- **Add manually**: Remote (URL) with its Headers (+ Add header: name and value, e.g. `Authorization` and
  `Bearer <token>`, or `X-Api-Key`; the value is sent exactly as written and kept as a global key, or left empty to be
  set per project), or Local (command) with Command, Arguments (one per field; paste a whole command line to fill them)
  and the secret names (+ Add secret), which the server gets as environment variables.
Install shows the exact command ("HobStack will run this command to test it:") and the key values for the project.
**Run test and install** starts the server once to check it answers. If the test fails ("The test failed."), you get
**Try again** or **Install without test**.

## Turning it on in a project
Project Settings → MCP servers ("servers the agents can call in this project"): tick a server on or off, fill its keys
(saved per project; "type to override" when a global key exists; Clear removes a value), **Add MCP server**.
A server marked **Default** is on in every project unless turned off there.

## Sign-in (OAuth servers such as Atlassian)
A remote server that needs signing in shows "Sign in needed" and **Connect**. Connect asks where:
"All projects on <account>" (every project on that Claude account) or "Only this project". Your browser opens the
service's sign-in page; come back to HobStack after. Afterwards: "Connected via <account>" or "Connected · own sign-in",
with Reconnect, Use own sign-in, Disconnect. Until connected, agents in that project run without the server.

## The server's page
Usage (Exposes, Each project provides, Recent use, Installed in, Sign-in), Code, Versions; **Default for all
projects**, Global keys ("Used by every project that has no own value."), Unpublish.

## When agents ask for a server
An agent's install_mcp request goes to Needs you with the exact command: Install / Install without test / Decline.
You always approve it, even with Full autonomy (a lead may install a keyless server directly when you asked it in chat).

## Common problems
- The test fails: the command is missing on this machine (npx, uvx, docker), a key is wrong or the server is slow.
  Read the error, fix the key, Try again; Install without test only if you trust it.
- Agents don't see the server: it is not on in that project, it still needs sign-in, or a required key is empty.
- A registry search finds nothing: try another word, or Update now.

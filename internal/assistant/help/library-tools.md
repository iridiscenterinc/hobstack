# Library: tools
Tools are small scripts agents run in a project; agents usually propose them and you publish the good ones to reuse elsewhere.

Open: Library → Tools (`#/library/tools`). Per project: project Settings → Tools (`#/p/{project}/edit?tab=tools`; the tab shows
only when the project has tools). One tool's page: `#/library/item/{item}`.

## How tools arrive
- An agent proposes a tool; it appears as a card in the agent's chat ("Share to Tool library?") and under
  "Proposed · needs you" on the Library page, with the command it runs and its code.
- **Review code** first. Then **Publish** (tested once on your machine), **Publish without test** (asks for
  confirmation), **Keep in <project>** (not shared: it stays installed only in this project) or **Decline**.
- **+ New tool** adds one by hand (the "New tool / skill / server" form, **Create and publish**).

## A tool's page
Usage (How agents call it, Recent use, Installed in), Code, Versions, Default for all projects, Global keys, Unpublish.
A published version is fixed; a new one goes to the projects that take the latest. In a project's Settings an item
shows "Latest vN" or "Pinned vN", with "Update to vN" when a newer version exists.

## Common problems
- "Tools with secrets are off on Windows.": a tool that needs secrets cannot run on Windows.
- The test failed on Publish: read the error, ask the agent to fix the tool, or Publish without test if you trust it.

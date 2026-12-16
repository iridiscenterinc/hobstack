# Library: skills
Skills are instructions (a SKILL.md with optional files) an agent loads when a task matches; add them to the Library, turn them on per project.

Open: Library → Skills (`#/library/skills`). Add a skill: **+ Add skill** (`#/library/skill/add`; for a project:
`#/library/skill/add?project={project}`). Per project: project Settings → Skills (`#/p/{project}/edit?tab=skills`).
One skill's page: `#/library/item/{item}`.

## Adding a skill
On "Add skill":
- **Search skills.sh** (pdf, frontend, testing…).
- **Official (Anthropic)**: skills published by Anthropic in anthropics/skills.
- **From your Claude**: skills in ~/.claude/skills, claude.ai or your Claude Code plugins.
- **Add manually**.
Install shows the source, "Name in Library", the Description ("Agents load the skill when a task matches this
description.") and the files (click one to preview); warnings appear for scripts and sensitive content. From a project
you also get "Enable in <project>". "Update available" on a skill from a source shows the diff before updating.

## In a project
Project Settings → Skills: tick a skill on or off, **Always load** (agents load it at the start of every run, not only
when its description fits; Reset follows the skill's global setting), **Add skill**.
On the skill's page: **Default for all projects** and **Always load** for every project.

## Using a skill from chat
In an agent's chat, type `/` as the first character to pick a skill turned on in the project.

## Common problems
- An agent "wanted the skill x" (Needs you): the skill is not in this project. "Add "x" to this project" installs it from
  the Library, or opens Add skill when it is not in the Library.
- Skills bundled with Claude Code (not from the Library) are refused for agents: add a Library copy instead.
- A skill never seems to load: turn on Always load, or ask for it with `/` in chat.

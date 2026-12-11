# Code notes cover the whole project (short design)

## Why
The init run ("Map the code into memory") wrote 5-7 notes on projects with 550-860 PHP files (2026-12-11: Mobile-API 7 notes
for 25 domains, ApiReports 6 for 26), for $0.5-0.8 in a few minutes. The notes were good, but only the architecture and
3-4 main flows: the prompt said "as many notes as the project deserves", with no list of the code's parts and no point
at which the work is done, so the model stopped early.

## Decisions
- codenotes.Areas splits each folder's code files (codefiles list: git ls-files) into areas: the project folder and the
  container folders (app, src, lib, internal, pkg, cmd, apps, packages, modules, Domains, Http) are split into their
  subfolders, as is any folder with 300+ code files; the rest is one area each. Under 3 code files = trivial, left out.
  The files right inside a split folder form their own area ("(top-level files)"). Only source extensions count; tests,
  vendor, lang, docs, build output and hidden folders are skipped. At most 80 areas (the largest).
- An area is covered by a code note with a path equal to it or inside it; a note on a parent folder does not cover it.
- The init turn lists the areas with their file count and covering notes ("N of M areas covered"); the rules ask for
  every area to be covered, one note per main flow for areas over 60 files, skipping only after reading an area, never
  stopping while an area is uncovered, biggest uncovered first; the last message lists the areas skipped on purpose.
  A run that hits the 30 min limit keeps its notes and the next Refresh continues from the uncovered areas.
- GET /api/projects/{id}/memory/map adds "areas"; the Code view shows "Covered N of M code areas · K without notes",
  which opens the uncovered list (biggest first).

## Approaches considered
- Only a stronger prompt ("write 20-40 notes"): a number the model guesses at, with no way to see what is missing.
- Several runs, one per area: more starts and cost, and cross-area flows would be split.

## Not changed
Timeout (30 min), model (sonnet), the note limits and the tools of the run.

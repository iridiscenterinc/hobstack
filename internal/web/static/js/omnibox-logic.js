// omnibox-logic.js: the pure part of the shared search / ask field in the top bar (omnibox.js).
// No DOM; it imports only other pure logic modules, so it runs under `node --test scripts/jstest/`.

import { fold } from "./text-logic.js";
import { looksLikeSentence } from "./assistant-logic.js";

export { fold }; // other modules import it from here

const MAX_TASKS = 6;
const MAX_PROJECTS = 5;
const MAX_RECENT = 8;
const MAX_COMMANDS = 5;

// NEW_PROJECT_WORDS: what the "New project" row answers to (folded); the text matches when it starts one of them at a
// word start (at least 2 characters: "pro", "new p", "create"; not "re" or "jec") or it contains one ("new project for the shop")
const NEW_PROJECT_WORDS = ["new project", "create project", "add project", "set up a project", "setup project", "proiect nou"];

// matchesNewProject: the text asks for the "New project" row
export function matchesNewProject(text) {
  const q = fold(String(text || "").trim()).replace(/\s+/g, " ");
  if (q.length < 2) return false;
  return NEW_PROJECT_WORDS.some((w) => w.startsWith(q) || w.includes(" " + q) || q.includes(w));
}

// taskMatcher: the board's search rule. An empty text matches everything; otherwise the title (folded) contains
// the text, or the text is a task number (T-215, t215, 215).
export function taskMatcher(query) {
  const q = fold(String(query || "").trim());
  const num = /^(?:t-?)?(\d+)$/.exec(q)?.[1];
  return (t) => !q || fold(t.title).includes(q) || (!!num && String(t.number) === num);
}

// rankProjects: without text, the recents (in their order), then the favorites, then the rest; the current project last.
// With text: the name starts with the text, the name contains it, the category contains it; ties keep the order above.
export function rankProjects(projects, q, recent, currentId) {
  const base = (p) => {
    const r = recent.indexOf(p.id);
    return (p.id === currentId ? 1e6 : 0) + (r >= 0 ? r : (p.favorite ? 1000 : 2000));
  };
  const needle = String(q || "").trim().toLowerCase();
  const tier = (p) => {
    if (!needle) return 0;
    const name = p.name.toLowerCase();
    if (name.startsWith(needle)) return 0;
    if (name.includes(needle)) return 1;
    if ((p.category || "").toLowerCase().includes(needle)) return 2;
    return -1;
  };
  return projects
    .map((p, i) => ({ p, t: tier(p), b: base(p), i }))
    .filter((x) => x.t >= 0)
    .sort((a, b) => a.t - b.t || a.b - b.b || a.i - b.i)
    .map((x) => x.p);
}

// omniRows: what the dropdown shows for the text q.
//   empty text   -> the recent projects (max 8)
//   with text    -> the current project's tasks (open ones first, then Done by most recent; max 6), then projects (max 5)
//   ask: true    -> an "ask" row first (no match, or the text reads as a sentence), the send row last
//   no match     -> one "send" row to the root lead (root = {id, name}), or "none" without one
//   "New project" (kind "new", the AI wizard): last on an empty field, and after the projects when the text asks for it
// commands: the mods' commands that fit the page ({title, words?}); with text, the ones whose title or words contain
// it (folded) come first, max 5.
export function omniRows({ q, tasks = [], projects = [], recent = [], currentId = null, root = null, commands = [], ask = false }) {
  const text = String(q || "").trim();
  if (!text) {
    return [...rankProjects(projects, "", recent, currentId).slice(0, MAX_RECENT).map((project) => ({ kind: "project", project })),
      { kind: "new" }];
  }
  const match = taskMatcher(text);
  const found = tasks.filter((t) => t.status !== "archived" && match(t));
  const open = found.filter((t) => t.status !== "done");
  const done = found.filter((t) => t.status === "done")
    .sort((a, b) => (Date.parse(b.updatedAt) || 0) - (Date.parse(a.updatedAt) || 0));
  const needle = fold(text);
  const rows = [
    ...commands.filter((c) => [c.title, ...(c.words || [])].some((w) => fold(w).includes(needle)))
      .slice(0, MAX_COMMANDS).map((command) => ({ kind: "command", command })),
    ...[...open, ...done].slice(0, MAX_TASKS).map((task) => ({ kind: "task", task })),
    ...rankProjects(projects, text, recent, currentId).slice(0, MAX_PROJECTS).map((project) => ({ kind: "project", project })),
    ...(matchesNewProject(text) ? [{ kind: "new" }] : []),
  ];
  // with the assistant: an "ask" row first when nothing matches or the text reads as a sentence; the send row stays last
  const askRow = ask && (!rows.length || looksLikeSentence(text)) ? [{ kind: "ask", text }] : [];
  if (askRow.length) return [...askRow, ...rows, ...(root ? [{ kind: "send", text, root }] : [])];
  if (rows.length) return rows;
  return root ? [{ kind: "send", text, root }] : [{ kind: "none" }];
}

// enterAction: what Enter does on the selected row (an index out of range = the first row); null = nothing
export function enterAction(rows, active, { newTab = false } = {}) {
  if (!rows.length) return null;
  const row = rows[active] ?? rows[0];
  switch (row.kind) {
    case "task": return { type: "task", id: row.task.id };
    case "project": return { type: "project", id: row.project.id, newTab };
    case "ask": return { type: "ask", text: row.text };
    case "send": return { type: "send", text: row.text, agentId: row.root.id };
    case "command": return { type: "command", command: row.command };
    case "new": return { type: "new", newTab };
    default: return null;
  }
}

// The task summary's pure logic (tested in scripts/jstest/task-summary.test.mjs): which rows the top of the
// task modal shows, from the task's goal / doneWhen / doneMet / outcome / verified / notDone.

const TONES = new Set(["neutral", "working", "waiting", "you", "warn", "done"]);

const list = (v) => (Array.isArray(v) ? v.filter((x) => typeof x === "string" && x.trim()) : []);

// hasSummary: the task carries a summary written by an agent, goal or outcome (then the full description and
// report are folded under it). A Done when list alone (the user's own, from the board) does not replace the description.
export function hasSummary(task) {
  return !!((task.goal || "").trim() || (task.outcome || "").trim());
}

// summaryRows: [{key, label, kind: "line" | "checks" | "bullets" | "how", value}] in the order Goal, Done when,
// Outcome, How it works, Verified, Not done; the rows with no content are left out. Done when = [{text, met}] once the task has a
// report (an outcome); before that, and on tasks whose worker cannot report (a root's own), a plain list of texts.
export function summaryRows(task) {
  const rows = [];
  const goal = (task.goal || "").trim();
  if (goal) rows.push({ key: "goal", label: "Goal", kind: "line", value: goal });
  const outcome = (task.outcome || "").trim();
  const met = new Set(Array.isArray(task.doneMet) ? task.doneMet : []);
  const items = list(task.doneWhen);
  if (items.length && outcome) {
    rows.push({ key: "doneWhen", label: "Done when", kind: "checks", value: items.map((text, i) => ({ text, met: met.has(i + 1) })) });
  } else if (items.length) {
    rows.push({ key: "doneWhen", label: "Done when", kind: "bullets", value: items });
  }
  if (outcome) rows.push({ key: "outcome", label: "Outcome", kind: "line", value: outcome });
  const how = howOf(task);
  if (how) rows.push({ key: "how", label: "How it works", kind: "how", value: how });
  const verified = list(task.verified);
  if (verified.length) rows.push({ key: "verified", label: "Verified", kind: "bullets", value: verified });
  const notDone = list(task.notDone);
  if (notDone.length) rows.push({ key: "notDone", label: "Not done", kind: "bullets", value: notDone });
  return rows;
}

// statusClass: the classes of the status line for a tone (an unknown tone is neutral).
export function statusClass(tone) {
  return "ts-status ts-" + (TONES.has(tone) ? tone : "neutral");
}

const str = (v) => (typeof v === "string" ? v.trim() : "");

// howOf: the task's howItWorks as {flow, parts: [{name, file, role}]} (the parts without a name dropped), or null
// when it has neither a flow nor a part.
export function howOf(task) {
  const h = task && task.howItWorks;
  if (!h || typeof h !== "object") return null;
  const flow = str(h.flow);
  const parts = (Array.isArray(h.parts) ? h.parts : [])
    .filter((p) => p && typeof p === "object" && str(p.name))
    .map((p) => ({ name: str(p.name), file: str(p.file), role: str(p.role) }));
  return flow || parts.length ? { flow, parts } : null;
}

// modifiedFor: the entry of the task's modified files (GET /modified: absolute paths) that a part's file names;
// the file is relative to the agent's folder, so it matches the end of the path at a "/" boundary; with several
// matches the shortest path wins (the one nearest the folder). null = none.
export function modifiedFor(file, modified) {
  const rel = str(file).replace(/\\/g, "/").replace(/^(\.\/)+/, "").replace(/\/+$/, "");
  if (!rel || !Array.isArray(modified)) return null;
  let best = null;
  for (const m of modified) {
    const p = String((m && m.path) || "").replace(/\\/g, "/");
    if ((p === rel || p.endsWith("/" + rel)) && (!best || p.length < best.p.length)) best = { m, p };
  }
  return best ? best.m : null;
}

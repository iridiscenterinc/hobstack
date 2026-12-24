// needs-bell-logic.js: the pure part of the Needs you bell (needs-bell.js): the rows and their actions from GET /api/needs,
// and the toast for what is new between two reads. No DOM; tested in scripts/jstest/needs-bell.test.mjs.
// The row keys are the ones notify_source.go uses (q:, s:, a:, r:, w:, m:, mod:, l:, f:, c:, u:), the texts the same short lines.

import { resetText, switchChoices } from "./usage-logic.js";

// clip: one line, at most n characters, with "…"
function clip(s, n) {
  const t = String(s || "").split(/\s+/).filter(Boolean).join(" ");
  return t.length <= n ? t : t.slice(0, n - 1).trimEnd() + "…";
}

// a POST action on a row; primary = the main button
const post = (label, path, primary = false, body) => ({ label, path, ...(primary ? { primary } : {}), ...(body ? { body } : {}) });

// accessActions: the buttons of an access request that one click settles (the rest only open the project)
function accessActions(r) {
  const base = `/api/access/${r.id}`;
  if (r.kind === "mcp_auth" || r.skill) return []; // sign-in and skills need the project's own screens
  if (r.kind === "blocked") {
    // need_command: the task waits; Keep blocked (= dismiss) tells the agent to go on without it
    return [post(`Allow "${r.prefix}" on ${r.ref || "this task"}`, `${base}/allow-task`, true),
      post("Allow in project", `${base}/allow-project`), post("Keep blocked", `${base}/dismiss`)];
  }
  if (r.prefix) {
    const where = r.taskId ? `on ${r.ref || "this task"}` : "in chat";
    const out = [post(`Allow "${r.prefix}" ${where}`, `${base}/allow-task`, true)];
    if (r.kind === "ask" && r.hasShell) out.push(post("Allow in project", `${base}/allow-project`));
    if (r.kind === "ask") out.push(post("Block", `${base}/block-project`));
    out.push(post("Dismiss", `${base}/dismiss`));
    return out;
  }
  if (r.canEnablePackages) return [post("Allow package installs", `${base}/enable-packages`, true), post("Dismiss", `${base}/dismiss`)];
  if (r.canAllowWeb) {
    return [post(`Allow web ${r.taskId ? `on ${r.ref || "this task"}` : "in chat"}`, `${base}/allow-web-task`, true),
      post("Allow for agent", `${base}/enable-web`), post("Dismiss", `${base}/dismiss`)];
  }
  return [];
}

// accessText: the same line as notify_source.go
function accessText(r) {
  const name = r.agentName || "An agent";
  if (r.kind === "mcp_auth" && r.server) return `${r.server} needs you to sign in`;
  if (r.skill) return `${name} wanted the skill "${r.skill}"`;
  if (r.kind === "blocked") return `${name} can't go on without ${clip(r.prefix, 60)} (blocked)`;
  if (r.prefix) return `${name} wants to run ${clip(r.prefix, 60)}`;
  return `${name} was denied ${r.tool || "a tool"}`;
}

// smallQuestion: a chat question short enough to answer from the bell (one or two lines, no code); the rest open
// their page, where the whole question reads well
const SMALL_QUESTION = 200;
export function smallQuestion(q) {
  const t = String(q?.text || "");
  return !q?.taskId && t.length <= SMALL_QUESTION && !t.includes("```") && t.split("\n").length <= 3;
}

// needRows: one project's rows, in the board's order: account, questions, fill-ins, stuck, access, agent requests,
// MCP, hooks, mods, work, Library. Each row: { key, text, actions: [{label, path, primary?, body?}], answer?: {id, options}, code?,
// href? } (code: the exact command / URL the action allows or runs, shown under the text; href: where the row opens, the
// task's window for a row about a task, otherwise the project's board). Only small things are settled in the bell: a question
// on a task, a long one and a task's steps open the task.
export function needRows(p) {
  const names = new Map((p.agents || []).map((a) => [a.id, a.name]));
  const who = (id) => names.get(id) || "An agent";
  const rows = [];
  const add = (key, text, actions = [], extra = {}) => rows.push({ key, text, actions, ...extra });
  if (p.accountError) add(`c:${p.id}`, `Claude account ${p.accountName || "Default"} failed`);
  // a usage limit: the team waits for the reset; one click moves it to an account that works (it comes back by itself)
  if (p.usage?.waiting) {
    const when = resetText(p.usage.until);
    add(`u:${p.id}`, `Claude usage limit on ${p.usage.accountName}${when ? ` · resets ${when}` : ""}`,
      switchChoices(p.usage).filter((c) => !c.used).map((c, i) =>
        post(`Switch to ${c.name}`, `/api/projects/${p.id}/switch-account`, i === 0, { accountId: c.id })));
  }
  const task = (id) => (id ? { href: `#/p/${p.id}/tasks/${id}` } : {});
  for (const q of p.questions || []) {
    if (smallQuestion(q)) add(`q:${q.id}`, `${who(q.agentId)} asks: ${clip(q.text, 140)}`, [], { answer: { id: q.id, options: q.options || [] } });
    else add(`q:${q.id}`, `${who(q.agentId)} asks: ${clip(q.text, 140)}`, [], task(q.taskId));
  }
  for (const f of p.fillIns || []) add(`f:${f.taskId}`, `T-${f.number} has steps for you`, [], task(f.taskId));
  for (const s of p.stuck || []) add(`s:${s.taskId}`, `${s.ref} is stuck`, [post("Nudge", `/api/tasks/${s.taskId}/nudge`, true)], task(s.taskId));
  // a command is shown whole (detail), as on the board's card: the grant is the prefix, the context is the command
  for (const r of p.access || []) add(`a:${r.id}`, accessText(r), accessActions(r), { ...(r.prefix && r.detail ? { code: r.detail } : {}), ...task(r.taskId) });
  for (const r of p.agentRequests || []) {
    add(`r:${r.id}`, `${r.leadName || who(r.leadId)} wants to add ${r.spec?.name || "an agent"}`,
      [post("Approve", `/api/agent-requests/${r.id}/approve`, true), post("Dismiss", `/api/agent-requests/${r.id}/dismiss`)]);
  }
  for (const r of p.mcpRequests || []) {
    // Install runs the command on this computer (the install probe): the row shows exactly what runs, as the board's card does.
    // With keys to fill in, or nothing to show, Install needs the project's card.
    const code = r.url || [r.command, ...(r.args || [])].filter(Boolean).join(" ");
    const oneClick = !(r.secrets || []).length && !!code;
    add(`m:${r.id}`, `${r.agentName || "An agent"} wants the MCP server ${r.name}`, oneClick
      ? [post("Install", `/api/mcp-requests/${r.id}/install`, true, {}), post("Decline", `/api/mcp-requests/${r.id}/decline`)] : [],
    code ? { code } : {});
  }
  for (const r of p.hookRequests || []) {
    // Approve makes the command run on this computer: the row shows exactly what runs, as the board's card does.
    add(`hk:${r.id}`, `${r.agentName || who(r.agentId)} wants ${r.hookId ? "to change the hook" : "a hook:"} ${r.name}`,
      [post("Approve", `/api/hook-requests/${r.id}/approve`, true), post("Decline", `/api/hook-requests/${r.id}/decline`)], { code: r.text });
  }
  for (const r of p.modRequests || []) add(`mod:${r.id}`, `${r.agentName || "An agent"} proposed the mod ${r.name}`);
  for (const r of p.workRequests || []) {
    add(`w:${r.id}`, `${r.fromProject || "A linked project"} asks for work: ${clip(r.title, 100)}`,
      [post("Approve", `/api/project-requests/${r.id}/approve`, true), post("Decline", `/api/project-requests/${r.id}/dismiss`)]);
  }
  for (const it of p.libraryProposals || []) add(`l:${it.id}`, `${it.madeBy || "An agent"} proposed ${it.name} for the Library`);
  return rows;
}

// needKeys: the keys of every row, by project id
export function needKeys(resp) {
  const m = new Map();
  for (const p of resp?.projects || []) m.set(p.id, new Set(needRows(p).map((r) => r.key)));
  return m;
}

// toastFor: the toast for the rows that were not there at the previous read (prev = needKeys of it; null = the first read,
// when everything counts as seen), only in projects other than the one on screen (currentPid). null = no toast.
export function toastFor(prev, resp, currentPid) {
  if (!prev) return null;
  const fresh = []; // [{ project, rows }]
  for (const p of resp?.projects || []) {
    if (p.id === currentPid) continue;
    const seen = prev.get(p.id) || new Set();
    const rows = needRows(p).filter((r) => !seen.has(r.key));
    if (rows.length) fresh.push({ project: p, rows });
  }
  if (!fresh.length) return null;
  if (fresh.length > 1) return `${fresh.length} projects need you`;
  const { project, rows } = fresh[0];
  return rows.length === 1 ? `${project.name}: ${rows[0].text}` : `${project.name}: ${rows.length} new items`;
}

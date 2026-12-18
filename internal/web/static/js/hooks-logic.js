// Pure logic of the Hooks tab (Instructions > Hooks): the events, the column options, the one-line summary of a
// rule, the validation (mirrors store.CheckHook) and the reorder inside an event. Tested in scripts/jstest/hooks.test.mjs.

export const GROUP_A = "While an agent works (Claude Code)";
export const GROUP_B = "On tasks (HobStack)";

export const MAX_HOOKS = 50;
export const MAX_TEXT = 4000;
export const MAX_NAME = 60;

// EVENTS, in the order the tab lists them. matcher: the tool filter (Pre/PostToolUse); move: from / to selects
// (Before move); column: one required column (Entered column); instruction: false = only a command.
export const EVENTS = [
  { key: "PreToolUse", label: "Before a tool", group: GROUP_A, matcher: true, instruction: true,
    hint: "Runs before the agent uses a tool. A command can deny the call." },
  { key: "PostToolUse", label: "After a tool", group: GROUP_A, matcher: true, instruction: true,
    hint: "Runs after a tool call, e.g. a formatter after an edit." },
  { key: "Stop", label: "Agent stops", group: GROUP_A, instruction: true,
    hint: "Runs when the agent is about to stop. It can make the agent continue." },
  { key: "SessionStart", label: "Session start", group: GROUP_A, instruction: true,
    hint: "Runs when a Claude session starts or resumes." },
  { key: "UserPromptSubmit", label: "Message to the agent", group: GROUP_A, instruction: true,
    hint: "Runs when a message reaches the agent." },
  { key: "PreCompact", label: "Before compaction", group: GROUP_A, instruction: false,
    hint: "Runs before Claude compacts the conversation. Command only." },
  { key: "task_created", label: "Task created", group: GROUP_B, instruction: true },
  { key: "report_sent", label: "Report sent", group: GROUP_B, instruction: true },
  { key: "sent_back", label: "Sent back", group: GROUP_B, instruction: true },
  { key: "needs_you", label: "Needs you", group: GROUP_B, instruction: true,
    hint: "A task starts waiting for you." },
  { key: "run_failed", label: "Run failed", group: GROUP_B, instruction: true },
  { key: "before_move", label: "Before move", group: GROUP_B, move: true, instruction: true,
    hint: "Runs right before a task changes column. The move waits for it." },
  { key: "entered_column", label: "Entered column", group: GROUP_B, column: true, instruction: true,
    hint: "Runs after a task arrived in a column." },
];

export const eventOf = (key) => EVENTS.find((e) => e.key === key) || null;
export const groups = () => [GROUP_A, GROUP_B];

// columnOptions: [{key, label}] of the board's columns in board order: Queued, In progress, the stages, Review, Done.
export function columnOptions(stages) {
  return [
    { key: "queued", label: "Queued" },
    { key: "in_progress", label: "In progress" },
    ...(stages || []).map((s) => ({ key: `stage:${s.id}`, label: s.name })),
    { key: "review", label: "Review" },
    { key: "done", label: "Done" },
  ];
}

// columnLabel: "" = "Any column"; a stage that no longer exists = "removed column"
export function columnLabel(key, stages) {
  if (!key) return "Any column";
  return columnOptions(stages).find((c) => c.key === key)?.label || "removed column";
}

// ruleSummary: "Before move · In progress → Review · command"
export function ruleSummary(rule, stages) {
  const ev = eventOf(rule.event);
  const parts = [ev ? ev.label : rule.event];
  if (rule.event === "before_move") parts.push(`${columnLabel(rule.from, stages)} → ${columnLabel(rule.to, stages)}`);
  else if (rule.event === "entered_column") parts.push(columnLabel(rule.column, stages));
  else if (rule.matcher && ev?.matcher) parts.push(rule.matcher);
  parts.push(rule.action === "instruction" ? "instruction" : "command");
  return parts.join(" · ");
}

// authorLabel: "Created by Rook" for a rule an agent made (a deleted agent = "an agent"), "" for the user's own
export function authorLabel(rule, agents) {
  if (rule.createdBy == null) return "";
  const a = (agents || []).find((x) => x.id === rule.createdBy);
  return `Created by ${a ? a.name : "an agent"}`;
}

const len = (s) => [...String(s || "").trim()].length;

// validate: field -> message, {} when the rule is fine. Same limits as store.CheckHook (the server has the last word).
export function validate(rule) {
  const out = {};
  const n = len(rule.name);
  if (n < 1 || n > MAX_NAME) out.name = `Name must be 1 to ${MAX_NAME} characters`;
  const ev = eventOf(rule.event);
  if (!ev) out.event = "Choose an event";
  if (rule.action !== "command" && rule.action !== "instruction") out.action = "Choose Command or Instruction";
  else if (ev && rule.action === "instruction" && !ev.instruction) out.action = "This event can only run a command";
  const t = len(rule.text);
  if (t < 1 || t > MAX_TEXT) out.text = `Text must be 1 to ${MAX_TEXT} characters`;
  if (ev?.column && !rule.column) out.column = "Choose a column";
  return out;
}

// normalize: the body to send; the filters that do not belong to the event are cleared (the server refuses them)
export function normalize(rule) {
  const ev = eventOf(rule.event);
  return {
    name: String(rule.name || "").trim(),
    event: rule.event,
    matcher: ev?.matcher ? String(rule.matcher || "").trim() : "",
    from: ev?.move ? rule.from || "" : "",
    to: ev?.move ? rule.to || "" : "",
    column: ev?.column ? rule.column || "" : "",
    action: ev && !ev.instruction ? "command" : rule.action,
    text: String(rule.text || ""),
    enabled: rule.enabled !== false,
  };
}

// groupByEvent: [{event, rules}] in the order of EVENTS, only the events that have rules (rules keep their order)
export function groupByEvent(rules) {
  return EVENTS.map((event) => ({ event, rules: (rules || []).filter((r) => r.event === event.key) }))
    .filter((g) => g.rules.length);
}

export const enabledCount = (rules) => (rules || []).filter((r) => r.enabled).length;

// reorderIds: the whole list's ids after dropping rule `fromId` onto rule `toId` of the same event
// (the dragged one takes the target's place); null when it is not a move within one event.
export function reorderIds(rules, fromId, toId) {
  const a = rules.find((r) => r.id === fromId);
  const b = rules.find((r) => r.id === toId);
  if (!a || !b || a.id === b.id || a.event !== b.event) return null;
  const ids = rules.map((r) => r.id);
  const to = ids.indexOf(toId);
  ids.splice(ids.indexOf(fromId), 1);
  ids.splice(to, 0, fromId);
  return ids;
}

// ---- hooks on tasks (board card and task modal) ----

// heldKey: the board column key ("c0".."c3" standard, "s<id>" stage) a task is drawn in while a before-move hook holds it,
// or null when it is not held (or its stage no longer exists). heldColumn is "queued|in_progress|review|done|stage:<id>".
const STD_KEYS = { queued: "c0", in_progress: "c1", review: "c2", done: "c3" };
export function heldKey(task, stages) {
  const h = task?.hook?.heldColumn;
  if (!h) return null;
  if (STD_KEYS[h]) return STD_KEYS[h];
  if (h.startsWith("stage:")) {
    const id = Number(h.slice(6));
    return (stages || []).some((s) => s.id === id) ? "s" + id : null;
  }
  return null;
}

// hookLabel: the short card label of a task's hook state, or null. kind: "running" | "waiting" | "failed".
// A failure shows only while nothing runs (the next move clears it on the server). A running board hook carries
// its runId and name (the card's Stop hook). live: the project's running Claude Code hook commands (claudeHooks /
// the hook_live event); one on this task shows as running too, without a runId (it ends with the agent's run).
export function hookLabel(task, live = []) {
  const h = task?.hook;
  if (h?.running) return { kind: "running", text: `Hook: ${h.running.name} running…`, runId: h.running.runId, name: h.running.name };
  const mine = (live || []).filter((x) => task && x.taskId === task.id);
  if (mine.length) {
    const more = mine.length > 1 ? ` +${mine.length - 1}` : "";
    return { kind: "running", text: `Hook: ${mine[0].name}${more} running…`, name: mine[0].name, claude: true };
  }
  if (h?.waiting?.length) return { kind: "waiting", text: "Hook waiting" };
  if (task?.hookFailed) return { kind: "failed", text: `Hook failed: ${task.hookFailed}` };
  return null;
}

// formatDuration: "850 ms", "4.2 s", "1m 05s", "1h 02m"; no end = running until now.
export function formatDuration(startedAt, endedAt, now = Date.now()) {
  const s = Date.parse(startedAt);
  if (!s) return "";
  const end = endedAt ? Date.parse(endedAt) : now;
  const ms = Math.max(0, end - s);
  if (ms < 1000) return `${ms} ms`;
  if (ms < 10000) return `${(ms / 1000).toFixed(1)} s`;
  const sec = Math.round(ms / 1000);
  if (sec < 60) return `${sec} s`;
  const m = Math.floor(sec / 60);
  if (m < 60) return `${m}m ${String(sec % 60).padStart(2, "0")}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, "0")}m`;
}

// runTitle: "Before move · In progress → Review" for a run row (event label, plus the move for before_move).
export function runTitle(run, stages) {
  const ev = eventOf(run.event);
  const label = ev ? ev.label : run.event;
  if (run.event === "before_move") return `${label} · ${columnLabel(run.from, stages)} → ${columnLabel(run.to, stages)}`;
  return label;
}

// runStatusText: the status word for a run row ("Failed (exit 3)").
export function runStatusText(run) {
  switch (run.status) {
    case "waiting": return "Waiting";
    case "running": return "Running";
    case "done": return "OK";
    case "failed": return run.exitCode != null ? `Failed (exit ${run.exitCode})` : "Failed";
    case "stopped": return "Stopped";
    case "interrupted": return "Interrupted";
    default: return run.status;
  }
}

// heldNotice: the modal's line while a before-move hook holds the task ("Moving to Review - waiting for hook lint"),
// or "". The target is the task's current column (a stage when it sits in one); hook = the task's `hook` view.
export function heldNotice(task, hook, stages) {
  if (!hook?.heldColumn) return "";
  const stage = task.stageId && task.status !== "review" && task.status !== "done" ? (stages || []).find((s) => s.id === task.stageId) : null;
  const std = { queued: "Queued", in_progress: "In progress", review: "Review", blocked: "Review", done: "Done" };
  const target = stage ? stage.name : std[task.status] || task.status;
  const what = hook.running ? `hook ${hook.running.name}` : "hooks";
  return `Moving to ${target} \u2014 waiting for ${what}`;
}

// MATCHER_TOOLS: the tools offered as ticks for the tool matcher (Pre/PostToolUse), in the order shown. key goes
// into the matcher as written (Claude Code matches tool names exactly, case included; "|" joins several).
export const MATCHER_TOOLS = [
  { group: "Change files", key: "Edit", desc: "Changes part of a file" },
  { group: "Change files", key: "Write", desc: "Creates or overwrites a file" },
  { group: "Change files", key: "MultiEdit", desc: "Several changes in one file" },
  { group: "Change files", key: "NotebookEdit", desc: "Edits a Jupyter notebook" },
  { group: "Read and search", key: "Read", desc: "Reads a file" },
  { group: "Read and search", key: "Glob", desc: "Finds files by name" },
  { group: "Read and search", key: "Grep", desc: "Searches inside files" },
  { group: "Commands and web", key: "Bash", desc: "Runs a shell command" },
  { group: "Commands and web", key: "WebFetch", desc: "Opens a web page" },
  { group: "Commands and web", key: "WebSearch", desc: "Searches the web" },
  { group: "Other", key: "Skill", desc: "Loads a skill" },
  { group: "Other", key: "mcp__.*", label: "Any MCP tool", desc: "Tools of MCP servers (Jira, a browser...) and HobStack's own" },
];

// parseMatcher splits a matcher into the offered tools that are ticked and the rest (kept as typed, joined by "|").
export function parseMatcher(m) {
  const picked = new Set();
  const other = [];
  for (const part of String(m || "").split("|").map((x) => x.trim()).filter(Boolean)) {
    if (MATCHER_TOOLS.some((t) => t.key === part)) picked.add(part);
    else other.push(part);
  }
  return { picked, other: other.join("|") };
}

// joinMatcher builds the matcher back: the ticked tools in MATCHER_TOOLS order, then the other text.
export function joinMatcher(picked, other) {
  const parts = MATCHER_TOOLS.filter((t) => picked.has(t.key)).map((t) => t.key);
  const rest = String(other || "").split("|").map((x) => x.trim()).filter(Boolean);
  return [...new Set([...parts, ...rest])].join("|");
}

// liveHookText: the line in an agent's "is working" block while its Claude Code hooks run ("" = none).
// "Hook Lint running after Edit", "Hook Guard running before Bash", "Hooks Lint, Tests running".
export function liveHookText(live, agentId) {
  const mine = (live || []).filter((x) => x.agentId === agentId);
  if (!mine.length) return "";
  if (mine.length > 1) return `Hooks ${[...new Set(mine.map((x) => x.name))].join(", ")} running`;
  const h = mine[0];
  const when = h.tool ? (h.event === "PreToolUse" ? ` before ${h.tool}` : h.event === "PostToolUse" ? ` after ${h.tool}` : "") : "";
  return `Hook ${h.name} running${when}`;
}

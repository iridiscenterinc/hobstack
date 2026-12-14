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

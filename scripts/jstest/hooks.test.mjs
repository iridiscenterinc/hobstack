// Tests for the Hooks tab's pure logic (hooks-logic.js). Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { EVENTS, columnOptions, ruleSummary, validate, normalize, groupByEvent, enabledCount, reorderIds, authorLabel } from "../../internal/web/static/js/hooks-logic.js";

test("EVENTS: the 13 keys, PreCompact is command only", () => {
  assert.equal(EVENTS.length, 13);
  assert.equal(EVENTS.find((e) => e.key === "PreCompact").instruction, false);
  assert.ok(EVENTS.find((e) => e.key === "PreToolUse").matcher);
  assert.ok(EVENTS.find((e) => e.key === "before_move").move);
  assert.ok(EVENTS.find((e) => e.key === "entered_column").column);
});

test("columnOptions: board order with the stages between In progress and Review", () => {
  const o = columnOptions([{ id: 7, name: "QA" }, { id: 9, name: "Docs" }]);
  assert.deepEqual(o.map((c) => c.key), ["queued", "in_progress", "stage:7", "stage:9", "review", "done"]);
  assert.equal(o[2].label, "QA");
  assert.equal(columnOptions(null).length, 4);
});

test("ruleSummary", () => {
  const st = [{ id: 7, name: "QA" }];
  assert.equal(ruleSummary({ event: "before_move", from: "in_progress", to: "review", action: "command" }, st),
    "Before move · In progress → Review · command");
  assert.equal(ruleSummary({ event: "before_move", from: "", to: "stage:7", action: "instruction" }, st),
    "Before move · Any column → QA · instruction");
  assert.equal(ruleSummary({ event: "entered_column", column: "done", action: "command" }, st), "Entered column · Done · command");
  assert.equal(ruleSummary({ event: "PostToolUse", matcher: "Edit|Write", action: "command" }, st), "After a tool · Edit|Write · command");
  assert.equal(ruleSummary({ event: "Stop", matcher: "x", action: "instruction" }, st), "Agent stops · instruction");
  assert.match(ruleSummary({ event: "entered_column", column: "stage:99", action: "command" }, st), /removed column/);
});

test("validate", () => {
  const ok = { name: "Lint", event: "PostToolUse", action: "command", text: "npm run lint" };
  assert.deepEqual(validate(ok), {});
  assert.ok(validate({ ...ok, name: "  " }).name);
  assert.ok(validate({ ...ok, name: "x".repeat(61) }).name);
  assert.ok(validate({ ...ok, text: "" }).text);
  assert.ok(validate({ ...ok, text: "x".repeat(4001) }).text);
  assert.deepEqual(validate({ ...ok, text: "x".repeat(4000) }), {});
  assert.ok(validate({ ...ok, event: "nope" }).event);
  assert.ok(validate({ ...ok, event: "PreCompact", action: "instruction" }).action);
  assert.ok(validate({ ...ok, event: "entered_column" }).column);
  assert.deepEqual(validate({ ...ok, event: "entered_column", column: "done" }), {});
  assert.ok(validate({ ...ok, action: "" }).action);
});

test("normalize clears the filters that do not belong to the event", () => {
  const n = normalize({ name: " A ", event: "Stop", matcher: "Bash", from: "queued", to: "done", column: "done", action: "command", text: "x" });
  assert.deepEqual(n, { name: "A", event: "Stop", matcher: "", from: "", to: "", column: "", action: "command", text: "x", enabled: true });
  const m = normalize({ name: "m", event: "before_move", from: "queued", to: "done", column: "done", action: "command", text: "x", enabled: false });
  assert.equal(m.from, "queued");
  assert.equal(m.column, "");
  assert.equal(m.enabled, false);
  assert.equal(normalize({ name: "p", event: "PreCompact", action: "instruction", text: "x" }).action, "command");
});

test("groupByEvent and enabledCount", () => {
  const rules = [{ id: 1, event: "Stop", enabled: true }, { id: 2, event: "PreToolUse", enabled: false }, { id: 3, event: "Stop", enabled: true }];
  const g = groupByEvent(rules);
  assert.deepEqual(g.map((x) => x.event.key), ["PreToolUse", "Stop"]);
  assert.deepEqual(g[1].rules.map((r) => r.id), [1, 3]);
  assert.equal(enabledCount(rules), 2);
  assert.equal(enabledCount(null), 0);
});

test("reorderIds: within one event only", () => {
  const rules = [{ id: 1, event: "Stop" }, { id: 2, event: "PreToolUse" }, { id: 3, event: "Stop" }, { id: 4, event: "Stop" }];
  assert.deepEqual(reorderIds(rules, 4, 1), [4, 1, 2, 3]);
  assert.deepEqual(reorderIds(rules, 1, 4), [2, 3, 4, 1]);
  assert.deepEqual(reorderIds(rules, 1, 3), [2, 3, 1, 4]);
  assert.equal(reorderIds(rules, 1, 2), null);
  assert.equal(reorderIds(rules, 1, 1), null);
  assert.equal(reorderIds(rules, 1, 99), null);
});

import { heldKey, hookLabel, formatDuration, runTitle, runStatusText, liveHookText } from "../../internal/web/static/js/hooks-logic.js";

test("heldKey maps the held column to the board column key", () => {
  const st = [{ id: 7 }];
  assert.equal(heldKey({ hook: { heldColumn: "queued" } }, st), "c0");
  assert.equal(heldKey({ hook: { heldColumn: "in_progress" } }, st), "c1");
  assert.equal(heldKey({ hook: { heldColumn: "review" } }, st), "c2");
  assert.equal(heldKey({ hook: { heldColumn: "done" } }, st), "c3");
  assert.equal(heldKey({ hook: { heldColumn: "stage:7" } }, st), "s7");
  assert.equal(heldKey({ hook: { heldColumn: "stage:8" } }, st), null);
  assert.equal(heldKey({ hook: { heldColumn: "" } }, st), null);
  assert.equal(heldKey({ hook: null }, st), null);
  assert.equal(heldKey({}, st), null);
});

test("hookLabel: running, waiting, failed", () => {
  assert.deepEqual(hookLabel({ hook: { running: { runId: 1, name: "lint" }, waiting: [] } }), { kind: "running", text: "Hook: lint running…", runId: 1, name: "lint" });
  assert.deepEqual(hookLabel({ hook: { running: null, waiting: ["a"] } }), { kind: "waiting", text: "Hook waiting" });
  assert.deepEqual(hookLabel({ hook: null, hookFailed: "tests" }), { kind: "failed", text: "Hook failed: tests" });
  assert.equal(hookLabel({ hook: null, hookFailed: "" }), null);
  assert.equal(hookLabel({}), null);
});

test("formatDuration", () => {
  const t0 = "2026-12-14T10:00:00Z";
  const at = (s) => new Date(Date.parse(t0) + s * 1000).toISOString();
  assert.equal(formatDuration(t0, at(0.85)), "850 ms");
  assert.equal(formatDuration(t0, at(4.2)), "4.2 s");
  assert.equal(formatDuration(t0, at(45)), "45 s");
  assert.equal(formatDuration(t0, at(65)), "1m 05s");
  assert.equal(formatDuration(t0, at(3720)), "1h 02m");
  assert.equal(formatDuration(t0, null, Date.parse(t0) + 12000), "12 s");
  assert.equal(formatDuration("", null), "");
});

test("runTitle and runStatusText", () => {
  const st = [{ id: 7, name: "QA" }];
  assert.equal(runTitle({ event: "before_move", from: "queued", to: "stage:7" }, st), "Before move · Queued → QA");
  assert.equal(runTitle({ event: "sent_back" }, st), "Sent back");
  assert.equal(runStatusText({ status: "failed", exitCode: 3 }), "Failed (exit 3)");
  assert.equal(runStatusText({ status: "done" }), "OK");
});

import { heldNotice } from "../../internal/web/static/js/hooks-logic.js";

test("heldNotice", () => {
  const h = { heldColumn: "queued", running: { runId: 1, name: "lint" }, waiting: [] };
  assert.equal(heldNotice({ status: "done" }, h, []), "Moving to Done \u2014 waiting for hook lint");
  assert.equal(heldNotice({ status: "queued", stageId: 7 }, { heldColumn: "review", running: null, waiting: ["a"] }, [{ id: 7, name: "QA" }]),
    "Moving to QA \u2014 waiting for hooks");
  assert.equal(heldNotice({ status: "done" }, null, []), "");
  assert.equal(heldNotice({ status: "done" }, { heldColumn: "", running: null, waiting: [] }, []), "");
});

test("authorLabel: the user's own rule has none, an agent's names it, a deleted agent is an agent", () => {
  const agents = [{ id: 4, name: "Rook" }];
  assert.equal(authorLabel({ createdBy: null }, agents), "");
  assert.equal(authorLabel({}, agents), "");
  assert.equal(authorLabel({ createdBy: 4 }, agents), "Created by Rook");
  assert.equal(authorLabel({ createdBy: 9 }, agents), "Created by an agent");
});

import { MATCHER_TOOLS, parseMatcher, joinMatcher } from "../../internal/web/static/js/hooks-logic.js";

test("parseMatcher / joinMatcher: ticks for known tools, the rest kept as typed", () => {
  const m = parseMatcher(" Write|Edit | mcp__team__create_task|Bash ");
  assert.deepEqual([...m.picked].sort(), ["Bash", "Edit", "Write"]);
  assert.equal(m.other, "mcp__team__create_task");
  assert.equal(joinMatcher(m.picked, m.other), "Edit|Write|Bash|mcp__team__create_task");
  assert.equal(joinMatcher(new Set(), ""), "");
  assert.equal(joinMatcher(new Set(["Edit"]), "Edit|x"), "Edit|x");
  assert.deepEqual([...parseMatcher("mcp__.*").picked], ["mcp__.*"]);
  assert.equal(parseMatcher("bash").other, "bash");
  assert.ok(MATCHER_TOOLS.every((t) => t.desc));
});

test("hookLabel: a running Claude Code hook on the task, without Stop", () => {
  const live = [{ taskId: 5, agentId: 2, name: "Lint", event: "PostToolUse", tool: "Edit" }, { taskId: 6, agentId: 3, name: "x" }];
  assert.deepEqual(hookLabel({ id: 5 }, live), { kind: "running", text: "Hook: Lint running…", name: "Lint", claude: true });
  assert.equal(hookLabel({ id: 5 }, [...live, { taskId: 5, name: "Tests" }]).text, "Hook: Lint +1 running…");
  assert.equal(hookLabel({ id: 7 }, live), null);
  // a board hook's run wins (it has Stop)
  assert.equal(hookLabel({ id: 5, hook: { running: { runId: 1, name: "deploy" } } }, live).runId, 1);
});

test("liveHookText: the agent's running hooks", () => {
  assert.equal(liveHookText([], 2), "");
  assert.equal(liveHookText([{ agentId: 2, name: "Lint", event: "PostToolUse", tool: "Edit" }], 2), "Hook Lint running after Edit");
  assert.equal(liveHookText([{ agentId: 2, name: "Guard", event: "PreToolUse", tool: "Bash" }], 2), "Hook Guard running before Bash");
  assert.equal(liveHookText([{ agentId: 2, name: "Notes", event: "Stop", tool: "" }], 2), "Hook Notes running");
  assert.equal(liveHookText([{ agentId: 2, name: "A" }, { agentId: 2, name: "B" }, { agentId: 3, name: "C" }], 2), "Hooks A, B running");
});

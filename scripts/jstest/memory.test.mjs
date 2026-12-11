// Tests for the Memory tab's pure logic (memory-logic.js). Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { byKind, kindCounts, pathSummary, staleText, mapSummary, coverage } from "../../internal/web/static/js/memory-logic.js";

const rows = [{ id: 1, kind: "rule" }, { id: 2, kind: "code" }, { id: 3 }, { id: 4, kind: "code" }];

test("byKind: rows without a kind are rules", () => {
  assert.deepEqual(byKind(rows, "rule").map((r) => r.id), [1, 3]);
  assert.deepEqual(byKind(rows, "code").map((r) => r.id), [2, 4]);
  assert.deepEqual(byKind(null, "code"), []);
});

test("kindCounts", () => {
  assert.deepEqual(kindCounts(rows), { rule: 2, code: 2 });
  assert.deepEqual(kindCounts([]), { rule: 0, code: 0 });
});

test("pathSummary", () => {
  assert.equal(pathSummary([]), "");
  assert.equal(pathSummary(undefined), "");
  assert.equal(pathSummary(["a"]), "a");
  assert.equal(pathSummary(["a", "b", "c"]), "a +2");
});

test("staleText", () => {
  assert.equal(staleText(null), "");
  assert.equal(staleText({ tasks: ["T-1", "T-2", "T-3"] }), "3 changes since");
  assert.equal(staleText({ tasks: ["T-1"] }), "1 change since");
  assert.equal(staleText({ tasks: [], missing: ["x"] }), "path missing");
  assert.equal(staleText({ tasks: [], missingLabels: ["x"] }), "path missing");
  assert.equal(staleText({ tasks: ["T-1"], missingLabels: ["x"] }), "path missing");
  assert.equal(staleText({ tasks: [] }), "");
});

test("mapSummary", () => {
  assert.equal(mapSummary({ added: 3, updated: 1, forgotten: 0, costUsd: 0.1234 }), "$0.12 · 3 added, 1 updated, 0 removed");
});

test("coverage: covered count and the uncovered areas, biggest first", () => {
  const areas = [
    { label: "app/Domains/Awb", files: 150, notes: ["awb.flow"] },
    { label: "app/Domains/Lockers", files: 20, notes: null },
    { label: "config", files: 26, notes: [] },
  ];
  assert.deepEqual(coverage(areas), { covered: 1, total: 3, missing: ["config · 26 files", "app/Domains/Lockers · 20 files"] });
  assert.deepEqual(coverage(null), { covered: 0, total: 0, missing: [] });
  assert.equal(coverage([{ label: "a", files: 1, notes: [] }]).missing[0], "a · 1 file");
});

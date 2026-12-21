// Tests for the wizard's link choices. Run: node --test scripts/jstest/
import test from "node:test";
import assert from "node:assert/strict";
import { linkChoices } from "../../internal/web/static/js/setup-links-logic.js";

const projects = [
  { id: 1, name: "Storefront", category: "Work" },
  { id: 2, name: "admin api", category: " work " },
  { id: 3, name: "Blog", category: "Personal" },
  { id: 4, name: "Landing", category: "" },
];

test("a category offers its projects, the rest go to the select", () => {
  const { shown, others } = linkChoices(projects, "WORK", []);
  assert.deepEqual(shown.map((p) => p.id), [2, 1]);
  assert.deepEqual(others.map((p) => p.id), [3, 4]);
});

test("ticked projects stay shown whatever the category; no category = only the ticked ones", () => {
  assert.deepEqual(linkChoices(projects, "Work", [3]).shown.map((p) => p.id), [2, 3, 1]);
  const none = linkChoices(projects, "  ", [4]);
  assert.deepEqual(none.shown.map((p) => p.id), [4]);
  assert.deepEqual(none.others.map((p) => p.id), [2, 3, 1]);
  assert.deepEqual(linkChoices([], "Work", [9]), { shown: [], others: [] });
});

// Tests for the task summary rows at the top of the task modal. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { hasSummary, summaryRows, statusClass, howOf, modifiedFor } from "../../internal/web/static/js/task-summary-logic.js";

const full = {
  goal: "Save the lead", doneWhen: ["x", "y"], doneMet: [2],
  outcome: "Saved", verified: ["tinker"], notDone: ["HTTP POST"],
};

test("a full summary gives the five rows in order", () => {
  const rows = summaryRows(full);
  assert.deepEqual(rows.map((r) => r.key), ["goal", "doneWhen", "outcome", "verified", "notDone"]);
  assert.deepEqual(rows.map((r) => r.label), ["Goal", "Done when", "Outcome", "Verified", "Not done"]);
  assert.deepEqual(rows[1].value, [{ text: "x", met: false }, { text: "y", met: true }]);
  assert.equal(rows[1].kind, "checks");
  assert.equal(rows[0].kind, "line");
  assert.deepEqual(rows[3], { key: "verified", label: "Verified", kind: "bullets", value: ["tinker"] });
  assert.equal(hasSummary(full), true);
});

test("empty rows are left out", () => {
  const rows = summaryRows({ ...full, verified: [], notDone: [] });
  assert.deepEqual(rows.map((r) => r.key), ["goal", "doneWhen", "outcome"]);
});

test("an old task has no rows and no summary", () => {
  const old = { goal: "", doneWhen: [], doneMet: [], outcome: "", verified: [], notDone: [] };
  assert.deepEqual(summaryRows(old), []);
  assert.equal(hasSummary(old), false);
  // fields missing altogether (light list, old server) behave the same
  assert.deepEqual(summaryRows({}), []);
  assert.equal(hasSummary({}), false);
});

test("Done when alone is not a summary: the description stays open", () => {
  assert.equal(hasSummary({ doneWhen: ["a"] }), false);
  assert.equal(hasSummary({ goal: "g" }), true);
  assert.equal(hasSummary({ outcome: "o" }), true);
});

test("before any report the Done when items are a plain list, not unmet checks", () => {
  const [row] = summaryRows({ doneWhen: ["a", "b"], doneMet: [] });
  assert.deepEqual(row, { key: "doneWhen", label: "Done when", kind: "bullets", value: ["a", "b"] });
});

test("statusClass maps tones, unknown = neutral", () => {
  assert.equal(statusClass("warn"), "ts-status ts-warn");
  assert.equal(statusClass("bogus"), "ts-status ts-neutral");
  assert.equal(statusClass(undefined), "ts-status ts-neutral");
});

test("How it works comes right after Outcome, cleaned", () => {
  const rows = summaryRows({ ...full, howItWorks: { flow: " A calls B. ", parts: [{ name: " Cart::total ", file: "src/Cart.php", role: "sums" }, { name: "", role: "dropped" }, "bad"] } });
  assert.deepEqual(rows.map((r) => r.key), ["goal", "doneWhen", "outcome", "how", "verified", "notDone"]);
  assert.deepEqual(rows[3], { key: "how", label: "How it works", kind: "how",
    value: { flow: "A calls B.", parts: [{ name: "Cart::total", file: "src/Cart.php", role: "sums" }] } });
});

test("no How it works row without content", () => {
  for (const howItWorks of [null, undefined, {}, { flow: " ", parts: [] }, "text"]) {
    assert.equal(howOf({ howItWorks }), null);
    assert.ok(!summaryRows({ ...full, howItWorks }).some((r) => r.key === "how"));
  }
  assert.deepEqual(howOf({ howItWorks: { parts: [{ name: "f" }] } }), { flow: "", parts: [{ name: "f", file: "", role: "" }] });
});

test("modifiedFor matches a relative file to the end of a modified path", () => {
  const mod = [{ path: "/p/app/src/Cart.php" }, { path: "/p/app/Cart.php" }];
  assert.equal(modifiedFor("src/Cart.php", mod), mod[0]);
  assert.equal(modifiedFor("./Cart.php", mod), mod[1]);
  assert.equal(modifiedFor("/p/app/Cart.php", mod), mod[1]);
  assert.equal(modifiedFor("art.php", mod), null);
  assert.equal(modifiedFor("", mod), null);
  assert.equal(modifiedFor("x.php", null), null);
});

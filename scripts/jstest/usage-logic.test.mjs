import { test } from "node:test";
import assert from "node:assert/strict";
import { resetText, switchChoices, usageLine } from "../../internal/web/static/js/usage-logic.js";

const now = new Date(2026, 11, 21, 14, 0);
const at = (d, h, m) => new Date(2026, 11, d, h, m).toISOString();

test("resetText: today, tomorrow, later", () => {
  assert.equal(resetText(at(21, 21, 50), now), "at 21:50");
  assert.equal(resetText(at(22, 1, 40), now), "tomorrow at 01:40");
  assert.equal(resetText(at(26, 9, 0), now), "on Sat 26 Dec at 09:00");
  assert.equal(resetText(null, now), "");
});

test("switchChoices: working accounts first, used ones marked", () => {
  const u = { switchTo: [{ id: 2, name: "Spare", until: at(21, 23, 0) }, { id: 0, name: "Default" }] };
  assert.deepEqual(switchChoices(u, now).map((c) => [c.name, c.used]), [["Default", false], ["Spare", true]]);
  // a limit already past counts as working
  assert.equal(switchChoices({ switchTo: [{ id: 2, name: "Spare", until: at(21, 9, 0) }] }, now)[0].used, false);
});

test("usageLine: paused by the limit, moved, nothing", () => {
  assert.equal(usageLine(null), null);
  const limit = usageLine({ waiting: true, accountName: "Default", until: at(21, 21, 50) }, now);
  assert.equal(limit.kind, "limit");
  assert.match(limit.text, /usage limit on Default · resets at 21:50/);
  const moved = usageLine({ waiting: false, accountName: "Work", home: { id: 0, name: "Default", until: at(21, 21, 50) } }, now);
  assert.equal(moved.kind, "moved");
  assert.match(moved.text, /^On Work while Default is used up · back on Default by itself at 21:50$/);
  assert.equal(moved.back, null); // Default still used up: no Switch back
  const free = usageLine({ waiting: false, accountName: "Work", home: { id: 0, name: "Default" } }, now);
  assert.equal(free.back, 0);
});

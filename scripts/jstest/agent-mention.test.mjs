// Tests for the agent-name detection. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { mentionRegex, splitMentions, projectMentions } from "../../internal/web/static/js/agent-mention-logic.js";

const split = (text, names) => splitMentions(text, mentionRegex(names));

test("no names = the text as is", () => {
  assert.equal(mentionRegex([]), null);
  assert.deepEqual(split("Atlas did it", []), ["Atlas did it"]);
  assert.deepEqual(split("", ["Atlas"]), []);
});
test("whole words only", () => {
  assert.deepEqual(split("Atlas asked Atlassian, Atlas2 and Atlas.", ["Atlas"]),
    [{ agent: "Atlas" }, " asked Atlassian, Atlas2 and ", { agent: "Atlas" }, "."]);
});
test("case-sensitive", () => assert.deepEqual(split("atlas and Atlas", ["Atlas"]), ["atlas and ", { agent: "Atlas" }]));
test("longest name first, punctuation in names", () => {
  assert.deepEqual(split("Ana Maria told Ana; Get over here! agreed", ["Ana", "Ana Maria", "Get over here!"]),
    [{ agent: "Ana Maria" }, " told ", { agent: "Ana" }, "; ", { agent: "Get over here!" }, " agreed"]);
});
test("diacritics are letters", () => assert.deepEqual(split("Ștefan Ana", ["Ana", "Ște"]), ["Ștefan ", { agent: "Ana" }]));
test("You and one-letter names are skipped", () => {
  assert.equal(mentionRegex(["You", "X", " "]), null);
});

test("projectMentions: names to ids, the current project and short names left out", () => {
  const pm = projectMentions([{ id: 1, name: "Storefront" }, { id: 2, name: "Billing Service" }, { id: 3, name: "UI" }, { id: 4, name: "Billing" }], 1);
  assert.deepEqual([...pm.byName.entries()], [["Billing Service", 2], ["Billing", 4]]);
  const parts = splitMentions("Ask Billing Service, not Storefront or billing.", pm.re);
  assert.deepEqual(parts, ["Ask ", { agent: "Billing Service" }, ", not Storefront or billing."]);
  assert.equal(projectMentions([{ id: 1, name: "Storefront" }], 1), null);
  assert.equal(projectMentions(null), null);
});

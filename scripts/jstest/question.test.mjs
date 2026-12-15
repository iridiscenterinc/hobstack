// Tests for question-logic.js. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { structureQuestion } from "../../internal/web/static/js/question-logic.js";

test("numbered steps become a list, separated from the text around them", () => {
  const got = structureQuestion("Endpoints in routes/ooh.php:\n(1) POST users\n(2) GET permissions\nThe UI shows Read.");
  assert.equal(got, "Endpoints in routes/ooh.php:\n\n1. POST users\n2. GET permissions\n\nThe UI shows Read.");
});

test("short labels become bold and open a paragraph", () => {
  const got = structureQuestion("Context here.\nWhat I don't know: who calls it.\nOption A: only users.*\nOption B: users.* or IT");
  assert.equal(got, "Context here.\n\n**What I don't know:** who calls it.\n\n**Option A:** only users.*\n\n**Option B:** users.* or IT");
  assert.equal(structureQuestion("Options:"), "**Options:**");
});

test("no label on paths, URLs, long sentences or list items", () => {
  for (const s of [
    "See https://x.io: it fails",
    "routes/ooh.php: the file",
    "The endpoints would all live in the routes file, with the prefix: x",
    "- Note: a list item",
    "T-9: the task",
  ]) assert.ok(!structureQuestion(s).includes("**"), s);
});

test("markdown and code blocks stay as they are", () => {
  const md = "**Already:** bold\n\n- a\n- b";
  assert.equal(structureQuestion(md), md);
  const code = "```\nKey: value\n(1) x\n```";
  assert.equal(structureQuestion(code), code);
});

test("an indented line stays the list item's continuation", () => {
  assert.equal(structureQuestion("1. a\n   more of a\n2. b"), "1. a\n   more of a\n2. b");
});

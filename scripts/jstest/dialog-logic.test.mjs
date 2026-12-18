// Tests for the confirmation dialog's text split. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { splitConfirm } from "../../internal/web/static/js/dialog-logic.js";

test("the first question becomes the title", () => {
  assert.deepEqual(splitConfirm("Start a new chat with Foreman? Foreman starts a fresh session. Earlier messages stay saved."),
    { title: "Start a new chat with Foreman?", body: "Foreman starts a fresh session. Earlier messages stay saved." });
});

test("a lone question has no body", () => {
  assert.deepEqual(splitConfirm("Delete file a.png?"), { title: "Delete file a.png?", body: "" });
});

test("no question: everything is the title", () => {
  assert.deepEqual(splitConfirm("Runs this command: ls"), { title: "Runs this command: ls", body: "" });
});

test("a ? inside a word or path does not split", () => {
  assert.deepEqual(splitConfirm("Open a.php?x=1 now? Sure."), { title: "Open a.php?x=1 now?", body: "Sure." });
});

test("empty input", () => {
  assert.deepEqual(splitConfirm(undefined), { title: "", body: "" });
});

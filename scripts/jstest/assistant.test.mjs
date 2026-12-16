// Tests for the assistant routing rules. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { looksLikeSentence, pageContext, ASK_WORDS } from "../../internal/web/static/js/assistant-logic.js";

test("looksLikeSentence", () => {
  for (const s of ["how do I add a hook", "unde schimb contul?", "instalează mcp-ul gitea pe SelfAWB", "what?"]) assert.equal(looksLikeSentence(s), true, s);
  for (const s of ["SelfAWB API tests", "Fix login page", "T-9", "", "add hook now", "my API is slow today"]) assert.equal(looksLikeSentence(s), false, s);
  assert.ok(ASK_WORDS.has("poti") && ASK_WORDS.has("sterge"));
});

test("pageContext", () => {
  assert.deepEqual(pageContext("#/p/3/tasks?task=9", { project: { id: 3, name: "Atlas" }, task: { id: 90, number: 9 } }),
    { route: "#/p/3/tasks?task=9", projectId: 3, projectName: "Atlas", taskRef: "T-9", agentName: "", itemName: "", section: "tasks" });
  assert.equal(pageContext("#/p/3/tasks/9", { task: { ref: "T-9" } }).taskRef, "T-9");
  assert.equal(pageContext("#/p/3/team/7", { agent: { name: "Rex" } }).agentName, "Rex");
  assert.equal(pageContext("#/p/3/edit?tab=mcp", {}).section, "settings/mcp");
  assert.deepEqual(pageContext("#/library/item/5", { item: { name: "gitea" } }),
    { route: "#/library/item/5", projectId: 0, projectName: "", taskRef: "", agentName: "", itemName: "gitea", section: "library/item" });
  assert.equal(pageContext("#/settings/updates", {}).section, "settings/updates");
  assert.equal(pageContext("#/", {}).section, "projects");
  assert.equal(pageContext("", undefined).route, "#/");
});

test("pageContext: old agent link and mod tab", () => {
  const a = pageContext("#/p/3/agent/7", { agent: { name: "Rex" } });
  assert.equal(a.section, "team");
  assert.equal(a.agentName, "Rex");
  assert.equal(pageContext("#/p/3/mod/hello.abc", {}).section, "mod");
});

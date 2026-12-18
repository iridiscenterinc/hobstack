// Tests for the "waiting on linked projects" card texts. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { waitingLine, waitingTag } from "../../internal/web/static/js/waiting-logic.js";

const pending = { requestId: 3, ref: "W-3", projectId: 9, projectName: "Backend", status: "pending", taskId: null, taskRef: "", taskStatus: "", agentName: "" };
const approved = { requestId: 4, ref: "W-4", projectId: 7, projectName: "Billing", status: "approved", taskId: 55, taskRef: "T-12", taskStatus: "in_progress", agentName: "Lead" };

test("the line names each project once", () => {
  assert.equal(waitingLine([]), "");
  assert.equal(waitingLine(undefined), "");
  assert.equal(waitingLine([pending, approved, { ...pending, requestId: 5 }]), "Waiting on Backend, Billing");
});

test("a pending request waits for approval there and links to that board", () => {
  const t = waitingTag(pending);
  assert.equal(t.text, "⇢ Backend · approval");
  assert.equal(t.href, "#/p/9");
  assert.ok(t.pending);
  assert.match(t.title, /^W-3: waiting for the user's approval in Backend\./);
});

test("an approved request links to its task there", () => {
  const t = waitingTag(approved);
  assert.equal(t.text, "⇢ Billing · T-12");
  assert.equal(t.href, "#/p/7/tasks/55");
  assert.equal(t.title, "W-4: T-12 in Billing, with Lead (In progress). This task continues when it is delivered.");
});

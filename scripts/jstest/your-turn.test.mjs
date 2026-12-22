// Tests for the "your turn" band on board cards. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { yourTurn, yoursFirst, inNeeds } from "../../internal/web/static/js/your-turn-logic.js";

const t = (o = {}) => ({ id: 7, status: "review", ...o });

test("nothing waits on the user", () => {
  assert.equal(yourTurn(t({ status: "in_progress" }), {}), null);
  assert.equal(yourTurn(t(), { userDecides: [8] }, "Mara"), null);
  assert.equal(yourTurn(null, {}), null);
});

test("each kind, most urgent first", () => {
  const p = {
    agents: [{ id: 3, name: "Kai" }],
    questions: [{ taskId: 7, agentId: 3, status: "open" }, { taskId: 7, agentId: 4, status: "answered" }],
    access: [{ taskId: 7 }, { taskId: 7 }],
    userDecides: [7],
    fillIns: [{ taskId: 7, open: 3 }],
  };
  assert.deepEqual(yourTurn(t(), p), { kind: "question", text: "Kai asks you" });
  delete p.questions;
  assert.deepEqual(yourTurn(t(), p), { kind: "access", text: "Approve 2 requests" });
  p.access = [];
  assert.deepEqual(yourTurn(t(), p), { kind: "decide", text: "Your call: accept or send back" });
  p.userDecides = [];
  assert.deepEqual(yourTurn(t(), p), { kind: "fill", text: "3 steps left for you" });
  assert.deepEqual(yourTurn(t(), { fillIns: [{ taskId: 7, open: 1 }] }), { kind: "fill", text: "A step left for you" });
  assert.deepEqual(yourTurn(t(), {}, "you"), { kind: "review", text: "Waiting for your review" });
});

test("an answered question does not count", () => {
  assert.equal(yourTurn(t({ status: "in_progress" }), { questions: [{ taskId: 7, status: "answered" }] }), null);
  assert.deepEqual(yourTurn(t({ status: "in_progress" }), { questions: [{ taskId: 7, status: "open" }] }), { kind: "question", text: "A question for you" });
});

test("a done task never asks", () => {
  assert.equal(yourTurn(t({ status: "done" }), { fillIns: [{ taskId: 7, open: 1 }] }), null);
});

test("yours first, the rest keep their order", () => {
  const gs = [1, 2, 3, 4, 5].map((n) => ({ n }));
  assert.deepEqual(yoursFirst(gs, (g) => g.n === 2 || g.n === 5).map((g) => g.n), [2, 5, 1, 3, 4]);
});

test("what moves the card into Needs you", () => {
  assert.equal(inNeeds(null), false);
  assert.equal(inNeeds({ kind: "access" }), false);
  for (const kind of ["question", "decide", "fill", "review"]) assert.equal(inNeeds({ kind }), true, kind);
});

test("a blocked command the task needs names it on the band", () => {
  const p = { access: [{ taskId: 7, kind: "ask", prefix: "make" }, { taskId: 7, kind: "blocked", prefix: "docker" }] };
  assert.deepEqual(yourTurn({ id: 7, status: "in_progress" }, p), { kind: "access", text: 'Needs "docker" · blocked' });
});

// your-turn-logic.js: what a task on the board waits for from the user, if anything. The card draws it as a band at its
// top (workspace.js taskCard) and the board puts these cards first in their column. Pure, tested
// (scripts/jstest/your-turn.test.mjs).

// yourTurn(t, project, reviewer): {kind, text} or null. reviewer = who a task in Review waits on ("you" = the user).
// The order is the order of urgency: an agent's question first (its run is waiting), then a command to approve,
// the decision on a report, the steps left to fill in, and a review that waits on the user.
export function yourTurn(t, project, reviewer) {
  if (!t || t.status === "done" || t.status === "archived") return null;
  const p = project || {};
  const q = (p.questions || []).find((x) => x.taskId === t.id && (x.status || "open") === "open");
  const asker = q && (p.agents || []).find((a) => a.id === q.agentId);
  if (q) return { kind: "question", text: asker ? `${asker.name} asks you` : "A question for you" };
  const access = (p.access || []).filter((a) => a.taskId === t.id);
  // a need_command card: the task cannot go on until the user lifts the block (or keeps it)
  const need = access.find((a) => a.kind === "blocked");
  if (need) return { kind: "access", text: `Needs "${need.prefix}" · blocked` };
  if (access.length) return { kind: "access", text: access.length === 1 ? "Approve a request" : `Approve ${access.length} requests` };
  if (t.status === "review" && (p.userDecides || []).includes(t.id)) return { kind: "decide", text: "Your call: accept or send back" };
  const fill = (p.fillIns || []).find((f) => f.taskId === t.id);
  if (fill) {
    const n = fill.open || 0;
    return { kind: "fill", text: n > 1 ? `${n} steps left for you` : "A step left for you" };
  }
  if (t.status === "review" && reviewer === "you") return { kind: "review", text: "Waiting for your review" };
  return null;
}

// inNeeds: the task's card moves from its column into Needs you, because the task window has all it takes to act:
// the question box, Accept / Send back with the decisions, the steps to tick. An access request stays a card in
// Needs you (its Allow / Block buttons are there) and the task keeps its band in its own column.
export function inNeeds(turn) {
  return !!turn && turn.kind !== "access";
}

// yoursFirst: a stable sort that puts the groups whose card waits on the user first, keeping the order otherwise.
export function yoursFirst(groups, isYours) {
  return groups.map((g, i) => [g, isYours(g) ? 0 : 1, i]).sort((a, b) => a[1] - b[1] || a[2] - b[2]).map((x) => x[0]);
}

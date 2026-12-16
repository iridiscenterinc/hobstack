// Tests for the pure part of the Brainstorm debate page. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import {
  selectionSummary, consensusCounts, topicBadge, nestReactions, toneLabel, roundPill, verdictSteps,
  mentionPrefill, segments, selectedFragments, verdictGate, moreGate, topicSlug, memoryDraft, taskDraft, clip, cardState,
  signoffRows, signCount, tasksOn, acceptLabel, acceptedText, verdictMemoryDraft, sourceName, readTotals,
} from "../../internal/web/static/js/brainstorm-logic.js";

// a debate: round 1 asks (Atlas, Lens), round 2 reacts, a dispute decided on round 2
const ans = (id, roundId, agentId, agentName, frags, extra = {}) => ({
  id, roundId, agentId, agentName, kind: "answer", status: "done", superseded: false, data: {},
  fragments: frags.map(([fid, label, selected]) => ({ id: fid, cardId: id, label, text: label + " text", selected: !!selected })),
  ...extra,
});
const react = (id, roundId, agentId, agentName, items, extra = {}) => ({
  id, roundId, agentId, agentName, kind: "reaction", status: "done", superseded: false, fragments: [], data: { items }, ...extra,
});
const debate = () => ({
  topic: { id: 4, projectId: 1, name: "Permissions", autoRounds: 3, status: "open", participants: [1, 2] },
  rounds: [
    { id: 10, kind: "ask", auto: true, text: "Is the structure right?" },
    { id: 11, kind: "react", auto: true, text: "" },
  ],
  cards: [
    ans(100, 10, 2, "Lens", [[1, "Fixed matrix", true], [2, "Route test"]]),
    ans(101, 10, 1, "Atlas", [[3, "Base stays"], [4, "Read on create", true]]),
    react(102, 11, 2, "Lens", [{ to: 1, tone: "dispute", text: "No" }]),
    react(103, 11, 1, "Atlas", [{ to: 2, tone: "partial", text: "Ok, partly" }]),
  ],
  moderations: [
    { id: 7, roundId: 10, status: "done", headline: "h1", points: [{ kind: "common" }], dispute: null, choice: null, stale: false },
    { id: 8, roundId: 11, status: "done", headline: "h2",
      points: [{ kind: "common" }, { kind: "common" }, { kind: "single" }, { kind: "disputed" }],
      dispute: { question: "Which?", options: [{ agent: 1, title: "Atlas's way", text: "a" }, { agent: 2, title: "Lens's way", text: "b" }] },
      choice: 1, stale: false },
  ],
  verdict: null,
  agentsOrder: [1, 2],
});

test("selectionSummary lowercases the first letter of each label", () => {
  assert.equal(selectionSummary([{ label: "Fixed matrix" }, { label: "Read on create" }]), "Going forward with: fixed matrix; read on create.");
  assert.equal(selectionSummary([]), "");
  assert.equal(selectionSummary(null), "");
  assert.equal(selectionSummary([{ label: "" }, { label: "X" }]), "Going forward with: x.");
});

test("consensusCounts counts the points by kind", () => {
  assert.deepEqual(consensusCounts(debate().moderations[1]), { common: 2, single: 1, disputed: 1 });
  assert.deepEqual(consensusCounts(null), { common: 0, single: 0, disputed: 0 });
  assert.deepEqual(consensusCounts({ points: null }), { common: 0, single: 0, disputed: 0 });
});

test("topicBadge follows the topic's facts", () => {
  assert.deepEqual(topicBadge({ status: "decided", openDispute: true }), { kind: "done", text: "decided" });
  assert.deepEqual(topicBadge({ status: "open", openDispute: true, moderated: true }), { kind: "warn", text: "1 to decide" });
  assert.deepEqual(topicBadge({ status: "open", moderated: true, verdict: "done" }), { kind: "ok", text: "verdict ready" });
  assert.deepEqual(topicBadge({ status: "open", moderated: true, verdict: "running" }), { kind: null, text: "" });
  assert.deepEqual(topicBadge({ status: "open", moderated: true, verdict: "failed" }), { kind: "warn", text: "ready for a verdict" });
  assert.deepEqual(topicBadge({ status: "open", moderated: true }), { kind: "warn", text: "ready for a verdict" });
  assert.deepEqual(topicBadge({ status: "open" }), { kind: null, text: "" });
  assert.deepEqual(topicBadge({ archived: true, status: "decided" }), { kind: null, text: "" });
  // an old list item without the facts
  assert.deepEqual(topicBadge({ name: "old" }), { kind: null, text: "" });
  assert.deepEqual(topicBadge(null), { kind: null, text: "" });
});

test("nestReactions indents an answer to the author of an earlier reaction", () => {
  const v = debate();
  const rows = nestReactions(v.cards.filter((c) => c.roundId === 11));
  assert.deepEqual(rows.map((r) => [r.card.id, r.item.to, r.nested]), [[102, 1, false], [103, 2, true]]);
  // several items: one row each; a card not done gives one row with no item
  const more = nestReactions([
    react(1, 11, 1, "Atlas", [{ to: 2, tone: "agree", text: "a" }, { to: 3, tone: "dispute", text: "b" }]),
    react(2, 11, 3, "Forge", [{ to: 1, tone: "agree", text: "c" }]),
    { id: 3, agentId: 2, kind: "reaction", status: "running", data: {} },
    react(4, 11, 2, "Lens", [{ to: 3, tone: "agree", text: "d" }]),
  ]);
  assert.deepEqual(more.map((r) => [r.card.id, r.item?.text ?? null, r.nested]),
    [[1, "a", false], [1, "b", false], [2, "c", true], [3, null, false], [4, "d", true]]);
  assert.deepEqual(nestReactions([]), []);
  assert.deepEqual(nestReactions([{ id: 9, kind: "reaction", status: "done", data: null }]), [{ card: { id: 9, kind: "reaction", status: "done", data: null }, item: null, nested: false }]);
});

test("toneLabel names the tone and the agent", () => {
  assert.equal(toneLabel("dispute", "Atlas"), "disputes Atlas");
  assert.equal(toneLabel("partial", "Atlas"), "partly agrees with Atlas");
  assert.equal(toneLabel("agree", "Atlas"), "agrees with Atlas");
  assert.equal(toneLabel("agree", ""), "agrees");
});

test("roundPill: the round, the limit and the phase", () => {
  assert.equal(roundPill(debate()), "Round 2 of 3: reactions");
  const one = debate();
  one.rounds = one.rounds.slice(0, 1);
  assert.equal(roundPill(one), "Round 1 of 3: answers");
  // more rounds than the limit (user rounds, One more round)
  const many = debate();
  many.rounds.push({ id: 12, kind: "ask" }, { id: 13, kind: "react" });
  assert.equal(roundPill(many), "Round 4 of 4: reactions");
  // a verdict in the latest round
  const v = debate();
  v.verdict = { id: 1, cardId: 200 };
  v.cards.push({ id: 200, roundId: 11, kind: "verdict", status: "running" });
  assert.equal(roundPill(v), "Round 2 of 3: verdict");
  assert.equal(roundPill({ topic: { autoRounds: 3 }, rounds: [], cards: [] }), "");
  // an old topic: no automatic rounds
  assert.equal(roundPill({ topic: { autoRounds: 0 }, rounds: [{ id: 1 }, { id: 2 }], cards: [] }), "Round 2 of 2: answers");
});

test("verdictSteps: the way to the verdict", () => {
  const steps = verdictSteps(debate());
  assert.deepEqual(steps.map((s) => s.label), [
    "Question", "Round 1: 2 answers", "Round 2: reactions", "Your decision: Lens's way", "Your selection: 2 fragments", "Verdict"]);
  assert.deepEqual(steps.map((s) => s.now), [false, false, false, false, false, true]);
  const bare = verdictSteps({ topic: {}, rounds: [{ id: 1, kind: "ask" }], cards: [ans(1, 1, 1, "A", [[1, "x"]])], moderations: [] });
  assert.deepEqual(bare.map((s) => s.label), ["Question", "Round 1: 1 answer", "Verdict"]);
});

test("mentionPrefill puts the agent and the lead-in", () => {
  assert.equal(mentionPrefill({ name: "Atlas" }, "agree"), "@Atlas I agree: ");
  assert.equal(mentionPrefill({ name: "Atlas" }, "dispute"), "@Atlas I disagree: ");
  assert.equal(mentionPrefill({ name: "Atlas" }, "ask"), "@Atlas ");
  assert.equal(mentionPrefill("Atlas"), "@Atlas ");
});

test("segments group an ask round with the reaction rounds after it", () => {
  const v = debate();
  v.cards.push(ans(104, 10, 1, "Atlas", [[9, "old"]], { superseded: true }));
  v.cards.push({ id: 105, roundId: 11, agentId: 1, kind: "verdict", status: "waiting", fragments: [], data: {} });
  v.rounds.push({ id: 12, kind: "ask", text: "Next?" });
  v.cards.push(ans(106, 12, 2, "Lens", [[10, "n"]], { status: "running" }));
  const segs = segments(v);
  assert.equal(segs.length, 2);
  // answers in team order (Atlas first), the superseded one and the verdict left out
  assert.deepEqual(segs[0].answers.map((c) => c.id), [101, 100]);
  assert.deepEqual(segs[0].reacts.map((r) => [r.round.id, r.number, r.cards.map((c) => c.id)]), [[11, 2, [102, 103]]]);
  assert.equal(segs[0].moderation.id, 8);
  assert.equal(segs[0].number, 1);
  assert.equal(segs[1].ask.id, 12);
  assert.equal(segs[1].moderation, null);
  assert.equal(segs[1].last, true);
  assert.equal(segs[0].last, false);
  // an old topic: rounds without a kind are ask rounds
  assert.equal(segments({ rounds: [{ id: 1 }, { id: 2 }], cards: [], moderations: [] }).length, 2);
  assert.deepEqual(segments({ rounds: [], cards: [] }), []);
});

test("selectedFragments: the ticked fragments of the live answers, with authors", () => {
  const v = debate();
  v.cards.push(ans(104, 10, 1, "Atlas", [[9, "old", true]], { superseded: true }));
  const sel = selectedFragments(v);
  assert.deepEqual(sel.map((f) => [f.id, f.agentName, f.label]), [[4, "Atlas", "Read on create"], [1, "Lens", "Fixed matrix"]]);
  assert.deepEqual(selectedFragments({ cards: [] }), []);
});

test("verdictGate tells why the verdict cannot be asked yet", () => {
  assert.deepEqual(verdictGate(debate()), { ok: true, why: "" });
  const open = debate();
  open.moderations[1].choice = null;
  assert.equal(verdictGate(open).ok, false);
  assert.match(verdictGate(open).why, /You decide/);
  const busy = debate();
  busy.cards[0].status = "running";
  assert.match(verdictGate(busy).why, /answer/);
  const reading = debate();
  reading.moderations[1].status = "running";
  assert.match(verdictGate(reading).why, /consensus/);
  const none = debate();
  none.moderations = []; // an old topic: no moderation, the verdict can still be asked (as the server)
  assert.equal(verdictGate(none).ok, true);
  const writing = debate();
  writing.verdict = { id: 3, cardId: 300, acceptedAt: null };
  writing.cards.push({ id: 300, roundId: 11, kind: "verdict", status: "running" });
  assert.match(verdictGate(writing).why, /being written/);
  assert.equal(verdictGate({ topic: { archived: true }, rounds: [], cards: [], moderations: [] }).ok, false);
});

test("moreGate: One more round only after the latest round was read (as the server)", () => {
  assert.deepEqual(moreGate(debate()), { ok: true, why: "" });
  const busy = debate();
  busy.cards[2].status = "waiting"; // a reaction still on its way
  assert.equal(moreGate(busy).ok, false);
  assert.match(moreGate(busy).why, /answered/);
  const reading = debate();
  reading.moderations[1].status = "running";
  assert.match(moreGate(reading).why, /moderator/);
  const waitingMod = debate();
  waitingMod.moderations[1].status = "waiting";
  assert.equal(moreGate(waitingMod).ok, false);
  // a new reaction round just added: its cards wait, the old reading is done
  const stacked = debate();
  stacked.rounds.push({ id: 12, kind: "react", auto: false, text: "" });
  stacked.cards.push(react(104, 12, 1, "Atlas", [], { status: "waiting" }));
  assert.equal(moreGate(stacked).ok, false);
  // the verdict and its sign-offs being written do not hold it back
  const signing = debate();
  signing.verdict = { id: 3, cardId: 300, acceptedAt: null };
  signing.cards.push({ id: 300, roundId: 11, kind: "verdict", status: "done", verdictId: 3 });
  signing.cards.push({ id: 301, roundId: 11, kind: "signoff", status: "running", verdictId: 3 });
  assert.equal(moreGate(signing).ok, true);
  // a superseded answer does not count
  const replaced = debate();
  replaced.cards.push(ans(105, 10, 1, "Atlas", [], { status: "running", superseded: true }));
  assert.equal(moreGate(replaced).ok, true);
  assert.equal(moreGate({ topic: { archived: true }, rounds: [], cards: [], moderations: [] }).ok, false);
});

test("topicSlug and the memory draft", () => {
  assert.equal(topicSlug({ id: 4, name: "Permisiuni și Roluri!" }), "permisiuni-si-roluri");
  assert.equal(topicSlug({ id: 4, name: "???" }), "topic-4");
  assert.equal(topicSlug({ id: 4, name: "x".repeat(80) }).length, 51);
  const d = memoryDraft({ id: 4, name: "Permissions" }, [
    { label: "Fixed matrix", text: "7 x 3", agentName: "Lens" }, { label: "Read on create", text: "auto", agentName: "Atlas" }]);
  assert.equal(d.key, "decision.permissions");
  assert.equal(d.summary, "Going forward with: fixed matrix; read on create.");
  assert.equal(d.body, "- Fixed matrix (Lens): 7 x 3\n- Read on create (Atlas): auto");
  const long = memoryDraft({ id: 1, name: "a" }, Array.from({ length: 30 }, (_, i) => ({ label: "Label number " + i, text: "t", agentName: "A" })));
  assert.ok([...long.summary].length <= 140);
});

test("taskDraft: the topic as title, the fragments with authors as description", () => {
  const d = taskDraft({ id: 4, projectId: 1, name: "Permissions" }, [{ label: "Fixed matrix", text: "7 x 3", agentName: "Lens" }]);
  assert.equal(d.title, "Permissions");
  assert.equal(d.description, "From the brainstorm topic #Permissions (#/p/1/brainstorm/4):\n\n- Fixed matrix (Lens): 7 x 3");
});

test("cardState: the line of a card that is not done", () => {
  assert.equal(cardState({ status: "waiting" }), "Waiting");
  assert.equal(cardState({ status: "waiting", busy: "T-4", priority: true }), "Waiting, busy on T-4 · runs next");
  assert.equal(cardState({ status: "waiting", kind: "reaction" }), "Waiting for its turn");
  assert.equal(cardState({ status: "running" }), "Working…");
  assert.equal(cardState({ status: "failed", error: "boom" }), "boom");
  assert.equal(cardState({ status: "failed" }), "Failed.");
  assert.equal(cardState({ status: "stopped" }), "Stopped.");
  assert.equal(cardState({ status: "skipped" }), "Skipped.");
  assert.equal(cardState({ status: "done" }), "");
});

test("clip cuts with an ellipsis", () => {
  assert.equal(clip("abcdef", 4), "abc…");
  assert.equal(clip("abc", 4), "abc");
  assert.equal(clip(null, 4), "");
});

// a written verdict on the debate: Atlas wrote it, Lens and Atlas signed (Lens with a reserve and a task)
const withVerdict = () => {
  const d = debate();
  d.verdict = {
    id: 30, topicId: 4, authorId: 1, cardId: 200, headline: "The structure stays.",
    decisions: [{ text: "Fixed matrix", sources: [2, 0] }, { text: "Read on create", sources: [1] }],
    excluded: [{ agent: 1, text: "Per-category actions", why: "you rejected it" }],
    tasks: [{ key: "t1", owner: 1, title: "Forbid self-edit", description: "", off: false },
      { key: "t2", owner: 1, title: "Read with create", description: "", off: true }],
    edited: false, editedAt: null, acceptedAt: null, taskIds: [],
  };
  d.cards.push(
    { id: 200, roundId: 11, agentId: 1, agentName: "Atlas", kind: "verdict", status: "done", verdictId: 30, data: {}, fragments: [] },
    { id: 202, roundId: 11, agentId: 2, agentName: "Lens", kind: "signoff", status: "done", verdictId: 30, stance: "reserve",
      text: "I want the route test.", updatedAt: "2026-12-16T10:00:00Z", fragments: [],
      data: { note: "I want the route test.", task: { title: "Route test", description: "d", accepted: false } } },
    { id: 201, roundId: 11, agentId: 1, agentName: "Atlas", kind: "signoff", status: "done", verdictId: 30, stance: "agree",
      text: "", updatedAt: "2026-12-16T10:00:00Z", fragments: [], data: { note: "" } },
    { id: 199, roundId: 11, agentId: 1, agentName: "Atlas", kind: "signoff", status: "done", verdictId: 29, stance: "agree", data: {}, fragments: [] },
  );
  return d;
};

test("signoffRows: the latest verdict's sign-offs in team order", () => {
  const rows = signoffRows(withVerdict());
  assert.deepEqual(rows.map((r) => [r.card.id, r.state, r.note, !!r.task, r.accepted, r.beforeEdit]),
    [[201, "agree", "", false, false, false], [202, "reserve", "I want the route test.", true, false, false]]);
  const d = withVerdict();
  d.verdict.edited = true;
  d.verdict.editedAt = "2026-12-16T11:00:00Z";
  d.cards.find((c) => c.id === 201).status = "running";
  const after = signoffRows(d);
  assert.deepEqual(after.map((r) => [r.state, r.beforeEdit]), [["running", false], ["reserve", true]]);
  assert.deepEqual(signoffRows(debate()), []);
});

test("signCount: every done sign-off signs, agree or reserve (the proposed task is optional)", () => {
  const d = withVerdict();
  assert.deepEqual(signCount(d), { signed: 2, total: 2 }); // the reserve's task is not added yet: it still signs
  const lens = d.cards.find((c) => c.id === 202);
  lens.data = { note: "A reserve with no task." };
  assert.deepEqual(signCount(d), { signed: 2, total: 2 });
  d.cards.find((c) => c.id === 201).status = "running";
  lens.status = "failed";
  assert.deepEqual(signCount(d), { signed: 0, total: 2 });
  assert.deepEqual(signCount(debate()), { signed: 0, total: 0 });
});

test("tasksOn / acceptLabel / acceptedText", () => {
  const v = withVerdict().verdict;
  assert.equal(tasksOn(v), 1);
  assert.equal(tasksOn(null), 0);
  assert.equal(acceptLabel(0), "Accept the verdict");
  assert.equal(acceptLabel(1), "Accept the verdict and create 1 task");
  assert.equal(acceptLabel(3), "Accept the verdict and create 3 tasks");
  assert.equal(acceptedText(0), "Verdict accepted. The topic is marked decided.");
  assert.equal(acceptedText(1), "Verdict accepted. 1 task added to Queued. The topic is marked decided.");
  assert.equal(acceptedText(2), "Verdict accepted. 2 tasks added to Queued. The topic is marked decided.");
});

test("sourceName: 0 is the user", () => {
  const names = { 1: "Atlas" };
  assert.equal(sourceName(0, (id) => names[id]), "You");
  assert.equal(sourceName(1, (id) => names[id]), "Atlas");
});

test("verdictMemoryDraft: the headline and the numbered decisions", () => {
  const d = withVerdict();
  const m = verdictMemoryDraft(d.topic, d.verdict);
  assert.equal(m.key, "decision.permissions");
  assert.equal(m.summary, "The structure stays.");
  assert.equal(m.body, "The structure stays.\n\n1. Fixed matrix\n2. Read on create");
  const long = verdictMemoryDraft(d.topic, { ...d.verdict, headline: "x".repeat(200) });
  assert.equal([...long.summary].length, 140);
});

test("readTotals: this answer's selected fragments and the whole selection", () => {
  const d = debate();
  const lens = d.cards[0];
  assert.deepEqual(readTotals(lens, d), { on: 1, of: 2, total: 2 });
  const old = { ...lens, fragments: [{ id: 0, label: "Answer", text: "t", selected: false }] };
  assert.deepEqual(readTotals(old, d), { on: 0, of: 0, total: 2 });
});

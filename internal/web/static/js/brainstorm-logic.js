// brainstorm-logic.js: the pure part of the Brainstorm debate page (brainstorm.js), tested in
// scripts/jstest/brainstorm-logic.test.mjs. No DOM here.
//
// "view" is GET /api/brainstorm/{id}: { topic, files, rounds, cards, moderations, verdict, agentsOrder }.
// Cards come flat (every round, superseded and verdict / sign-off cards included); old cards are answers.

const ACTIVE = new Set(["waiting", "running"]);

// clip: at most n characters, the last one an ellipsis when cut
export function clip(s, n) {
  const chars = [...String(s ?? "")];
  return chars.length <= n ? chars.join("") : chars.slice(0, n - 1).join("") + "…";
}

const lowerFirst = (s) => (s ? s.charAt(0).toLowerCase() + s.slice(1) : "");

// cardState: the line of a card that is not done ("" when done). Reactions wait for their turn (one at a time).
export function cardState(c) {
  switch (c?.status) {
    case "waiting":
      if (c.kind === "reaction") return "Waiting for its turn" + (c.priority ? " · runs next" : "");
      return (c.busy ? `Waiting, busy on ${c.busy}` : "Waiting") + (c.priority ? " · runs next" : "");
    case "running": return "Working…";
    case "stopped": return c.error || "Stopped.";
    case "failed": return c.error || "Failed.";
    case "skipped": return c.error || "Skipped.";
  }
  return "";
}

// selectionSummary:"Going forward with: a; b." from the selected fragments' labels ("" without any)
export function selectionSummary(frags) {
  const labels = (frags || []).map((f) => lowerFirst(String(f?.label || "").trim())).filter(Boolean);
  return labels.length ? `Going forward with: ${labels.join("; ")}.` : "";
}

// consensusCounts: the moderation's points by kind
export function consensusCounts(m) {
  const out = { common: 0, single: 0, disputed: 0 };
  for (const p of m?.points || []) if (p && p.kind in out) out[p.kind]++;
  return out;
}

// topicBadge: the badge of a topic in the list, from the list's facts (status, openDispute, moderated, verdict)
export function topicBadge(t) {
  const none = { kind: null, text: "" };
  if (!t || t.archived) return none;
  if (t.status === "decided") return { kind: "done", text: "decided" };
  if (t.openDispute) return { kind: "warn", text: "1 to decide" };
  if (t.verdict === "done") return { kind: "ok", text: "verdict ready" };
  if (ACTIVE.has(t.verdict)) return none; // the verdict is being written
  if (t.moderated) return { kind: "warn", text: "ready for a verdict" };
  return none;
}

// nestReactions: the rows of a reaction round, one per item (a card that is not done gives one row with no item).
// A row is nested when it answers the author of an earlier reaction card of the same round.
export function nestReactions(cards) {
  const rows = [];
  const earlier = new Set(); // the authors of the reactions above
  for (const card of cards || []) {
    const items = card?.status === "done" ? card.data?.items || [] : [];
    if (!items.length) rows.push({ card, item: null, nested: false });
    for (const item of items) rows.push({ card, item, nested: earlier.has(item.to) });
    if (card?.agentId != null) earlier.add(card.agentId);
  }
  return rows;
}

// toneLabel: the pill of a reaction ("disputes Atlas", "partly agrees with Atlas", "agrees with Atlas")
export function toneLabel(tone, toName) {
  const to = toName ? " " + toName : "";
  if (tone === "dispute") return "disputes" + to;
  if (tone === "partial") return "partly agrees" + (to ? " with" + to : "");
  return "agrees" + (to ? " with" + to : "");
}

const roundKind = (r) => r?.kind || "ask";
const isVerdictCard = (c) => c?.kind === "verdict" || c?.kind === "signoff";
// liveCards: the cards drawn in the thread (no superseded answers, no verdict / sign-off cards)
const liveCards = (view) => (view?.cards || []).filter((c) => !c.superseded && !isVerdictCard(c));

// verdictCard: the latest verdict's card (null without a verdict)
export function verdictCard(view) {
  const v = view?.verdict;
  return v ? (view.cards || []).find((c) => c.id === v.cardId) || null : null;
}

// roundPill: "Round 2 of 3: reactions" ("" before the first round). The limit is the topic's automatic rounds,
// or the number of rounds when there are more (user rounds, One more round, old topics).
export function roundPill(view) {
  const rounds = view?.rounds || [];
  if (!rounds.length) return "";
  const n = rounds.length;
  const last = rounds[n - 1];
  const m = Math.max(view.topic?.autoRounds || 0, n);
  const vc = verdictCard(view);
  const phase = vc && vc.roundId === last.id ? "verdict" : roundKind(last) === "react" ? "reactions" : "answers";
  return `Round ${n} of ${m}: ${phase}`;
}

const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

// selectedFragments: the ticked fragments of the live answers, with { agentId, agentName, cardId }; in thread order
export function selectedFragments(view) {
  const out = [];
  for (const seg of segments(view)) {
    for (const c of seg.answers) {
      for (const f of c.fragments || []) {
        if (f.selected && f.id) out.push({ ...f, cardId: c.id, agentId: c.agentId, agentName: c.agentName });
      }
    }
  }
  return out;
}

// latestDecision: the option the user picked on the latest moderation that has a choice (null without one)
function latestDecision(view) {
  const mods = view?.moderations || [];
  for (let i = mods.length - 1; i >= 0; i--) {
    const m = mods[i];
    if (m.dispute && m.choice != null) return m.dispute.options?.[m.choice] || null;
  }
  return null;
}

// verdictSteps: the line "Question · Round 1: N answers · Round 2: reactions · Your decision · Your selection · Verdict"
export function verdictSteps(view) {
  const steps = [{ label: "Question", now: false }];
  const cards = liveCards(view);
  (view?.rounds || []).forEach((r, i) => {
    if (roundKind(r) === "react") {
      steps.push({ label: `Round ${i + 1}: reactions`, now: false });
    } else {
      const n = cards.filter((c) => c.roundId === r.id && c.kind !== "reaction" && c.status === "done").length;
      steps.push({ label: `Round ${i + 1}: ${plural(n, "answer", "answers")}`, now: false });
    }
  });
  const choice = latestDecision(view);
  if (choice) steps.push({ label: `Your decision: ${choice.title}`, now: false });
  const sel = selectedFragments(view).length;
  if (sel) steps.push({ label: `Your selection: ${plural(sel, "fragment", "fragments")}`, now: false });
  steps.push({ label: "Verdict", now: true });
  return steps;
}

// mentionPrefill: the composer's text for the Agree / Dispute / Ask buttons
export function mentionPrefill(agent, kind) {
  const name = typeof agent === "string" ? agent : agent?.name || "";
  const lead = kind === "agree" ? "I agree: " : kind === "dispute" ? "I disagree: " : "";
  return `@${name} ${lead}`;
}

// segments: the thread as ask rounds, each with its answers (team order), the reaction rounds after it and the
// latest moderation of those rounds.
// -> [{ ask, number, answers, reacts: [{ round, number, cards }], moderation, last }]
export function segments(view) {
  const rounds = view?.rounds || [];
  const cards = liveCards(view);
  const order = view?.agentsOrder || [];
  const rank = (id) => { const i = order.indexOf(id); return i < 0 ? order.length : i; };
  const modOf = new Map((view?.moderations || []).map((m) => [m.roundId, m]));
  const segs = [];
  rounds.forEach((r, i) => {
    const own = cards.filter((c) => c.roundId === r.id);
    if (roundKind(r) === "react" && segs.length) {
      segs[segs.length - 1].reacts.push({ round: r, number: i + 1, cards: own.sort((a, b) => a.id - b.id) });
    } else {
      segs.push({
        ask: r, number: i + 1, reacts: [], moderation: null, last: false,
        answers: own.sort((a, b) => rank(a.agentId) - rank(b.agentId) || a.id - b.id),
      });
    }
    if (modOf.has(r.id)) segs[segs.length - 1].moderation = modOf.get(r.id);
  });
  if (segs.length) segs[segs.length - 1].last = true;
  return segs;
}

// latestModeration: the newest moderation of the topic (null without one)
export function latestModeration(view) {
  const mods = view?.moderations || [];
  return mods.length ? mods[mods.length - 1] : null;
}

// verdictGate: can the verdict be asked now? The same checks as the server, so the button says why not.
export function verdictGate(view) {
  const no = (why) => ({ ok: false, why });
  if (view?.topic?.archived) return no("The topic is archived.");
  if (!(view?.rounds || []).length) return no("Ask the team a question first.");
  const vc = verdictCard(view);
  if (vc && !view.verdict.acceptedAt && ACTIVE.has(vc.status)) return no("A verdict is already being written.");
  if (liveCards(view).some((c) => ACTIVE.has(c.status))) return no("Wait until every agent has answered.");
  const m = latestModeration(view);
  if (m && ACTIVE.has(m.status)) return no("Wait for the consensus: the moderator is still reading the round.");
  if (m && m.status === "done" && m.dispute && m.choice == null) return no("Pick an option under You decide first, or ask for one more round.");
  return { ok: true, why: "" };
}

// moreGate: can One more round start now? Only once the latest round was read: no answer or reaction on its way
// and the moderator not reading (the server's checks, so repeated clicks do not stack paid rounds). The verdict
// and its sign-offs do not hold it back.
export function moreGate(view) {
  const no = (why) => ({ ok: false, why });
  if (view?.topic?.archived) return no("The topic is archived.");
  if (liveCards(view).some((c) => c.verdictId == null && ACTIVE.has(c.status))) return no("Wait until every agent has answered.");
  const m = latestModeration(view);
  if (m && ACTIVE.has(m.status)) return no("Wait for the consensus: the moderator is still reading the round.");
  return { ok: true, why: "" };
}

// topicSlug: the topic's name for a memory key (lowercase ASCII, dashes, max 51 so "decision.<slug>" fits 60)
export function topicSlug(topic) {
  const s = String(topic?.name || "").normalize("NFD").replace(/\p{M}/gu, "").toLowerCase()
    .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 51).replace(/-+$/, "");
  return s || `topic-${topic?.id ?? 0}`;
}

const fragLines = (frags) => frags.map((f) => `- ${f.label} (${f.agentName || "Agent"}): ${f.text}`).join("\n");

// memoryDraft: Save to Memory from the selection (a rule; the summary max 140, the text max 4000)
export function memoryDraft(topic, frags) {
  return {
    key: `decision.${topicSlug(topic)}`,
    summary: clip(selectionSummary(frags), 140),
    body: clip(fragLines(frags || []), 4000),
  };
}

// taskDraft: the New task form prefilled from the selection
export function taskDraft(topic, frags) {
  return {
    title: topic?.name || "",
    description: `From the brainstorm topic #${topic?.name || ""} (#/p/${topic?.projectId}/brainstorm/${topic?.id}):\n\n${fragLines(frags || [])}`,
  };
}

// ---------- the verdict view ----------

// signoffRows: the sign-offs of the latest verdict, in team order.
// -> [{ card, state ("agree" | "reserve" when done, else the card's status), note, task, accepted, beforeEdit }]
// beforeEdit: signed before the user edited the verdict (nothing runs again; the row says so).
export function signoffRows(view) {
  const v = view?.verdict;
  if (!v) return [];
  const order = view.agentsOrder || [];
  const rank = (id) => { const i = order.indexOf(id); return i < 0 ? order.length : i; };
  const edited = v.editedAt ? Date.parse(v.editedAt) : NaN;
  return (view.cards || [])
    .filter((c) => c.kind === "signoff" && c.verdictId === v.id)
    .sort((a, b) => rank(a.agentId) - rank(b.agentId) || a.id - b.id)
    .map((card) => {
      const done = card.status === "done";
      const task = card.data?.task || null;
      return {
        card,
        state: done ? (card.stance === "reserve" ? "reserve" : "agree") : card.status,
        note: card.data?.note || (done ? card.text || "" : ""),
        task,
        accepted: !!task?.accepted,
        beforeEdit: done && !Number.isNaN(edited) && Date.parse(card.updatedAt) < edited,
      };
    });
}

// signCount: "N / M agents sign". Every done sign-off signs, agree or reserve; a reserve's proposed task is optional
// (adding it to the verdict is an action, not a condition).
export function signCount(view) {
  const rows = signoffRows(view);
  const signed = rows.filter((r) => r.state === "agree" || r.state === "reserve").length;
  return { signed, total: rows.length };
}

// tasksOn: the verdict's ticked tasks (the ones Accept creates)
export function tasksOn(v) {
  return (v?.tasks || []).filter((t) => !t.off).length;
}

export function acceptLabel(n) {
  return n ? `Accept the verdict and create ${plural(n, "task", "tasks")}` : "Accept the verdict";
}

// acceptedText: the banner after Accept
export function acceptedText(n) {
  return `Verdict accepted. ${n ? `${plural(n, "task", "tasks")} added to Queued. ` : ""}The topic is marked decided.`;
}

// sourceName: a decision's source chip; 0 is the user
export function sourceName(id, nameOf) {
  return id === 0 ? "You" : nameOf(id) || "an agent";
}

// verdictMemoryDraft: Save to Memory from the verdict (a rule; the summary max 140, the text max 4000)
export function verdictMemoryDraft(topic, v) {
  const lines = (v?.decisions || []).map((d, i) => `${i + 1}. ${d.text}`);
  return {
    key: `decision.${topicSlug(topic)}`,
    summary: clip(v?.headline || "", 140),
    body: clip([v?.headline || "", lines.join("\n")].filter(Boolean).join("\n\n"), 4000),
  };
}

// readTotals: the Read all footer: this answer's selected fragments (on of of) and the whole selection (total)
export function readTotals(card, view) {
  const frags = (card?.fragments || []).filter((f) => f.id);
  return { on: frags.filter((f) => f.selected).length, of: frags.length, total: selectedFragments(view).length };
}

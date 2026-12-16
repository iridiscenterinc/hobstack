// brainstorm-verdict.js: the verdict view of a Brainstorm topic (#/p/<pid>/brainstorm/<tid>/verdict), as the mockup:
// the steps that led here, the Verdict box (headline, numbered decisions with their sources, "N / M agents sign"),
// Sign-offs (a reserve's task can be added as a separate task), Not now (what was left out), Proposed tasks (toggles),
// and the footer: Accept the verdict and create N tasks / Save to Memory / Edit the verdict / One more round; after
// Accept, the banner with Undo. brainstorm.js owns the state and the requests; this file only builds the DOM.
import { el } from "./ui.js";
import {
  verdictSteps, verdictCard, signoffRows, signCount, tasksOn, acceptLabel, acceptedText, sourceName, cardState, moreGate,
} from "./brainstorm-logic.js";

const MAX_DECISIONS = 10;
const MAX_TASKS = 8;

// verdictView(view, a) -> Element. view = GET /api/brainstorm/{id}; a = the page's actions:
//   face(name, id, size), nameOf(id), locked (archived), debateHref, busy(key), redraw(),
//   act(key, fn) / actBtn(key, label, fn, cls, disabled) (an action under a busy key; the topic reloads after),
//   cardButtons(card, retry) (Run now / Stop / Retry of a card not done),
//   req: { task(key, off), reserve(cardId), accept(), undo(), retryVerdict(), more(), saveEdit(headline, lines) },
//   edit: null | { headline, lines, error } (the inline edit, kept by the page across redraws),
//   startEdit(), cancelEdit(), memory: null | Element (the open Save to Memory form), openMemory()
export function verdictView(view, a) {
  const v = view.verdict;
  const steps = el("nav", { class: "bs-steps", "aria-label": "How the team got here" },
    verdictSteps(view).map((s) => el("span", { class: "bs-step" + (s.now ? " now" : ""), "aria-current": s.now ? "step" : null },
      el("i", { class: "dot", "aria-hidden": "true" }), s.label)));
  const vc = verdictCard(view);
  if (!v || !vc) {
    return el("div", { class: "bs-verdict" }, steps,
      el("section", { class: "bs-box bs-verdict-empty" },
        el("p", {}, "This topic has no verdict yet. Ask for it under the debate once the team has answered."),
        el("a", { class: "btn", href: a.debateHref }, "See the debate")));
  }
  const author = a.nameOf(v.authorId);
  if (vc.status !== "done") {
    const failed = vc.status === "failed" || vc.status === "stopped";
    return el("div", { class: "bs-verdict" }, steps,
      el("section", { class: "bs-box bs-vstrip" + (failed ? " failed" : ""), "aria-label": "Verdict" },
        a.face(author, v.authorId, 26),
        failed ? failNote(vc.status === "stopped" ? "The verdict was stopped." : "The verdict could not be written.", vc.error)
          : el("span", { class: "bs-vstrip-text" }, `${author} is writing the verdict · ${cardState(vc)}`),
        el("span", { class: "grow" }),
        a.cardButtons(vc, failed ? a.req.retryVerdict : null)));
  }
  const accepted = !!v.acceptedAt;
  return el("div", { class: "bs-verdict" }, steps,
    verdictBox(view, a, author),
    el("div", { class: "bs-vcols" }, signoffBox(view, a, accepted), excludedBox(view, a)),
    tasksBox(view, a, accepted),
    footer(view, a, accepted));
}

// the Verdict box: headline and decisions, or their inline edit
function verdictBox(view, a, author) {
  const v = view.verdict;
  const { signed, total } = signCount(view);
  const head = el("div", { class: "bs-row wrap" },
    el("span", { class: "bs-eyebrow ok" }, "Verdict"),
    el("span", { class: "bs-vby" }, a.face(author, v.authorId, 18), `Written by ${author}`, v.edited ? " · edited by you" : ""),
    el("span", { class: "grow" }),
    total ? el("span", { class: "bs-vsign" }, `${signed} / ${total} ${total === 1 ? "agent signs" : "agents sign"}`) : null);
  if (a.edit) return el("section", { class: "bs-box bs-vbox", "aria-label": "Verdict" }, head, editForm(a));
  return el("section", { class: "bs-box bs-vbox", "aria-label": "Verdict" }, head,
    el("h2", { class: "bs-vheadline" }, v.headline),
    el("ol", { class: "bs-decisions" }, (v.decisions || []).map((d, i) => el("li", { class: "bs-decision" },
      el("span", { class: "bs-decision-n", "aria-hidden": "true" }, String(i + 1)),
      el("span", { class: "bs-decision-text" }, d.text),
      (d.sources || []).length ? el("span", { class: "bs-srcs", "aria-label": "Sources" }, d.sources.map((id) => {
        const name = sourceName(id, a.nameOf);
        return el("span", { class: "bs-src" + (id === 0 ? " you" : "") }, id === 0 ? null : a.face(name, id, 16), name);
      })) : null))));
}

// editForm: the headline and one field per decision; the page keeps the values (a redraw keeps text and focus)
function editForm(a) {
  const e = a.edit;
  const headline = el("input", {
    type: "text", class: "bs-vedit-head", maxlength: 200, value: e.headline, "aria-label": "Headline", "data-focus-key": "vedit:headline",
    oninput: (ev) => { e.headline = ev.target.value; },
  });
  const lines = e.lines.map((text, i) => el("div", { class: "bs-vedit-line" },
    el("span", { class: "bs-decision-n", "aria-hidden": "true" }, String(i + 1)),
    el("textarea", {
      rows: 2, maxlength: 300, value: text, "aria-label": `Decision ${i + 1}`, "data-focus-key": `vedit:line:${i}`,
      oninput: (ev) => { e.lines[i] = ev.target.value; },
    }),
    el("button", {
      type: "button", class: "bs-vedit-rm", "aria-label": `Remove decision ${i + 1}`, title: "Remove", disabled: e.lines.length < 2 || null,
      "data-focus-key": `vedit:rm:${i}`, onclick: () => { e.lines.splice(i, 1); a.redraw(); },
    }, "×")));
  return el("form", {
    class: "bs-vedit",
    onsubmit: (ev) => { ev.preventDefault(); a.req.saveEdit(e.headline, e.lines); },
  },
  el("label", { class: "bs-sel-label" }, "Headline"), headline,
  el("span", { class: "bs-sel-label" }, "Decisions"),
  lines,
  e.lines.length < MAX_DECISIONS ? el("button", {
    type: "button", class: "link-btn bs-vedit-add", "data-focus-key": "vedit:add",
    onclick: () => { e.lines.push(""); a.redraw(); },
  }, "+ Add a decision") : null,
  e.error ? el("p", { class: "bs-state failed", role: "alert" }, e.error) : null,
  el("div", { class: "bs-row" }, el("span", { class: "grow" }),
    el("button", { type: "button", class: "btn small ghost", "data-focus-key": "vedit:cancel", onclick: a.cancelEdit }, "Cancel"),
    el("button", { type: "submit", class: "btn primary small", "data-focus-key": "vedit:save", disabled: a.busy("vedit") || null }, "Save the verdict")));
}

// Sign-offs: one row per participant; a reserve with a proposed task can add it as a separate task
function signoffBox(view, a, accepted) {
  const v = view.verdict;
  const rows = signoffRows(view);
  const full = (v.tasks || []).length >= MAX_TASKS;
  const pill = (r) => {
    if (r.state === "agree") return el("span", { class: "bs-pill ok" }, "agrees");
    if (r.state === "reserve") return r.accepted ? el("span", { class: "bs-pill ok" }, "agrees · task added")
      : el("span", { class: "bs-pill warn" }, "agrees, with a reservation");
    if (r.state === "failed" || r.state === "stopped") return el("span", { class: "bs-pill bad" }, r.state);
    if (r.state === "skipped") return el("span", { class: "bs-pill" }, "skipped");
    return el("span", { class: "bs-pill" }, r.state === "running" ? "signing…" : "waiting");
  };
  return el("section", { class: "bs-box bs-vside", "aria-label": "Sign-offs" },
    el("h3", { class: "bs-vh" }, "Sign-offs"),
    rows.length ? rows.map((r) => {
      const c = r.card;
      const name = c.agentName || a.nameOf(c.agentId);
      const notDone = !["agree", "reserve"].includes(r.state);
      return el("div", { class: "bs-sign" },
        a.face(name, c.agentId, 28),
        el("div", { class: "bs-sign-body" },
          el("div", { class: "bs-row wrap" }, el("b", {}, name), pill(r),
            r.beforeEdit ? el("span", { class: "bs-before-edit" }, "signed before your edit") : null),
          r.note ? el("p", {}, r.note) : null,
          notDone && r.state !== "skipped" ? el("div", { class: "bs-row wrap" },
            r.state === "failed" || r.state === "stopped"
              ? failNote(r.state === "stopped" ? "Stopped before signing." : "Could not sign.", c.error)
              : el("span", { class: "bs-state " + r.state }, cardState(c)),
            el("span", { class: "grow" }), a.cardButtons(c)) : null,
          r.state === "reserve" && r.task && !r.accepted ? el("div", { class: "bs-reserve-task" },
            el("span", { class: "bs-sel-label" }, "Proposed task"),
            el("span", {}, r.task.title),
            accepted ? null : a.actBtn(`reserve:${c.id}`, "Add as a separate task", () => a.req.reserve(c.id), "btn small bs-outline",
              a.locked || full)) : null,
          r.state === "reserve" && r.accepted ? el("p", { class: "muted" }, "Its task is on the list of proposed tasks.") : null));
    }) : el("p", { class: "muted" }, "The participants sign once the verdict is written."));
}

// Not now: what the verdict left out, and why
function excludedBox(view, a) {
  const out = view.verdict.excluded || [];
  return el("section", { class: "bs-box bs-vside", "aria-label": "Not now" },
    el("h3", { class: "bs-vh" }, "Not now"),
    out.length ? out.map((o) => {
      const name = a.nameOf(o.agent);
      return el("div", { class: "bs-out" }, a.face(name, o.agent, 18),
        el("div", {}, el("div", { class: "bs-out-text" }, o.text), el("div", { class: "muted bs-out-why" }, o.why)));
    }) : el("p", { class: "muted" }, "Nothing was left out."));
}

// Proposed tasks: toggles; the ticked ones become tasks on Accept
function tasksBox(view, a, accepted) {
  const tasks = view.verdict.tasks || [];
  return el("section", { class: "bs-box", "aria-label": "Proposed tasks" },
    el("div", { class: "bs-row wrap" }, el("h3", { class: "bs-vh" }, "Proposed tasks for the board"),
      tasks.length && !accepted ? el("span", { class: "muted bs-vhint" }, "untick what you do not want now") : null),
    tasks.length ? tasks.map((t) => {
      const on = !t.off;
      const name = a.nameOf(t.owner);
      const key = `task:${t.key}`;
      return el("button", {
        type: "button", class: "bs-vtask" + (on ? " on" : ""), "aria-pressed": String(on), "data-focus-key": key,
        disabled: accepted || a.locked || a.busy(key) || null, title: t.description || null,
        onclick: () => a.act(key, () => a.req.task(t.key, on)),
      },
      el("span", { class: "bs-frag-check", "aria-hidden": "true" }, on ? "✓" : ""),
      el("span", { class: "bs-vtask-text" }, t.title),
      el("span", { class: "bs-vtask-owner" }, a.face(name, t.owner, 18), name));
    }) : el("p", { class: "muted" }, "The verdict proposes no tasks."));
}

// the footer: Accept / Save to Memory / Edit / One more round, or the accepted banner with Undo
function footer(view, a, accepted) {
  const v = view.verdict;
  if (accepted) {
    return el("div", { class: "bs-vfoot" },
      el("div", { class: "bs-done-banner", role: "status" },
        el("span", { class: "bs-done-check", "aria-hidden": "true" }, "✓"),
        el("span", { class: "bs-done-text" }, acceptedText((v.taskIds || []).length)),
        a.actBtn("vundo", "Undo", a.req.undo, "btn bs-undo", a.locked),
        el("button", { type: "button", class: "btn bs-outline", "data-focus-key": "vmemory", onclick: a.openMemory }, "Save to Memory")),
      a.memory);
  }
  const n = tasksOn(v);
  return el("div", { class: "bs-vfoot" },
    el("div", { class: "bs-row wrap" },
      a.actBtn("vaccept", acceptLabel(n), a.req.accept, "btn primary big", a.locked || !!a.edit),
      el("button", { type: "button", class: "btn big bs-outline", "data-focus-key": "vmemory", onclick: a.openMemory }, "Save to Memory"),
      el("button", {
        type: "button", class: "btn big", "data-focus-key": "vedit", disabled: a.locked || !!a.edit || null, onclick: a.startEdit,
      }, "Edit the verdict"),
      el("span", { class: "grow" }),
      a.actBtn("vmore", "One more round", a.req.more, "btn big bs-more", a.locked || !moreGate(view).ok)),
    a.memory);
}

// failNote: a readable line for a run that failed, with the raw error as smaller secondary text (also as a title)
export function failNote(text, raw) {
  const detail = String(raw || "").trim();
  return el("div", { class: "bs-fail" },
    el("p", { class: "bs-state failed" }, text),
    detail && detail !== text ? el("p", { class: "bs-fail-raw", title: detail }, detail) : null);
}

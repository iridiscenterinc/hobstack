// brainstorm-read.js: the "Read all" modal of a Brainstorm answer: its fragments as toggles, Select all / Deselect all,
// the arrows between the agents of the round, Basis, Another answer, Done.
// A minimal version: the full modal (as the mockup) comes with the verdict view and replaces this file.
import { el } from "./ui.js";
import { cardState } from "./brainstorm-logic.js";

let cur = null; // the open modal: { overlay, onKey, ids, id, ctx }

// openReadAll(cards, index, ctx): cards = the answers of the round (the arrows move between them)
//   ctx: { face(card, size), role(card), toggle(frag, on), selectAll(card, on), another(card), archived() -> bool,
//          busy(card, action) -> bool }
export function openReadAll(cards, index, ctx) {
  closeReadAll();
  const box = el("div", { class: "bs-idea bs-read", tabindex: "-1", role: "dialog", "aria-modal": "true", "aria-labelledby": "bs-read-title" });
  const overlay = el("div", { class: "modal-overlay bs-idea-overlay" }, box);
  let downOnOverlay = false;
  overlay.addEventListener("mousedown", (e) => { downOnOverlay = e.target === overlay; });
  overlay.addEventListener("click", (e) => { if (downOnOverlay && e.target === overlay) closeReadAll(); });
  const onKey = (e) => {
    if (e.key === "Escape") { e.preventDefault(); closeReadAll(); return; }
    if (e.target.closest?.("input, textarea, select")) return;
    if (e.key === "ArrowRight") move(1);
    if (e.key === "ArrowLeft") move(-1);
  };
  document.addEventListener("keydown", onKey);
  document.body.append(overlay);
  cur = { overlay, box, onKey, cards, id: cards[index]?.id, ctx, focus: null };
  draw();
  box.focus();
}

// syncReadAll(get): after a reload, the fresh cards (get(id) -> card | undefined); the modal closes when its card is gone
export function syncReadAll(get) {
  if (!cur) return;
  const fresh = cur.cards.map((c) => get(c.id)).filter(Boolean);
  if (!fresh.some((c) => c.id === cur.id)) { closeReadAll(); return; }
  cur.cards = fresh;
  draw();
}

export function closeReadAll() {
  if (!cur) return;
  document.removeEventListener("keydown", cur.onKey);
  cur.overlay.remove();
  cur = null;
}

function move(step) {
  if (!cur || cur.cards.length < 2) return;
  const i = cur.cards.findIndex((c) => c.id === cur.id);
  cur.id = cur.cards[(i + step + cur.cards.length) % cur.cards.length].id;
  draw();
}

function draw() {
  const { box, cards, ctx } = cur;
  const i = Math.max(0, cards.findIndex((c) => c.id === cur.id));
  const c = cards[i];
  const frags = c.fragments || [];
  const selectable = frags.filter((f) => f.id);
  const on = selectable.filter((f) => f.selected).length;
  const all = selectable.length > 0 && on === selectable.length;
  const locked = ctx.archived?.();
  const nav = (label, step, glyph) => el("button", {
    type: "button", class: "bs-idea-nav", "aria-label": label, title: label, disabled: cards.length < 2 || null, onclick: () => move(step),
  }, glyph);
  const fragNode = (f) => {
    if (!f.id) { // an old card's text: shown, not selectable
      return el("div", { class: "bs-frag fixed" }, el("span", {}, el("span", { class: "bs-frag-label" }, f.label), f.text));
    }
    return el("button", {
      type: "button", class: "bs-frag" + (f.selected ? " on" : ""), "aria-pressed": String(!!f.selected), disabled: locked || null,
      "data-frag": f.id,
      onclick: () => { cur.focus = f.id; ctx.toggle(f, !f.selected); },
    },
    el("span", { class: "bs-frag-check", "aria-hidden": "true" }, f.selected ? "✓" : ""),
    el("span", {}, el("span", { class: "bs-frag-label" }, f.label), f.text));
  };
  const done = c.status === "done";
  box.replaceChildren(
    el("div", { class: "bs-idea-head" },
      ctx.face(c, 26),
      el("span", { class: "bs-idea-who" }, el("b", {}, c.agentName || "Agent"), ctx.role(c) ? ` · ${ctx.role(c)}` : ""),
      el("span", { class: "grow" }),
      el("span", { class: "bs-idea-count" }, `${i + 1} / ${cards.length}`),
      nav("Previous agent", -1, "‹"), nav("Next agent", 1, "›"),
      el("button", { type: "button", class: "bs-idea-nav", "aria-label": "Close", title: "Close", onclick: closeReadAll }, "×")),
    el("div", { class: "bs-idea-body" },
      el("h2", { class: "bs-idea-title", id: "bs-read-title" }, c.title || (done ? "Answer" : cardState(c))),
      done && selectable.length ? el("div", { class: "bs-read-hint" },
        el("span", { class: "muted" }, "Tick the parts you need. The rest does not go further."),
        el("button", {
          type: "button", class: "link-btn", disabled: locked || null, onclick: () => ctx.selectAll(c, !all),
        }, all ? "Deselect all" : "Select all")) : null,
      done ? frags.map(fragNode) : el("p", { class: "muted" }, cardState(c)),
      c.basis ? el("p", { class: "bs-idea-meta" }, el("span", {}, "Based on: "), c.basis) : null),
    el("div", { class: "bs-idea-actions" },
      selectable.length ? el("span", { class: "bs-read-count" }, `${on} of ${selectable.length} from ${c.agentName || "this agent"}`) : null,
      el("span", { class: "grow" }),
      done && c.kind === "answer" ? el("button", {
        type: "button", class: "btn", disabled: locked || ctx.busy?.(c, "another") || null,
        title: "Ask this agent for a new answer to the same round; it replaces this one when done",
        onclick: () => ctx.another(c),
      }, "Another answer") : null,
      el("button", { type: "button", class: "btn primary", onclick: closeReadAll }, "Done")));
  if (cur.focus) box.querySelector(`[data-frag="${cur.focus}"]`)?.focus();
}

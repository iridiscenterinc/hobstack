// brainstorm-read.js: the "Read all" modal of a Brainstorm answer (as the mockup): the answer's fragments as toggles,
// Select all / Deselect all, the arrows between the agents of the round (also ← / →), Basis, Another answer, Done.
// Esc closes, Tab stays inside the dialog, and the focus goes back to the button that opened it.
import { el } from "./ui.js";
import { cardState } from "./brainstorm-logic.js";

let cur = null; // the open modal: { overlay, box, onKey, cards, id, agentId, roundId, ctx, opener, openerKey }

const FOCUSABLE = "button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])";

// openReadAll(cards, index, ctx): cards = the done answers of the round, in team order (the arrows move between them)
//   ctx: { opener (the button that opened it; the focus goes back there), face(card, size), role(card), totals(card) -> { on, of, total }, toggle(frag, on), selectAll(card, on),
//          another(card), pending(card) -> bool (another answer is being written), archived() -> bool,
//          busy(card, action) -> bool }
export function openReadAll(cards, index, ctx) {
  const opener = ctx.opener || document.activeElement;
  closeReadAll(false);
  const box = el("div", { class: "bs-idea bs-read", tabindex: "-1", role: "dialog", "aria-modal": "true", "aria-labelledby": "bs-read-title" });
  const overlay = el("div", { class: "modal-overlay bs-idea-overlay" }, box);
  let downOnOverlay = false;
  overlay.addEventListener("mousedown", (e) => { downOnOverlay = e.target === overlay; });
  overlay.addEventListener("click", (e) => { if (downOnOverlay && e.target === overlay) closeReadAll(); });
  const onKey = (e) => {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeReadAll(); return; }
    if (e.key === "Tab") { trapTab(e); return; }
    if (e.target.closest?.("input, textarea, select")) return;
    if (e.key === "ArrowRight") { e.preventDefault(); move(1); }
    if (e.key === "ArrowLeft") { e.preventDefault(); move(-1); }
  };
  document.addEventListener("keydown", onKey, true);
  document.body.append(overlay);
  const c = cards[index] || cards[0];
  cur = {
    overlay, box, onKey, cards, id: c?.id, agentId: c?.agentId, roundId: c?.roundId, ctx,
    opener: opener instanceof HTMLElement ? opener : null, openerKey: opener?.dataset?.focusKey || "",
  };
  draw();
  (box.querySelector('[data-k="close"]') || box).focus();
}

// syncReadAll(roundCards): after a reload; roundCards(roundId) -> the round's done answers now. When the open answer
// was replaced (Another answer), the same agent's new answer is shown; the modal closes when the agent has none.
export function syncReadAll(roundCards) {
  if (!cur) return;
  const fresh = roundCards(cur.roundId) || [];
  const now = fresh.find((c) => c.id === cur.id) || fresh.find((c) => c.agentId === cur.agentId);
  if (!now) { closeReadAll(); return; }
  cur.cards = fresh;
  cur.id = now.id;
  draw();
}

// closeReadAll(restore = true): the focus goes back to the opener (or the node that replaced it after a redraw)
export function closeReadAll(restore = true) {
  if (!cur) return;
  const { opener, openerKey, onKey, overlay } = cur;
  document.removeEventListener("keydown", onKey, true);
  overlay.remove();
  cur = null;
  if (!restore) return;
  const back = opener?.isConnected ? opener
    : openerKey ? document.querySelector(`[data-focus-key="${CSS.escape(openerKey)}"]`) : null;
  back?.focus({ preventScroll: true });
}

// trapTab: Tab and Shift+Tab cycle inside the dialog
function trapTab(e) {
  const items = [...cur.box.querySelectorAll(FOCUSABLE)].filter((n) => n.offsetParent !== null || n === document.activeElement);
  if (!items.length) { e.preventDefault(); cur.box.focus(); return; }
  const first = items[0];
  const last = items[items.length - 1];
  const inside = cur.box.contains(document.activeElement);
  if (e.shiftKey && (!inside || document.activeElement === first || document.activeElement === cur.box)) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && (!inside || document.activeElement === last)) {
    e.preventDefault();
    first.focus();
  }
}

function move(step) {
  if (!cur || cur.cards.length < 2) return;
  const i = Math.max(0, cur.cards.findIndex((c) => c.id === cur.id));
  const next = cur.cards[(i + step + cur.cards.length) % cur.cards.length];
  cur.id = next.id;
  cur.agentId = next.agentId;
  draw();
}

function draw() {
  const { box, cards, ctx } = cur;
  // the focused control is found again after the redraw by its data-k
  const had = box.contains(document.activeElement) ? document.activeElement.dataset?.k || "" : null;
  const i = Math.max(0, cards.findIndex((c) => c.id === cur.id));
  const c = cards[i];
  const frags = c.fragments || [];
  const selectable = frags.filter((f) => f.id);
  const { on, of, total } = ctx.totals(c);
  const all = of > 0 && on === of;
  const locked = ctx.archived?.();
  const name = c.agentName || "Agent";
  const role = ctx.role(c);
  const nav = (label, step, glyph, k) => el("button", {
    type: "button", class: "bs-idea-nav", "aria-label": label, title: label, "data-k": k,
    disabled: cards.length < 2 || null, onclick: () => move(step),
  }, glyph);
  const fragNode = (f) => {
    if (!f.id) { // an old card's text: shown, not selectable
      return el("div", { class: "bs-frag fixed" }, el("span", {}, el("span", { class: "bs-frag-label" }, f.label), f.text));
    }
    return el("button", {
      type: "button", class: "bs-frag" + (f.selected ? " on" : ""), "aria-pressed": String(!!f.selected), disabled: locked || null,
      "data-k": `frag:${f.id}`,
      onclick: () => ctx.toggle(f, !f.selected),
    },
    el("span", { class: "bs-frag-check", "aria-hidden": "true" }, f.selected ? "✓" : ""),
    el("span", {}, el("span", { class: "bs-frag-label" }, f.label), f.text));
  };
  const done = c.status === "done";
  const pending = ctx.pending?.(c);
  box.replaceChildren(
    el("div", { class: "bs-idea-head" },
      ctx.face(c, 28),
      el("span", { class: "bs-idea-who" }, el("b", {}, name), role ? el("span", { class: "muted" }, ` ${role}`) : null),
      el("span", { class: "grow" }),
      el("span", { class: "bs-idea-count", "aria-label": `Agent ${i + 1} of ${cards.length}` }, `${i + 1} / ${cards.length}`),
      nav("Previous agent", -1, "‹", "prev"), nav("Next agent", 1, "›", "next"),
      el("button", { type: "button", class: "bs-idea-nav", "aria-label": "Close", title: "Close (Esc)", "data-k": "close", onclick: () => closeReadAll() }, "×")),
    el("div", { class: "bs-idea-body" },
      el("h2", { class: "bs-idea-title", id: "bs-read-title" }, c.title || (done ? "Answer" : cardState(c))),
      done && selectable.length ? el("div", { class: "bs-read-hint" },
        el("span", { class: "muted" }, "Tick the parts you need. The rest does not go further."),
        el("button", {
          type: "button", class: "link-btn", disabled: locked || null, "data-k": "all", onclick: () => ctx.selectAll(c, !all),
        }, all ? "Deselect all" : "Select all")) : null,
      done ? frags.map(fragNode) : el("p", { class: "muted" }, cardState(c)),
      c.basis ? el("p", { class: "bs-idea-meta" }, el("span", {}, "Based on: "), c.basis) : null),
    el("div", { class: "bs-idea-actions" },
      of ? el("span", { class: "bs-read-count" }, `${on} of ${of} ${of === 1 ? "fragment" : "fragments"} from ${name}`) : null,
      total ? el("span", { class: "muted bs-read-total" }, `(${total} in total in the selection)`) : null,
      el("span", { class: "grow" }),
      pending ? el("span", { class: "bs-state running" }, "Writing another answer…") : null,
      done && c.kind === "answer" ? el("button", {
        type: "button", class: "btn", "data-k": "another", disabled: locked || pending || ctx.busy?.(c, "another") || null,
        title: "Ask this agent for a new answer to the same round; it replaces this one when done",
        onclick: () => ctx.another(c),
      }, "Another answer") : null,
      el("button", { type: "button", class: "btn primary", "data-k": "done", onclick: () => closeReadAll() }, "Done")));
  if (had !== null) {
    const n = had ? box.querySelector(`[data-k="${CSS.escape(had)}"]`) : null;
    (n && !n.disabled ? n : box).focus({ preventScroll: true });
  }
}

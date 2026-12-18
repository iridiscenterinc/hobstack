import { el } from "./ui.js";
import { splitConfirm } from "./dialog-logic.js";

// dialog.js: HobStack's own confirmation dialog, in place of the browser's confirm() (which shows the plain
// system box, or a sheet in the app window). confirmDialog resolves true on the confirm button / Enter, false on
// Cancel, Esc or a click outside. Stable theme hooks: .hs-dialog-overlay, .hs-dialog, .hs-dialog.danger (docs/themes.md).
//
//   if (!(await confirmDialog(`Delete agent ${a.name}?`, { ok: "Delete", danger: true }))) return;
//
// message: without a title, its first question ("...?") becomes the title and the rest the body (dialog-logic.js).
// opts: title, ok (the confirm button's label, default "OK"), cancel ("Cancel"), danger (red button + icon).

let open = null; // the dialog on screen: a second call waits for it to close first

export async function confirmDialog(message, opts = {}) {
  while (open) await open;
  let done;
  open = new Promise((r) => { done = r; });
  try { return await show(message, opts); } finally { open = null; done(); }
}

function show(message, { title, ok = "OK", cancel = "Cancel", danger = false } = {}) {
  const parts = title ? { title, body: String(message || "") } : splitConfirm(message);
  const before = document.activeElement;
  return new Promise((resolve) => {
    const yes = el("button", { type: "button", class: "btn " + (danger ? "hs-dialog-danger" : "primary"), onclick: () => finish(true) }, ok);
    const no = el("button", { type: "button", class: "btn ghost", onclick: () => finish(false) }, cancel);
    const titleId = "hs-dialog-title";
    const box = el("div", { class: "hs-dialog" + (danger ? " danger" : ""), role: "alertdialog", "aria-modal": "true", "aria-labelledby": titleId },
      el("div", { class: "hs-dialog-icon", "aria-hidden": "true" }, danger ? "!" : "?"),
      el("div", { class: "hs-dialog-text" },
        el("h2", { id: titleId }, parts.title),
        parts.body && el("p", {}, parts.body)),
      el("div", { class: "hs-dialog-actions" }, no, yes));
    const overlay = el("div", { class: "hs-dialog-overlay", onmousedown: (e) => { if (e.target === overlay) finish(false); } }, box);

    // the dialog holds the keyboard: Esc cancels, Enter presses the focused button, Tab stays on the two buttons
    const onKey = (e) => {
      if (e.key === "Escape") { e.preventDefault(); e.stopImmediatePropagation(); finish(false); }
      else if (e.key === "Enter") { e.preventDefault(); e.stopImmediatePropagation(); finish(document.activeElement !== no); }
      else if (e.key === "Tab") { e.preventDefault(); (document.activeElement === yes ? no : yes).focus(); }
      else if (!e.metaKey && !e.ctrlKey) e.stopImmediatePropagation(); // no page shortcuts behind it
    };

    function finish(answer) {
      window.removeEventListener("keydown", onKey, true);
      overlay.classList.add("leaving");
      setTimeout(() => overlay.remove(), 120);
      if (before && before.isConnected && typeof before.focus === "function") before.focus({ preventScroll: true });
      resolve(answer);
    }

    window.addEventListener("keydown", onKey, true);
    document.body.append(overlay);
    yes.focus();
  });
}

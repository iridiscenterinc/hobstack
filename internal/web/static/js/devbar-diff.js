// devbar-diff.js: "Changed files" of the Git panel (devbar.js): a window with the uncommitted diff of each changed
// file, only what changed (GET /api/projects/{id}/git/{folder}/diff?path=), the files on the left; the up / down
// arrows move between them, Esc closes. "Open file" shows the whole file in the code explorer.
import { api } from "./api.js";
import { el } from "./ui.js";
import { diffBlock } from "./changes.js";

export function openDiff({ projectId, folderId, files, start, more = 0, openFile }) {
  let index = Math.max(0, files.findIndex((f) => f.path === start));
  const cache = new Map(); // path -> the diff (or {error})
  const list = el("div", { class: "devbar-diff-list", role: "listbox", "aria-label": "Changed files" });
  const head = el("div", { class: "devbar-panel-head" });
  const body = el("div", { class: "devbar-diff-body" });

  const close = () => { overlay.remove(); document.removeEventListener("keydown", onKey, true); };
  const onKey = (e) => {
    if (e.key === "Escape") { e.stopPropagation(); close(); return; }
    if ((e.key === "ArrowDown" || e.key === "ArrowUp") && !e.target.closest?.("input, textarea")) {
      e.preventDefault();
      show(Math.min(files.length - 1, Math.max(0, index + (e.key === "ArrowDown" ? 1 : -1))));
    }
  };

  function drawList() {
    list.replaceChildren(...files.map((f, i) => {
      const slash = f.path.lastIndexOf("/");
      return el("button", { type: "button", class: "devbar-diff-item" + (i === index ? " on" : ""), role: "option",
        "aria-selected": i === index ? "true" : "false", title: f.path, onclick: () => show(i) },
        el("span", { class: `devbar-letter l-${f.letter === "?" ? "new" : f.letter}` }, f.letter),
        el("span", { class: "devbar-diff-name" }, f.path.slice(slash + 1),
          slash >= 0 ? el("span", { class: "devbar-muted" }, " " + f.path.slice(0, slash)) : null),
        el("span", { class: "devbar-plus" }, f.added ? `+${f.added}` : ""),
        el("span", { class: "devbar-minus" }, f.deleted ? `-${f.deleted}` : ""));
    }), ...(more > 0 ? [el("div", { class: "devbar-muted devbar-more" }, `${more} more not shown`)] : []));
    list.children[index]?.scrollIntoView({ block: "nearest" });
  }

  async function show(i) {
    index = i;
    drawList();
    const f = files[i];
    const canOpen = f.rel && f.letter !== "D";
    head.replaceChildren(
      el("strong", { class: "devbar-mono devbar-diff-path" }, f.path),
      el("span", { class: "devbar-plus" }, f.added ? `+${f.added}` : ""),
      el("span", { class: "devbar-minus" }, f.deleted ? `-${f.deleted}` : ""),
      el("span", { class: "grow" }),
      canOpen ? el("button", { type: "button", class: "btn small", title: "The whole file in the code explorer",
        onclick: () => { close(); openFile(folderId, f.rel); } }, "Open file") : null,
      el("button", { type: "button", class: "btn small ghost", "aria-label": "Close", onclick: close }, "✕"));
    let d = cache.get(f.path);
    if (!d) {
      body.replaceChildren(el("p", { class: "devbar-panel-empty" }, "Loading…"));
      try {
        d = await api(`/api/projects/${projectId}/git/${folderId}/diff?path=${encodeURIComponent(f.path)}`);
      } catch (err) {
        d = { error: err.message };
      }
      cache.set(f.path, d);
      if (files[index] !== f) return; // moved on meanwhile
    }
    if (d.error) body.replaceChildren(el("p", { class: "devbar-panel-empty" }, d.error));
    else if (d.binary) body.replaceChildren(el("p", { class: "devbar-panel-empty" }, "Binary file: no text diff."));
    else if (!d.hunks?.length) body.replaceChildren(el("p", { class: "devbar-panel-empty" }, "No text changes (a folder, a mode change or an empty file)."));
    else body.replaceChildren(...[diffBlock(f.path, d.hunks),
      d.truncated ? el("p", { class: "devbar-panel-empty" }, "The diff is too big: only its first part is shown.") : null].filter(Boolean));
    body.scrollTop = 0;
  }

  const overlay = el("div", { class: "devbar-modal", onclick: (e) => { if (e.target === overlay) close(); } },
    el("div", { class: "devbar-modal-box devbar-diff", role: "dialog", "aria-label": "Changed files" },
      el("div", { class: "devbar-diff-cols" }, list, el("div", { class: "devbar-diff-main" }, head, body))));
  document.body.append(overlay);
  document.addEventListener("keydown", onKey, true);
  show(index);
  return close;
}

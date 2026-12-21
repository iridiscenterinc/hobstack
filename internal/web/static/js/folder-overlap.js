import { api } from "./api.js";
import { el } from "./ui.js";

// folder-overlap.js: a warning under a folder path field when another project already uses that folder, holds it or
// sits inside it (GET /api/folder-overlap). Only a warning, with a link to the project: two teams on the same files
// undo each other's work, but it can be on purpose. Used by the wizard (step 1) and the project form's Folders.

// overlapNote(input, exceptId): the note element to put after the field; it follows the input's value (typed, pasted
// or set by Browse..., which dispatches "change"). exceptId = the project being edited (its own folders do not count).
export function overlapNote(input, exceptId = 0) {
  const note = el("p", { class: "folder-overlap", hidden: true, role: "status" });
  let timer = null;
  let asked = "";
  const check = async () => {
    const path = input.value.trim();
    if (path === asked) return;
    asked = path;
    if (!path) { note.hidden = true; return; }
    let res;
    try {
      res = await api(`/api/folder-overlap?path=${encodeURIComponent(path)}${exceptId ? `&project=${exceptId}` : ""}`);
    } catch { return; }
    if (asked !== path) return; // typed on meanwhile
    const hits = res?.projects || [];
    note.hidden = !hits.length;
    note.replaceChildren(...hits.flatMap((h, i) => [
      i ? el("br") : null,
      el("span", { class: "folder-overlap-mark", "aria-hidden": "true" }, "!"),
      ` ${lead(h.relation)} `,
      el("a", { href: `#/p/${h.id}`, title: h.path }, h.name),
      h.relation === "same" ? "" : ` (${h.path})`,
      ". Two teams on the same files undo each other's work.",
    ].filter((x) => x !== null)));
  };
  const later = () => { clearTimeout(timer); timer = setTimeout(check, 400); };
  input.addEventListener("input", later);
  input.addEventListener("change", check);
  setTimeout(check, 0); // a value already in the field (editing a saved project, coming back to step 1)
  return note;
}

function lead(relation) {
  if (relation === "same") return "This folder is already in the project";
  if (relation === "inside") return "This folder is inside a folder of";
  return "This folder holds a folder of";
}

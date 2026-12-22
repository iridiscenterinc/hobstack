import { el } from "./ui.js";
import { headerOf, parseHeader } from "./row-list-logic.js";

// rowList: an editable list with one input per row (the MCP server's arguments, the secrets' names), instead of a
// textarea with one value per line. Each row has a remove button; "+ Add …" and Enter add a row after the current one.
// Pasting text that splits into several values fills one row per value (and a pasted "NAME=value" secret keeps NAME), so a whole
// command line pasted into an argument row becomes its arguments.
//   opts: { placeholder, addLabel, split, mono, label (aria) }
// Returns { node, values(), setValues(list), focus() }.
export function rowList(opts) {
  const rows = el("div", { class: "row-list-rows" });
  const add = el("button", { type: "button", class: "link-btn row-list-add" }, opts.addLabel);
  const node = el("div", { class: "row-list", role: "group", "aria-label": opts.label || opts.addLabel }, rows, add);

  const inputs = () => [...rows.querySelectorAll("input")];
  const renumber = () => inputs().forEach((inp, i) => inp.setAttribute("aria-label", `${opts.label || "Value"} ${i + 1}`));

  function makeRow(value = "") {
    const input = el("input", { type: "text", value, placeholder: opts.placeholder || "", autocomplete: "off", spellcheck: "false",
      class: opts.mono ? "mono" : "" });
    const remove = el("button", { type: "button", class: "row-list-remove", title: "Remove", "aria-label": "Remove" }, "×");
    const row = el("div", { class: "row-list-row" }, input, remove);
    remove.addEventListener("click", () => {
      const next = row.nextElementSibling || row.previousElementSibling;
      row.remove();
      if (!rows.children.length) rows.append(makeRow());
      renumber();
      (next || rows.firstElementChild).querySelector("input").focus();
    });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") { e.preventDefault(); insertAfter(row, [""]); }
      else if (e.key === "Backspace" && !input.value && rows.children.length > 1) { e.preventDefault(); remove.click(); }
    });
    input.addEventListener("paste", (e) => {
      const text = e.clipboardData ? e.clipboardData.getData("text") : "";
      const parts = opts.split(text);
      // one value as typed: the browser pastes it normally (a "NAME=value" secret still keeps only NAME)
      if (!parts.length || (parts.length === 1 && parts[0] === text.trim())) return;
      e.preventDefault();
      const before = input.value.slice(0, input.selectionStart), after = input.value.slice(input.selectionEnd);
      input.value = before + parts[0];
      const last = insertAfter(row, parts.slice(1));
      if (after) last.value += after;
    });
    return row;
  }

  // insertAfter puts one row per value after row, focuses the last one and returns its input.
  function insertAfter(row, values) {
    let at = row, last = null;
    for (const v of values) {
      const r = makeRow(v);
      at.after(r);
      at = r;
      last = r.querySelector("input");
    }
    renumber();
    if (last) { last.focus(); last.setSelectionRange(last.value.length, last.value.length); }
    return last;
  }

  add.addEventListener("click", () => {
    const last = rows.lastElementChild;
    if (last && !last.querySelector("input").value) { last.querySelector("input").focus(); return; }
    insertAfter(last, [""]);
  });
  rows.append(makeRow());
  renumber();
  return {
    node,
    values: () => inputs().map((i) => i.value.trim()).filter(Boolean),
    // setValues replaces every row (an empty list leaves one empty row)
    setValues: (list) => {
      rows.replaceChildren(...(list.length ? list : [""]).map((v) => makeRow(v)));
      renumber();
    },
    focus: () => inputs()[0].focus(),
  };
}

// headerList: the HTTP headers of a remote MCP server, a name and an optional (hidden) value per row. A pasted
// "Name: value" fills both fields, several lines fill several rows. headers() returns [{ name, value }].
export function headerList() {
  const rows = el("div", { class: "row-list-rows" });
  const add = el("button", { type: "button", class: "link-btn row-list-add" }, "+ Add header");

  function makeRow() {
    const attrs = { autocomplete: "off", spellcheck: "false", class: "mono" };
    const name = el("input", { ...attrs, type: "text", placeholder: "Authorization", "aria-label": "Header name" });
    const value = el("input", { ...attrs, type: "password", autocomplete: "new-password", placeholder: "Bearer your-token", "aria-label": "Header value" });
    const remove = el("button", { type: "button", class: "row-list-remove", title: "Remove", "aria-label": "Remove" }, "×");
    const row = el("div", { class: "row-list-row header-row" }, name, value, remove);
    row.fields = { name, value };
    remove.addEventListener("click", () => {
      const next = row.nextElementSibling || row.previousElementSibling;
      row.remove();
      if (!rows.children.length) rows.append(makeRow());
      (next || rows.firstElementChild).fields.name.focus();
    });
    name.addEventListener("paste", (e) => {
      const lines = (e.clipboardData ? e.clipboardData.getData("text") : "").split(/\r?\n/).filter((l) => l.includes(":"));
      if (!lines.length || name.value.trim()) return;
      e.preventDefault();
      let at = row;
      lines.forEach((line, i) => {
        if (i) { const r = makeRow(); at.after(r); at = r; }
        const h = parseHeader(line);
        at.fields.name.value = h.name;
        at.fields.value.value = h.value;
      });
      at.fields.value.focus();
    });
    return row;
  }
  add.addEventListener("click", () => {
    let last = rows.lastElementChild;
    if (last.fields.name.value) { last = makeRow(); rows.append(last); }
    last.fields.name.focus();
  });
  rows.append(makeRow());
  return {
    node: el("div", { class: "row-list", role: "group", "aria-label": "Headers" }, rows, add),
    headers: () => [...rows.children].map((r) => headerOf(r.fields.name.value, r.fields.value.value)).filter((h) => h.name || h.value),
  };
}

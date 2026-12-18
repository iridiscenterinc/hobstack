// The Hooks section of a project (#/p/<id>/hooks, next to Memory): the project's hook rules ("on event X, run a
// command or tell the agent"). Each change is saved at once. The project page's own stream calls refresh() on
// "hooks" events, so the pane opens no stream of its own.
// Spec: docs/superpowers/specs/2026-12-14-hobstack-project-hooks-design.md
import { api } from "./api.js";
import { el, toast } from "./ui.js";
import { confirmDialog } from "./dialog.js";
import {
  EVENTS, MAX_HOOKS, MAX_NAME, MAX_TEXT, groups, eventOf, columnOptions, ruleSummary, validate, normalize,
  groupByEvent, reorderIds, authorLabel, MATCHER_TOOLS, parseMatcher, joinMatcher,
} from "./hooks-logic.js";

const EMPTY = { name: "", event: "PostToolUse", matcher: "", from: "", to: "", column: "", action: "command", text: "", enabled: true };

// hooksPane(projectId, getStages, getAgents): the section's content. getStages() returns the project's current stages,
// getAgents() its agents (to name who created a rule).
export function hooksPane(projectId, getStages, getAgents = () => []) {
  const root = el("div", { class: "hooks-pane" });
  let rules = [];
  let editing = null; // a rule id, "new" or null
  let draft = null; // the form's values while editing

  async function load() {
    try {
      rules = await api(`/api/projects/${projectId}/hooks`);
      draw();
    } catch (err) { toast(err.message); }
  }

  let dirty = false; // a hooks event arrived while the form was open: re-read after it closes
  // refresh: a "hooks" event or a resync of the project page
  root.refresh = () => { if (editing) dirty = true; else load(); };

  // leaveForm: the form is closed; catch up with what changed meanwhile
  function leaveForm() {
    editing = draft = null;
    if (dirty) { dirty = false; load(); } else draw();
  }

  async function save(rule) {
    const body = normalize(rule);
    try {
      if (editing === "new") await api(`/api/projects/${projectId}/hooks`, { method: "POST", body });
      else await api(`/api/hooks/${editing}`, { method: "PUT", body });
    } catch (err) { toast(err.message); return; }
    editing = draft = null;
    await load();
  }

  // PUT is a full replace: always send the whole rule
  async function setEnabled(r, on) {
    try {
      await api(`/api/hooks/${r.id}`, { method: "PUT", body: normalize({ ...r, enabled: on }) });
    } catch (err) { toast(err.message); }
    await load();
  }

  async function remove(r) {
    if (!(await confirmDialog(`Delete the hook "${r.name}"?`, { ok: "Delete", danger: true }))) return;
    try { await api(`/api/hooks/${r.id}`, { method: "DELETE" }); } catch (err) { toast(err.message); }
    if (editing === r.id) editing = draft = null;
    await load();
  }

  async function move(fromId, toId) {
    const ids = reorderIds(rules, fromId, toId);
    if (!ids) return;
    try { await api(`/api/projects/${projectId}/hooks/order`, { method: "PUT", body: { ids } }); } catch (err) { toast(err.message); }
    await load();
  }

  function startEdit(r) {
    editing = r ? r.id : "new";
    draft = r ? { ...r } : { ...EMPTY };
    draw();
  }

  function cancel() { leaveForm(); }

  function row(r) {
    const off = !r.enabled;
    const node = el("div", { class: "hook-row" + (off ? " off" : ""), draggable: "true" },
      el("span", { class: "hook-grip", title: "Drag to reorder within this event", "aria-hidden": "true" }, "⋮⋮"),
      el("label", { class: "set-switch", title: r.enabled ? "On" : "Off" },
        el("input", { type: "checkbox", class: "switch-input", checked: r.enabled, "aria-label": `${r.name} on or off`,
          onchange: (e) => setEnabled(r, e.target.checked) }),
        el("span", { class: "switch-track", "aria-hidden": "true" })),
      el("div", { class: "hook-main" },
        el("div", { class: "hook-name" }, r.name),
        el("div", { class: "hint" }, [ruleSummary(r, getStages()), authorLabel(r, getAgents())].filter(Boolean).join(" · ")),
        el("code", { class: "hook-text" }, r.text.length > 140 ? r.text.slice(0, 140) + "…" : r.text)),
      el("button", { type: "button", class: "btn small ghost", onclick: () => startEdit(r) }, "Edit"),
      el("button", { type: "button", class: "btn small ghost danger", onclick: () => remove(r) }, "Delete"));
    node.addEventListener("dragstart", (e) => {
      e.dataTransfer.setData("text/hobstack-hook", String(r.id));
      e.dataTransfer.effectAllowed = "move";
      node.classList.add("dragging");
    });
    node.addEventListener("dragend", () => node.classList.remove("dragging"));
    node.addEventListener("dragover", (e) => {
      if (e.dataTransfer.types.includes("text/hobstack-hook")) { e.preventDefault(); node.classList.add("drop-target"); }
    });
    node.addEventListener("dragleave", () => node.classList.remove("drop-target"));
    node.addEventListener("drop", (e) => {
      node.classList.remove("drop-target");
      const from = Number(e.dataTransfer.getData("text/hobstack-hook"));
      if (!from) return;
      e.preventDefault();
      move(from, r.id);
    });
    return node;
  }

  // form: the add / edit form for `draft`
  function form() {
    const d = draft;
    const ev = () => eventOf(d.event);
    const errs = {};
    const box = el("form", { class: "hook-form", novalidate: true });

    function paint() {
      box.replaceChildren();
      const e = ev();
      const name = el("input", { type: "text", value: d.name, maxlength: MAX_NAME, placeholder: "e.g. Lint after edits",
        oninput: (x) => { d.name = x.target.value; } });
      const event = el("select", { onchange: (x) => { d.event = x.target.value; if (!eventOf(d.event).instruction) d.action = "command"; paint(); } },
        groups().map((g) => el("optgroup", { label: g },
          EVENTS.filter((x) => x.group === g).map((x) => el("option", { value: x.key, selected: x.key === d.event }, x.label)))));
      const colSelect = (key, any) => el("select", { onchange: (x) => { d[key] = x.target.value; } },
        any ? el("option", { value: "", selected: !d[key] }, "Any column") : el("option", { value: "", selected: !d[key], disabled: true }, "Choose a column…"),
        // a removed stage: show the truth, selected and not choosable
        gone(key) ? el("option", { value: d[key], selected: true, disabled: true }, "Removed column") : null,
        columnOptions(getStages()).map((c) => el("option", { value: c.key, selected: c.key === d[key] }, c.label)));
      // the stage a rule points at may have been removed: keep it visible so saving does not silently change it
      const gone = (key) => d[key] && !columnOptions(getStages()).some((c) => c.key === d[key]);

      const counter = el("span", { class: "hint hook-count" });
      const text = el("textarea", { rows: 5, value: d.text, maxlength: MAX_TEXT, spellcheck: "false",
        placeholder: d.action === "command" ? "npm run lint --fix" : "Tell the agent what to do at this step.",
        oninput: (x) => { d.text = x.target.value; count(); } });
      const count = () => { counter.textContent = `${[...d.text].length} / ${MAX_TEXT}`; };
      count();

      const action = el("div", { class: "hook-action", role: "group", "aria-label": "What the rule does" },
        ["command", "instruction"].map((a) => el("button", {
          type: "button", class: "btn small " + (d.action === a ? "primary" : "ghost"), "aria-pressed": String(d.action === a),
          disabled: a === "instruction" && !e.instruction, title: a === "instruction" && !e.instruction ? "This event can only run a command" : null,
          onclick: () => { d.action = a; paint(); } }, a === "command" ? "Command" : "Instruction")));

      // the tool matcher as ticks with a short description, plus a field for any other name or pattern
      function matcherField() {
        const m = parseMatcher(d.matcher);
        const summary = el("p", { class: "hint hook-matcher-sum" });
        const sync = () => {
          d.matcher = joinMatcher(m.picked, m.other);
          summary.textContent = d.matcher ? `Runs on: ${d.matcher.split("|").join(", ")}` : "Nothing ticked: runs on every tool.";
        };
        const groupsOf = [...new Set(MATCHER_TOOLS.map((t) => t.group))];
        const box = el("div", { class: "hook-matcher" }, groupsOf.map((g) => el("fieldset", { class: "hook-matcher-group" },
          el("legend", {}, g),
          MATCHER_TOOLS.filter((t) => t.group === g).map((t) => el("label", { class: "hook-tool" },
            el("input", { type: "checkbox", checked: m.picked.has(t.key),
              onchange: (x) => { if (x.target.checked) m.picked.add(t.key); else m.picked.delete(t.key); sync(); } }),
            el("span", { class: "hook-tool-text" },
              el("span", { class: "hook-tool-name" }, t.label || t.key),
              el("span", { class: "hook-tool-desc" }, t.desc)))))));
        const other = el("input", { type: "text", value: m.other, placeholder: "Other tool names or a pattern, e.g. mcp__team__create_task",
          oninput: (x) => { m.other = x.target.value; sync(); } });
        sync();
        return el("div", { class: "field" }, el("label", {}, "Tools \u00b7 optional"), box,
          el("div", { class: "field" }, other), summary);
      }

      const err = (k) => errs[k] ? el("p", { class: "hint hook-err" }, errs[k]) : null;
      box.append(...[
        el("div", { class: "hook-fields" },
          el("div", { class: "field" }, el("label", {}, "Name"), name, err("name")),
          el("div", { class: "field" }, el("label", {}, "Event"), event, err("event"))),
        e.hint ? el("p", { class: "hint" }, e.hint) : null,
        e.matcher ? matcherField() : null,
        e.move ? el("div", { class: "hook-fields" },
          el("div", { class: "field" }, el("label", {}, "From"), colSelect("from", true), gone("from") ? el("p", { class: "hint warn" }, "This column was removed.") : null),
          el("div", { class: "field" }, el("label", {}, "To"), colSelect("to", true), gone("to") ? el("p", { class: "hint warn" }, "This column was removed.") : null)) : null,
        e.column ? el("div", { class: "field" }, el("label", {}, "Column"), colSelect("column", false),
          gone("column") ? el("p", { class: "hint warn" }, "This column was removed. Choose another.") : null, err("column")) : null,
        el("div", { class: "field" }, el("label", {}, "What it does"), action, err("action")),
        el("div", { class: "field" }, el("label", {}, d.action === "command" ? "Command" : "Instruction"), text,
          el("div", { class: "hook-foot" }, err("text"), counter)),
        d.action === "command"
          ? el("p", { class: "hint warn" }, "A command runs on this machine with your user's permissions, without asking.")
          : null,
        el("div", { class: "hook-buttons" },
          el("button", { type: "button", class: "btn ghost", onclick: cancel }, "Cancel"),
          el("button", { type: "submit", class: "btn primary" }, editing === "new" ? "Add hook" : "Save"))].filter(Boolean));
    }

    box.addEventListener("submit", (x) => {
      x.preventDefault();
      for (const k of Object.keys(errs)) delete errs[k];
      Object.assign(errs, validate(d));
      if (Object.keys(errs).length) { paint(); return; }
      save(d);
    });
    paint();
    return box;
  }

  function draw() {
    root.replaceChildren();
    const atMax = rules.length >= MAX_HOOKS;
    root.append(el("div", { class: "section-head" },
      el("div", {}, el("h2", {}, "Hooks"),
        el("p", { class: "hint" }, "Rules for this project: when something happens, run a command or give the agent an instruction. Saved as you change them.")),
      el("button", { type: "button", class: "btn small", disabled: atMax || editing === "new", title: atMax ? `A project can have at most ${MAX_HOOKS} hooks` : null,
        onclick: () => startEdit(null) }, "+ Add hook")));
    if (editing === "new") root.append(el("div", { class: "hook-card" }, form()));
    if (!rules.length && editing !== "new") {
      root.append(el("p", { class: "hint hooks-empty" }, "No hooks yet. Add one to run a check after edits, remind the agent at a step, or react when a task moves."));
      return;
    }
    const grouped = groupByEvent(rules);
    const lastA = grouped.filter((g) => g.event.group === groups()[0]).pop();
    for (const g of grouped) {
      const wrap = el("section", { class: "hook-group" });
      wrap.append(el("h3", {}, g.event.label, el("span", { class: "hint" }, ` \u00b7 ${g.event.group}`)));
      for (const r of g.rules) wrap.append(r.id === editing ? el("div", { class: "hook-card" }, form()) : row(r));
      root.append(wrap);
      // the note under the last Claude Code group
      if (g === lastA) root.append(el("p", { class: "hint" }, "Runs inside every agent run of this project. A hook can block a tool, never approve one."));
    }
  }

  draw();
  load();
  return root;
}

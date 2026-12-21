import { api } from "./api.js";
import { el, toast, agentBody, avatar, kindOf } from "./ui.js";
import { teamCanvas } from "./canvas.js";
import { agentEditor } from "./agent.js";
import { randomAgentName } from "./agent-names.js";
import { confirmDialog } from "./dialog.js";

// team-settings.js: Settings → Team (#/p/<id>/edit?tab=team[&agent=<id>]). The team canvas, full width (who reports to
// whom, reviewers, + Agent, drag to link); the ⚙ on an agent (or a double click) opens its settings in a window. It moved here from the
// project page's Team tab, which is gone (the old #/p/<id>/team[/<agent>] addresses redirect here, app.js).
// The canvas sits outside the project form; the agent's form is a <form> of its own and saves by itself.

export function teamSettings(projectId, startAgent) {
  let project = null;
  let info = { editors: [] };
  let selected = startAgent || null;
  let modal = null; // the open agent settings window: { id, editor, close }
  const canvas = teamCanvas({
    onSelect: (id) => select(id),
    onEdit: (id) => openSettings(id),
    onChanged: () => reload(),
    onCreate: (pos, link) => createAgent(pos, link),
    onDelete: (id) => deleteAgent(id),
    onAdd: () => { location.hash = `#/p/${projectId}/agents/new` + (selected ? `?parent=${selected}` : ""); },
  });
  const root = el("section", { class: "section team-set" },
    el("div", { class: "section-head" }, el("h2", {}, "Team")),
    el("p", { class: "hint" }, "Who reports to whom and who reviews whom. Drag from an agent's edge to link it; double-click empty space for a new agent. The \u2699 on an agent opens its settings."),
    canvas.el);

  async function reload() {
    try {
      project = await api(`/api/projects/${projectId}`);
    } catch (err) {
      toast(err.message);
      return;
    }
    if (selected && !project.agents.some((a) => a.id === selected)) selected = null;
    canvas.render(project, selected);
  }

  function select(id) {
    selected = id;
    canvas.render(project, selected);
  }

  // openSettings: the agent's settings in a window over the page (the same form as before: agent.js agentEditor).
  // Esc / a click outside / x close it, asking first when it has unsaved changes.
  function openSettings(id) {
    const a = project?.agents.find((x) => x.id === id);
    if (!a) return null;
    modal?.close(false);
    select(id);
    const editor = agentEditor({
      projectId, project, info, agent: a,
      onSaved: async () => { m.close(false); await reload(); },
      onDeleted: async () => { m.close(false); selected = null; await reload(); },
    });
    const closeBtn = el("button", { type: "button", class: "modal-close", "aria-label": "Close", title: "Close", onclick: () => m.close(true) }, "\u00d7");
    const dialog = el("div", { class: "modal agent-modal", role: "dialog", "aria-modal": "true", "aria-label": `Settings of ${a.name}` },
      el("div", { class: "agent-modal-head" },
        avatar(a.name, kindOf(a), 30),
        el("div", { class: "grow" }, el("h2", {}, a.name), a.role ? el("p", { class: "hint" }, a.role) : null),
        closeBtn),
      el("div", { class: "agent-modal-body" }, editor.el));
    const overlay = el("div", { class: "modal-overlay" }, dialog);
    let downOnOverlay = false;
    overlay.addEventListener("mousedown", (e) => { downOnOverlay = e.target === overlay; });
    overlay.addEventListener("click", (e) => { if (downOnOverlay && e.target === overlay) m.close(true); });
    const onKey = (e) => {
      if (e.key !== "Escape" || document.querySelector(".hs-dialog-overlay")) return;
      e.preventDefault();
      m.close(true);
    };
    document.addEventListener("keydown", onKey);
    document.body.append(overlay);
    history.replaceState(null, "", `#/p/${projectId}/edit?tab=team&agent=${id}`);
    const m = {
      id, editor,
      async close(ask) {
        if (ask && editor.isDirty() && !(await confirmDialog(`You have unsaved changes to ${a.name}. Discard them?`,
          { title: "Discard your changes?", ok: "Discard", danger: true }))) return;
        document.removeEventListener("keydown", onKey);
        overlay.remove();
        editor.destroy();
        if (modal === m) modal = null;
        history.replaceState(null, "", `#/p/${projectId}/edit?tab=team`);
      },
    };
    modal = m;
    return editor;
  }

  // createAgent: a new agent at pos on the canvas, linked as link says ({parentId, detached}), with a free funny name;
  // its settings open so it gets a role
  async function createAgent(pos, { parentId, detached }) {
    const body = agentBody({
      name: randomAgentName(project.agents.map((a) => a.name)), role: "", model: "sonnet", background: "", instructions: "",
      doneDef: "", tools: ["write", "shell"], responsibilities: "", parentId, reviewerId: null, detached,
      folderId: project.agents.find((x) => x.id === parentId)?.folderId ?? null, // like its lead
    });
    try {
      const a = await api(`/api/projects/${projectId}/agents`, { method: "POST", body });
      if (pos) await api(`/api/agents/${a.id}/position`, { method: "PUT", body: pos });
      selected = a.id;
      await reload();
      openSettings(a.id)?.focusName();
    } catch (err) {
      toast(err.message);
    }
  }

  async function deleteAgent(id) {
    const a = project.agents.find((x) => x.id === id);
    if (!a || !(await confirmDialog(`Delete agent ${a.name}? Its finished tasks stay on the board, without an assignee.`, { ok: "Delete", danger: true }))) return;
    try {
      await api(`/api/agents/${id}`, { method: "DELETE" });
    } catch (err) {
      toast(err.message);
      return;
    }
    if (modal?.id === id) modal.close(false);
    if (selected === id) selected = null;
    await reload();
  }

  const infoLoaded = api("/api/info").then((i) => { info = i; }).catch(() => {});
  // ?agent=<id> in the address (an old Team link, New agent): its settings open once the team and the info are in
  Promise.all([reload(), infoLoaded]).then(() => { if (startAgent) openSettings(startAgent); });
  return { el: root, destroy: () => { modal?.close(false); canvas.destroy(); } };
}

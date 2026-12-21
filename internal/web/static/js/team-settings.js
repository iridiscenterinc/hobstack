import { api } from "./api.js";
import { el, toast, agentBody } from "./ui.js";
import { teamCanvas } from "./canvas.js";
import { agentEditor, editableKey } from "./agent.js";
import { randomAgentName } from "./agent-names.js";
import { confirmDialog } from "./dialog.js";

// team-settings.js: Settings → Team (#/p/<id>/edit?tab=team[&agent=<id>]). The team canvas (who reports to whom,
// reviewers, + Agent, drag to link) and, beside it, the selected agent's details form. It moved here from the
// project page's Team tab, which is gone (the old #/p/<id>/team[/<agent>] addresses redirect here, app.js).
// The canvas and the form sit outside the project form: the agent's form is a <form> of its own and saves by itself.

export function teamSettings(projectId, startAgent) {
  let project = null;
  let info = { editors: [] };
  let selected = startAgent || null;
  let editor = null;
  let editorKey = "";
  const details = el("div", { class: "team-set-details" });
  const canvas = teamCanvas({
    onSelect: (id) => pick(id),
    onEdit: (id) => pick(id),
    onChanged: () => reload(),
    onCreate: (pos, link) => createAgent(pos, link),
    onDelete: (id) => deleteAgent(id),
    onAdd: () => { location.hash = `#/p/${projectId}/agents/new` + (selected ? `?parent=${selected}` : ""); },
  });
  const root = el("section", { class: "section team-set" },
    el("div", { class: "section-head" }, el("h2", {}, "Team")),
    el("p", { class: "hint" }, "Who reports to whom and who reviews whom. Drag from an agent's edge to link it; double-click empty space for a new agent. Pick an agent to change it."),
    el("div", { class: "team-set-grid" }, el("div", { class: "team-set-canvas" }, canvas.el), details));

  async function reload() {
    try {
      project = await api(`/api/projects/${projectId}`);
    } catch (err) {
      toast(err.message);
      return;
    }
    if (selected && !project.agents.some((a) => a.id === selected)) selected = null;
    canvas.render(project, selected);
    renderDetails(false);
  }

  function renderDetails(force) {
    const a = project?.agents.find((x) => x.id === selected);
    if (!a) {
      editor?.destroy();
      editor = null;
      editorKey = "";
      details.replaceChildren(el("p", { class: "empty" }, "Pick an agent on the canvas to change its role, model, lead or reviewer."));
      return null;
    }
    const key = a.id + ":" + editableKey(a, project.agents);
    if (!force && editor && editorKey.startsWith(a.id + ":") && (editor.isDirty() || key === editorKey)) return editor;
    editor?.destroy();
    editorKey = key;
    editor = agentEditor({
      projectId, project, info, agent: a,
      onSaved: () => reload(),
      onDeleted: async () => { selected = null; editor = null; await reload(); },
    });
    details.replaceChildren(editor.el);
    return editor;
  }

  // leave: true when the open form has no unsaved changes, or the user gives them up
  async function leave() {
    if (!editor || !editor.isDirty()) return true;
    const name = project.agents.find((x) => x.id === selected)?.name || "the agent";
    const yes = await confirmDialog(`You have unsaved changes to ${name}. Discard them?`, { title: "Discard your changes?", ok: "Discard", danger: true });
    if (yes) { editor?.destroy(); editor = null; }
    return yes;
  }

  async function pick(id) {
    if (id !== selected && !(await leave())) { canvas.render(project, selected); return; }
    selected = id;
    canvas.render(project, selected);
    renderDetails(true);
    history.replaceState(null, "", `#/p/${projectId}/edit?tab=team${id ? "&agent=" + id : ""}`);
  }

  // createAgent: a new agent at pos on the canvas, linked as link says ({parentId, detached}), with a free funny name
  async function createAgent(pos, { parentId, detached }) {
    if (!(await leave())) return;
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
      renderDetails(true)?.focusName();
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
    if (selected === id) { editor?.destroy(); editor = null; selected = null; }
    await reload();
  }

  api("/api/info").then((i) => { info = i; if (selected) renderDetails(true); }).catch(() => {});
  reload();
  return { el: root, isDirty: () => !!editor?.isDirty(), destroy: () => { editor?.destroy(); canvas.destroy(); } };
}

// devbar.js: the git and Docker status bar at the bottom of a project's pages (one segment per folder) and its
// panels. The data: GET /api/projects/{id}/devstate (the bar), .../git/{folder} and .../docker/{folder} (the
// panels), internal/web/devstate.go. Actions are refused (409) while an agent works in the same checkout; the
// panels disable them with the server's sentence. Texts and rules: devbar-logic.js (tested).
import { api } from "./api.js";
import { el, svg, toast } from "./ui.js";
import { confirmDialog } from "./dialog.js";
import { segments, ago } from "./devbar-logic.js";

const POLL_MS = 20000;

// 16 px icons (stroke)
const ICONS = {
  branch: ["M5 2.5v8", "M5 10.5a2 2 0 1 0 0 4 2 2 0 0 0 0-4z", "M11 3.5a2 2 0 1 0 0 4 2 2 0 0 0 0-4z", "M11 7.5c0 2.5-3 2.5-5.6 3.6"],
  cube: ["M8 1.8l5.7 3.1v6.2L8 14.2l-5.7-3.1V4.9z", "M2.3 4.9L8 8l5.7-3.1", "M8 8v6.2"],
  fetch: ["M13 8a5 5 0 1 1-1.5-3.6", "M13 2.5v3h-3"],
  pull: ["M8 2.5v8.5", "M4.5 7.5L8 11l3.5-3.5", "M3 13.5h10"],
  push: ["M8 13.5V5", "M4.5 8.5L8 5l3.5 3.5", "M3 2.5h10"],
  chevron: ["M4.5 6.5L8 10l3.5-3.5"],
};
export function devIcon(kind, cls = "devbar-icon") {
  return svg("svg", { class: cls, width: 14, height: 14, viewBox: "0 0 16 16", fill: "none", stroke: "currentColor",
    "stroke-width": 1.4, "stroke-linejoin": "round", "stroke-linecap": "round", "aria-hidden": "true" },
    ICONS[kind].map((d) => svg("path", { d })));
}

// arrows: "↑3 ↓0" with the arrows colored by the theme's classes
const arrows = (ahead, behind) => [
  el("span", { class: "devbar-up" + (ahead ? " on" : "") }, "↑ ", String(ahead)),
  el("span", { class: "devbar-down" + (behind ? " on" : "") }, "↓ ", String(behind)),
];

// mountDevbar: the bar for the project. openFile(folderId, path) opens a file in the code explorer;
// ask(text) / agents() serve "Ask <agent> to fix it" (devbar-docker.js).
export function mountDevbar({ projectId, getProject, openFile, prefillChat }) {
  const bar = el("div", { class: "devbar", role: "status", "aria-label": "Git and Docker" });
  // the last answer of this project, kept across visits: the bar is drawn at once from it (no pop-in while the
  // first read, which can wait on Docker, runs), then refreshed
  let dev = readCache(projectId);
  let panel = null;       // the open panel: { kind, folderId, node, chip, refresh }
  let timer = 0;
  let loading = false;
  let gone = false;

  async function refresh() {
    if (gone || loading) return;
    loading = true;
    try {
      dev = await api(`/api/projects/${projectId}/devstate`);
      writeCache(projectId, dev);
      draw();
      panel?.refresh();
    } catch { /* the bar stays as it was: a slow or failed read is not an error for the user */ }
    finally { loading = false; }
  }

  function draw() {
    const narrow = window.innerWidth < 760;
    const segs = segments(dev, { narrow });
    bar.hidden = segs.length === 0;
    bar.replaceChildren(...segs.map((s) => segment(s)));
    if (panel) { // the chip was redrawn: keep the panel anchored to the new one
      const chip = bar.querySelector(`[data-panel="${panel.kind}-${panel.folderId}"]`);
      if (chip) { panel.chip = chip; chip.classList.add("open"); place(); } else closePanel();
    }
  }

  function segment(s) {
    const parts = [];
    if (s.git) {
      const g = s.git;
      parts.push(el("button", { type: "button", class: "devbar-chip devbar-branch", "data-panel": `git-${s.folderId}`,
        title: `Git: ${g.branch}${s.label ? ` (${s.label})` : ""}`, onclick: (e) => togglePanel("git", s.folderId, e.currentTarget) },
        devIcon("branch"), s.label ? el("span", { class: "devbar-folder" }, s.label) : null,
        el("span", { class: "devbar-mono" }, g.branch)));
      if (g.vsBase) parts.push(el("span", { class: "devbar-item devbar-vs" }, arrows(g.vsBase.ahead, g.vsBase.behind), ` vs ${g.vsBase.base}`));
      if (g.changed) parts.push(el("span", { class: "devbar-item devbar-changed" }, el("span", { class: "devbar-dot" }), g.changed));
      if (g.remote) parts.push(el("span", { class: "devbar-item devbar-remote" }, g.remote));
    }
    if (s.docker) {
      const d = s.docker;
      if (s.git) parts.push(el("span", { class: "devbar-sep", "aria-hidden": "true" }));
      parts.push(el("button", { type: "button", class: "devbar-chip devbar-docker", "data-panel": `docker-${s.folderId}`,
        title: "Docker" + (d.note ? `: ${d.note}` : ""), onclick: (e) => togglePanel("docker", s.folderId, e.currentTarget) },
        devIcon("cube"),
        // a note already names Docker ("Docker not running"); otherwise the label, then the profile and counts
        d.note ? el("span", { class: "devbar-note" }, d.note) : [el("span", {}, "Docker"),
          el("span", { class: "devbar-profile" }, d.profile),
          el("span", { class: "devbar-count ok", title: `${d.running} running` }, el("span", { class: "devbar-dot" }), String(d.running)),
          d.stopped ? el("span", { class: "devbar-count bad", title: `${d.stopped} stopped` }, el("span", { class: "devbar-dot" }), String(d.stopped)) : null,
        ]));
    }
    return el("div", { class: "devbar-seg" }, parts);
  }

  // ---------- panels ----------
  function togglePanel(kind, folderId, chip) {
    if (panel && panel.kind === kind && panel.folderId === folderId) { closePanel(); return; }
    closePanel();
    const node = el("div", { class: "devbar-panel", role: "dialog", "aria-label": kind === "git" ? "Git" : "Docker" });
    panel = { kind, folderId, node, chip, refresh: () => {} };
    chip.classList.add("open");
    document.body.append(node);
    const ctx = { projectId, folderId, node, getProject, openFile, prefillChat, refreshBar: refresh, place, close: closePanel,
      folderName: () => (dev?.folders || []).find((f) => f.id === folderId)?.name || "" };
    panel.refresh = kind === "git" ? gitPanel(ctx) : dockerPanelLoader(ctx);
    place();
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", place);
  }
  function closePanel() {
    if (!panel) return;
    panel.chip?.classList.remove("open");
    panel.node.remove();
    panel = null;
    document.removeEventListener("pointerdown", outside, true);
    document.removeEventListener("keydown", onKey);
    window.removeEventListener("resize", place);
  }
  // above the bar, aligned with its chip and kept on screen
  function place() {
    if (!panel) return;
    const r = panel.chip.getBoundingClientRect();
    const top = bar.getBoundingClientRect().top;
    const w = panel.node.offsetWidth;
    const left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8));
    Object.assign(panel.node.style, { left: `${left}px`, bottom: `${Math.max(8, window.innerHeight - top + 6)}px` });
  }
  const outside = (e) => {
    if (!panel) return;
    if (panel.node.contains(e.target) || panel.chip.contains(e.target)) return;
    if (e.target.closest?.(".hs-dialog-overlay, .modal-overlay, .devbar-modal")) return; // its own dialogs
    closePanel();
  };
  const onKey = (e) => {
    if (e.key !== "Escape" || document.querySelector(".hs-dialog-overlay, .devbar-modal")) return;
    closePanel();
  };

  // the Docker panel lives in devbar-docker.js, loaded the first time it opens
  function dockerPanelLoader(ctx) {
    let real = null;
    import("./devbar-docker.js").then((m) => { if (panel?.node === ctx.node) { real = m.dockerPanel(ctx); place(); } })
      .catch((err) => toast(err.message));
    return () => real?.();
  }

  // polling while the page is visible; a focus refreshes at once
  const tick = () => { if (document.visibilityState === "visible") refresh(); };
  timer = setInterval(tick, POLL_MS);
  const onFocus = () => refresh();
  window.addEventListener("focus", onFocus);
  let resizeT = 0;
  const onResize = () => { clearTimeout(resizeT); resizeT = setTimeout(() => dev && draw(), 150); };
  window.addEventListener("resize", onResize);
  // no answer known yet (the project's first visit): the bar stays, empty, until the first read says otherwise
  if (dev) draw();
  refresh();

  return {
    el: bar,
    refresh,
    destroy() {
      gone = true;
      clearInterval(timer);
      closePanel();
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("resize", onResize);
    },
  };
}

// readCache / writeCache: the last /devstate answer per project (localStorage "hobstack-devbar-<pid>").
const CACHE = (pid) => `hobstack-devbar-${pid}`;
function readCache(pid) {
  try { return JSON.parse(localStorage.getItem(CACHE(pid)) || "null"); } catch { return null; }
}
function writeCache(pid, dev) {
  try { localStorage.setItem(CACHE(pid), JSON.stringify(dev)); } catch { /* storage full: the bar just waits next time */ }
}

// runAction posts an action; a refusal (409) or a failed command is told in a toast. Returns the answer or null.
export async function runAction(path, body, okText) {
  try {
    const r = await api(path, { method: "POST", body });
    if (r && r.ok === false) {
      const line = String(r.output || "").trim().split("\n").filter(Boolean).pop() || "the command failed";
      toast(line);
      return r;
    }
    if (okText) toast(okText, "ok");
    return r;
  } catch (err) {
    toast(err.message);
    return null;
  }
}

// ---------- the Git panel ----------
function gitPanel(ctx) {
  const { projectId, folderId, node } = ctx;
  const base = `/api/projects/${projectId}/git/${folderId}`;
  let data = null;
  let showFiles = false;
  let tab = "local";   // the branches shown: local | remote
  let working = false; // an action is running from this panel

  async function load() {
    try { data = await api(base); } catch (err) { node.replaceChildren(el("div", { class: "devbar-panel-empty" }, err.message)); return; }
    draw();
  }

  async function act(action, body, okText) {
    if (working) return;
    working = true;
    draw();
    await runAction(`${base}/${action}`, body, okText);
    working = false;
    await load();
    ctx.refreshBar();
  }

  function draw() {
    if (!data) return;
    const st = data.state;
    if (!st.repo) { node.replaceChildren(el("div", { class: "devbar-panel-empty" }, "This folder is not a git repository.")); return; }
    const busy = data.busy || "";
    const off = !!busy || working;
    const changes = data.changes || { files: [], total: 0 };
    const added = changes.files.reduce((n, f) => n + (f.added || 0), 0);
    const deleted = changes.files.reduce((n, f) => n + (f.deleted || 0), 0);
    const pid = projectId;

    const head = el("div", { class: "devbar-panel-head" },
      devIcon("branch"), el("strong", { class: "devbar-mono" }, st.branch),
      st.base && st.base !== st.branch ? el("span", { class: "devbar-muted" }, `from ${st.base}`) : null,
      el("span", { class: "grow" }),
      el("span", { class: "devbar-muted" }, st.worktree || ""));

    // a click on a branch switches to it, after a confirm (refused while an agent works there)
    const switchTo = async (name, body, okText, question, ok) => {
      if (off) return;
      if (!(await confirmDialog(question, { ok }))) return;
      act("switch", body, okText);
    };
    const tip = (text) => (busy ? `${text} — ${busy}` : text);
    const rows = (data.branches || []).map((b) => el(b.current ? "div" : "button", {
      type: b.current ? null : "button", class: "devbar-branch-row" + (b.current ? " current" : " pick"), disabled: !b.current && off ? true : null,
      title: b.current ? `${b.name}: the current branch` : tip(`Switch to ${b.name}`),
      onclick: b.current ? null : (e) => { if (e.target.closest("a")) return; switchTo(b.name, { branch: b.name }, `Switched to ${b.name}`,
        `Switch to ${b.name}? The folder's files change to that branch.`, "Switch"); } },
      el("span", { class: "devbar-mono devbar-bname" }, b.name),
      el("span", { class: "devbar-counts" }, arrows(b.ahead, b.behind), " ",
        el("span", { class: "devbar-muted" }, b.vsUpstream ? b.upstream : (b.current || b.name !== st.base ? st.base || "" : ""))),
      el("span", { class: "devbar-who" }, b.agent ? `${b.agent}, ${ago(b.last)}` : ""),
      b.taskId ? el("a", { class: "devbar-task", href: `#/p/${pid}/tasks/${b.taskId}` }, b.taskRef) : el("span")));

    // the remote branches (as of the last fetch): one with no local copy is checked out as a new local branch
    const remotes = data.remotes || [];
    const remoteRows = remotes.map((b) => {
      const here = b.local && b.local === st.branch;
      const what = b.local ? (here ? "current" : `local: ${b.local}`) : "not local";
      const onclick = here ? null : () => (b.local
        ? switchTo(b.local, { branch: b.local }, `Switched to ${b.local}`, `Switch to ${b.local}? The folder's files change to that branch.`, "Switch")
        : switchTo(b.name, { branch: b.name, remote: true }, `Checked out ${b.name}`,
          `Check out ${b.name}? It becomes a local branch tracking the remote one, and the folder's files change to it.`, "Check out"));
      return el(here ? "div" : "button", { type: here ? null : "button", class: "devbar-branch-row devbar-remote-row" + (here ? " current" : " pick"),
        disabled: !here && off ? true : null, title: here ? `${b.name}: the current branch's remote` : tip(b.local ? `Switch to ${b.local}` : `Check out ${b.name}`), onclick },
        el("span", { class: "devbar-mono devbar-bname" }, b.name),
        el("span", { class: "devbar-counts" }, arrows(b.ahead, b.behind), " ", el("span", { class: "devbar-muted" }, st.base || "")),
        el("span", { class: "devbar-who" }, b.author ? `${b.author}, ${ago(b.when)}` : ""),
        el("span", { class: "devbar-local" + (b.local ? "" : " none") }, what));
    });
    const tabBtn = (key, label) => el("button", { type: "button", class: "devbar-tab" + (tab === key ? " on" : ""), "aria-pressed": tab === key ? "true" : "false",
      onclick: () => { tab = key; draw(); } }, label);
    const tabs = el("div", { class: "devbar-tabs" },
      tabBtn("local", `Local ${(data.branches || []).length}`), tabBtn("remote", `Remote ${remotes.length}`),
      el("span", { class: "grow" }),
      tab === "remote" ? el("span", { class: "devbar-muted devbar-fetched" }, data.lastFetch ? `fetched ${ago(data.lastFetch)}` : "as of the last fetch") : null);
    const branchList = tab === "remote"
      ? (remoteRows.length ? el("div", { class: "devbar-branches" }, remoteRows)
        : el("div", { class: "devbar-panel-empty" }, "No remote branches. Fetch to read them, or Push to create one."))
      : el("div", { class: "devbar-branches" }, rows);

    const files = showFiles ? el("div", { class: "devbar-files" },
      el("div", { class: "devbar-label" }, `CHANGED FILES`, el("span", { class: "devbar-muted" }, ` ${changes.total}, uncommitted`)),
      changes.files.map((f) => {
        const slash = f.path.lastIndexOf("/");
        const dir = slash >= 0 ? f.path.slice(0, slash + 1) : "";
        const name = f.path.slice(slash + 1);
        // the diff window: only what changed, every changed file one arrow away
        const open = () => import("./devbar-diff.js").then((m) => m.openDiff({ projectId, folderId, files: changes.files,
          start: f.path, openFile: (folder, path) => { ctx.close(); ctx.openFile(folder, path); } })).catch((err) => toast(err.message));
        return el("button", { type: "button", class: "devbar-file", onclick: open, title: `${f.path}: show the changes` },
          el("span", { class: `devbar-letter l-${f.letter === "?" ? "new" : f.letter}` }, f.letter),
          el("span", { class: "devbar-fpath" }, el("span", { class: "devbar-muted" }, dir), name),
          el("span", { class: "devbar-plus" }, f.added ? `+${f.added}` : ""),
          el("span", { class: "devbar-minus" }, f.deleted ? `-${f.deleted}` : ""));
      }),
      changes.total > changes.files.length ? el("div", { class: "devbar-muted devbar-more" }, `${changes.total - changes.files.length} more not shown`) : null) : null;

    const iconBtn = (kind, label, action, okText, disabled) => el("button", { type: "button", class: "btn small devbar-icon-btn",
      title: disabled && busy ? `${label} — ${busy}` : label, "aria-label": label, disabled: disabled || working,
      onclick: () => act(action, null, okText) }, devIcon(kind));

    node.replaceChildren(...[
      head,
      tabs,
      branchList,
      files,
      el("div", { class: "devbar-panel-foot" },
        iconBtn("fetch", "Fetch: update the remote's branches", "fetch", "Fetched", false),
        iconBtn("pull", "Pull (fast-forward only)", "pull", "Pulled", !!busy),
        iconBtn("push", st.hasUpstream ? `Push to ${st.upstream}` : "Push (sets the upstream on origin)", "push", "Pushed", !!busy),
        el("button", { type: "button", class: "btn small devbar-files-btn", disabled: !changes.total, "aria-expanded": showFiles ? "true" : "false",
          onclick: () => { showFiles = !showFiles; draw(); ctx.place(); } },
          "Changed files", el("span", { class: "devbar-amber" }, String(changes.total)),
          added ? el("span", { class: "devbar-plus" }, `+${added}`) : null, deleted ? el("span", { class: "devbar-minus" }, `-${deleted}`) : null,
          devIcon("chevron")),
        busy ? el("span", { class: "devbar-busy", title: busy }, "agent working") : null,
        working ? el("span", { class: "devbar-muted" }, "working…") : null),
    ].filter(Boolean));
    ctx.place();
  }

  node.append(el("div", { class: "devbar-panel-empty" }, "Loading…"));
  load();
  return load;
}


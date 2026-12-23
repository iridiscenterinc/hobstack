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
  external: ["M9 3h4v4", "M13 3L7.5 8.5", "M11.5 9.5V13h-8.5V4.5H6.5"],
  trash: ["M3 4.5h10", "M6.5 4.5V3h3v1.5", "M4.5 4.5l.6 8.5h5.8l.6-8.5", "M7 7v3.8", "M9 7v3.8"],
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
    return told(await api(path, { method: "POST", body }), okText);
  } catch (err) {
    toast(err.message);
    return null;
  }
}

// told: a failed command's last output line, else okText, in a toast; returns the answer.
function told(r, okText) {
  if (r && r.ok === false) {
    toast(String(r.output || "").trim().split("\n").filter(Boolean).pop() || "the command failed");
    return r;
  }
  if (okText) toast(okText, "ok");
  return r;
}

// panelCache: the last answer of a panel (git / docker) per project and folder, in memory and in localStorage
// ("hobstack-devbar-panel-<kind>-<pid>-<folder>"), so a panel opens at once with what it showed last, also after a
// reload, and is read again in the background. set returns false when the answer did not change (no redraw).
const panelMem = new Map();
export const panelCache = {
  key: (kind, pid, folder) => `hobstack-devbar-panel-${kind}-${pid}-${folder}`,
  get(key) {
    if (panelMem.has(key)) return JSON.parse(panelMem.get(key));
    try {
      const raw = localStorage.getItem(key);
      if (raw) { panelMem.set(key, raw); return JSON.parse(raw); }
    } catch { /* unreadable: read it again */ }
    return null;
  },
  set(key, data) {
    const raw = JSON.stringify(data);
    if (panelMem.get(key) === raw) return false;
    panelMem.set(key, raw);
    try { localStorage.setItem(key, raw); } catch { /* storage full: memory only */ }
    return true;
  },
};

// ---------- the Git panel ----------
function gitPanel(ctx) {
  const { projectId, folderId, node } = ctx;
  const base = `/api/projects/${projectId}/git/${folderId}`;
  let data = null;
  let tab = "local";   // the branches shown: local | remote
  let working = false; // an action is running from this panel

  const cacheKey = panelCache.key("git", projectId, folderId);
  // always: redraw even when the answer is the same (after an action, to drop "working…")
  async function load(always = false) {
    let fresh;
    try { fresh = await api(base); } catch (err) {
      if (!data) node.replaceChildren(el("div", { class: "devbar-panel-empty" }, err.message));
      return;
    }
    const changed = panelCache.set(cacheKey, fresh);
    if (changed || !data || always) { data = fresh; draw(); }
    else data = fresh;
  }

  async function act(action, body, okText) {
    if (working) return;
    working = true;
    draw();
    await runAction(`${base}/${action}`, body, okText);
    working = false;
    await load(true);
    ctx.refreshBar();
  }

  // the delete call: a not-merged answer comes back quietly (the panel then asks about force), the rest is told like
  // any action
  async function runDelete(name, force) {
    try {
      const r = await api(`${base}/delete-branch`, { method: "POST", body: { branch: name, force } });
      return r && r.notMerged ? r : told(r, `Deleted ${name}`);
    } catch (err) {
      toast(err.message);
      return null;
    }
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
      devIcon("branch"), el("strong", { class: "devbar-mono", title: st.branch }, st.branch),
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
    // delete a local branch: git branch -d after a confirm; one with unmerged commits asks again before -D
    const deleteBranch = async (b) => {
      if (working) return;
      const baseNote = b.name === st.base ? ` It is the base branch the others are compared to.` : "";
      if (!(await confirmDialog(`Delete the branch ${b.name}?${baseNote} The remote branch, if any, stays.`, { ok: "Delete", danger: true }))) return;
      working = true;
      draw();
      let r = await runDelete(b.name, false);
      if (r && r.notMerged) {
        working = false;
        draw();
        if (await confirmDialog(`Delete ${b.name} anyway? Its commits are not merged into ${st.base || "the current branch"} or its upstream; they are lost unless another branch has them.`,
          { title: `${b.name} is not merged`, ok: "Delete anyway", danger: true })) {
          working = true;
          draw();
          r = await runDelete(b.name, true);
        }
      }
      working = false;
      await load(true);
      ctx.refreshBar();
    };
    // only the current branch shows ↑ / ↓ (from the panel's state, no extra git call): against its upstream when it is
    // the base branch, else against the base
    const vsUp = st.branch === st.base;
    const currentName = (b) => el("span", { class: "devbar-bcell" },
      el("span", { class: "devbar-mono devbar-bname", title: b.name }, b.name),
      vsUp && !st.hasUpstream ? null : el("span", { class: "devbar-counts" },
        arrows(vsUp ? st.ahead || 0 : st.baseAhead || 0, vsUp ? st.behind || 0 : st.baseBehind || 0),
        " ", el("span", { class: "devbar-muted" }, vsUp ? st.upstream : st.base || "")));
    const rows = (data.branches || []).map((b) => el("div", { class: "devbar-branch-line" }, el(b.current ? "div" : "button", {
      type: b.current ? null : "button", class: "devbar-branch-row" + (b.current ? " current" : " pick"), disabled: !b.current && off ? true : null,
      title: b.current ? `${b.name}: the current branch` : tip(`Switch to ${b.name}`),
      onclick: b.current ? null : (e) => { if (e.target.closest("a")) return; switchTo(b.name, { branch: b.name }, `Switched to ${b.name}`,
        `Switch to ${b.name}? The folder's files change to that branch.`, "Switch"); } },
      b.current ? currentName(b) : el("span", { class: "devbar-mono devbar-bname", title: b.name }, b.name),
      el("span", { class: "devbar-who" }, b.agent ? `${b.agent}, ${ago(b.last)}` : ""),
      b.taskId ? el("a", { class: "devbar-task", href: `#/p/${pid}/tasks/${b.taskId}` }, b.taskRef) : el("span")),
      b.current ? el("span", { class: "devbar-del-spacer" })
        : el("button", { type: "button", class: "devbar-del", disabled: working ? true : null, title: `Delete ${b.name}`,
          "aria-label": `Delete ${b.name}`, onclick: () => deleteBranch(b) }, devIcon("trash"))));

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
        el("span", { class: "devbar-mono devbar-bname", title: b.name }, b.name),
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

    // Changed files: the diff window with every changed file on the left (only what changed)
    const openChanged = () => import("./devbar-diff.js").then((m) => m.openDiff({ projectId, folderId, files: changes.files,
      more: changes.total - changes.files.length,
      openFile: (folder, path) => { ctx.close(); ctx.openFile(folder, path); } })).catch((err) => toast(err.message));

    const iconBtn = (kind, label, action, okText, disabled) => el("button", { type: "button", class: "btn small devbar-icon-btn",
      title: disabled && busy ? `${label} — ${busy}` : label, "aria-label": label, disabled: disabled || working,
      onclick: () => act(action, null, okText) }, devIcon(kind));

    node.replaceChildren(...[
      head,
      tabs,
      branchList,
      el("div", { class: "devbar-panel-foot" },
        iconBtn("fetch", "Fetch: update the remote's branches", "fetch", "Fetched", false),
        iconBtn("pull", "Pull (fast-forward only)", "pull", "Pulled", !!busy),
        iconBtn("push", st.hasUpstream ? `Push to ${st.upstream}` : "Push (sets the upstream on origin)", "push", "Pushed", !!busy),
        el("button", { type: "button", class: "btn small devbar-files-btn", disabled: !changes.total,
          title: "The uncommitted changes, file by file", onclick: openChanged },
          "Changed files", el("span", { class: "devbar-amber" }, String(changes.total)),
          added ? el("span", { class: "devbar-plus" }, `+${added}`) : null, deleted ? el("span", { class: "devbar-minus" }, `-${deleted}`) : null),
        busy ? el("span", { class: "devbar-busy", title: busy }, "agent working") : null,
        working ? el("span", { class: "devbar-muted" }, "working…") : null),
    ].filter(Boolean));
    ctx.place();
  }

  // the last answer is drawn at once (no "Loading…" on every open), then read again and redrawn
  data = panelCache.get(cacheKey);
  if (data) draw();
  else node.append(el("div", { class: "devbar-panel-empty" }, "Loading…"));
  load();
  return load;
}


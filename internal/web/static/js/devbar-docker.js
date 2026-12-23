// devbar-docker.js: the Docker panel of the status bar (devbar.js): the daemon, the active profile (the picker,
// devbar-picker.js), the services with port / status / since and Logs, the stopped service's last log line, Start /
// Restart all / Ask <agent> to fix it / Stop all. Data: GET /api/projects/{id}/docker/{folder}.
import { api } from "./api.js";
import { el, toast } from "./ui.js";
import { confirmDialog } from "./dialog.js";
import { devIcon, runAction, panelCache } from "./devbar.js";
import { ago, duration, askText, firstStopped, serviceStatus } from "./devbar-logic.js";

const DAEMON = {
  running: "daemon running",
  down: "daemon not running",
  missing: "Docker is not installed",
  compose_v1: "Docker Compose v2 needed",
};

// askAgents: who can get "Ask <agent> to fix it": the folder's own agents (a project with several folders), the
// one working there first, then the root lead.
export function askAgents(project, folderId) {
  const agents = (project?.agents || []).filter((a) => !a.detached);
  const first = project?.folders?.[0]?.id;
  const many = (project?.folders || []).length > 1;
  const own = many ? agents.filter((a) => !a.isRoot && (a.folderId ?? first) === folderId) : [];
  own.sort((a, b) => Number(!!b.activeRunId) - Number(!!a.activeRunId));
  const roots = agents.filter((a) => a.isRoot);
  const out = [...own, ...roots];
  return out.length ? out : agents.slice(0, 1);
}

// portCells: the published ports; a running web service's are links to its page.
function portCells(s, up) {
  const ports = s.ports ? s.ports.split(", ") : [];
  const web = new Map(up ? (s.web || []).map((w) => [String(w.port), w.url]) : []);
  return ports.flatMap((p, i) => [i ? " " : null, web.has(p)
    ? el("a", { class: "devbar-port-link", href: web.get(p), target: "_blank", rel: "noopener", title: `Open ${web.get(p)}` }, p)
    : p]).filter((x) => x !== null);
}

export function dockerPanel(ctx) {
  const { projectId, folderId, node } = ctx;
  const base = `/api/projects/${projectId}/docker/${folderId}`;
  let data = null;
  let working = false;

  // the last answer is drawn at once; the read in the background redraws only when something changed (a compose
  // file found elsewhere, a service started...), never with "Loading…" again
  const cacheKey = panelCache.key("docker", projectId, folderId);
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

  async function ask(agent, s) {
    let logs = "";
    try { logs = (await api(`${base}/logs?service=${encodeURIComponent(s.name)}&tail=20`)).lines; } catch { /* the message goes without them */ }
    ctx.close();
    ctx.prefillChat(agent.id, askText(s.name, s.exitCode, s.since, logs));
  }

  function draw() {
    if (!data) return;
    const daemon = data.daemon?.state || "missing";
    const busy = data.busy || "";
    const off = !!busy || working;
    const files = data.files || [];
    const profile = data.profile || { name: "Default" };
    const nFiles = (data.selection?.files || []).length;

    const head = el("div", { class: "devbar-panel-head" },
      devIcon("cube"), el("strong", {}, "Docker"),
      el("span", { class: "devbar-daemon " + (daemon === "running" ? "ok" : "bad") }, el("span", { class: "devbar-dot" }), DAEMON[daemon] || daemon),
      el("span", { class: "grow" }),
      files.length && daemon === "running" ? el("button", { type: "button", class: "devbar-profile-btn", title: "Choose what starts",
        onclick: () => openPicker() },
        "Profile: ", el("strong", {}, profile.name), el("span", { class: "devbar-muted" }, ` ${nFiles} compose file${nFiles === 1 ? "" : "s"}`),
        devIcon("chevron")) : null);

    if (daemon !== "running") {
      const hint = daemon === "down" ? "Start Docker Desktop (or the docker service), then refresh."
        : daemon === "compose_v1" ? "HobStack uses `docker compose` (v2): update Docker or install the compose plugin."
          : "Install Docker to see and start this folder's services.";
      node.replaceChildren(head, el("div", { class: "devbar-panel-empty" }, hint));
      ctx.place();
      return;
    }
    if (!files.length) {
      node.replaceChildren(head, el("div", { class: "devbar-panel-empty" }, "No compose file in this folder."));
      ctx.place();
      return;
    }

    const services = data.services || [];
    const rows = services.map((s) => {
      const up = s.state === "running" || s.state === "restarting";
      const stopped = s.state === "exited" || s.state === "dead";
      return el("div", { class: "devbar-svc-row" },
        el("span", { class: "devbar-svc-name devbar-mono" }, el("span", { class: "devbar-dot " + (up ? "ok" : stopped ? "bad" : "idle") }), s.name),
        el("span", { class: "devbar-mono devbar-muted devbar-ports" }, portCells(s, up)),
        el("span", { class: up ? "devbar-ok" : stopped ? "devbar-bad" : "devbar-muted" }, serviceStatus(s)),
        el("span", { class: "devbar-muted" }, up ? duration(s.since) : ago(s.since)),
        s.state ? el("button", { type: "button", class: "btn small", onclick: () => openLogs(s.name) }, "Logs") : el("span"));
    });

    // the running web services' pages, one click to the browser
    const links = services.filter((s) => s.state === "running").flatMap((s) => (s.web || []).map((w) => ({ service: s.name, ...w })));
    const webBox = links.length ? el("div", { class: "devbar-web" },
      el("span", { class: "devbar-label devbar-web-label" }, "OPEN IN BROWSER"),
      links.map((w) => el("a", { class: "devbar-web-link", href: w.url, target: "_blank", rel: "noopener", title: `Open ${w.url}` },
        el("span", { class: "devbar-dot ok" }), el("span", {}, w.service), el("span", { class: "devbar-mono" }, w.url.replace(/^https?:\/\//, "")),
        devIcon("external")))) : null;

    const last = data.lastLine;
    const stoppedBox = last ? el("div", { class: "devbar-stopped" },
      el("div", { class: "devbar-stopped-title" }, `${last.service} stopped${last.since ? " " + ago(last.since) : ""}`),
      last.line ? el("div", { class: "devbar-mono" }, `last log line: ${last.line}`) : null) : null;

    const first = firstStopped(services);
    const agents = askAgents(ctx.getProject(), folderId);
    const askBtn = first && agents.length ? (agents.length === 1
      ? el("button", { type: "button", class: "btn small", onclick: () => ask(agents[0], first) }, `Ask ${agents[0].name} to fix it`)
      : (() => {
        const menu = el("details", { class: "menu devbar-switch" },
          el("summary", { class: "btn small" }, `Ask ${agents[0].name} to fix it`),
          el("div", { class: "menu-panel devbar-switch-panel" },
            agents.map((a) => el("button", { type: "button", class: "devbar-switch-item", onclick: () => { menu.open = false; ask(a, first); } }, a.name))));
        return menu;
      })()) : null;
    const t = (label) => (busy ? `${label} — ${busy}` : label);

    node.replaceChildren(...[
      head,
      webBox,
      data.error ? el("div", { class: "devbar-stopped" }, el("div", { class: "devbar-stopped-title" }, "docker compose says"),
        el("div", { class: "devbar-mono" }, data.error)) : null,
      services.length ? el("div", { class: "devbar-svc" },
        el("div", { class: "devbar-svc-row devbar-svc-head" }, el("span", {}, "SERVICE"), el("span", {}, "PORT"), el("span", {}, "STATUS"),
          el("span", {}, "SINCE"), el("span")),
        rows) : null,
      stoppedBox,
      el("div", { class: "devbar-panel-foot" },
        first ? el("button", { type: "button", class: "btn small primary", disabled: off, title: t(`Start ${first.name}`),
          onclick: () => act("up", { services: [first.name] }, `Started ${first.name}`) }, `Start ${first.name}`)
          : el("button", { type: "button", class: "btn small", disabled: off, title: t(data.command || "Start"),
            onclick: () => act("up", {}, "Started") }, "Start"),
        el("button", { type: "button", class: "btn small", disabled: off, title: t("Restart every service"),
          onclick: () => act("restart", {}, "Restarted") }, "Restart all"),
        askBtn,
        el("span", { class: "grow" }),
        busy ? el("span", { class: "devbar-busy", title: busy }, "agent working") : null,
        working ? el("span", { class: "devbar-muted" }, "working…") : null,
        // Stop all only while something runs: nothing to stop otherwise
        !services.some((s) => s.state === "running" || s.state === "restarting") ? null
          : el("button", { type: "button", class: "btn small danger devbar-stop-all", disabled: off, title: t("Stop every service"),
          onclick: async () => {
            if (!(await confirmDialog(`Stop all services of ${ctx.folderName() || "this folder"}?`, { ok: "Stop all", danger: true }))) return;
            act("stop", {}, "Stopped");
          } }, "Stop all")),
    ].filter(Boolean));
    ctx.place();
  }

  // the logs of a service in a modal: the last 200 lines, Refresh, Copy
  function openLogs(service) {
    const pre = el("pre", { class: "devbar-logs" }, "Loading…");
    const loadLogs = async () => {
      try { pre.textContent = (await api(`${base}/logs?service=${encodeURIComponent(service)}`)).lines || "(no output)"; pre.scrollTop = pre.scrollHeight; }
      catch (err) { pre.textContent = err.message; }
    };
    const close = () => { overlay.remove(); document.removeEventListener("keydown", onKey, true); };
    const onKey = (e) => { if (e.key === "Escape") { e.stopPropagation(); close(); } };
    const overlay = el("div", { class: "devbar-modal", onclick: (e) => { if (e.target === overlay) close(); } },
      el("div", { class: "devbar-modal-box", role: "dialog", "aria-label": `Logs of ${service}` },
        el("div", { class: "devbar-panel-head" }, el("strong", { class: "devbar-mono" }, service), el("span", { class: "devbar-muted" }, "last 200 lines"),
          el("span", { class: "grow" }),
          el("button", { type: "button", class: "btn small", onclick: loadLogs }, "Refresh"),
          el("button", { type: "button", class: "btn small", onclick: async () => {
            try { await navigator.clipboard.writeText(pre.textContent); toast("Copied", "ok"); } catch (err) { toast(err.message); }
          } }, "Copy"),
          el("button", { type: "button", class: "btn small ghost", "aria-label": "Close", onclick: close }, "✕")),
        pre));
    document.body.append(overlay);
    document.addEventListener("keydown", onKey, true);
    loadLogs();
  }

  function openPicker() {
    import("./devbar-picker.js").then((m) => m.openPicker({ ...ctx, docker: data, onDone: async () => { await load(true); ctx.refreshBar(); } }))
      .catch((err) => toast(err.message));
  }

  data = panelCache.get(cacheKey);
  if (data) draw();
  else node.append(el("div", { class: "devbar-panel-empty" }, "Loading…"));
  load();
  return load;
}

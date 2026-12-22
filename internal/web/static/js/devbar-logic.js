// devbar-logic.js: the texts and selection rules of the git and Docker status bar (devbar.js). No DOM; tested in
// scripts/jstest/devbar-logic.test.mjs. The data comes from GET /api/projects/{id}/devstate, .../git/{folder} and
// .../docker/{folder} (internal/web/devstate.go).

// filesChanged: "1 file changed", "N files changed"; "" for none.
export function filesChanged(n) {
  if (!n) return "";
  return n === 1 ? "1 file changed" : `${n} files changed`;
}

// remoteText: the branch against its upstream: "nothing on remote" (no upstream), "↑1 to push", "↓2 on origin",
// "↑1 ↓2 on origin"; "" when they are equal.
export function remoteText(g) {
  if (!g.hasUpstream) return "nothing on remote";
  const remote = (g.upstream || "").split("/")[0] || "remote";
  if (g.ahead && g.behind) return `↑${g.ahead} ↓${g.behind} on ${remote}`;
  if (g.behind) return `↓${g.behind} on ${remote}`;
  if (g.ahead) return `↑${g.ahead} to push`;
  return "";
}

// dockerNote: why the Docker segment shows no counts ("" = it does).
export function dockerNote(d) {
  if (d.state === "down") return "Docker not running";
  if (d.state === "missing") return "Docker not installed";
  if (d.state === "compose_v1") return "Docker Compose v2 needed";
  if (d.error) return "Compose error";
  return "";
}

// segments: one per folder with git or compose files. label = the folder's name when the project has several
// folders. narrow = only the branch and the Docker dot.
export function segments(dev, { narrow = false } = {}) {
  const folders = dev?.folders || [];
  const many = folders.length > 1;
  return folders.filter((f) => f.git || f.docker).map((f) => {
    let git = null;
    if (f.git) {
      const g = f.git;
      const vs = !narrow && g.base && g.base !== g.branch && !g.detached ? { ahead: g.baseAhead || 0, behind: g.baseBehind || 0, base: g.base } : null;
      git = { branch: g.branch, detached: !!g.detached, vsBase: vs, changed: narrow ? "" : filesChanged(g.changed), remote: narrow ? "" : remoteText(g) };
    }
    let docker = null;
    if (f.docker) {
      const d = f.docker;
      docker = { profile: d.profile?.name || "Default", running: d.running || 0, stopped: d.stopped || 0, note: dockerNote(d) };
    }
    return { folderId: f.id, label: many ? f.name : null, busy: f.busy || "", git, docker };
  });
}

const valid = (iso) => {
  if (!iso) return null;
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) || t.getFullYear() < 2000 ? null : t;
};

// duration: how long since iso, short: "5 min", "2 h", "3 days".
export function duration(iso, now = new Date()) {
  const t = valid(iso);
  if (!t) return "";
  const min = Math.max(0, Math.floor((now - t) / 60000));
  if (min < 60) return `${Math.max(1, min)} min`;
  const h = Math.floor(min / 60);
  if (h < 24) return `${h} h`;
  const d = Math.floor(h / 24);
  return d === 1 ? "1 day" : `${d} days`;
}

// ago: "just now", "20 min ago", "3 h ago", "2 days ago"; "" without a time.
export function ago(iso, now = new Date()) {
  const t = valid(iso);
  if (!t) return "";
  if (now - t < 60000) return "just now";
  return `${duration(iso, now)} ago`;
}

// askText: the chat message that hands a stopped service to an agent (the user sends it).
export function askText(service, exitCode, since, logs, now = new Date()) {
  const when = ago(since, now);
  const lines = String(logs || "").replace(/\n+$/, "").split("\n").slice(-20).join("\n");
  return `${service} stopped (exit ${exitCode || 0})${when ? " " + when : ""}. Last log lines:\n\`\`\`\n${lines}\n\`\`\`\nFix it.`;
}

const quote = (a) => (a === "" || /[\s"']/.test(a) ? JSON.stringify(a) : a);

// pickerCommand: the command the selection runs (as the server builds it); "" without files.
export function pickerCommand(sel) {
  const files = sel?.files || [];
  if (!files.length) return "";
  const args = ["compose"];
  for (const f of files) args.push("-f", f);
  for (const p of sel.composeProfiles || []) args.push("--profile", p);
  args.push("up", "-d", ...(sel.services || []));
  return ["docker", ...args.map(quote)].join(" ");
}

// uncheckedServices: the services not ticked (none when the selection means all).
export function uncheckedServices(all, sel) {
  const on = sel?.services || [];
  if (!on.length) return [];
  return all.filter((s) => !on.includes(s));
}

export function startLabel(n) {
  return n === 1 ? "Start 1 service" : `Start ${n} services`;
}

const sameSet = (a = [], b = []) => a.length === b.length && a.every((x) => b.includes(x));

// profileModified: the picker's selection differs from the saved profile (files in order, profiles and services as sets).
export function profileModified(saved, sel) {
  if (!saved) return true;
  const fa = saved.files || [], fb = sel.files || [];
  if (fa.length !== fb.length || fa.some((f, i) => f !== fb[i])) return true;
  return !sameSet(saved.composeProfiles, sel.composeProfiles) || !sameSet(saved.services, sel.services);
}

// firstStopped: the stopped service to show (an error exit first); null = none.
export function firstStopped(services) {
  let pick = null;
  for (const s of services || []) {
    if (s.state !== "exited" && s.state !== "dead") continue;
    if (!pick || (!pick.exitCode && s.exitCode)) pick = s;
  }
  return pick;
}

// serviceStatus: the table's status text.
export function serviceStatus(s) {
  if (s.state === "exited" || s.state === "dead") return s.exitCode ? `stopped (exit ${s.exitCode})` : "stopped";
  if (!s.state) return "not started";
  return s.state;
}

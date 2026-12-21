import { api } from "./api.js";
import { el, toast } from "./ui.js";

// Sign-in (OAuth) for remote MCP servers from Library. A sign-in belongs either to one project or to one
// Claude account (then every project on that account without a sign-in of its own uses it). The routes go
// through a project: scope "account" means that project's account. The Connect button on the "needs you to
// sign in" card, in Instructions > MCP servers and on the Library item page all go through here.
// The server never sends a token to the page: only the sign-in address and the connection state.

const oauthPath = (projectId, itemId) => `/api/projects/${projectId}/library/${itemId}/oauth`;

// startSignIn: asks HobStack for the sign-in address of the connection (scope "account" or "project") and
// opens it. In the app window the shim sends window.open to the system browser; in a browser it is a new tab.
// The page learns the result later (SSE "mcp_auth" on project pages, window focus on the Library item page).
export async function startSignIn(projectId, itemId, name, scope) {
  const { url } = await api(`${oauthPath(projectId, itemId)}/start`, { method: "POST", body: { scope } });
  links.set(linkKey(projectId, itemId, scope), { url, at: Date.now() });
  const w = window.open(url, "_blank");
  if (w) {
    try { w.opener = null; } catch { /* another origin: nothing to clear */ }
  }
  // the request may take a while (discovery, registration): a browser can block the late window.open
  if (!w && !window.hobstackApp) {
    toast(`Your browser blocked the sign-in page for ${name}.`, "error",
      { label: "Open it", onClick: () => window.open(url, "_blank") });
    return;
  }
  toast(`Sign in to ${name} in your browser, then come back here.`, "ok");
}

// The last sign-in address per (project, item, scope), for the "Copy link" button next to Connect: to finish the
// sign-in in another browser or profile (e.g. the one logged in to the right account). It lives in this
// module, not in the button, so it survives the redraws (SSE, window focus). The address works once, for
// 10 minutes, and only on this computer (it comes back to 127.0.0.1).
const LINK_TTL = 10 * 60 * 1000;
const links = new Map(); // "<projectId>/<itemId>/<scope>" -> {url, at}
const linkKey = (projectId, itemId, scope) => `${projectId}/${itemId}/${scope}`;

// freshLink: the newest address not older than LINK_TTL among the given scopes ("" if none)
function freshLink(projectId, itemId, scopes) {
  let best = null;
  for (const scope of scopes) {
    const l = links.get(linkKey(projectId, itemId, scope));
    if (l && Date.now() - l.at <= LINK_TTL && (!best || l.at > best.at)) best = l;
  }
  return best ? best.url : "";
}

// copyButton: "Copy link", shown only while a fresh sign-in address exists for this project, item and one of the scopes
function copyButton(projectId, itemId, scopes) {
  const b = el("button", { type: "button", class: "btn small ghost signin-copy", title: "Copy the sign-in address to open it in another browser on this computer" }, "Copy link");
  const refresh = () => { b.hidden = !freshLink(projectId, itemId, scopes); };
  b.addEventListener("click", async () => {
    const url = freshLink(projectId, itemId, scopes);
    refresh();
    if (!url) return;
    try {
      await navigator.clipboard.writeText(url);
      b.textContent = "Copied";
      setTimeout(() => { b.textContent = "Copy link"; }, 1500);
    } catch {
      toast(url, "ok"); // the clipboard was refused: show it to copy by hand
    }
  });
  refresh();
  b.refresh = refresh;
  return b;
}

// disconnect: signs out one connection: the project's own (scope "project") or its account's ("account").
// It returns the project's new state ({needed, connected, via, accountName, connectedAt, lastError}).
export function disconnect(projectId, itemId, scope) {
  return api(`${oauthPath(projectId, itemId)}?scope=${encodeURIComponent(scope)}`, { method: "DELETE" });
}

// runButton: a button that starts the sign-in with a fixed scope and is disabled while the request runs
function runButton(label, cls, projectId, itemId, name, scope) {
  const b = el("button", { type: "button", class: cls }, label);
  const copy = copyButton(projectId, itemId, [scope]);
  b.addEventListener("click", async () => {
    b.disabled = true;
    try { await startSignIn(projectId, itemId, name, scope); }
    catch (err) { toast(err.message); }
    finally { b.disabled = false; copy.refresh(); }
  });
  return el("span", { class: "signin-wrap" }, b, copy);
}

// signInButton: Connect for a project. With opts.scope it signs that connection in directly; without it,
// it asks where: "For all projects on <account>" (first, the default) or "Only this project".
export function signInButton(label, cls, projectId, itemId, name, { scope, accountName } = {}) {
  if (scope) return runButton(label, cls, projectId, itemId, name, scope);
  const account = accountName || "this Claude account";
  const menu = el("details", { class: "menu signin-menu" });
  const choice = (scope, title, hint, primary) => {
    const b = el("button", { type: "button", class: `signin-choice${primary ? " primary" : ""}` },
      el("span", { class: "signin-choice-title" }, title), el("span", { class: "signin-choice-hint" }, hint));
    b.addEventListener("click", async () => {
      menu.open = false;
      summary.classList.add("busy");
      try { await startSignIn(projectId, itemId, name, scope); }
      catch (err) { toast(err.message); }
      finally { summary.classList.remove("busy"); copy.refresh(); }
    });
    return b;
  };
  const summary = el("summary", { class: cls }, label);
  const copy = copyButton(projectId, itemId, ["account", "project"]);
  menu.append(summary, el("div", { class: "menu-panel signin-panel" },
    el("div", { class: "menu-label" }, `Connect ${name} for`),
    choice("account", `All projects on ${account}`, "Projects with a sign-in of their own keep it.", true),
    choice("project", "Only this project", "Other projects are not affected.", false)));
  // the panel is placed against the window (position: fixed), under the button and kept on screen: a narrow
  // column such as Needs you clips anything that overflows it, so a panel inside it would be cut off
  const place = () => {
    const panel = menu.querySelector(".signin-panel");
    const r = summary.getBoundingClientRect();
    const w = panel.offsetWidth, h = panel.offsetHeight;
    const left = Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8));
    const below = r.bottom + 6;
    const top = below + h > window.innerHeight - 8 && r.top - 6 - h > 8 ? r.top - 6 - h : below;
    Object.assign(panel.style, { position: "fixed", left: `${left}px`, top: `${top}px`, right: "auto" });
  };
  // a scroll (the board, the column) would leave a fixed panel behind: it closes
  const onScroll = (e) => { if (!menu.querySelector(".signin-panel").contains(e.target)) menu.open = false; };
  menu.addEventListener("toggle", () => {
    if (menu.open) {
      place();
      window.addEventListener("scroll", onScroll, true);
      window.addEventListener("resize", place);
    } else {
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", place);
    }
  });
  // a click outside closes it; the listener goes away with the button
  const outside = (e) => {
    if (!menu.isConnected) { document.removeEventListener("pointerdown", outside); return; }
    if (!menu.contains(e.target)) menu.open = false;
  };
  document.addEventListener("pointerdown", outside);
  return el("span", { class: "signin-wrap" }, menu, copy);
}

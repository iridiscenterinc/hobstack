// needs-bell.js: the bell on the top bar's first row. It counts everything that waits for the user in every project
// (GET /api/needs, the same lists as each board's Needs you) and opens a panel grouped by project, where the requests that
// one click settles are approved in place. A toast says when something new arrives in a project that is not on screen.
// The rows and the toast come from needs-bell-logic.js (tested). Stable theme hooks: .needs-bell, .needs-bell-count, .needs-bell-panel.
import { api } from "./api.js";
import { el, svg, toast, setTopbarBell } from "./ui.js";
import { projectMark } from "./project-mark.js";
import { needRows, needKeys, toastFor } from "./needs-bell-logic.js";

const REFRESH_MS = 15000;

let data = null; // the last GET /api/needs
let seen = null; // needKeys of the previous read (null until the first one)
let panel = null; // the open panel, or null

// one button, moved into every new top bar (each page draws its own bar)
const count = el("span", { class: "needs-bell-count", hidden: true });
const button = el("button", { type: "button", class: "needs-bell", "aria-haspopup": "dialog", "aria-expanded": "false",
  title: "Needs you", "aria-label": "Needs you", onclick: () => (panel ? close() : open()) },
svg("svg", { class: "needs-bell-icon", width: 18, height: 18, viewBox: "0 0 16 16", fill: "none", stroke: "currentColor",
  "stroke-width": 1.4, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" },
svg("path", { d: "M4 6.5a4 4 0 0 1 8 0c0 3.2 1.3 4.5 1.3 4.5H2.7S4 9.7 4 6.5z" }),
svg("path", { d: "M6.6 13.2a1.5 1.5 0 0 0 2.8 0" })),
count);

// currentProject: the project on screen (#/p/<id>...), 0 elsewhere
function currentProject() {
  const m = /^#\/p\/(\d+)/.exec(location.hash);
  return m ? Number(m[1]) : 0;
}

function drawCount() {
  const n = data?.total || 0;
  count.hidden = !n;
  count.textContent = n > 99 ? "99+" : String(n);
  const label = n ? `${n} ${n === 1 ? "thing needs" : "things need"} you` : "Nothing needs you";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.classList.toggle("has-needs", n > 0);
}

// load: one read of /api/needs; the toast for what is new, the count, and the open panel (unless the user is typing in it).
// A call while a read is running (an action that just finished) waits for it and reads once more, so the result is never older
// than the call.
let running = null;
let again = false;
async function load() {
  if (running) {
    again = true;
    return running;
  }
  running = (async () => {
    do {
      again = false;
      try {
        data = await api("/api/needs");
      } catch {
        continue; // the server is restarting or gone: keep what we have, the next tick tries again
      }
      const text = toastFor(seen, data, currentProject());
      seen = needKeys(data);
      drawCount();
      if (text) toast(text, "ok", { label: "Show", onClick: open });
      if (panel && !typing()) drawPanel();
    } while (again);
  })();
  try {
    await running;
  } finally {
    running = null;
  }
}

// typing: an answer field in the panel has focus and text (a redraw would lose it)
function typing() {
  const a = document.activeElement;
  return !!(panel && a && panel.contains(a) && a.tagName === "INPUT" && a.value.trim());
}

// act: one action of a row; the row's buttons stay disabled until the answer, then the panel reads everything again
async function act(row, path, body) {
  const buttons = row.querySelectorAll("button, input");
  for (const b of buttons) b.disabled = true;
  try {
    await api(path, { method: "POST", ...(body !== undefined ? { body } : {}) });
  } catch (err) {
    toast(err.message);
    for (const b of buttons) b.disabled = false;
  }
  await load();
  if (panel) drawPanel(true);
}

function rowNode(p, r) {
  const href = r.href || `#/p/${p.id}`; // a row about a task opens the task's window
  const node = el("div", { class: "nb-row", "data-key": r.key });
  const buttons = r.actions.map((a) => el("button", { type: "button", class: "btn small" + (a.primary ? " primary" : ""),
    onclick: () => act(node, a.path, a.body) }, a.label));
  let answer = null;
  if (r.answer) {
    const input = el("input", { type: "text", class: "nb-answer-input", placeholder: "Your answer", "aria-label": "Your answer" });
    const send = (text) => { if (text.trim()) act(node, `/api/questions/${r.answer.id}/answer`, { text: text.trim() }); };
    input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); send(input.value); } });
    answer = el("div", { class: "nb-answer" },
      r.answer.options.map((o) => el("button", { type: "button", class: "btn small", onclick: () => send(o) }, o)),
      el("div", { class: "nb-answer-line" }, input,
        el("button", { type: "button", class: "btn small primary", onclick: () => send(input.value) }, "Send")));
  }
  const openBtn = r.actions.length || r.answer ? null
    : el("a", { class: "btn small" + (r.href ? " primary" : ""), href, onclick: close }, r.href ? "Open task" : "Open");
  // native append writes null as the text "null": only the parts that exist
  node.append(...[
    el("a", { class: "nb-text", href, onclick: close }, r.text),
    r.code ? el("code", { class: "nb-code", title: r.key.startsWith("m:") ? "Install runs this on your computer" : null }, r.code) : null,
    answer,
    buttons.length || openBtn ? el("div", { class: "nb-actions" }, ...buttons, openBtn) : null,
  ].filter(Boolean));
  return node;
}

function drawPanel(force) {
  if (!panel || (!force && typing())) return;
  const projects = data?.projects || [];
  const body = projects.length
    ? projects.map((p) => el("section", { class: "nb-project" },
      el("a", { class: "nb-head", href: `#/p/${p.id}`, onclick: close }, projectMark(p, "nb-mark"),
        el("span", { class: "nb-name" }, p.name), el("span", { class: "nb-n" }, String(p.needs))),
      needRows(p).map((r) => rowNode(p, r))))
    : [el("p", { class: "nb-empty" }, "Nothing needs you right now.")];
  panel.replaceChildren(el("div", { class: "nb-title" }, "Needs you"), el("div", { class: "nb-list" }, body));
  place();
}

// place: under the button on a top bar, to its right in a sidebar (nav side / rail), always inside the window
function place() {
  if (!panel) return;
  const r = button.getBoundingClientRect();
  const w = Math.min(420, window.innerWidth - 16);
  panel.style.width = `${w}px`;
  if (r.left < 300 && r.top > 0 && document.documentElement.dataset.nav && document.documentElement.dataset.nav !== "top" && window.innerWidth > 1100) {
    panel.style.left = `${Math.round(r.right + 12)}px`;
    panel.style.top = `${Math.round(Math.max(8, Math.min(r.top, window.innerHeight - panel.offsetHeight - 8)))}px`;
  } else {
    panel.style.left = `${Math.round(Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8)))}px`;
    panel.style.top = `${Math.round(r.bottom + 6)}px`;
  }
}

function open() {
  if (panel) return;
  panel = el("div", { class: "needs-bell-panel", role: "dialog", "aria-label": "Needs you" });
  document.body.append(panel);
  button.setAttribute("aria-expanded", "true");
  drawPanel(true);
  load();
}

function close() {
  panel?.remove();
  panel = null;
  button.setAttribute("aria-expanded", "false");
}

// refreshNeedsBell: read the needs again now. Called on the app stream's "projects" event (any project's tasks,
// questions or requests changed; coalesced to one per project per second by the server) and by the project page when
// its own Needs you count changes, so the bell and the board move together. Calls during a read coalesce (load).
let soon = null;
export function refreshNeedsBell() {
  if (soon) return;
  soon = setTimeout(() => { soon = null; load(); }, 150);
}

// started once from app.js
export function initNeedsBell() {
  setTopbarBell(() => { drawCount(); return button; });
  load();
  setInterval(() => { if (!document.hidden) load(); }, REFRESH_MS); // a hidden page catches up on visibilitychange
  window.addEventListener("focus", load);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) load(); });
  window.addEventListener("hashchange", close);
  window.addEventListener("resize", place);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && panel) { e.stopPropagation(); close(); } }, true);
  document.addEventListener("mousedown", (e) => {
    if (panel && !panel.contains(e.target) && !button.contains(e.target)) close();
  });
}

import { api } from "./api.js";
import { el, svg, toast } from "./ui.js";
import { renderMarkdown, userText } from "./md.js";
import { cachedProjects } from "./project-cache.js";
import { pageContext, splitRoutes, isRoute, batchStatus, batchActions, clipValue } from "./assistant-logic.js";
import { openFeedback } from "./feedback.js";

// assistant.js: Kai, HobStack's own assistant (spec docs/superpowers/specs/2026-12-16-hobstack-assistant-design.md).
// The ✦ button at the bottom right of every page (.hs-assistant-button) opens a floating chat panel
// (.hs-assistant-panel); ⌘K's "Ask Kai" row opens it with the question already sent (openAssistant).
// The answers come through the app-level stream (/api/events, type "assistant": message / status / batch / navigate /
// bug_report); app.js routes them to assistantEvent. A change Kai makes is a card in the chat (a "batch" row): Apply /
// Drop while it waits for the user, Undo once applied (internal/assistant/changes.go). Both class names are part of the themes' stable contract.

const STORE_KEY = "hobstack-assistant"; // {open, expanded}
const CLIENT_KEY = "hobstack-client-id"; // this tab's id: open_page / draft_bug_report act only in the tab that asked

// MODES: the three ways the assistant may act; the texts are the spec's, shared with Settings → Assistant
export const MODES = [
  ["ask", "Ask me every time", "Every change is proposed first; nothing changes until you Apply."],
  ["mixed", "Mixed", "New tasks and Start / Stop team happen directly; configuration changes are proposed."],
  ["direct", "Direct", "What you ask happens directly."],
];
// MODES_NOW: the line under the modes (first-use card, Settings → Assistant): what Kai can change, and what always asks
export const MODES_NOW = "I can change projects' settings, agents, columns, recurring tasks, folders, Library items (and add new " +
  "MCP servers and skills), tasks and start / stop teams. Full autonomy, new or turned-on Library items and folders always ask you first; " +
  "keys and Claude accounts stay with you.";
export const modeLabel = (m) => MODES.find(([k]) => k === m)?.[1] || "Mode not chosen";

const s = {
  mounted: false,
  available: false, // GET /api/assistant answered: the button, the panel and ⌘K's ask row exist
  status: { working: false, error: "", mode: "" },
  prefs: {},
  messages: [],      // the visible conversation, oldest first
  batches: new Map(), // change cards by id (the "batch" rows), as the server last sent them
  keyDrafts: new Map(), // batch id -> {key name: typed value}, only in this page, for the MCP keys on a card
  ids: new Set(),    // message ids already drawn (the POST answer and the stream both bring a user row)
  local: [],         // rows shown only in this tab (pages opened), never saved
  unread: false,
  ui: null,          // the DOM (built once)
};

// clientId: a random id for this browser tab, kept for the tab's life (sessionStorage)
export function clientId() {
  let id = "";
  try { id = sessionStorage.getItem(CLIENT_KEY) || ""; } catch { /* storage off: a new id per page load */ }
  if (!id) {
    id = Math.random().toString(36).slice(2, 10) + Date.now().toString(36);
    try { sessionStorage.setItem(CLIENT_KEY, id); } catch { /* see above */ }
  }
  return id;
}

function readState() {
  try { return JSON.parse(localStorage.getItem(STORE_KEY) || "{}") || {}; } catch { return {}; }
}
function saveState(patch) {
  const next = { ...readState(), ...patch };
  try { localStorage.setItem(STORE_KEY, JSON.stringify(next)); } catch { /* not kept */ }
}

// assistantAvailable: the ⌘K field shows "Ask Kai" only when the assistant answered
export function assistantAvailable() { return s.available; }

// currentPage: what the assistant is told about the page (assistant.Page), from the address and the open things on it
function currentPage() {
  const hash = location.hash || "#/";
  const pid = Number(/^#\/p\/(\d+)/.exec(hash)?.[1]) || 0;
  const project = pid ? (cachedProjects() || []).find((p) => p.id === pid) || null : null;
  const text = (sel) => document.querySelector(sel)?.textContent?.trim() || "";
  const taskRef = text(".modal-overlay .modal-head-main .task-id");
  const agentName = text(".console:not([hidden]) .agent-pick-name");
  const itemName = text(".lib-item-title");
  return {
    ...pageContext(hash, {
      project, task: taskRef ? { ref: taskRef } : null, agent: agentName ? { name: agentName } : null,
      item: itemName ? { name: itemName } : null,
    }),
    clientId: clientId(),
  };
}

// mountAssistant: once, after the first page (app.js). Without the assistant (503) nothing is drawn.
export async function mountAssistant() {
  if (s.mounted) return;
  s.mounted = true;
  await load();
  if (!s.available) return;
  build();
  if (readState().open) setOpen(true, { focus: false });
  render();
}

// load: GET /api/assistant into the state; false when the assistant is not there
async function load() {
  let d;
  try { d = await api("/api/assistant"); } catch { s.available = false; return false; }
  s.available = true;
  s.status = d.status || s.status;
  s.prefs = d.prefs || {};
  s.spend = d.spend || {};
  s.messages = d.messages || [];
  s.ids = new Set(s.messages.map((m) => m.id));
  s.batches = new Map((d.batches || []).map((b) => [b.id, b]));
  return true;
}

// refreshAssistant: Settings → Assistant changed something (mode, button, new chat): read it again and redraw
export async function refreshAssistant() {
  if (!s.mounted) { await mountAssistant(); return; }
  const was = s.available;
  await load();
  if (s.available && !s.ui) build();
  if (s.ui) render();
  if (!was && s.available) placeButton();
}

// assistantResync: the app stream came back after a gap: events may have been lost
export function assistantResync() { if (s.mounted) refreshAssistant(); }

// openAssistant: open the panel; with a text, send it as a message (⌘K's ask row)
export async function openAssistant(text) {
  if (!s.mounted) await mountAssistant();
  if (!s.available) { toast("The assistant is not available"); return; }
  setOpen(true, { focus: !text });
  if (text && text.trim()) await send(text.trim());
}

// assistantEvent: the "assistant" events of the app stream ({kind, data})
export function assistantEvent(ev) {
  if (!s.ui || !ev) return;
  const d = ev.data || {};
  if (ev.kind === "message") {
    if (d.id && s.ids.has(d.id)) return;
    if (d.id) s.ids.add(d.id);
    s.messages.push(d);
    if (d.role !== "user" && !isOpen()) s.unread = true;
    render();
  } else if (ev.kind === "batch") {
    // a change card was made or decided (here or in another tab)
    if (d.id) s.batches.set(d.id, d);
    render();
  } else if (ev.kind === "status") {
    s.status = { ...s.status, ...d };
    render();
  } else if (ev.kind === "settings") {
    // Settings → Assistant changed (maybe in another tab): the mode chip, the first-use card, the floating button
    s.prefs = d;
    s.status = { ...s.status, mode: d.mode || "" };
    render();
  } else if (ev.kind === "navigate") {
    // only the tab that asked moves; another open tab (or a closed one) ignores it
    if (!d.route || d.clientId !== clientId()) return;
    location.hash = d.route;
    s.local.push({ kind: "opened", route: d.route, after: lastId() });
    render();
  } else if (ev.kind === "bug_report") {
    if (d.clientId !== clientId()) return;
    openFeedback(null, { kind: "bug", prefill: { title: d.title || "", body: d.body || "" }, includeLog: d.includeLog !== false });
  }
}

const lastId = () => (s.messages.length ? s.messages[s.messages.length - 1].id || 0 : 0);
const isOpen = () => !!s.ui && !s.ui.panel.hidden;

// ---------- the DOM ----------

function build() {
  const input = el("textarea", { class: "hsa-input", rows: 1, maxlength: 8000, "aria-label": "Message to Kai",
    placeholder: "Ask Kai…" });
  const sendBtn = el("button", { type: "button", class: "btn small primary hsa-send", onclick: () => submit() }, "Send");
  const stopBtn = el("button", { type: "button", class: "btn small hsa-stop", onclick: stop }, "Stop");
  const list = el("div", { class: "hsa-list", role: "log", "aria-live": "polite" });
  const working = el("div", { class: "hsa-working", hidden: true },
    el("span", { class: "hsa-spinner", "aria-hidden": "true" }), el("span", {}, "working…"), stopBtn);
  const modeCard = el("div", { class: "hsa-modes", hidden: true });
  const ctx = el("span", { class: "hsa-context" });
  const chip = el("button", { type: "button", class: "hsa-chip", title: "How freely it acts · Settings → Assistant",
    onclick: () => { location.hash = "#/settings/assistant"; } });
  const menu = el("details", { class: "hsa-menu" },
    el("summary", { class: "hsa-icon-btn", "aria-label": "More", title: "More" }, "⋯"),
    el("div", { class: "hsa-menu-panel" },
      el("button", { type: "button", onclick: () => { menu.open = false; newChat(); } }, "New chat"),
      el("button", { type: "button", onclick: () => { menu.open = false; location.hash = "#/settings/assistant"; } }, "Settings")));
  const expandBtn = el("button", { type: "button", class: "hsa-icon-btn", onclick: () => setExpanded(!panel.classList.contains("expanded")) });
  const minBtn = el("button", { type: "button", class: "hsa-icon-btn", "aria-label": "Minimize", title: "Minimize",
    onclick: () => setOpen(false) }, "–");
  const panel = el("section", { class: "hs-assistant-panel", role: "dialog", "aria-label": "Kai, the HobStack assistant", hidden: true },
    el("header", { class: "hsa-head" },
      el("span", { class: "hsa-mark", "aria-hidden": "true" }, "✦"),
      el("h2", { class: "hsa-title" }, "Kai"),
      chip,
      el("span", { class: "grow" }),
      ctx, menu, expandBtn, minBtn),
    list,
    working,
    modeCard,
    el("div", { class: "hsa-compose" }, input, sendBtn));
  const dot = el("span", { class: "hsa-unread", hidden: true, "aria-hidden": "true" });
  const button = el("button", { type: "button", class: "hs-assistant-button", "aria-label": "Ask Kai", title: "Ask Kai, the HobStack assistant",
    onclick: () => setOpen(true) }, el("span", { class: "hsa-star", "aria-hidden": "true" }, "✦"),
    el("span", { class: "hsa-btn-label", "aria-hidden": "true" }, "Ask Kai"), dot);

  input.addEventListener("input", grow);
  // keys stay in the panel: Enter / Esc must not reach a task modal or the board underneath
  panel.addEventListener("keydown", (e) => {
    e.stopPropagation();
    if (e.key === "Escape") { e.preventDefault(); if (menu.open) menu.open = false; else setOpen(false); }
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit(); }
  });
  document.addEventListener("click", (e) => { if (menu.open && !menu.contains(e.target)) menu.open = false; });

  s.ui = { panel, button, dot, list, working, modeCard, chip, ctx, expandBtn, input, sendBtn };
  document.body.append(button, panel);
  setExpanded(!!readState().expanded, false);
  watchPlacement();
}

function grow() {
  const i = s.ui.input;
  i.style.height = "auto";
  i.style.height = Math.min(i.scrollHeight, 180) + "px";
}

function setOpen(on, { focus = true } = {}) {
  if (!s.ui) return;
  const { panel, button } = s.ui;
  if (on) {
    // opened over a modal (task, file view, code explorer) only on purpose: it goes above that modal's overlay
    panel.classList.toggle("over-modal", !!document.querySelector(".modal-overlay, .fv-overlay, .cx-overlay"));
    panel.hidden = false;
    s.unread = false;
    render();
    scrollDown();
    if (focus) s.ui.input.focus();
  } else {
    panel.hidden = true;
    panel.classList.remove("over-modal");
    if (panel.contains(document.activeElement)) button.focus();
  }
  button.hidden = on || !!s.prefs.hidden;
  saveState({ open: on });
  placeButton();
}

function setExpanded(on, save = true) {
  const { panel, expandBtn } = s.ui;
  panel.classList.toggle("expanded", on);
  expandBtn.textContent = on ? "⤡" : "⤢";
  expandBtn.setAttribute("aria-label", on ? "Make smaller" : "Expand");
  expandBtn.title = on ? "Make smaller" : "Expand";
  if (save) saveState({ expanded: on });
  scrollDown();
}

// placeButton: the button and the panel move left of the agent panel when it covers the bottom-right corner
// (drawer, docked or floating chat: whatever the layout, its box on screen decides)
let placeQueued = false;
function placeButton() {
  if (placeQueued) return;
  placeQueued = true;
  requestAnimationFrame(() => {
    placeQueued = false;
    let right = 0;
    const c = [...document.querySelectorAll(".console")].find((n) => !n.hidden && n.isConnected && !n.closest(".view-pending"));
    if (c) {
      const r = c.getBoundingClientRect();
      const W = window.innerWidth, H = window.innerHeight;
      if (r.width && r.right > W - 80 && r.bottom > H - 80 && r.left > 0) right = Math.max(0, W - r.left);
    }
    document.documentElement.style.setProperty("--hsa-right", right + "px");
  });
}
function watchPlacement() {
  new MutationObserver(placeButton).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["class", "hidden"] });
  window.addEventListener("resize", placeButton);
  placeButton();
}

function scrollDown() {
  if (!s.ui) return;
  requestAnimationFrame(() => { s.ui.list.scrollTop = s.ui.list.scrollHeight; });
}

// render: the whole panel from the state (the conversation is short: up to 200 rows)
function render() {
  if (!s.ui) return;
  const { list, working, modeCard, chip, button, dot, sendBtn } = s.ui;
  const stick = list.scrollHeight - list.scrollTop - list.clientHeight < 40;
  button.hidden = !s.ui.panel.hidden || !!s.prefs.hidden;
  dot.hidden = !s.unread;
  chip.textContent = modeLabel(s.prefs.mode);
  chip.classList.toggle("unset", !s.prefs.mode);
  // the context of the session, against the limit after which a fresh session starts
  drawContext(s.ui.ctx, s.status.context, s.status.contextLimit);

  const rows = [];
  if (!s.messages.length) rows.push(emptyNode());
  const local = [...s.local];
  for (const m of s.messages) {
    rows.push(messageNode(m));
    while (local.length && local[0].after <= (m.id || 0)) rows.push(openedNode(local.shift()));
  }
  for (const o of local) rows.push(openedNode(o));
  list.replaceChildren(...rows);

  working.hidden = !s.status.working;
  sendBtn.textContent = s.status.working ? "Queue" : "Send";
  sendBtn.title = s.status.working ? "It answers after the current answer" : "";
  drawModes(modeCard);
  if (stick) scrollDown();
}

// drawContext: how full the conversation's context is, as a small ring in the panel's head (the numbers in its tooltip).
// It stays quiet: muted until 80% of the limit, amber from there, red at the limit; nothing before the first answer.
function drawContext(box, used, limit) {
  if (!used) { box.replaceChildren(); return; }
  const k = (n) => (n >= 1e6 ? (n / 1e6).toFixed(1).replace(/\.0$/, "") + "M" : Math.round(n / 1000) + "K");
  const f = limit > 0 ? Math.min(used / limit, 1) : 0;
  const R = 6, C = 2 * Math.PI * R;
  box.className = "hsa-context" + (f >= 1 ? " bad" : f >= 0.8 ? " warn" : "");
  box.title = limit > 0
    ? `Context ${k(used)} of ${k(limit)} tokens. Past it, the next message starts a fresh session with a short recap (Settings → Assistant).`
    : `Context ${k(used)} tokens (no limit set in Settings → Assistant).`;
  box.setAttribute("aria-label", box.title);
  box.replaceChildren(svg("svg", { viewBox: "0 0 16 16", width: 16, height: 16, "aria-hidden": "true" },
    svg("circle", { class: "hsa-ctx-track", cx: 8, cy: 8, r: R }),
    limit > 0 ? svg("circle", { class: "hsa-ctx-fill", cx: 8, cy: 8, r: R, "stroke-dasharray": `${(f * C).toFixed(2)} ${C.toFixed(2)}`,
      transform: "rotate(-90 8 8)" }) : null));
}

function emptyNode() {
  const ask = (q) => el("button", { type: "button", class: "hsa-suggest", onclick: () => send(q) }, q);
  return el("div", { class: "hsa-empty" },
    el("p", {}, "I'm Kai. I know HobStack: where things are, how they work, and why something is stuck. I can open the right page, or make the change for you."),
    el("div", { class: "hsa-suggests" },
      ask("How do I add a hook?"),
      ask("Why did my team stop?"),
      ask("Where do I change the Claude account?")));
}

function messageNode(m) {
  if (m.role === "batch") return batchNode(s.batches.get(m.batchId), m);
  if (m.role === "user") {
    return el("div", { class: "hsa-msg hsa-user" }, el("div", { class: "hsa-bubble" }, userText(m.text || "")));
  }
  if (m.role === "event") {
    const span = el("span", {}, m.text || "");
    linkRoutes(span); // e.g. the deleted account's row names #/settings/assistant
    const linked = !!span.querySelector("a");
    const needsAccount = !linked && /sign|log ?in|account|not installed|cannot start|claude/i.test(m.text || "");
    return el("div", { class: "hsa-msg hsa-event" }, span,
      needsAccount ? el("a", { href: "#/settings/accounts", class: "hsa-route" }, "Claude accounts →") : null);
  }
  const body = renderMarkdown(m.text || "");
  linkRoutes(body);
  return el("div", { class: "hsa-msg hsa-answer" }, body);
}

// batchNode: a change card. Each line is "<label>: <from> → <to>"; long values are cut with a "more" toggle.
const ACTION_TEXT = { apply: "Apply", drop: "Drop", undo: "Undo" };
function batchNode(b, m) {
  if (!b) return el("div", { class: "hsa-msg hsa-event" }, el("span", {}, m.text || "A change"));
  const st = batchStatus(b.status);
  const value = (text, cls) => {
    const c = clipValue(text);
    const span = el("span", { class: cls }, c.short);
    if (!c.cut) return span;
    const more = el("button", { type: "button", class: "hsa-more", onclick: () => {
      const open = more.textContent === "more";
      span.textContent = open ? c.full : c.short;
      span.classList.toggle("full", open);
      more.textContent = open ? "less" : "more";
    } }, "more");
    return el("span", { class: "hsa-val-wrap" }, span, more);
  };
  const lines = (b.changes || []).map((c) => el("li", { class: "hsa-change" },
    el("span", { class: "hsa-change-label" }, c.label),
    c.from ? value(c.from, "hsa-from") : null,
    c.from ? el("span", { class: "hsa-arrow", "aria-hidden": "true" }, "→") : null,
    value(c.to, "hsa-to")));
  // the keys an MCP server needs: typed here and sent only with Apply (kept in memory while the panel redraws)
  const keys = b.status === "proposed" ? b.keys || [] : [];
  const typed = s.keyDrafts.get(b.id) || {};
  const keyRows = keys.map((k) => el("label", { class: "hsa-key" },
    el("span", { class: "hsa-key-name" }, k),
    el("input", { type: "password", class: "hsa-key-input", autocomplete: "off", spellcheck: "false", value: typed[k] || "",
      placeholder: "value", "aria-label": `Value of ${k}`,
      oninput: (e) => { s.keyDrafts.set(b.id, { ...(s.keyDrafts.get(b.id) || {}), [k]: e.target.value }); } })));
  const buttons = batchActions(b.status).map((a) => el("button", {
    type: "button", class: "btn small" + (a === "apply" ? " primary" : a === "drop" ? " ghost" : ""),
    onclick: (e) => decide(b, a, e.currentTarget),
  }, ACTION_TEXT[a]));
  return el("div", { class: `hsa-msg hsa-card hsa-card-${st.tone}`, "data-batch": b.id },
    el("div", { class: "hsa-card-head" },
      el("span", { class: `hsa-card-status ${st.tone}` }, st.text),
      el("strong", { class: "hsa-card-title" }, b.title || m.text || "Change"),
      el("span", { class: "hsa-card-id" }, `#${b.id}`)),
    lines.length ? el("ul", { class: "hsa-changes" }, lines) : null,
    keyRows.length ? el("div", { class: "hsa-keys" },
      el("p", { class: "hsa-keys-hint" }, "Keys for this server. They go only to HobStack's Library, never to Kai."), keyRows) : null,
    b.note ? el("p", { class: "hsa-card-note" }, b.note) : null,
    b.error ? el("p", { class: "hsa-card-error" }, b.error) : null,
    buttons.length ? el("div", { class: "hsa-card-actions" }, buttons) : null);
}

// decide: Apply / Drop / Undo on a card; the answer is the card's new state (the "batch" event brings it to other tabs)
async function decide(b, action, btn) {
  const card = btn.closest(".hsa-card");
  card?.querySelectorAll("button").forEach((x) => { x.disabled = true; });
  try {
    const body = action === "apply" && b.keys?.length ? { keys: s.keyDrafts.get(b.id) || {} } : {};
    const v = await api(`/api/assistant/batches/${b.id}/${action}`, { method: "POST", body });
    if (v?.id) s.batches.set(v.id, v);
    if (v?.status && v.status !== "proposed") s.keyDrafts.delete(b.id);
  } catch (err) {
    toast(err.message);
  }
  render();
}

function openedNode(o) {
  return el("div", { class: "hsa-msg hsa-event" }, el("span", {}, "Opened the page"),
    el("a", { href: o.route, class: "hsa-route", title: o.route }, "Open it again →"));
}

// linkRoutes: app routes written in an answer ("#/p/3/hooks", `#/p/3/hooks`, [Hooks](#/p/3/hooks)) become links
function linkRoutes(root) {
  for (const code of [...root.querySelectorAll("code")]) {
    if (code.closest("pre")) continue;
    if (isRoute(code.textContent)) code.replaceWith(routeLink(code.textContent.trim(), ""));
  }
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (n) => (n.parentElement?.closest("pre, code, a") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT),
  });
  const texts = [];
  while (walker.nextNode()) texts.push(walker.currentNode);
  for (const t of texts) {
    const parts = splitRoutes(t.nodeValue);
    if (parts.length === 1 && typeof parts[0] === "string") continue;
    t.replaceWith(...parts.map((p) => (typeof p === "string" ? p : routeLink(p.route, p.label))));
  }
}
function routeLink(route, label) {
  return el("a", { href: route, class: "hsa-route", title: route }, (label || "Open it") + " →");
}

// drawModes: the first-use card (no mode chosen yet), above the input; the input works before choosing
function drawModes(box) {
  if (s.prefs.mode) { box.hidden = true; box.replaceChildren(); return; }
  if (!box.hidden && box.childElementCount) return; // already drawn: keep the focus on its buttons
  box.hidden = false;
  box.replaceChildren(
    el("p", { class: "hsa-modes-title" }, "How should I work?"),
    el("p", { class: "hint" }, "Until you choose, every change is proposed. You can change it in Settings → Assistant."),
    el("div", { class: "hsa-mode-list" }, MODES.map(([key, title, text]) =>
      el("button", { type: "button", class: "hsa-mode", onclick: () => chooseMode(key) },
        el("strong", {}, title), el("span", {}, text)))),
    el("p", { class: "hint hsa-modes-now" }, MODES_NOW));
}

async function chooseMode(mode) {
  try {
    s.prefs = await api("/api/assistant/settings", { method: "PUT", body: { mode } });
    s.status = { ...s.status, mode };
    render();
    s.ui.input.focus();
  } catch (err) { toast(err.message); }
}

async function submit() {
  const text = s.ui.input.value.trim();
  if (!text) return;
  if (await send(text)) {
    s.ui.input.value = "";
    grow();
  }
}

async function send(text) {
  try {
    const d = await api("/api/assistant/messages", { method: "POST", body: { text, page: currentPage() } });
    const msg = d?.message;
    if (msg?.id && !s.ids.has(msg.id)) {
      s.ids.add(msg.id);
      s.messages.push(msg);
    }
    // the server's status after Send: a run that could not start is already working false with its error
    // (its status event may have come before this answer, so no guess here)
    if (d?.status) s.status = { ...s.status, ...d.status };
    render();
    scrollDown();
    return true;
  } catch (err) {
    toast(err.message);
    return false;
  }
}

async function stop() {
  try { await api("/api/assistant/stop", { method: "POST" }); } catch (err) { toast(err.message); }
}

// newChat: a new Claude session; the earlier messages stay saved but leave the panel
export async function newChat() {
  try {
    await api("/api/assistant/new-chat", { method: "POST" });
  } catch (err) {
    toast(err.status === 409 ? "Wait for the answer (or Stop it), then start a new chat" : err.message);
    return false;
  }
  s.local = [];
  await refreshAssistant();
  return true;
}

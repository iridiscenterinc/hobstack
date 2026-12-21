// assistant-logic.js: the pure rules that route the ⌘K text to the assistant and describe the page it is asked on.
// No DOM; the folding helper comes from text-logic.js. Tested by scripts/jstest/assistant.test.mjs.
import { fold } from "./text-logic.js";

// ASK_WORDS: first words (folded, English + Romanian) that make a longer text an instruction or a question.
export const ASK_WORDS = new Set([
  "how", "where", "why", "what", "which", "can", "could", "should", "install", "add", "change", "set", "show", "open",
  "remove", "delete", "create", "make", "help", "explain",
  "cum", "unde", "de", "ce", "care", "poti", "instaleaza", "adauga", "schimba", "seteaza", "arata", "deschide",
  "sterge", "creeaza", "fa", "ajuta", "explica",
]);

// looksLikeSentence: true when the text ends with "?", or has 4+ words and starts with an ask word.
// Short names ("SelfAWB API tests", "Fix login page") stay a search.
export function looksLikeSentence(text) {
  const t = String(text || "").trim();
  if (!t) return false;
  if (t.endsWith("?")) return true;
  const words = t.split(/\s+/);
  return words.length >= 4 && ASK_WORDS.has(fold(words[0]));
}

const TABS = new Set(["tasks", "team", "files", "memory", "map", "brainstorm", "stats", "hooks"]);

// pageContext: what the assistant is told about the page (assistant.Page without clientId).
// hash = location.hash; known = the objects the page already has ({project:{id,name}, task:{ref|number}, agent:{name}, item:{name}}).
// Unknown values are "" / 0.
export function pageContext(hash, { project, task, agent, item } = {}) {
  const h = String(hash || "#/");
  const path = h.split("?")[0];
  const query = h.includes("?") ? h.slice(h.indexOf("?") + 1) : "";
  const parts = path.replace(/^#\/?/, "").split("/").filter(Boolean);
  const ctx = {
    route: h, projectId: 0, projectName: "", taskRef: "", agentName: "", itemName: "", section: "",
  };
  const m = /^p\/(\d+)$/.exec(parts.slice(0, 2).join("/"));
  const agentRoute = parts[2] === "agent"; // the old #/p/3/agent/7 links open the Team tab
  const modRoute = parts[2] === "mod"; // a mod's tab: #/p/3/mod/<slug>.<id>
  if (m) {
    ctx.projectId = Number(m[1]);
    ctx.projectName = project?.name || "";
    if (parts[2] === "edit") {
      ctx.section = "settings";
      const tab = /(?:^|&)tab=(\w+)/.exec(query)?.[1];
      if (tab) ctx.section += "/" + tab;
    } else if (agentRoute) {
      ctx.section = "team";
    } else if (modRoute) {
      ctx.section = "mod";
    } else {
      ctx.section = TABS.has(parts[2]) ? parts[2] : "tasks";
    }
    const overlay = /(?:^|&)task=(\d+)/.test(query) || (ctx.section === "tasks" && /^\d+$/.test(parts[3] || ""));
    if (overlay && task) ctx.taskRef = task.ref || (task.number ? "T-" + task.number : "");
    if (ctx.section === "team" && agent) ctx.agentName = agent.name || "";
  } else if (parts[0] === "library") {
    ctx.section = parts[1] === "item" ? "library/item" : "library" + (parts[1] ? "/" + parts[1] : "");
    if (parts[1] === "item" && item) ctx.itemName = item.name || "";
  } else if (parts[0] === "settings") {
    ctx.section = "settings" + (parts[1] ? "/" + parts[1] : "");
  } else if (parts[0] === "mods" || parts[0] === "gallery") {
    ctx.section = "mods";
  } else if (parts[0] === "setup" || parts[0] === "new") {
    ctx.section = "new-project";
  } else if (!parts.length) {
    ctx.section = "projects";
  }
  return ctx;
}

// ROUTE_RE: a markdown link to an app route "[label](#/p/3/hooks)", or a bare route "#/p/3/hooks" (not inside a word or
// a URL; a trailing "." or "," is not part of it).
const ROUTE_RE = /\[([^\]\n]+)\]\((#\/[^\s)]*)\)|(?<![\w/#])(#\/[\w\-./?=&%]*[\w/=])/g;

// splitRoutes: the text of an assistant answer cut into plain text and the app routes it names, so the panel can draw
// each route as an "Open it" link. -> [string | {route, label}] (label = the markdown link's text, "" for a bare route).
export function splitRoutes(text) {
  const s = String(text || "");
  const out = [];
  let last = 0;
  for (const m of s.matchAll(ROUTE_RE)) {
    if (m.index > last) out.push(s.slice(last, m.index));
    out.push(m[1] != null ? { route: m[2], label: m[1] } : { route: m[3], label: "" });
    last = m.index + m[0].length;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

// isRoute: the whole text is one app route ("`#/settings/assistant`" in an answer becomes a link).
export function isRoute(text) {
  const parts = splitRoutes(String(text || "").trim());
  return parts.length === 1 && typeof parts[0] === "object" && !parts[0].label;
}

// ---- change cards (phase 2) ----

// BATCH_STATUS: a card's status badge and its tone (a CSS class suffix)
const BATCH_STATUS = {
  proposed: ["Waiting for you", "wait"],
  applied: ["Done", "done"],
  dropped: ["Dropped", "off"],
  undone: ["Undone", "off"],
  failed: ["Failed", "bad"],
};
export function batchStatus(status) {
  const [text, tone] = BATCH_STATUS[status] || [status || "", "off"];
  return { text, tone };
}

// batchActions: the buttons a card has in its status (Apply / Drop while proposed, Undo once applied)
export function batchActions(status) {
  if (status === "proposed") return ["apply", "drop"];
  if (status === "applied") return ["undo"];
  return [];
}

// clipValue: a card value cut at n characters (spaces folded) for the short view; full = the whole text, for "more"
export function clipValue(text, n = 160) {
  const full = String(text ?? "");
  const flat = full.replace(/\s+/g, " ").trim();
  if (flat.length <= n) return { short: flat, cut: false, full };
  return { short: flat.slice(0, n).replace(/\s+\S*$/, "") + "…", cut: true, full };
}

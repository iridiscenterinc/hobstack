import { el, toast, avatar, kindOf } from "./ui.js";
import { api } from "./api.js";
import { ruleSummary } from "./hooks-logic.js";

// hookRequestBox: an agent's command hook (create_hook / update_hook), in "Needs you". The user sees the exact
// command and approves it (the rule becomes active) or declines. The command goes in with textContent only.
export function hookRequestBox(r, { agent, stages = [], onDone }) {
  const buttons = [];
  const lock = (on) => { for (const b of buttons) b.disabled = on; };
  async function decide(what) {
    lock(true);
    try {
      await api(`/api/hook-requests/${r.id}/${what}`, { method: "POST" });
      toast(what === "approve" ? `Hook "${r.name}" is active.` : "Declined.", what === "approve" ? "ok" : undefined);
      await onDone?.();
    } catch (err) {
      lock(false);
      toast(err.message);
    }
  }
  const btn = (label, cls, fn) => { const b = el("button", { type: "button", class: cls, onclick: fn }, label); buttons.push(b); return b; };
  const who = r.agentName || "An agent";
  return el("div", { class: "question hook-request" },
    el("div", { class: "question-head" }, agent ? avatar(agent.name, kindOf(agent), 20) : null,
      el("strong", {}, `${who} ${r.hookId ? "wants to change the hook" : "wants a hook:"} ${r.name}`)),
    el("p", { class: "question-text hint" }, ruleSummary({ ...r, from: r.from, to: r.to }, stages) + (r.enabled ? "" : " · off")),
    el("pre", { class: "hook-request-cmd" }, r.text),
    el("p", { class: "question-text hint" }, "Runs on this machine with your permissions, without command rules."),
    el("div", { class: "actions" },
      btn("Approve", "btn small primary", () => decide("approve")),
      btn("Decline", "btn small", () => decide("decline"))));
}

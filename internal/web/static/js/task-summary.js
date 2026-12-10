// The short summary at the top of the task modal: the status line (computed by HobStack), then Goal,
// Done when, Outcome, Verified, Not done (filled by the agents), then the items left for the user.
import { el } from "./ui.js";
import { agentText } from "./md.js";
import { summaryRows, statusClass } from "./task-summary-logic.js";

// taskSummary(task, statusLine, label, forYou): label = the task state's name ("In progress"); forYou = the
// "Left for you" / "Your steps" node (kept by the modal, redrawn there), shown last when it has content.
export function taskSummary(task, statusLine, label, forYou) {
  const line = statusLine && statusLine.text;
  const status = el("div", { class: statusClass(statusLine && statusLine.tone) },
    el("span", { class: "ts-dot", "aria-hidden": "true" }),
    el("strong", {}, label),
    line ? el("span", { class: "ts-why" }, " · ", agentText(line)) : null);
  const rows = summaryRows(task).map((r) => el("div", { class: "ts-row ts-" + r.key },
    el("span", { class: "ts-label" }, r.label),
    el("div", { class: "ts-value" }, value(r))));
  return el("section", { class: "task-summary", "aria-label": "Task summary" },
    status, rows.length ? el("div", { class: "ts-rows" }, rows) : null, forYou);
}

function value(r) {
  if (r.kind === "line") return el("span", {}, agentText(r.value));
  if (r.kind === "checks") {
    return el("ul", { class: "ts-checks" }, r.value.map((c) => el("li", { class: "ts-check" + (c.met ? " met" : "") },
      el("span", { class: "ts-mark", "aria-label": c.met ? "met" : "not met yet" }, c.met ? "✓" : "○"),
      el("span", {}, agentText(c.text)))));
  }
  return el("ul", { class: "ts-bullets" }, r.value.map((b) => el("li", {}, agentText(b))));
}

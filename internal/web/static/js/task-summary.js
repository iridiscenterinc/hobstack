// The short summary at the top of the task modal: the status line (computed by HobStack), then Goal,
// Done when, Outcome, Verified, Not done (filled by the agents), then the items left for the user.
import { el } from "./ui.js";
import { agentText } from "./md.js";
import { summaryRows, statusClass } from "./task-summary-logic.js";

// taskSummary(task, statusLine, label, forYou, fileAction): label = the task state's name ("In progress"); forYou = the
// "Left for you" / "Your steps" node (kept by the modal, redrawn there), shown last when it has content.
// fileAction(file) -> a click handler for a "How it works" part's file (the file modal), or null (the file stays text).
export function taskSummary(task, statusLine, label, forYou, fileAction = () => null) {
  const line = statusLine && statusLine.text;
  const status = el("div", { class: statusClass(statusLine && statusLine.tone) },
    el("span", { class: "ts-dot", "aria-hidden": "true" }),
    el("strong", {}, label),
    line ? el("span", { class: "ts-why" }, " · ", agentText(line)) : null);
  const rows = summaryRows(task).map((r) => el("div", { class: "ts-row ts-" + r.key },
    el("span", { class: "ts-label" }, r.label),
    el("div", { class: "ts-value" }, value(r, fileAction))));
  return el("section", { class: "task-summary", "aria-label": "Task summary" },
    status, rows.length ? el("div", { class: "ts-rows" }, rows) : null, forYou);
}

function value(r, fileAction) {
  if (r.kind === "line") return el("span", {}, agentText(r.value));
  if (r.kind === "how") return howValue(r.value, fileAction);
  if (r.kind === "checks") {
    return el("ul", { class: "ts-checks" }, r.value.map((c) => el("li", { class: "ts-check" + (c.met ? " met" : "") },
      el("span", { class: "ts-mark", "aria-label": c.met ? "met" : "not met yet" }, c.met ? "✓" : "○"),
      el("span", {}, agentText(c.text)))));
  }
  return el("ul", { class: "ts-bullets" }, r.value.map((b) => el("li", {}, agentText(b))));
}

// howValue: the flow as text, then the parts: name (mono), file (a link to the file modal when the task modified it),
// and the role. Everything goes in as text (el / agentText), never as HTML.
function howValue(how, fileAction) {
  const parts = how.parts.map((p) => {
    const open = p.file ? fileAction(p.file) : null;
    const file = !p.file ? null : open
      ? el("button", { type: "button", class: "ts-how-file link-btn", title: "Open the file", onclick: (e) => { e.stopPropagation(); open(); } }, p.file)
      : el("span", { class: "ts-how-file" }, p.file);
    return el("li", { class: "ts-how-part" },
      el("div", { class: "ts-how-head" }, el("code", { class: "ts-how-name" }, p.name), file),
      p.role ? el("div", { class: "ts-how-role" }, agentText(p.role)) : null);
  });
  return el("div", { class: "ts-how" },
    how.flow ? el("p", { class: "ts-how-flow" }, agentText(how.flow)) : null,
    parts.length ? el("ul", { class: "ts-how-parts" }, parts) : null);
}

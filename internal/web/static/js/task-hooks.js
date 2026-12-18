// The Hooks tab of the task modal: the project hook commands that ran (or run) on the task, newest first.
// Pure text helpers are in hooks-logic.js (tested). Everything is drawn with el() / textContent, never innerHTML.
import { api } from "./api.js";
import { el, toast } from "./ui.js";
import { formatDuration, runTitle, runStatusText } from "./hooks-logic.js";
import { confirmDialog } from "./dialog.js";

// hooksView: show(runs, stages) redraws the list; open output blocks stay open between redraws.
export function hooksView() {
  const root = el("div", { class: "task-hooks" });
  const opened = new Set(); // run ids whose output is expanded

  async function stop(run) {
    if (!(await confirmDialog(`Stop hook "${run.hookName}"?`, { ok: "Stop hook", danger: true }))) return;
    try { await api(`/api/hook-runs/${run.id}/stop`, { method: "POST" }); } catch (err) { toast(err.message); }
  }

  function row(run, stages) {
    const isLive = run.status === "running";
    const text = run.output; // a running run's output is its live tail (the server fills it in)
    const out = el("details", { class: "hook-output" },
      el("summary", {}, text ? "Output" : "No output"),
      el("pre", {}, text));
    out.open = opened.has(run.id) || (isLive && !!text);
    out.addEventListener("toggle", () => { out.open ? opened.add(run.id) : opened.delete(run.id); });
    if (!text) out.querySelector("summary").style.pointerEvents = "none";
    return el("li", { class: "hook-run " + run.status },
      el("div", { class: "hook-run-head" },
        el("strong", { class: "hook-run-name" }, run.hookName),
        el("span", { class: "hook-run-status " + run.status }, runStatusText(run)),
        el("span", { class: "grow" }),
        el("span", { class: "hook-run-time", title: new Date(run.startedAt).toLocaleString() }, formatDuration(run.startedAt, run.endedAt)),
        isLive || run.status === "waiting" ? el("button", { type: "button", class: "btn ghost small danger", onclick: () => stop(run) }, "Stop hook") : null),
      el("div", { class: "hook-run-event" }, runTitle(run, stages)),
      // the rule's command as it is now (not kept per run; gone when the rule was deleted)
      run.command ? el("code", { class: "hook-run-command", title: "The rule's current command" }, run.command) : null,
      out);
  }

  return {
    el: root,
    show(runs, stages) {
      if (!runs.length) { root.replaceChildren(el("p", { class: "hint" }, "No hook has run on this task.")); return; }
      root.replaceChildren(el("ol", { class: "hook-runs" }, ...runs.map((r) => row(r, stages))));
    },
    error(msg) { root.replaceChildren(el("p", { class: "hint" }, msg)); },
  };
}

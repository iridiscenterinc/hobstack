// The Hooks tab of the task modal: the project hook commands that ran (or run) on the task, newest first.
// Pure text helpers are in hooks-logic.js (tested). Everything is drawn with el() / textContent, never innerHTML.
import { api } from "./api.js";
import { el, toast } from "./ui.js";
import { formatDuration, runTitle, runStatusText } from "./hooks-logic.js";

// The output of a running hook is not stored until it ends; it only comes as "hook" stream events (deltas).
// The workspace adds them here (also while the modal is closed); a running row shows what arrived, a finished
// run shows the stored output. At most LIVE_MAX characters per run are kept (the tail).
const LIVE_MAX = 64 * 1024;
const live = new Map();
export const hookLive = {
  add(runId, chunk) {
    const t = (live.get(runId) || "") + chunk;
    live.set(runId, t.length > LIVE_MAX ? t.slice(-LIVE_MAX) : t);
  },
  get: (runId) => live.get(runId) || "",
  drop: (runId) => live.delete(runId),
};
// outputOf: the text of a run's output block (live buffer while it runs, stored text otherwise)
export const outputOf = (run) => (run.status === "running" ? hookLive.get(run.id) || run.output : run.output);

// hooksView: show(runs, stages) redraws the list; open output blocks stay open between redraws.
export function hooksView() {
  const root = el("div", { class: "task-hooks" });
  const opened = new Set(); // run ids whose output is expanded

  async function stop(run) {
    if (!confirm(`Stop hook "${run.hookName}"?`)) return;
    try { await api(`/api/hook-runs/${run.id}/stop`, { method: "POST" }); } catch (err) { toast(err.message); }
  }

  function row(run, stages) {
    const isLive = run.status === "running";
    const text = outputOf(run);
    if (!isLive) hookLive.drop(run.id);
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
        isLive ? el("button", { type: "button", class: "btn ghost small danger", onclick: () => stop(run) }, "Stop hook") : null),
      el("div", { class: "hook-run-event" }, runTitle(run, stages)),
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

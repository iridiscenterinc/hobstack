import { el, toast } from "./ui.js";
import { api } from "./api.js";
import { introDone } from "./onboarding.js";
import { feedbackURL, fitLog } from "./feedback-logic.js";

// feedback.js: the weekly "What's missing in HobStack?" popup. Send opens GitHub's new issue page prefilled with the text
// (the user submits it there); Send, Later, Esc and a click outside ask again in a week (app.json, per machine).
// Never over the Claude setup page, the update window or the intro; at most once per page load.

let asked = false; // this page load already checked
let open = false;

// maybeAskFeedback: called after each route; checks once, 5 s after the first one (the update window comes first)
export function maybeAskFeedback() {
  if (asked) return;
  asked = true;
  setTimeout(async () => {
    if (!introDone() || busyScreen()) return;
    let st;
    try { st = await api("/api/feedback"); } catch { return; }
    if (st.due && !busyScreen()) openFeedback(st, { auto: true });
  }, 5000);
}

// busyScreen: another window is up (Claude setup, update, intro, any modal)
function busyScreen() {
  return !!document.querySelector(".cs-overlay, .upd-overlay, .modal-overlay");
}

// openFeedback: the popup. st = GET /api/feedback (fetched here when missing: Settings > Send feedback).
// kind "bug" = the bug report (Report a bug in the side menu and Settings): other texts, the bug.md template.
// prefill {title, body}: the text starts filled in (the assistant's draft_bug_report: the title is the first line);
// includeLog false leaves "Include the recent HobStack log" unticked.
export async function openFeedback(st, { auto = false, kind = "feedback", prefill = null, includeLog = true } = {}) {
  if (open) return;
  if (!st) {
    try { st = await api("/api/feedback"); } catch (err) { toast(err.message); return; }
  }
  open = true;
  const bug = kind === "bug";
  const text = el("textarea", { class: "fb-text", rows: bug ? 9 : 7, maxlength: 4000, "aria-label": bug ? "The bug" : "Your feedback",
    placeholder: bug ? "What happened, what you expected, and the steps to make it happen again…"
      : "A feature you miss, something that gets in the way, an idea…",
    oninput: () => { send.disabled = !text.value.trim(); logPart?.update(); } });
  const send = el("button", { type: "button", class: "btn small primary", disabled: true, onclick: onSend }, "Send on GitHub");
  // a bug report offers the app log's last lines (redacted by the server), shown before they are sent
  const logPart = bug ? logSection(() => [st.repo, text.value.trim() || " ", st.version, st.os, kind], includeLog) : null;
  if (prefill) {
    text.value = [prefill.title, prefill.body].map((x) => String(x || "").trim()).filter(Boolean).join("\n\n").slice(0, 4000);
    send.disabled = !text.value.trim();
    logPart?.update();
  }
  const box = el("div", { class: "upd-box fb-box", role: "dialog", "aria-modal": "true", "aria-label": bug ? "Report a bug" : "Feedback" },
    el("div", { class: "upd-head" },
      el("h2", {}, bug ? "Report a bug" : "What's missing in HobStack?"),
      el("button", { type: "button", class: "btn small ghost", "aria-label": "Close", onclick: () => close(true) }, "✕")),
    el("p", { class: "hint" }, (bug ? "Describe what went wrong. " : "Tell us what you would add or improve. ") +
      "Send opens a new issue on GitHub with your text, the HobStack version and your OS" + (bug ? " (and the log, if ticked)" : "") +
      "; you check it and submit it there " +
      "(a GitHub account is needed)" + (bug ? ". Screenshots can be pasted there." : ".")),
    text,
    logPart?.node,
    el("div", { class: "upd-actions fb-actions" },
      auto && el("button", { type: "button", class: "btn small ghost", onclick: stopAsking }, "Don't ask again"),
      el("span", { class: "fb-gap" }),
      el("button", { type: "button", class: "btn small", onclick: () => close(true) }, auto ? "Later" : "Cancel"),
      send));
  const overlay = el("div", { class: "upd-overlay fb-overlay", onclick: (e) => { if (e.target === overlay) close(true); } }, box);
  const onKey = (e) => {
    if (e.key === "Escape" && !e.target?.closest?.(".omni")) { e.stopPropagation(); close(true); }
    else if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !send.disabled) { e.preventDefault(); onSend(); }
  };

  // close: snooze = ask again in a week (only the automatic popup moves the date on Cancel; Send always does)
  function close(snooze) {
    document.removeEventListener("keydown", onKey, true);
    overlay.remove();
    open = false;
    if (snooze && auto) api("/api/feedback", { method: "PUT", body: { snooze: true } }).catch(() => {});
  }
  function onSend() {
    const value = text.value.trim();
    if (!value) return;
    window.open(feedbackURL(st.repo, value, st.version, st.os, kind, logPart?.lines() || []), "_blank", "noopener");
    // feedback sent by hand also moves the weekly question; a bug report does not
    if (!bug) api("/api/feedback", { method: "PUT", body: { snooze: true } }).catch(() => {});
    close(false);
    toast("Opened GitHub: check the issue and submit it there. Thank you!", "ok");
  }
  async function stopAsking() {
    try {
      await api("/api/feedback", { method: "PUT", body: { ask: false, snooze: true } });
      close(false);
      toast("HobStack won't ask again. Settings > General > Feedback turns it back on.", "ok");
    } catch (err) { toast(err.message); }
  }

  document.addEventListener("keydown", onKey, true);
  document.body.append(overlay);
  text.focus();
}

// logSection: "Include the recent log" for a bug report: a tick (on), what exactly goes into the issue (the newest lines
// that fit in GitHub's address, re-counted as the text grows) and Show log file, to drag the whole file into the issue.
// args() = [repo, text, version, os, kind] for fitLog. lines() = what to send ([] when unticked or there is no log).
// on = the tick's first state.
function logSection(args, on = true) {
  let all = [];
  const tick = el("input", { type: "checkbox", checked: on, "aria-label": "Include the recent log" });
  const count = el("span", { class: "hint" });
  const pre = el("pre", { class: "fb-log-pre" });
  const sent = () => (tick.checked ? fitLog(...args(), all) : []);
  const update = () => {
    const lines = fitLog(...args(), all);
    count.textContent = all.length ? `last ${lines.length} lines · folders in your home show as ~, tokens are hidden` : "no log yet";
    pre.textContent = lines.join("\n");
    tick.disabled = !all.length;
  };
  const reveal = el("button", { type: "button", class: "link-btn", onclick: async () => {
    try { await api("/api/feedback/log/reveal", { method: "POST" }); } catch (err) { toast(err.message); }
  } }, "Show log file");
  const node = el("div", { class: "fb-log" },
    el("label", { class: "fb-log-row" }, tick, el("span", {}, "Include the recent HobStack log"), count),
    el("details", { class: "fb-log-details" }, el("summary", {}, "See what is sent"), pre),
    el("p", { class: "hint" }, "For the whole file: ", reveal, ", then drag it into the issue on GitHub."));
  api("/api/feedback/log").then((r) => { all = r.lines || []; update(); }).catch(() => { node.hidden = true; });
  update();
  return { node, update, lines: sent };
}

// feedbackRows: the rows of Settings > General > Feedback ("Ask every week" and "Send feedback")
export function feedbackRows(settingRow, toggle) {
  const box = el("div", { class: "set-group" });
  async function draw() {
    let st;
    try { st = await api("/api/feedback"); } catch { box.replaceChildren(); return; }
    box.replaceChildren(
      settingRow("Ask for feedback every week", "Once a week HobStack asks what is missing or could be better.",
        toggle(st.ask, "Ask for feedback every week", async (on) => {
          try { await api("/api/feedback", { method: "PUT", body: { ask: on } }); } catch (err) { toast(err.message); }
          draw();
        })),
      settingRow("Send feedback", "Opens a new GitHub issue with your text, whenever you like.",
        el("button", { type: "button", class: "btn small", onclick: () => openFeedback(st) }, "Send feedback…")),
      settingRow("Report a bug", "Opens a new GitHub issue labeled bug, with the HobStack version and your OS.",
        el("button", { type: "button", class: "btn small", onclick: () => openFeedback(st, { kind: "bug" }) }, "Report a bug…")));
  }
  draw();
  return box;
}

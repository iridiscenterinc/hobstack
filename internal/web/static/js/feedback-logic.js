// feedback-logic.js: the pure part of the feedback popup (tested in scripts/jstest/feedback.test.mjs).

export const MAX_TITLE = 80;
export const MAX_TEXT = 4000;

const OS_NAMES = { darwin: "macOS", windows: "Windows", linux: "Linux" };

// KINDS: what the popup sends. template = the repo's .github/ISSUE_TEMPLATE file (it sets the label for anyone).
export const KINDS = {
  feedback: { template: "feedback.md", fallback: "Feedback" },
  bug: { template: "bug.md", fallback: "Bug report" },
};

// feedbackTitle: the first non-empty line, cut to MAX_TITLE characters ("…"); the kind's fallback when there is none
export function feedbackTitle(text, kind = "feedback") {
  const line = String(text || "").split("\n").map((l) => l.trim()).find((l) => l) || "";
  if (!line) return (KINDS[kind] || KINDS.feedback).fallback;
  const chars = Array.from(line);
  return chars.length > MAX_TITLE ? chars.slice(0, MAX_TITLE - 1).join("").trimEnd() + "…" : line;
}

// MAX_URL: GitHub answers 414 to a much longer new-issue address, so the log is cut to fit under it.
export const MAX_URL = 7500;

function issueURL(repo, kind, text, body) {
  const k = KINDS[kind] ? kind : "feedback";
  const q = new URLSearchParams({ template: KINDS[k].template, title: feedbackTitle(text, k), body });
  return `https://github.com/${repo}/issues/new?${q}`;
}

function baseBody(text, version, os) {
  let body = String(text || "").trim();
  const chars = Array.from(body);
  if (chars.length > MAX_TEXT) body = chars.slice(0, MAX_TEXT).join("") + "…";
  const v = !version || version === "dev" ? "dev build" : `v${version}`;
  return body + `\n\n---\nHobStack ${v} · ${OS_NAMES[os] || os || "unknown OS"}`;
}

// logBlock: the log lines as a folded section of the issue (GitHub renders <details>)
function logBlock(lines) {
  return `\n\n<details><summary>HobStack log (last ${lines.length} lines)</summary>\n\n\`\`\`text\n${lines.join("\n")}\n\`\`\`\n</details>`;
}

// fitLog: the newest of the log lines that still fit in the issue address with this text (oldest dropped first).
export function fitLog(repo, text, version, os, kind, lines) {
  const all = (lines || []).map((l) => String(l).replaceAll("```", "ʼʼʼ")); // a fence in the log would close the block
  const body = baseBody(text, version, os);
  let lo = 0, hi = all.length; // binary search on how many of the last lines fit
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (issueURL(repo, kind, text, body + logBlock(all.slice(all.length - mid))).length <= MAX_URL) lo = mid;
    else hi = mid - 1;
  }
  return lo ? all.slice(all.length - lo) : [];
}

// feedbackURL: GitHub's "new issue" page for repo ("owner/name"), prefilled with the text and the context line.
// Only the text, the version, the OS and (bug reports, when the user leaves it on) the app log's last lines are sent;
// the user checks and submits the issue on GitHub. The label comes from the repo's .github/ISSUE_TEMPLATE/feedback.md
// (labels: feedback), which applies for anyone; a labels= parameter needs triage rights.
// kind = "feedback" (default) | "bug" (the bug.md template, label bug). log = the redacted lines from GET /api/feedback/log.
export function feedbackURL(repo, text, version, os, kind = "feedback", log = []) {
  const body = baseBody(text, version, os);
  const lines = fitLog(repo, text, version, os, kind, log);
  return issueURL(repo, kind, text, lines.length ? body + logBlock(lines) : body);
}

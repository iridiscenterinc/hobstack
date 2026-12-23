// Tests for the feedback popup's issue URL. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { feedbackTitle, feedbackURL, fitLog, MAX_TITLE, MAX_TEXT, MAX_URL } from "../../internal/web/static/js/feedback-logic.js";

test("title is the first non-empty line", () => {
  assert.equal(feedbackTitle("\n\n  Dark mode for the map  \nmore text"), "Dark mode for the map");
  assert.equal(feedbackTitle("   \n "), "Feedback");
  assert.equal(feedbackTitle(""), "Feedback");
});

test("a long title is cut with an ellipsis", () => {
  const t = feedbackTitle("x".repeat(200));
  assert.equal(Array.from(t).length, MAX_TITLE);
  assert.ok(t.endsWith("…"));
  assert.equal(feedbackTitle("y".repeat(MAX_TITLE)), "y".repeat(MAX_TITLE));
});

test("the URL is GitHub's new issue page, prefilled", () => {
  const u = new URL(feedbackURL("HobStack/hobstack", "Needs a calendar & reminders\nfor tasks", "1.4.0", "darwin"));
  assert.equal(u.origin + u.pathname, "https://github.com/HobStack/hobstack/issues/new");
  assert.equal(u.searchParams.get("title"), "Needs a calendar & reminders");
  assert.equal(u.searchParams.get("template"), "feedback.md");
  assert.equal(u.searchParams.get("labels"), null);
  assert.equal(u.searchParams.get("body"), "Needs a calendar & reminders\nfor tasks\n\n---\nHobStack v1.4.0 · macOS");
});

test("dev builds and unknown systems", () => {
  const u = new URL(feedbackURL("o/r", "hi", "dev", "plan9"));
  assert.ok(u.searchParams.get("body").endsWith("HobStack dev build · plan9"));
});

test("a very long text is cut", () => {
  const body = new URL(feedbackURL("o/r", "z".repeat(MAX_TEXT + 500), "1.0.0", "linux")).searchParams.get("body");
  assert.ok(body.startsWith("z".repeat(MAX_TEXT) + "…\n\n---\n"));
});

test("a bug report uses the bug template and its own fallback title", () => {
  const u = new URL(feedbackURL("o/r", "Board freezes\nwhen dragging", "1.5.0", "darwin", "bug"));
  assert.equal(u.searchParams.get("template"), "bug.md");
  assert.equal(u.searchParams.get("title"), "Board freezes");
  assert.equal(feedbackTitle("", "bug"), "Bug report");
  assert.equal(new URL(feedbackURL("o/r", "x", "1", "linux", "nope")).searchParams.get("template"), "feedback.md");
});

test("a bug report carries the newest log lines that fit, folded", () => {
  const log = Array.from({ length: 200 }, (_, i) => `2026/12/15 10:00:${String(i).padStart(3, "0")} line ${i} ` + "x".repeat(60));
  const url = feedbackURL("o/r", "Carmen does not start", "1.5.1", "windows", "bug", log);
  assert.ok(url.length <= MAX_URL, `url ${url.length}`);
  const body = new URL(url).searchParams.get("body");
  assert.match(body, /<details><summary>HobStack log \(last \d+ lines\)<\/summary>/);
  assert.ok(body.includes("line 199 "), "the newest line is kept");
  assert.ok(!body.includes("line 0 "), "the oldest lines are dropped first");
  const kept = fitLog("o/r", "Carmen does not start", "1.5.1", "windows", "bug", log);
  assert.equal(kept[kept.length - 1], log[199]);
  assert.ok(body.includes(`last ${kept.length} lines`));
});

test("no log, or nothing fits: the body has no log section", () => {
  assert.ok(!new URL(feedbackURL("o/r", "x", "1", "linux", "bug", [])).searchParams.get("body").includes("<details>"));
  const huge = ["y".repeat(20000)];
  assert.ok(!new URL(feedbackURL("o/r", "x", "1", "linux", "bug", huge)).searchParams.get("body").includes("<details>"));
});

test("a ``` in the log cannot close the code block", () => {
  const body = new URL(feedbackURL("o/r", "x", "1", "linux", "bug", ["before ``` after"])).searchParams.get("body");
  assert.equal(body.split("```").length - 1, 2);
});

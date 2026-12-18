// dialog-logic.js: the pure part of dialog.js (tested in scripts/jstest/dialog-logic.test.mjs).

// splitConfirm: a one-string confirmation becomes a title and a body. The title is the text up to the first
// "?" that ends a sentence (followed by a space or the end); with no such question the whole text is the title.
// "Delete agent Ana? Its tasks stay." -> {title: "Delete agent Ana?", body: "Its tasks stay."}
export function splitConfirm(message) {
  const text = String(message ?? "").trim();
  const m = /\?(\s+|$)/.exec(text);
  if (!m) return { title: text, body: "" };
  const end = m.index + 1;
  return { title: text.slice(0, end), body: text.slice(end).trim() };
}

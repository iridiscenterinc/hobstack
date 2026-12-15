// question-logic.js: makes an agent's question easier to read before it is drawn as
// markdown. Agents often write a question as plain lines: "(1) ..." for steps and
// "Option A: ..." / "What I don't know: ..." as labels. structureQuestion turns those into
// markdown (a numbered list, a bold label opening its own paragraph) and leaves text that
// is already markdown, and anything inside ``` blocks, as it is.

const NUMBERED = /^(\s*)\((\d{1,2})\)\s+/;      // "(1) text"
const LIST = /^\s*([-*]|\d+[.)])\s+/;            // a markdown list item
// "Label: text" or a line that is only "Label:"; the label is short words, without
// characters that mark a path, a URL, code or a sentence (/ . , ( ) ` *)
const LABEL = /^([^\s:/.,()`*#\-\d][^:/.,()`*]{0,38}?):(?:\s+(\S.*))?$/;

function labelOf(line) {
  const m = LABEL.exec(line);
  if (!m) return null;
  const label = m[1].trim();
  if (!label || /\d/.test(label) || label.split(/\s+/).length > 5) return null; // T-9: is a ref, not a label
  return { label, rest: m[2] || "" };
}

export function structureQuestion(text) {
  const lines = String(text || "").replace(/\r\n?/g, "\n").split("\n");
  const out = [];
  let fence = false;
  const blank = () => { if (out.length && out[out.length - 1].trim()) out.push(""); };
  for (let i = 0; i < lines.length; i++) {
    let line = lines[i];
    if (/^\s*```/.test(line)) { fence = !fence; out.push(line); continue; }
    if (fence) { out.push(line); continue; }
    line = line.replace(NUMBERED, "$1$2. ");
    const isList = LIST.test(line);
    const lab = !isList && labelOf(line.trim());
    if (lab) {
      blank();
      out.push(lab.rest ? `**${lab.label}:** ${lab.rest}` : `**${lab.label}:**`);
      continue;
    }
    // a plain line right after a list starts a new paragraph (markdown would glue it to the
    // last item); an indented line stays the item's continuation
    const prev = out[out.length - 1];
    if (!isList && line.trim() && prev && LIST.test(prev) && !/^\s/.test(line)) blank();
    // a list right after a plain line gets its own block too
    if (isList && prev && prev.trim() && !LIST.test(prev) && !/^\s/.test(prev)) blank();
    out.push(line);
  }
  return out.join("\n");
}

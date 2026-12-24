// Finds the names of the project's agents in a text, so the UI can show them in bold.
// Pure logic (no DOM), tested in scripts/jstest/agent-mention.test.mjs.

const escapeRe = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

// mentionRegex: one regex for all the names (longest first, so "Ana Maria" wins over "Ana"),
// matched exactly (case-sensitive) and only as whole words: not inside another word or number.
// null when there is no usable name. "You" is the user, not an agent.
export function mentionRegex(names) {
  const list = [...new Set((names || []).map((n) => String(n || "").trim()))]
    .filter((n) => n.length >= 2 && n !== "You")
    .sort((a, b) => b.length - a.length);
  if (!list.length) return null;
  return new RegExp(`(?<![\\p{L}\\p{N}_])(?:${list.map(escapeRe).join("|")})(?![\\p{L}\\p{N}_])`, "gu");
}

// splitMentions: the text cut into pieces: strings and { agent: "<name>" } for each mention.
export function splitMentions(text, re) {
  if (!re || !text) return text ? [text] : [];
  const out = [];
  let last = 0;
  for (const m of text.matchAll(re)) {
    if (m.index > last) out.push(text.slice(last, m.index));
    out.push({ agent: m[0] });
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

// projectMentions: the regex and the name -> id map for the projects named in texts (the chats link them to the project).
// Exact case and whole words like the agents; names under 3 characters are left out (too easy to hit by chance);
// exceptId (the project on screen) is not linked. null when no project can be named.
export function projectMentions(projects, exceptId) {
  const byName = new Map();
  for (const p of projects || []) {
    const name = String(p?.name || "").trim();
    if (name.length >= 3 && p.id !== exceptId && !byName.has(name)) byName.set(name, p.id);
  }
  const re = mentionRegex([...byName.keys()]);
  return re ? { re, byName } : null;
}

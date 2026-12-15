// gallery-logic.js: the pure part of the Gallery (gallery.js): the community mods of the index with the ones
// installed here, search and sorting. No DOM, so it runs under `node --test scripts/jstest/*.test.mjs`.
import { fold } from "./omnibox-logic.js";

// modCards: the mod cards of the Gallery: the index's mod entries (an index entry of another kind, e.g. a package
// from an older index, is dropped), each with `installed` = the installed mod (from GET /api/mods) that came from
// the same GitHub repo and folder, or null.
export function modCards(index, installedMods) {
  const mine = (installedMods || []).filter((m) => m.source === "github" && m.repo);
  return (index || []).filter((e) => e && e.kind === "mod").map((e) => ({
    ...e,
    installed: mine.find((m) => m.repo === e.repo && (m.path || "") === (e.path || "")) || null,
  }));
}

// filterMods: the cards matching the search (name, description, author, places; no case or diacritics).
export function filterMods(cards, q = "") {
  const query = fold(String(q || "").trim());
  if (!query) return (cards || []).slice();
  return (cards || []).filter((e) =>
    [e.name, e.description, e.author, ...(e.places || [])].map(fold).join("\n").includes(query));
}

const byName = (a, b) => String(a.name || "").localeCompare(String(b.name || ""), undefined, { sensitivity: "base" });
// newer: the later date first; an entry without a date goes after the ones that have one
const newer = (x, y) => (x && y ? y.localeCompare(x) : x ? -1 : y ? 1 : 0);

// dateOf: an RFC 3339 date, or "" when missing; Go writes a zero time.Time (an older index without the field)
// as "0001-01-01T00:00:00Z", which counts as missing too.
const dateOf = (s) => (s && !String(s).startsWith("0001-") ? String(s) : "");

// sortMods: a sorted copy. "popular" = stars; "updated" = updatedAt; "new" = createdAt (an older index does not
// have it, then updatedAt). Ties go by name.
export function sortMods(cards, how) {
  const list = (cards || []).slice();
  const cmp = {
    popular: (a, b) => (b.stars || 0) - (a.stars || 0),
    updated: (a, b) => newer(dateOf(a.updatedAt), dateOf(b.updatedAt)),
    new: (a, b) => newer(dateOf(a.createdAt) || dateOf(a.updatedAt), dateOf(b.createdAt) || dateOf(b.updatedAt)),
  }[how] || (() => 0);
  return list.sort((a, b) => cmp(a, b) || byName(a, b));
}

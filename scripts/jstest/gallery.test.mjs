// Tests for the pure logic of the Gallery (gallery-logic.js). Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { modCards, filterMods, sortMods } from "../../internal/web/static/js/gallery-logic.js";

const mods = [
  { kind: "mod", repo: "zed/clock", path: "", name: "Clock", description: "A clock", author: "zed", slug: "clock",
    places: ["sidebar"], permissions: ["data"], stars: 5, updatedAt: "2026-11-01T10:00:00Z" },
  { kind: "mod", repo: "zed/tools", path: "mods/dice", name: "Dice", description: "Roll", author: "zed", slug: "dice",
    places: ["command"], permissions: [], stars: 9, updatedAt: "2026-12-01T10:00:00Z" },
  { kind: "mod", repo: "ana/ceas", path: "", name: "Ceasul Ștefan", description: "", author: "ana", slug: "ceas",
    places: [], stars: 0, updatedAt: "" },
];
// an entry from an older index that still listed packages
const oldPackage = { repo: "ana/laravel-team", path: "", name: "Laravel API team", kinds: ["team"], stars: 12 };
const names = (list) => list.map((e) => e.name);

test("modCards keeps only the mods and marks the ones installed from the same repo and folder", () => {
  const installed = [
    { slug: "clock", source: "github", repo: "zed/clock", path: "" },
    { slug: "dice", source: "github", repo: "zed/tools", path: "other" }, // another folder of the repo
    { slug: "x", source: "folder", repo: "", path: "" },
  ];
  const cards = modCards([oldPackage, ...mods], installed);
  assert.deepEqual(names(cards), ["Clock", "Dice", "Ceasul Ștefan"]);
  assert.equal(cards[0].installed.slug, "clock");
  assert.equal(cards[1].installed, null);
  assert.deepEqual(modCards(null, null), []);
});

test("filterMods searches name, description, author and places without case or diacritics", () => {
  assert.deepEqual(names(filterMods(mods, "")), names(mods));
  assert.deepEqual(names(filterMods(mods, "  ")), names(mods));
  assert.deepEqual(names(filterMods(mods, "roll")), ["Dice"]);
  assert.deepEqual(names(filterMods(mods, "SIDEBAR")), ["Clock"]);
  assert.deepEqual(names(filterMods(mods, "stefan")), ["Ceasul Ștefan"]);
  assert.deepEqual(names(filterMods(mods, "nothing like this")), []);
  assert.deepEqual(names(filterMods([{ name: "x" }], "x")), ["x"]);
});

test("sortMods: popular by stars, then by name", () => {
  const list = [...mods, { name: "a mod", stars: 9 }];
  assert.deepEqual(names(sortMods(list, "popular")), ["a mod", "Dice", "Clock", "Ceasul Ștefan"]);
});

test("sortMods: updated by updatedAt, the ones without a date last", () => {
  assert.deepEqual(names(sortMods(mods, "updated")), ["Dice", "Clock", "Ceasul Ștefan"]);
});

test("sortMods: new by createdAt, falling back to updatedAt", () => {
  const list = [
    { name: "old", createdAt: "2025-01-01T00:00:00Z", updatedAt: "2026-12-05T00:00:00Z" },
    { name: "young", createdAt: "2026-11-30T00:00:00Z", updatedAt: "2026-11-30T00:00:00Z" },
    { name: "no created", updatedAt: "2026-06-01T00:00:00Z" },
  ];
  assert.deepEqual(names(sortMods(list, "new")), ["young", "no created", "old"]);
});

test("sortMods: Go's zero time (an index without the date) counts as no date", () => {
  const zero = "0001-01-01T00:00:00Z";
  const list = [
    { name: "zero created", createdAt: zero, updatedAt: "2026-12-06T00:00:00Z" },
    { name: "created", createdAt: "2026-11-01T00:00:00Z", updatedAt: "2026-11-02T00:00:00Z" },
    { name: "nothing", createdAt: zero, updatedAt: zero },
  ];
  assert.deepEqual(names(sortMods(list, "new")), ["zero created", "created", "nothing"]);
  assert.deepEqual(names(sortMods(list, "updated")), ["zero created", "created", "nothing"]);
});

test("sortMods does not change its input", () => {
  const list = mods.slice();
  sortMods(list, "popular");
  assert.deepEqual(names(list), names(mods));
});

// Tests for row-list-logic.js. Run: node --test scripts/jstest/*.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { splitArgs, splitNames } from "../../internal/web/static/js/row-list-logic.js";

test("a pasted command line becomes its arguments", () => {
  assert.deepEqual(splitArgs("-t stdio -r -H https://git.example.com"), ["-t", "stdio", "-r", "-H", "https://git.example.com"]);
  assert.deepEqual(splitArgs("  -y\n@playwright/mcp@latest  "), ["-y", "@playwright/mcp@latest"]);
});

test("quotes and backslashes keep spaces", () => {
  assert.deepEqual(splitArgs(`--dir "/Users/me/AI Dashboard" --name 'a b' x\\ y`), ["--dir", "/Users/me/AI Dashboard", "--name", "a b", "x y"]);
  assert.deepEqual(splitArgs(`--empty ""`), ["--empty", ""]);
  assert.deepEqual(splitArgs(`"say \\"hi\\""`), [`say "hi"`]);
});

test("one value stays one value", () => {
  assert.deepEqual(splitArgs("https://git.example.com"), ["https://git.example.com"]);
  assert.deepEqual(splitArgs(""), []);
});

test("secret names split on commas, spaces and lines; values are dropped", () => {
  assert.deepEqual(splitNames("META_TOKEN, DATABASE_URL\nGITEA_ACCESS_TOKEN"), ["META_TOKEN", "DATABASE_URL", "GITEA_ACCESS_TOKEN"]);
  assert.deepEqual(splitNames("GITEA_ACCESS_TOKEN=abc123"), ["GITEA_ACCESS_TOKEN"]);
  assert.deepEqual(splitNames("ONE"), ["ONE"]);
});

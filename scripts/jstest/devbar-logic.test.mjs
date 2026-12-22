import { test } from "node:test";
import assert from "node:assert/strict";
import {
  segments, filesChanged, remoteText, ago, duration, askText, pickerCommand, uncheckedServices, startLabel,
  profileModified, firstStopped, serviceStatus, dockerNote,
} from "../../internal/web/static/js/devbar-logic.js";

const now = new Date("2026-12-22T12:00:00Z");
const git = (o) => ({ repo: true, branch: "feat/x", base: "main", baseAhead: 3, baseBehind: 0, hasUpstream: false, upstream: "",
  ahead: 0, behind: 0, changed: 2, ...o });

test("filesChanged: singular, plural, none", () => {
  assert.equal(filesChanged(1), "1 file changed");
  assert.equal(filesChanged(2), "2 files changed");
  assert.equal(filesChanged(0), "");
});

test("remoteText: nothing on remote, to push, on origin", () => {
  assert.equal(remoteText(git({})), "nothing on remote");
  assert.equal(remoteText(git({ hasUpstream: true, upstream: "origin/feat/x", ahead: 1 })), "↑1 to push");
  assert.equal(remoteText(git({ hasUpstream: true, upstream: "origin/feat/x", behind: 2 })), "↓2 on origin");
  assert.equal(remoteText(git({ hasUpstream: true, upstream: "up/feat/x", ahead: 1, behind: 2 })), "↑1 ↓2 on up");
  assert.equal(remoteText(git({ hasUpstream: true, upstream: "origin/feat/x" })), "");
});

test("segments: one folder, no label; the base branch has no vs-base part", () => {
  const dev = { folders: [{ id: 1, name: "api", git: git({}), docker: { state: "running", profile: { name: "Dev" }, running: 2, stopped: 1 } }] };
  const [s] = segments(dev);
  assert.equal(s.label, null);
  assert.deepEqual(s.git.vsBase, { ahead: 3, behind: 0, base: "main" });
  assert.equal(s.git.changed, "2 files changed");
  assert.equal(s.git.remote, "nothing on remote");
  assert.deepEqual(s.docker, { profile: "Dev", running: 2, stopped: 1, note: "" });
  const [m] = segments({ folders: [{ id: 1, name: "api", git: git({ branch: "main", hasUpstream: true, upstream: "origin/main" }), docker: null }] });
  assert.equal(m.git.vsBase, null);
  assert.equal(m.docker, null);
});

test("segments: folder labels with several folders, hidden empty folders, narrow", () => {
  const dev = { folders: [
    { id: 1, name: "api", git: git({}), docker: null },
    { id: 2, name: "docs", git: null, docker: null },
    { id: 3, name: "web", git: null, docker: { state: "down", profile: { name: "Default" } } },
  ] };
  const s = segments(dev);
  assert.deepEqual(s.map((x) => [x.folderId, x.label]), [[1, "api"], [3, "web"]]);
  assert.equal(s[1].docker.note, "Docker not running");
  const [n] = segments(dev, { narrow: true });
  assert.equal(n.git.changed, "");
  assert.equal(n.git.remote, "");
  assert.equal(n.git.vsBase, null);
});

test("dockerNote: daemon states and compose errors", () => {
  assert.equal(dockerNote({ state: "running" }), "");
  assert.equal(dockerNote({ state: "down" }), "Docker not running");
  assert.equal(dockerNote({ state: "missing" }), "Docker not installed");
  assert.equal(dockerNote({ state: "compose_v1" }), "Docker Compose v2 needed");
  assert.equal(dockerNote({ state: "running", error: "yaml: bad" }), "Compose error");
});

test("ago and duration", () => {
  assert.equal(ago("2026-12-22T11:40:00Z", now), "20 min ago");
  assert.equal(ago("2026-12-22T11:59:40Z", now), "just now");
  assert.equal(ago("2026-12-22T09:00:00Z", now), "3 h ago");
  assert.equal(ago("2026-12-19T12:00:00Z", now), "3 days ago");
  assert.equal(ago("2026-12-21T12:00:00Z", now), "1 day ago");
  assert.equal(ago(null, now), "");
  assert.equal(ago("0001-01-01T00:00:00Z", now), "");
  assert.equal(duration("2026-12-22T10:00:00Z", now), "2 h");
  assert.equal(duration("2026-12-22T11:55:00Z", now), "5 min");
});

test("askText: the exact prefill with the last 20 lines", () => {
  const lines = Array.from({ length: 25 }, (_, i) => `line ${i + 1}`).join("\n") + "\n";
  const text = askText("redis", 1, "2026-12-22T11:40:00Z", lines, now);
  assert.equal(text, "redis stopped (exit 1) 20 min ago. Last log lines:\n```\n" +
    Array.from({ length: 20 }, (_, i) => `line ${i + 6}`).join("\n") + "\n```\nFix it.");
  assert.equal(askText("web", 0, null, "", now), "web stopped (exit 0). Last log lines:\n```\n\n```\nFix it.");
});

test("pickerCommand mirrors the server's command", () => {
  assert.equal(pickerCommand({ files: ["compose.yaml", "compose.dev.yaml"], composeProfiles: ["dev"], services: ["api", "db"] }),
    "docker compose -f compose.yaml -f compose.dev.yaml --profile dev up -d api db");
  assert.equal(pickerCommand({ files: ["my stack/compose.yml"], composeProfiles: [], services: [] }),
    'docker compose -f "my stack/compose.yml" up -d');
  assert.equal(pickerCommand({ files: [], services: [] }), "");
});

test("uncheckedServices and startLabel", () => {
  assert.deepEqual(uncheckedServices(["api", "db", "mail"], { services: ["api"] }), ["db", "mail"]);
  assert.deepEqual(uncheckedServices(["api", "db"], { services: [] }), []);
  assert.equal(startLabel(1), "Start 1 service");
  assert.equal(startLabel(3), "Start 3 services");
});

test("profileModified: order of files counts, sets of services / profiles do not", () => {
  const saved = { files: ["a.yml", "b.yml"], composeProfiles: ["x"], services: ["api", "db"] };
  assert.equal(profileModified(saved, { files: ["a.yml", "b.yml"], composeProfiles: ["x"], services: ["db", "api"] }), false);
  assert.equal(profileModified(saved, { files: ["b.yml", "a.yml"], composeProfiles: ["x"], services: ["api", "db"] }), true);
  assert.equal(profileModified(saved, { files: ["a.yml", "b.yml"], composeProfiles: [], services: ["api", "db"] }), true);
  assert.equal(profileModified(null, { files: [] }), true);
});

test("firstStopped prefers an error exit; serviceStatus", () => {
  const svcs = [{ name: "a", state: "running" }, { name: "b", state: "exited", exitCode: 0 }, { name: "c", state: "exited", exitCode: 1 }];
  assert.equal(firstStopped(svcs).name, "c");
  assert.equal(firstStopped([{ name: "a", state: "running" }]), null);
  assert.equal(serviceStatus({ state: "exited", exitCode: 1 }), "stopped (exit 1)");
  assert.equal(serviceStatus({ state: "exited", exitCode: 0 }), "stopped");
  assert.equal(serviceStatus({ state: "running" }), "running");
  assert.equal(serviceStatus({ state: "" }), "not started");
});

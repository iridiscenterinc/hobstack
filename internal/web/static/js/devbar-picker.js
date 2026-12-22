// devbar-picker.js: "What starts in <project>": the compose profile picker of the Docker panel (devbar-docker.js).
// Saved profiles as chips (plus the unsaved Default), the folder's compose files (base / override / separate stack),
// compose's own profiles, the services of the chosen files, the exact command; Save as profile, Stop unchecked,
// Start N services, and "Agents start this same profile" (the saved profile's for_agents).
// Routes: /api/projects/{id}/compose-profiles, /api/compose-profiles/{id}, POST .../docker/{folder}/up|stop-unchecked.
import { api } from "./api.js";
import { el, toast } from "./ui.js";
import { runAction } from "./devbar.js";
import { pickerCommand, uncheckedServices, startLabel, profileModified, serviceStatus } from "./devbar-logic.js";

const KIND = { base: "base", override: "override", stack: "separate stack" };

export function openPicker(ctx) {
  const { projectId, folderId } = ctx;
  const d = ctx.docker;
  const files = d.files || [];
  const stackFiles = new Set(files.filter((f) => f.kind === "stack").map((f) => f.path));
  const state = d.services || [];
  let saved = d.saved || [];
  // the chip in use: a saved profile's id, or null = Default (the proposal)
  let chip = d.activeId ?? null;
  let sel = clone(d.selection || { files: [], composeProfiles: [], services: [] });
  let serviceSet = null; // the ticked services; null = all of them
  let naming = false;    // Save as profile: the name field is open
  let busyAction = false;
  const busy = d.busy || "";
  const projectName = ctx.getProject()?.name || "this project";

  function clone(s) {
    return { files: [...(s.files || [])], composeProfiles: [...(s.composeProfiles || [])], services: [...(s.services || [])] };
  }
  function loadChip(id) {
    chip = id;
    const p = saved.find((x) => x.id === id);
    sel = clone(p || d.selection || {});
    if (!p && d.profile?.id != null) sel = clone({ files: defaultFiles(), composeProfiles: [], services: [] });
    serviceSet = sel.services.length ? new Set(sel.services) : null;
    naming = false;
    draw();
  }
  // Default after a saved profile was active: the base file and compose's own override file
  function defaultFiles() {
    const base = files.find((f) => f.kind === "base");
    if (!base) return files.filter((f) => f.kind === "override").slice(0, 1).map((f) => f.path);
    const stem = base.path.replace(/\.ya?ml$/, "");
    return [base.path, ...files.filter((f) => f.path === `${stem}.override.yaml` || f.path === `${stem}.override.yml`).map((f) => f.path)];
  }

  // the services the chosen (non-stack) files define, each with the files that define it
  function servicesOf() {
    const by = new Map();
    for (const f of sel.files) {
      if (stackFiles.has(f)) continue;
      for (const name of d.fileServices?.[f] || []) {
        if (!by.has(name)) by.set(name, []);
        by.get(name).push(f);
      }
    }
    return [...by.entries()].map(([name, from]) => ({ name, from }));
  }
  // the selection as sent: services [] = all of them
  function current() {
    const all = servicesOf().map((s) => s.name);
    const on = serviceSet ? all.filter((n) => serviceSet.has(n)) : all;
    return { files: [...sel.files], composeProfiles: [...sel.composeProfiles], services: on.length === all.length ? [] : on, count: on.length, all };
  }
  const mainSel = (c) => ({ ...c, files: c.files.filter((f) => !stackFiles.has(f)) });

  const close = () => { overlay.remove(); document.removeEventListener("keydown", onKey, true); };
  const onKey = (e) => {
    if (e.key === "Escape" && !document.querySelector(".hs-dialog-overlay")) { e.stopPropagation(); close(); }
  };
  const box = el("div", { class: "devbar-modal-box devbar-picker", role: "dialog", "aria-label": `What starts in ${projectName}` });
  const overlay = el("div", { class: "devbar-modal", onclick: (e) => { if (e.target === overlay) close(); } }, box);

  async function start() {
    const c = current();
    const p = saved.find((x) => x.id === chip);
    const body = p && !profileModified(p, c) ? { profileId: p.id } : { files: c.files, composeProfiles: c.composeProfiles, services: c.services };
    busyAction = true; draw();
    const r = await runAction(`/api/projects/${projectId}/docker/${folderId}/up`, body, startLabel(c.count).replace("Start", "Started"));
    busyAction = false;
    if (r?.ok) { close(); ctx.onDone(); } else draw();
  }
  async function stopUnchecked() {
    const c = current();
    busyAction = true; draw();
    const r = await runAction(`/api/projects/${projectId}/docker/${folderId}/stop-unchecked`,
      { files: c.files.filter((f) => !stackFiles.has(f)), composeProfiles: c.composeProfiles, services: c.services }, "Stopped the unchecked services");
    busyAction = false;
    draw();
    if (r?.ok) ctx.onDone();
  }
  async function saveAs(name) {
    const c = current();
    try {
      const p = await api(`/api/projects/${projectId}/compose-profiles`, { method: "POST",
        body: { folderId, name, files: c.files, composeProfiles: c.composeProfiles, services: c.services, forAgents: true } });
      saved = [...saved, p];
      chip = p.id;
      naming = false;
      await api(`/api/projects/${projectId}/docker/${folderId}/active`, { method: "PUT", body: { profileId: p.id } });
      toast(`Saved "${p.name}"`, "ok");
      ctx.onDone();
    } catch (err) { toast(err.message); }
    draw();
  }
  async function saveChanges(p) {
    const c = current();
    try {
      const u = await api(`/api/compose-profiles/${p.id}`, { method: "PUT",
        body: { name: p.name, files: c.files, composeProfiles: c.composeProfiles, services: c.services, forAgents: p.forAgents } });
      saved = saved.map((x) => (x.id === u.id ? u : x));
      toast(`Saved "${u.name}"`, "ok");
      ctx.onDone();
    } catch (err) { toast(err.message); }
    draw();
  }
  async function setForAgents(p, on) {
    try {
      const u = await api(`/api/compose-profiles/${p.id}`, { method: "PUT",
        body: { name: p.name, files: p.files, composeProfiles: p.composeProfiles, services: p.services, forAgents: on } });
      saved = saved.map((x) => (x.id === u.id ? u : x));
    } catch (err) { toast(err.message); }
    draw();
  }

  function draw() {
    const c = current();
    const p = saved.find((x) => x.id === chip) || null;
    const modified = p ? profileModified(p, c) : false;
    const svcs = servicesOf();
    const unchecked = uncheckedServices(c.all, c);
    const off = !!busy || busyAction;
    const tip = (label) => (busy ? `${label} — ${busy}` : label);
    const stateOf = (name) => state.find((s) => s.name === name);

    const chipBtn = (id, label, extra) => el("button", { type: "button", class: "devbar-chipbtn" + (chip === id ? " on" : ""),
      onclick: () => loadChip(id) }, label, extra);
    const profiles = el("div", { class: "devbar-picker-row" },
      el("span", { class: "devbar-label-inline" }, "PROFILE"),
      saved.map((x) => chipBtn(x.id, x.name, x.forAgents ? el("span", { class: "devbar-chip-tag" }, "default for agents") : null)),
      chipBtn(null, "Default", null),
      modified ? el("span", { class: "devbar-modified" }, "modified, unsaved") : null);

    const fileCards = files.map((f) => {
      const on = sel.files.includes(f.path);
      return el("label", { class: "devbar-file-card" + (on ? " on" : "") },
        el("input", { type: "checkbox", checked: on, onchange: (e) => {
          sel.files = e.target.checked ? [...sel.files, f.path] : sel.files.filter((x) => x !== f.path);
          draw();
        } }),
        el("span", { class: "devbar-file-text" }, el("span", { class: "devbar-mono" }, f.path), f.desc ? el("span", { class: "devbar-muted" }, f.desc) : null),
        el("span", { class: `devbar-kind k-${f.kind}` }, KIND[f.kind] || f.kind));
    });
    const composeProfiles = (d.profiles || []).length ? el("div", { class: "devbar-picker-sub" },
      el("div", { class: "devbar-label" }, "COMPOSE PROFILES"),
      el("div", { class: "devbar-picker-row" }, d.profiles.map((name) => el("label", { class: "devbar-chipbtn" + (sel.composeProfiles.includes(name) ? " on" : "") },
        el("input", { type: "checkbox", checked: sel.composeProfiles.includes(name), onchange: (e) => {
          sel.composeProfiles = e.target.checked ? [...sel.composeProfiles, name] : sel.composeProfiles.filter((x) => x !== name);
          draw();
        } }), name)))) : null;

    const svcRows = svcs.map((s) => {
      const on = !serviceSet || serviceSet.has(s.name);
      const st = stateOf(s.name);
      const from = s.from.length > 1 ? `${s.from[0]}, modified by ${s.from.slice(1).join(", ")}` : s.from[0];
      return el("label", { class: "devbar-svc-card" + (on ? " on" : "") },
        el("input", { type: "checkbox", checked: on, onchange: (e) => {
          const set = serviceSet || new Set(c.all);
          if (e.target.checked) set.add(s.name); else set.delete(s.name);
          serviceSet = set;
          draw();
        } }),
        el("span", { class: "devbar-mono devbar-svc-cname" }, s.name),
        el("span", { class: "devbar-muted devbar-svc-from" }, from),
        st ? el("span", { class: st.state === "running" ? "devbar-ok" : "devbar-bad" }, serviceStatus(st)) : el("span", { class: "devbar-muted" }, "not started"));
    });

    const main = mainSel(c);
    const cmd = pickerCommand({ ...main, services: c.services });
    const stackCmds = c.files.filter((f) => stackFiles.has(f)).map((f) => pickerCommand({ files: [f], composeProfiles: [], services: [] }));

    const nameField = el("input", { class: "input devbar-name", placeholder: "Profile name", maxlength: 40,
      onkeydown: (e) => { if (e.key === "Enter" && e.target.value.trim()) saveAs(e.target.value.trim()); } });
    const nothing = !c.files.length;

    box.replaceChildren(
      el("div", { class: "devbar-panel-head devbar-picker-head" },
        el("strong", {}, `What starts in ${projectName}`),
        el("span", { class: "devbar-muted" }, `${files.length} compose file${files.length === 1 ? "" : "s"} found in the folder`),
        el("span", { class: "grow" }),
        el("button", { type: "button", class: "btn small ghost", "aria-label": "Close", onclick: close }, "✕")),
      profiles,
      el("div", { class: "devbar-picker-body" },
        el("div", { class: "devbar-picker-col" },
          el("div", { class: "devbar-label" }, "FILES"),
          el("div", { class: "devbar-cards" }, fileCards),
          el("p", { class: "devbar-muted devbar-hint" }, "Overrides are applied on top of the base, in list order. A separate stack starts as its own compose project."),
          composeProfiles),
        el("div", { class: "devbar-picker-col" },
          el("div", { class: "devbar-label" }, `SERVICES (${c.count} of ${c.all.length})`),
          nothing ? el("p", { class: "devbar-muted" }, "Select at least one compose file.") : el("div", { class: "devbar-cards" }, svcRows))),
      el("div", { class: "devbar-picker-cmd" },
        el("div", { class: "devbar-label" }, "COMMAND THAT RUNS"),
        el("pre", { class: "devbar-cmd" }, [cmd, ...stackCmds].filter(Boolean).join("\n") || "—")),
      el("div", { class: "devbar-panel-foot" },
        el("label", { class: "devbar-agents", title: p ? "Agents get this command in their turn while this profile is active" : "Save the selection as a profile first" },
          el("input", { type: "checkbox", checked: !!p?.forAgents, disabled: !p, onchange: (e) => setForAgents(p, e.target.checked) }),
          "Agents start this same profile"),
        el("span", { class: "grow" }),
        naming ? [nameField, el("button", { type: "button", class: "btn small", onclick: () => nameField.value.trim() && saveAs(nameField.value.trim()) }, "Save"),
          el("button", { type: "button", class: "btn small ghost", onclick: () => { naming = false; draw(); } }, "Cancel")]
          : [p && modified ? el("button", { type: "button", class: "btn small", onclick: () => saveChanges(p) }, `Save "${p.name}"`) : null,
            el("button", { type: "button", class: "btn small devbar-save", disabled: nothing, onclick: () => { naming = true; draw(); nameField.focus(); } }, "Save as profile")],
        el("button", { type: "button", class: "btn small", disabled: off || !unchecked.length || nothing, title: tip(unchecked.length ? `Stop ${unchecked.join(", ")}` : "Nothing is unchecked"),
          onclick: stopUnchecked }, "Stop unchecked"),
        el("button", { type: "button", class: "btn small primary", disabled: off || nothing || (!c.count && !stackCmds.length), title: tip(cmd), onclick: start },
          startLabel(c.count))));
    if (naming) setTimeout(() => nameField.focus(), 0);
  }

  serviceSet = sel.services.length ? new Set(sel.services) : null;
  document.body.append(overlay);
  document.addEventListener("keydown", onKey, true);
  draw();
}

import { api } from "./api.js";
import { el, avatar, toast, topbar } from "./ui.js";
import { run } from "./library.js";
import { modCards, filterMods, sortMods } from "./gallery-logic.js";
import { permissionLabel, permissionShort, riskyPermission } from "./mods-logic.js";
import { openInstallScreen, placesText } from "./mods-install.js";
import { modInstallBar } from "./mods-add.js";
import { modsSettings } from "./mods-settings.js";

// The Mods page (#/mods; the old #/gallery still opens it; called the Gallery in the code). The install bar (GitHub, .zip / files, a folder), the mods installed here and
// the community mods listed by the gallery index. Everything from the index comes from strangers: only through
// el() / textContent.

const SORTS = [["popular", "Popular"], ["new", "New"], ["updated", "Updated"]];

// view state kept while the app runs (coming back keeps the search and the sort)
const state = { sort: "popular", q: "" };

// ago: "3 days ago", "Sep 28"
function ago(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  const days = Math.floor((Date.now() - d.getTime()) / 86400000);
  if (days < 1) return "today";
  if (days < 2) return "yesterday";
  if (days < 30) return `${days} days ago`;
  return d.toLocaleDateString("en-GB", { year: "numeric", month: "short", day: "numeric" });
}

export async function galleryView(root) {
  const [gallery, info, installedMods] = await Promise.all([
    api("/api/gallery").catch((err) => ({ failed: err.message })),
    api("/api/info").catch(() => ({})),
    api("/api/mods").then((r) => r.mods || []).catch(() => []),
  ]);
  const body = el("div", { class: "page lib-page gal-page" });

  const search = el("input", {
    type: "search", class: "search", "aria-label": "Search mods", placeholder: "Search mods…", value: state.q,
    oninput: () => { state.q = search.value; draw(); },
  });
  root.append(topbar("gallery", el("span", { class: "grow" }), search), body);

  // the page's own box: the install bar lives in it (and keeps a typed address across redraws), and a mod
  // folder or .zip dropped anywhere on it is installed
  const pane = el("div", { class: "gal-mods" });
  const mine = modsSettings({ listOnly: true, alive: () => body.isConnected }); // the mods installed here, any source
  const bar = modInstallBar({ canPick: !!info.canPickFolder, dropZone: pane, onDone: reload });
  body.append(pane);

  async function reload() {
    mine?.refresh();
    const fresh = await api("/api/mods").then((r) => r.mods || []).catch(() => null);
    if (!fresh) return;
    installedMods.splice(0, installedMods.length, ...fresh);
    draw();
  }

  // the gallery's error as a short reason: an HTTP answer ("the gallery answered 404 Not Found") stays as
  // "it answered 404 Not Found"; a network error (Go's long dial message) becomes a hint, the full text on hover
  const failReason = () => {
    const m = String(gallery.failed || "").match(/answered (.+)$/);
    return m ? `it answered ${m[1]}` : "check your internet connection";
  };

  // the line under the head when the index is an older saved copy (the network failed)
  function statusLine() {
    const st = gallery.status || {};
    if (gallery.failed || !st.offline) return null;
    return el("p", { class: "gal-status warn" },
      `Offline: showing the copy from ${ago(st.fetchedAt) || "earlier"}` + (st.error ? ` (${st.error})` : "") + ".");
  }

  function communityList(cards) {
    const shown = sortMods(filterMods(cards, state.q), state.sort);
    if (shown.length) return el("div", { class: "gal-grid" }, shown.map((e) => modCard(e, reload)));
    // a failed gallery is told here: the installed mods and the install bar do not depend on it
    if (gallery.failed) {
      return el("div", { class: "empty-state" },
        el("h2", {}, "Community mods are unavailable right now"),
        el("p", { title: gallery.failed }, `The community list could not be reached (${failReason()}). ` +
          "Your installed mods keep working, and you can still install one from GitHub, a .zip or a folder above."));
    }
    return el("div", { class: "empty-state" },
      el("h2", {}, cards.length ? "No mod matches" : "No community mods yet"),
      el("p", {}, cards.length ? "Try another search." : "Install one from GitHub, a .zip or a folder above, or drop a mod folder here."));
  }

  function draw() {
    const cards = modCards(gallery.index?.mods || [], installedMods);
    const sortSel = el("select", { class: "gal-sort", "aria-label": "Sort", value: state.sort,
      onchange: () => { state.sort = sortSel.value; draw(); } },
    SORTS.map(([id, label]) => el("option", { value: id }, label)));
    const head = el("div", { class: "lib-head" },
      el("div", { class: "lib-head-main" },
        el("div", { class: "lib-titles" }, el("h1", { class: "lib-title active" }, "Mods")),
        el("p", { class: "lib-sub" }, "Mods add features to HobStack's own pages. " +
          "You review what a mod does and asks for before it is installed. Drop a mod folder or .zip anywhere here.")),
      el("div", { class: "gal-controls" }, sortSel));
    pane.replaceChildren(...[head, statusLine(), bar, mine,
      el("h3", { class: "set-sub" }, cards.length ? `From the community · ${cards.length}` : "From the community"),
      communityList(cards)].filter(Boolean));
  }

  draw();
}

// modCard: one mod of the index. The card is not a link (no mod page: the install screen is the detail view).
function modCard(e, onInstalled) {
  let action;
  if (e.installed) {
    action = el("span", { class: "label-tag default" }, "Installed");
  } else {
    action = el("button", { type: "button", class: "btn small primary" }, "Install");
    action.addEventListener("click", async () => {
      let staged;
      // the address of the repo (and folder): the server pins it to the newest commit of that folder
      const url = e.repo + (e.path ? "/" + e.path : "");
      if (!(await run(action, "Loading…", async () => { staged = await api("/api/mods", { method: "POST", body: { url } }); }))) return;
      openInstallScreen(staged, {
        onInstall: async (token) => {
          const v = await api("/api/mods/install", { method: "POST", body: { token } });
          toast(`${v.name} installed`, "ok");
          onInstalled();
        },
      });
    });
  }
  const perms = e.permissions || [];
  return el("div", { class: "gal-card gal-mod" },
    e.preview ? el("img", { class: "gal-mod-shot", src: e.preview, alt: `${e.name} preview`, loading: "lazy", referrerpolicy: "no-referrer" }) : null,
    el("span", { class: "gal-card-top" },
      el("span", { class: "gal-name" }, e.name),
      el("span", { class: "lib-ver" }, e.version ? "v" + e.version : "")),
    el("span", { class: "gal-tags", "aria-label": "Where it appears" },
      (e.places || []).map((p) => el("span", { class: "label-tag" }, placesText([p])))),
    perms.length ? el("span", { class: "gal-tags", "aria-label": "Permissions" },
      perms.map((p) => el("span", { class: "label-tag" + (riskyPermission(p) ? " risky" : ""), title: permissionLabel(p, e) }, permissionShort(p)))) : null,
    e.description ? el("span", { class: "gal-desc" }, e.description) : null,
    el("span", { class: "gal-foot" },
      e.author ? el("span", { class: "lib-by" }, avatar(e.author, "worker", 22), el("span", {}, e.author)) : null,
      el("span", { class: "grow" }),
      el("span", { class: "gal-stars", title: "GitHub stars" }, "★ " + (e.stars || 0)),
      action));
}

// The Brainstorm tab of a project: topics on the left (like channels), on the right the debate of the open topic.
// A user message is an ask round: every participant answers with a stance, a title, a summary and fragments.
// After it, the agents react to each other for a few automatic rounds, and a moderator (HobStack, not an agent)
// writes the consensus of each round. The user selects fragments, settles the dispute ("You decide") and asks for
// a verdict, which the participants sign. The pure part is in brainstorm-logic.js; "Read all" in brainstorm-read.js;
// the verdict view in brainstorm-verdict.js.
import { api, upload } from "./api.js";
import { el, avatar, kindOf, toneOf, toast, clock } from "./ui.js";
import { userText } from "./md.js";
import { onPasteFiles, fileThumb, releaseThumb } from "./paste.js";
import { attachAgentMentions } from "./mentions.js";
import { openReadAll, syncReadAll, closeReadAll } from "./brainstorm-read.js";
import { verdictView, failNote } from "./brainstorm-verdict.js";
import { confirmDialog } from "./dialog.js";
import {
  selectionSummary, consensusCounts, topicBadge, nestReactions, toneLabel, roundPill, mentionPrefill, segments,
  selectedFragments, verdictGate, moreGate, verdictCard, latestModeration, memoryDraft, taskDraft, cardState, readTotals,
  verdictMemoryDraft,
} from "./brainstorm-logic.js";

// brainstormView(projectId, { agents, onBadge, newTask })
//   agents: () => the project's agents (current list from the workspace)
//   onBadge(n): the number of topics waiting on the user (the tab badge)
//   newTask({ title, description }): opens the New task modal prefilled
// open(topicId, sub): opens the topic (null = the first); sub "verdict" = its verdict view.
// refresh(topicId): after an SSE event "brainstorm" (0 / missing = reload everything, another topic = only the list).
export function brainstormView(projectId, { agents, onBadge, newTask }) {
  const st = {
    topics: [],      // the list from GET /api/projects/{id}/brainstorm
    topicId: null,   // the topic requested through the address (null = the first)
    sub: null,       // null = the debate, "verdict" = the verdict view
    data: null,      // GET /api/brainstorm/{tid}
    mode: "thread",  // "thread", "new" (the new topic form) or "edit"
    pending: [],     // files chosen for the next round
    busy: new Set(), // buttons pressed (a key per action), so we do not send twice
    sending: false,  // a round is being sent: Send stays disabled even if an event redraws
    author: null,    // "Written by": the agent chosen for the verdict (null = the default)
    memForm: null,   // the open Save to Memory form (kept across redraws)
    vEdit: null,     // the verdict view's inline edit: { verdictId, headline, lines, error } (kept across redraws)
    vMemForm: null,  // the verdict view's open Save to Memory form
    loaded: false,
  };
  const agentsNow = () => (typeof agents === "function" ? agents() : agents) || [];
  const agentBy = (id) => agentsNow().find((a) => a.id === id);
  const nameOf = (id) => agentBy(id)?.name || st.data?.cards.find((c) => c.agentId === id)?.agentName || "an agent";
  const face = (name, id, size) => avatar(name, kindOf(agentBy(id)), size);
  const tone = (id, name) => toneOf(name || nameOf(id), kindOf(agentBy(id)))[0];
  const topicHref = (id) => `#/p/${projectId}/brainstorm/${id}`;
  const archived = () => !!st.data?.topic.archived;
  // participants: the topic's agents in team order (the server's agentsOrder), then any left out
  const participants = () => {
    const d = st.data;
    if (!d) return [];
    const ids = [...(d.agentsOrder || []), ...d.topic.participants.filter((id) => !(d.agentsOrder || []).includes(id))];
    return ids.map(agentBy).filter(Boolean);
  };
  // the "Send to lead" menu open now (closes on a click outside, like the other menus)
  let sendMenu = null;
  const closeMenus = (e) => { if (sendMenu && !sendMenu.contains(e.target)) sendMenu.open = false; };
  document.addEventListener("pointerdown", closeMenus);

  const list = el("nav", { class: "bs-topics", "aria-label": "Topics" });
  const head = el("div", { class: "bs-head" });
  const thread = el("div", { class: "bs-thread" });
  const form = el("div", { class: "bs-form-slot", hidden: true });

  // ---------- the footer: suggested prompts, the composer, Ask for the verdict ----------
  const prompts = el("div", { class: "bs-prompts", hidden: true });
  const input = el("textarea", { rows: 1, "aria-label": "Message to the participants" });
  const picker = el("input", { type: "file", multiple: true, hidden: true });
  const chips = el("div", { class: "chips bs-pending" });
  const sendBtn = el("button", { type: "submit", class: "btn primary" }, "Send");
  // syncSend: Send needs text (the server refuses a round with only files), does not work on an archived topic
  // nor while the round is being sent
  const syncSend = () => {
    const noText = !input.value.trim();
    sendBtn.disabled = archived() || st.sending || noText;
    sendBtn.title = !archived() && noText && st.pending.length ? "Write a message to send with the files" : "";
  };
  const composerForm = el("form", { onsubmit: (e) => { e.preventDefault(); sendRound({}); } },
    el("button", { type: "button", class: "clip", "aria-label": "Attach files", title: "Attach files", onclick: () => picker.click() }, "\u{1F4CE}"),
    picker, input, sendBtn);
  const archivedNote = el("div", { class: "bs-archived-note", hidden: true });
  const verdictRow = el("div", { class: "bs-verdict-row" });
  // the top row: the prompts on the left, Ask for the verdict on the right (above the corner the assistant's button covers)
  const composer = el("div", { class: "composer bs-composer" },
    el("div", { class: "bs-foot-row" }, prompts, verdictRow), archivedNote, chips, composerForm);
  const grow = () => {
    input.style.height = "auto";
    input.style.height = input.scrollHeight + "px";
  };
  input.addEventListener("input", () => { grow(); syncSend(); });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      composerForm.requestSubmit();
    }
  });
  picker.addEventListener("change", () => { addPending(picker.files); picker.value = ""; });
  onPasteFiles(input, addPending);
  dropZone(composer, addPending);
  // @ in the composer: the topic's participants (the server asks only the @-mentioned agents)
  attachAgentMentions(input, composer, async () => participants().map((a) => ({ name: a.name, role: a.role })));

  const main = el("section", { class: "bs-main" }, head, form, thread, composer);
  const empty = el("div", { class: "bs-empty", hidden: true });
  const root = el("div", { class: "tab-body bs" }, list, main, empty);

  // ---------- data ----------
  async function loadList() {
    try {
      const res = await api(`/api/projects/${projectId}/brainstorm`);
      st.topics = res.topics || [];
      onBadge?.(res.openQuestions || 0);
    } catch (err) {
      toast(err.message);
    }
    renderList();
  }

  // current: the displayed topic (the one from the address, otherwise the first non-archived)
  function current() {
    const want = st.topics.find((t) => t.id === st.topicId);
    return want || st.topics.find((t) => !t.archived) || st.topics[0] || null;
  }

  async function loadTopic() {
    const t = current();
    if (!t) { st.data = null; render(); return; }
    try {
      const data = await api(`/api/brainstorm/${t.id}`);
      if (current()?.id !== t.id) return; // the topic changed in the meantime
      const same = st.data?.topic.id === t.id;
      if (!same) { st.author = null; st.memForm = null; st.vEdit = null; st.vMemForm = null; closeReadAll(); }
      st.data = data;
      render(same ? "keep" : "bottom");
    } catch (err) {
      if (err.status === 404) { st.data = null; render(); return; }
      toast(err.message);
    }
  }

  // ---------- topic list ----------
  function renderList() {
    const cur = current();
    const row = (t) => {
      const b = topicBadge(t);
      return el("a", {
        class: "bs-topic" + (st.mode !== "new" && t.id === cur?.id ? " active" : "") + (t.archived ? " archived" : "") +
          (t.status === "decided" ? " decided" : ""),
        href: topicHref(t.id), "aria-current": st.mode !== "new" && t.id === cur?.id ? "page" : null,
        onclick: () => { if (st.mode !== "thread") { st.mode = "thread"; render(); } },
      },
      el("span", { class: "bs-hash", "aria-hidden": "true" }, "#"),
      el("span", { class: "bs-topic-name" }, t.name),
      b.kind ? el("span", { class: `bs-badge ${b.kind}` }, b.text) : null);
    };
    const active = st.topics.filter((t) => !t.archived);
    const arch = st.topics.filter((t) => t.archived);
    fill(list,
      el("div", { class: "bs-topics-label" }, "Topics"),
      ...active.map(row),
      el("button", {
        type: "button", class: "bs-topic bs-new" + (st.mode === "new" ? " active" : ""),
        onclick: () => openForm("new"),
      }, el("span", { class: "bs-hash", "aria-hidden": "true" }, "+"), el("span", { class: "bs-topic-name" }, "New topic")),
      arch.length ? el("details", { class: "bs-archived", open: arch.some((t) => t.id === cur?.id) || null },
        el("summary", {}, `Archived (${arch.length})`), ...arch.map(row)) : null);
  }

  // ---------- the open topic ----------
  // render: scroll = "bottom" (topic just opened), "top" (the verdict view just opened) or "keep" (update)
  function render(scroll = "keep") {
    renderList();
    const noTopics = st.loaded && !st.topics.length && st.mode !== "new";
    empty.hidden = !noTopics;
    main.hidden = noTopics;
    if (noTopics) {
      empty.replaceChildren(
        el("h2", {}, "Brainstorm with your team"),
        el("p", {}, "Open a topic and ask a question: every participant answers, they react to each other, and HobStack shows where they agree. You settle the dispute and they write a verdict that becomes tasks."),
        el("button", { type: "button", class: "btn primary", onclick: () => openForm("new") }, "+ New topic"));
      return;
    }
    const inForm = st.mode !== "thread";
    form.hidden = !inForm;
    head.hidden = thread.hidden = composer.hidden = inForm;
    if (inForm) return;
    if (!st.data) {
      head.replaceChildren();
      composer.hidden = true;
      thread.replaceChildren(el("p", { class: "muted" }, st.loaded ? "Loading…" : ""));
      return;
    }
    const nearBottom = thread.scrollHeight - thread.scrollTop - thread.clientHeight < 120;
    const top = thread.scrollTop;
    renderHead();
    const focus = captureFocus();
    if (st.sub === "verdict") {
      composer.hidden = true;
      closeReadAll(false);
      renderVerdict();
      thread.scrollTop = scroll === "keep" ? top : 0;
      restoreFocus(focus);
      return;
    }
    renderThread();
    renderFoot();
    syncReadAll(roundAnswers); // the Read all modal is open: the fresh answers of its round
    if (scroll === "bottom" || nearBottom) thread.scrollTop = thread.scrollHeight;
    else thread.scrollTop = top;
    restoreFocus(focus);
  }

  // captureFocus / restoreFocus: a redraw (an SSE event, a reload after an action) moves or replaces the nodes of the
  // thread and the footer, which drops the focus. The same node (the Save to Memory form's fields, moved) gets it back
  // with its caret; a replaced one is found again by its data-focus-key.
  function captureFocus() {
    const a = document.activeElement;
    if (!a || a === input || !(thread.contains(a) || composer.contains(a))) return null;
    const caret = typeof a.selectionStart === "number" ? [a.selectionStart, a.selectionEnd] : null;
    return { node: a, key: a.dataset?.focusKey || "", caret };
  }
  function restoreFocus(f) {
    if (!f || (document.activeElement && document.activeElement !== document.body)) return;
    const n = f.node.isConnected ? f.node
      : f.key ? main.querySelector(`[data-focus-key="${CSS.escape(f.key)}"]`) : null;
    if (!n) return;
    n.focus({ preventScroll: true });
    if (f.caret) try { n.setSelectionRange(f.caret[0], f.caret[1]); } catch { /* not a text field */ }
  }

  function renderHead() {
    const { topic: t, files } = st.data;
    sendMenu = null;
    const leads = agentsNow().filter((a) => a.isRoot || a.isLead);
    const filePicker = el("input", { type: "file", multiple: true, hidden: true });
    filePicker.addEventListener("change", () => { uploadFiles(filePicker.files); filePicker.value = ""; });
    const fileRow = el("div", { class: "bs-files" },
      ...files.map((f) => el("span", { class: "bs-file" },
        el("a", { href: `/api/brainstorm/${t.id}/files/${f.id}`, target: "_blank", rel: "noopener", title: f.name }, f.name),
        el("button", { type: "button", "aria-label": `Remove ${f.name}`, title: "Remove", onclick: () => removeFile(f) }, "×"))),
      filePicker,
      el("button", { type: "button", class: "btn small ghost", onclick: () => filePicker.click(), disabled: t.archived || null }, "\u{1F4CE} Upload"));
    dropZone(fileRow, uploadFiles);

    // Send to lead: leads and roots; by default the first root
    let send = null;
    if (leads.length) {
      const sel = el("select", { class: "select-small", "aria-label": "Lead" },
        leads.map((a) => el("option", { value: a.id }, a.name)));
      sel.value = String((leads.find((a) => a.isRoot) || leads[0]).id);
      const menu = el("details", { class: "menu bs-send" },
        el("summary", { class: "btn small", title: "Send a summary of this topic to a lead" }, "Send to lead"),
        el("div", { class: "menu-panel bs-send-panel" },
          el("span", { class: "label" }, "Send a summary of this topic to"),
          sel,
          el("button", {
            type: "button", class: "btn primary small",
            onclick: async (e) => {
              e.currentTarget.disabled = true;
              try {
                await api(`/api/brainstorm/${t.id}/send`, { method: "POST", body: { leadId: Number(sel.value) } });
                menu.open = false;
                toast(`Sent to ${leads.find((a) => a.id === Number(sel.value))?.name || "the lead"}.`, "ok");
              } catch (err) { toast(err.message); }
              e.currentTarget.disabled = false;
            },
          }, "Send")));
      send = sendMenu = menu;
    }
    const pill = roundPill(st.data);
    fill(head,
      el("div", { class: "bs-head-top" },
        el("h2", { class: "bs-title" }, el("span", { class: "bs-hash" }, "#"), el("span", { class: "bs-title-text" }, t.name)),
        pill ? el("span", { class: "bs-pill accent" }, pill) : null,
        t.status === "decided" ? el("span", { class: "bs-pill ok" }, "Decided") : null,
        el("div", { class: "bs-faces", "aria-label": "Participants" },
          t.participants.map((id) => {
            const a = agentBy(id);
            return a ? el("span", { title: a.name }, face(a.name, id, 24)) : null;
          })),
        el("span", { class: "grow" }),
        el("div", { class: "bs-head-actions" },
          st.sub === "verdict" ? el("a", { class: "btn small", href: topicHref(t.id) }, "See the debate") : null,
          el("button", { type: "button", class: "btn small ghost", onclick: () => openForm("edit") }, "Edit"),
          el("button", { type: "button", class: "btn small ghost danger", onclick: () => deleteTopic(t) }, "Delete"),
          el("button", {
            type: "button", class: "btn small ghost", title: "Save a summary of this topic in the project's Files",
            onclick: async (e) => {
              e.currentTarget.disabled = true;
              try {
                const res = await api(`/api/brainstorm/${t.id}/save`, { method: "POST" });
                toast(`Saved ${res.name} to Files.`, "ok");
              } catch (err) { toast(err.message); }
              e.currentTarget.disabled = false;
            },
          }, "Save to Files"),
          send)),
      fileRow);
  }

  // the verdict view (#/p/<pid>/brainstorm/<tid>/verdict), drawn by brainstorm-verdict.js; the state and the
  // requests stay here
  function renderVerdict() {
    const d = st.data;
    const v = d.verdict;
    const t = d.topic;
    // the inline edit and the memory form belong to one verdict, and end once it is accepted
    if (st.vEdit && (!v || st.vEdit.verdictId !== v.id || v.acceptedAt)) st.vEdit = null;
    if (st.vMemForm && st.vMemForm.dataset.verdict !== String(v?.id)) st.vMemForm = null;
    const vurl = v ? `/api/brainstorm/verdicts/${v.id}` : "";
    const put = (body) => api(vurl, { method: "PUT", body });
    thread.replaceChildren(verdictView(d, {
      face, nameOf, locked: archived(), debateHref: topicHref(t.id),
      busy: (key) => st.busy.has(key),
      redraw: () => render(),
      act: (key, fn) => run(key, fn),
      actBtn,
      cardButtons,
      edit: st.vEdit,
      startEdit: () => {
        st.vEdit = { verdictId: v.id, headline: v.headline, lines: (v.decisions || []).map((x) => x.text), error: "" };
        render();
        thread.querySelector('[data-focus-key="vedit:headline"]')?.focus();
      },
      cancelEdit: () => {
        st.vEdit = null;
        render();
        thread.querySelector('[data-focus-key="vedit"]')?.focus();
      },
      memory: st.vMemForm,
      openMemory: () => {
        if (!st.vMemForm) {
          st.vMemForm = memoryForm(verdictMemoryDraft(t, v), () => { st.vMemForm = null; });
          st.vMemForm.dataset.verdict = String(v.id);
        }
        render();
        st.vMemForm.querySelector("input")?.focus();
      },
      req: {
        task: (key, off) => put({ task: { key, off } }),
        reserve: (cardId) => put({ reserveCardId: cardId }),
        accept: async () => {
          const res = await api(`${vurl}/accept`, { method: "POST" });
          const n = (res?.taskIds || []).length;
          toast(n ? `Verdict accepted: ${n} ${n === 1 ? "task" : "tasks"} in Queued.` : "Verdict accepted.", "ok");
          loadList();
        },
        undo: async () => {
          await post(`${vurl}/undo`);
          toast("Verdict undone: its tasks are deleted and the topic is open again.", "ok");
          loadList();
        },
        retryVerdict: () => post(`${vurl}/retry`),
        more: async () => {
          await post(`/api/brainstorm/${t.id}/more`);
          location.hash = topicHref(t.id); // back to the debate, where the new round runs
        },
        saveEdit: (headline, lines) => run("vedit", async () => {
          try {
            await put({ headline: headline.trim(), decisions: lines.map((x) => x.trim()) });
            st.vEdit = null;
            toast("Verdict saved.", "ok");
          } catch (err) {
            if (st.vEdit) st.vEdit.error = err.message; // shown in the form; the text stays
          }
        }),
      },
    }));
  }

  function renderThread() {
    const d = st.data;
    const segs = segments(d);
    if (!segs.length) {
      thread.replaceChildren(el("div", { class: "bs-hint" },
        el("p", {}, "Ask the team a question below. Every participant answers; then they react to each other and HobStack shows where they agree.")));
      return;
    }
    fill(thread,
      segs.map((seg) => [
        bubble(seg.ask),
        consensusBox(seg),
        el("div", { class: "bs-agents" }, seg.answers.map((c) => agentCard(c))),
        seg.reacts.map(reactSection),
      ]),
      selectionBox(),
      decideBox(),
      verdictStrip());
  }

  // bubble: the user's message of an ask round (a selection round says so)
  function bubble(r) {
    return el("div", { class: "bs-ask" },
      el("div", { class: "bs-bubble" },
        r.selection ? el("span", { class: "bs-bubble-tag" }, "Work only on the selection") : null,
        r.text ? userText(r.text) : null),
      r.createdAt ? el("span", { class: "bs-time" }, clock(r.createdAt)) : null);
  }

  // ---------- the consensus box ----------
  function consensusBox(seg) {
    const m = seg.moderation;
    const box = (...kids) => el("section", { class: "bs-box bs-consensus", "aria-label": "Consensus" }, ...kids);
    const label = el("div", { class: "bs-eyebrow" }, "Consensus");
    if (!m) {
      const working = seg.last && [...seg.answers, ...seg.reacts.flatMap((r) => r.cards)].some((c) => c.status === "waiting" || c.status === "running");
      return working ? box(label, el("p", { class: "muted" }, "The consensus comes when every agent has answered.")) : null;
    }
    if (m.status === "waiting" || m.status === "running") {
      return box(label, el("p", { class: "bs-reading" },
        el("span", { class: "typing-dots", "aria-hidden": "true" }, el("i"), el("i"), el("i")), "Reading the answers…"));
    }
    if (m.status === "failed") {
      return box(label, el("div", { class: "bs-row" },
        failNote("The moderator could not finish.", m.error),
        el("span", { class: "grow" }),
        actBtn(`mod:${m.id}:retry`, "Retry", () => post(`/api/brainstorm/moderations/${m.id}/retry`), "btn small", archived())));
    }
    const n = consensusCounts(m);
    const total = n.common + n.single + n.disputed;
    const part = (count, cls) => (count ? el("span", { class: cls, style: `flex-grow:${count}` }) : null);
    return box(
      el("div", { class: "bs-consensus-text" }, label, el("p", { class: "bs-consensus-head" }, m.headline || "")),
      el("div", { class: "bs-consensus-meter" },
        total ? el("div", { class: "bs-bar", role: "img", "aria-label": `${n.common} common, ${n.single} proposed by one, ${n.disputed} disputed` },
          part(n.common, "ok"), part(n.single, "warn"), part(n.disputed, "bad")) : null,
        el("div", { class: "bs-legend" },
          el("span", {}, el("i", { class: "dot ok" }), `${n.common} common ${n.common === 1 ? "point" : "points"}`),
          el("span", {}, el("i", { class: "dot warn" }), `${n.single} proposed by one`),
          el("span", {}, el("i", { class: "dot bad" }), `${n.disputed} disputed`))),
      m.stale ? el("div", { class: "bs-stale" }, "Answers changed · ",
        actBtn(`mod:${m.id}:refresh`, "Refresh", () => post(`/api/brainstorm/moderations/${m.id}/refresh`), "link-btn", archived())) : null);
  }

  // ---------- the agent cards ----------
  function agentCard(c) {
    const done = c.status === "done";
    const role = agentBy(c.agentId)?.role;
    const n = (c.fragments || []).filter((f) => f.selected && f.id).length;
    const prefill = (kind) => () => {
      input.value = mentionPrefill(c.agentName || nameOf(c.agentId), kind);
      grow();
      syncSend();
      input.focus();
      input.setSelectionRange(input.value.length, input.value.length);
    };
    const locked = archived();
    let body;
    if (done) {
      body = [
        el("h3", { class: "bs-card-title" }, c.title || "Answer"),
        c.summary ? el("p", { class: "bs-card-summary" }, c.summary) : null,
        n ? el("span", { class: "bs-pill accent bs-card-sel" }, `${n} ${n === 1 ? "fragment" : "fragments"} selected`) : null,
        el("div", { class: "bs-card-actions" },
          el("button", { type: "button", class: "btn small ghost", disabled: locked || null, "data-focus-key": `agree:${c.id}`, onclick: prefill("agree") }, "Agree"),
          el("button", { type: "button", class: "btn small ghost", disabled: locked || null, "data-focus-key": `dispute:${c.id}`, onclick: prefill("dispute") }, "Dispute"),
          el("button", { type: "button", class: "btn small ghost", disabled: locked || null, "data-focus-key": `ask:${c.id}`, onclick: prefill("ask") }, "Ask"),
          el("span", { class: "grow" }),
          el("button", { type: "button", class: "link-btn", "data-focus-key": `read:${c.id}`, onclick: (e) => readAll(c, e.currentTarget) }, "Read all")),
      ];
    } else {
      body = [
        c.title ? el("h3", { class: "bs-card-title" }, c.title) : null,
        stateLine(c),
        el("div", { class: "bs-card-actions" }, el("span", { class: "grow" }), cardButtons(c)),
      ];
    }
    return el("article", {
      class: `bs-agent-card s-${c.status}` + (n ? " has-sel" : ""), id: `bs-card-${c.id}`,
      style: `--c:${tone(c.agentId, c.agentName)}`, "aria-label": `${c.agentName || "Agent"}: ${c.title || cardState(c) || "answer"}`,
    },
    el("div", { class: "bs-who" }, face(c.agentName, c.agentId, 22),
      el("span", { class: "bs-agent" }, c.agentName || "Agent", role ? el("span", { class: "bs-role" }, ` · ${role}`) : null),
      c.stance ? el("span", { class: "bs-pill ok bs-stance", title: c.stance }, c.stance) : null),
    body);
  }

  function stateLine(c) {
    return el("p", { class: "bs-state " + c.status },
      c.status === "running" ? el("span", { class: "typing-dots", "aria-hidden": "true" }, el("i"), el("i"), el("i")) : null,
      cardState(c));
  }

  // cardButtons: Run now / Stop / Retry on a card that is not done (working, waiting, failed, stopped)
  function cardButtons(c, retry) {
    const act = (action, label, cls = "btn small") => actBtn(`${c.id}:${action}`, label, () => post(`/api/brainstorm/cards/${c.id}/${action}`), cls, archived());
    return [
      c.status === "waiting" && !c.priority ? act("run-now", "Run now") : null,
      c.status === "waiting" || c.status === "running" ? act("stop", "Stop", "btn small ghost") : null,
      c.status === "stopped" || c.status === "failed"
        ? (retry ? actBtn(`${c.id}:retry`, "Retry", retry, "btn small", archived()) : act("retry", "Retry")) : null,
    ];
  }

  // roundAnswers: the done answers of a round, in team order (the Read all modal moves between them)
  const roundAnswers = (roundId) => (segments(st.data).find((s) => s.ask.id === roundId)?.answers || []).filter((x) => x.status === "done");
  // anotherPending: the agent is writing another answer to this card's round (it replaces the card when done)
  const anotherPending = (c) => st.data.cards.some((x) => x.roundId === c.roundId && x.agentId === c.agentId && x.id > c.id &&
    x.kind === "answer" && !x.superseded && (x.status === "waiting" || x.status === "running"));

  function readAll(c, opener) {
    const list = roundAnswers(c.roundId);
    openReadAll(list, Math.max(0, list.findIndex((x) => x.id === c.id)), {
      opener,
      face: (x, size) => face(x.agentName, x.agentId, size),
      role: (x) => agentBy(x.agentId)?.role || "",
      totals: (x) => readTotals(x, st.data),
      pending: anotherPending,
      archived,
      busy: (x, action) => st.busy.has(`${x.id}:${action}`),
      toggle: (f, on) => run(`frag:${f.id}`, () => api(`/api/brainstorm/fragments/${f.id}`, { method: "PUT", body: { selected: on } })),
      selectAll: (x, on) => run(`${x.id}:all`, () => api(`/api/brainstorm/cards/${x.id}/select-all`, { method: "POST", body: { on } })),
      another: async (x) => {
        await run(`${x.id}:another`, () => api(`/api/brainstorm/cards/${x.id}/another`, { method: "POST" }));
        toast(`${x.agentName || "The agent"} is writing another answer.`, "ok");
      },
    });
  }

  // ---------- reactions ----------
  function reactSection(r) {
    return el("section", { class: "bs-reacts", "aria-label": `Round ${r.number} reactions` },
      el("h3", { class: "bs-eyebrow" }, `Round ${r.number}: they answer each other`),
      nestReactions(r.cards).map(({ card: c, item, nested }) => {
        const tag = item ? el("span", { class: `bs-pill ${{ dispute: "bad", partial: "warn" }[item.tone] || "ok"}` }, toneLabel(item.tone, nameOf(item.to))) : null;
        return el("div", { class: "bs-reply" + (nested ? " nested" : "") + (item ? "" : " dim") },
          face(c.agentName, c.agentId, 26),
          el("div", { class: "bs-reply-body" },
            el("div", { class: "bs-row" }, el("b", {}, c.agentName || "Agent"), tag,
              !item && c.status === "done" ? el("span", { class: "muted" }, "No reaction.") : null),
            item ? el("p", {}, item.text) : null,
            !item && c.status !== "done" ? el("div", { class: "bs-row" }, stateLine(c), el("span", { class: "grow" }), cardButtons(c)) : null));
      }));
  }

  // ---------- your selection ----------
  function selectionBox() {
    const sel = selectedFragments(st.data);
    if (!sel.length) { st.memForm = null; return null; }
    const t = st.data.topic;
    const authors = [...new Set(sel.map((f) => f.agentName || "Agent"))];
    const locked = archived();
    return el("section", { class: "bs-box bs-sel", "aria-label": "Your selection" },
      el("div", { class: "bs-row" },
        el("span", { class: "bs-eyebrow accent" }, "Your selection"),
        el("span", { class: "muted" }, `${sel.length} ${sel.length === 1 ? "fragment" : "fragments"} from ${authors.join(", ")}`),
        el("span", { class: "grow" }),
        actBtn("clear", "Clear", () => post(`/api/brainstorm/${t.id}/clear-selection`), "link-btn", locked)),
      el("div", { class: "bs-sel-summary" }, el("div", { class: "bs-sel-label" }, "Summary"), el("p", {}, selectionSummary(sel))),
      el("div", { class: "bs-chips" }, sel.map((f) => el("span", { class: "bs-chip" },
        face(f.agentName, f.agentId, 16), f.label,
        el("button", {
          type: "button", "aria-label": `Remove ${f.label} from the selection`, title: "Remove", disabled: locked || null, "data-focus-key": `chip:${f.id}`,
          onclick: () => run(`frag:${f.id}`, () => api(`/api/brainstorm/fragments/${f.id}`, { method: "PUT", body: { selected: false } })),
        }, "×")))),
      el("div", { class: "bs-row wrap" },
        el("button", {
          type: "button", class: "btn primary", disabled: locked || st.sending || null,
          title: "Start a round where the team continues only from these fragments (with your message, if any)",
          onclick: () => sendRound({ selection: true }),
        }, "Work only on the selection"),
        el("button", { type: "button", class: "btn", onclick: () => newTask?.(taskDraft(t, sel)) }, "Make a task from the selection"),
        el("button", {
          type: "button", class: "btn",
          onclick: () => {
            st.memForm = st.memForm || memoryForm(memoryDraft(st.data.topic, sel), () => { st.memForm = null; });
            render();
            st.memForm.querySelector("input")?.focus();
          },
        }, "Save to Memory")),
      st.memForm);
  }

  // memoryForm: Save to Memory (a rule decision.<topic>; the memory API) from a draft { key, summary, body };
  // close() forgets the form (the caller keeps it across redraws)
  function memoryForm(draft, close) {
    const key = el("input", { type: "text", maxlength: 60, value: draft.key, "aria-label": "Key" });
    const summary = el("input", { type: "text", maxlength: 140, value: draft.summary, "aria-label": "Summary" });
    const body = el("textarea", { rows: 4, maxlength: 4000, value: draft.body, "aria-label": "Text" });
    const err = el("p", { class: "bs-state failed", hidden: true });
    const save = el("button", { type: "submit", class: "btn primary small" }, "Save");
    const node = el("form", {
      class: "bs-mem",
      onsubmit: async (e) => {
        e.preventDefault();
        save.disabled = true;
        err.hidden = true;
        try {
          await api(`/api/projects/${projectId}/memory`, { method: "POST",
            body: { key: key.value.trim(), summary: summary.value.trim(), body: body.value.trim(), kind: "rule" } });
          toast(`Saved to Memory as ${key.value.trim()}.`, "ok");
          close();
          render();
        } catch (ex) {
          err.textContent = ex.status === 409 ? "An entry with this key already exists. Change the key, or edit the entry in Memory." : ex.message;
          err.hidden = false;
          save.disabled = false;
        }
      },
    },
    el("div", { class: "field" }, el("label", {}, "Key"), key),
    el("div", { class: "field" }, el("label", {}, "Summary"), summary),
    el("div", { class: "field" }, el("label", {}, "Text"), body),
    err,
    el("div", { class: "bs-row" }, el("span", { class: "grow" }),
      el("button", { type: "button", class: "btn small ghost", onclick: () => { close(); render(); } }, "Cancel"), save));
    return node;
  }

  // ---------- you decide ----------
  function decideBox() {
    const m = latestModeration(st.data);
    if (!m || m.status !== "done" || !m.dispute) return null;
    const rounds = st.data.rounds.length;
    const locked = archived();
    return el("section", { class: "bs-box bs-decide", "aria-label": "You decide" },
      el("div", { class: "bs-row" },
        el("span", { class: "bs-eyebrow bad" }, "You decide"),
        el("span", { class: "muted" }, `They did not agree after ${rounds} ${rounds === 1 ? "round" : "rounds"}`)),
      el("h3", { class: "bs-decide-q" }, m.dispute.question),
      el("div", { class: "bs-options" },
        (m.dispute.options || []).map((o, i) => el("button", {
          type: "button", class: "bs-option" + (m.choice === i ? " on" : ""), "aria-pressed": String(m.choice === i), "data-focus-key": `option:${m.id}:${i}`,
          style: `--c:${tone(o.agent)}`, disabled: locked || st.busy.has(`choice:${m.id}`) || null,
          onclick: () => run(`choice:${m.id}`, () => api(`/api/brainstorm/moderations/${m.id}/choice`, { method: "PUT", body: { choice: m.choice === i ? null : i } })),
        }, el("strong", {}, o.title), o.text)),
        actBtn("more", "One more round", () => post(`/api/brainstorm/${st.data.topic.id}/more`), "btn bs-more", locked || !moreGate(st.data).ok)));
  }

  // ---------- the verdict's state (the verdict view draws the verdict itself) ----------
  function verdictStrip() {
    const v = st.data.verdict;
    const c = verdictCard(st.data);
    if (!v || !c) return null;
    const author = nameOf(v.authorId);
    const open = el("a", { class: "btn small primary", href: `${topicHref(st.data.topic.id)}/verdict` }, "Open the verdict");
    let text, extra = null; // text: a string or a node
    if (v.acceptedAt) { text = "Verdict accepted."; extra = open; }
    else if (c.status === "done") { text = `The verdict by ${author} is ready.`; extra = open; }
    else if (c.status === "waiting" || c.status === "running") { text = `${author} is writing the verdict · ${cardState(c)}`; extra = cardButtons(c); }
    else {
      text = failNote(c.status === "stopped" ? "The verdict was stopped." : "The verdict could not be written.", c.error);
      extra = cardButtons(c, () => post(`/api/brainstorm/verdicts/${v.id}/retry`));
    }
    const failed = c.status === "failed" || c.status === "stopped";
    return el("section", { class: "bs-box bs-vstrip" + (c.status === "done" ? " ok" : failed ? " failed" : ""), "aria-label": "Verdict" },
      face(author, v.authorId, 26), typeof text === "string" ? el("span", { class: "bs-vstrip-text" }, text) : text,
      el("span", { class: "grow" }), extra);
  }

  // ---------- the footer ----------
  function renderFoot() {
    const t = st.data.topic;
    const m = latestModeration(st.data);
    const sel = selectedFragments(st.data).length;
    input.placeholder = sel ? `What should the team do with the ${sel} selected ${sel === 1 ? "fragment" : "fragments"}?` : "Reply to them, or tag an agent with @";
    // suggested prompts: the latest moderation's; a click puts the prompt in the composer (the user sends it)
    const list = !t.archived && m?.status === "done" ? m.prompts || [] : [];
    prompts.hidden = !list.length;
    prompts.replaceChildren(...list.map((p, i) => el("button", {
      type: "button", class: "bs-prompt", title: "Put this in the message", "data-focus-key": `prompt:${i}`,
      onclick: () => {
        input.value = p;
        grow();
        syncSend();
        input.focus();
        input.setSelectionRange(p.length, p.length);
      },
    }, p)));
    archivedNote.hidden = !t.archived;
    archivedNote.replaceChildren("This topic is archived. ",
      el("button", { type: "button", class: "link-btn", onclick: () => patchTopic({ archived: false }) }, "Unarchive"), " to continue.");
    input.disabled = t.archived;
    syncSend();
    // Ask for the verdict + Written by
    const people = participants();
    const gate = verdictGate(st.data);
    const who = el("select", { class: "select-small", "aria-label": "Written by", onchange: () => { st.author = Number(who.value); } },
      people.map((a) => el("option", { value: a.id }, a.name)));
    const def = people.find((a) => a.id === st.author) || people[0];
    if (def) who.value = String(def.id);
    verdictRow.hidden = t.archived || !st.data.rounds.length;
    // not ready: aria-disabled (a disabled button shows no tooltip in some browsers), the reason as visible text
    const why = !gate.ok ? gate.why : !def ? "The topic has no participants." : "";
    fill(verdictRow,
      why ? el("span", { class: "bs-gate", id: "bs-verdict-why" }, why) : null,
      el("label", { class: "bs-written" }, el("span", {}, "Written by"), who),
      el("button", {
        type: "button", class: "btn bs-ask-verdict", "data-focus-key": "verdict",
        "aria-disabled": why || st.busy.has("verdict") ? "true" : null, "aria-describedby": why ? "bs-verdict-why" : null,
        onclick: () => !why && run("verdict", async () => {
          await api(`/api/brainstorm/${t.id}/verdict`, { method: "POST", body: { authorId: Number(who.value) || 0 } });
          toast(`Asked ${people.find((a) => a.id === Number(who.value))?.name || "the agent"} to write the verdict.`, "ok");
        }),
      }, "Ask for the verdict"));
  }

  // ---------- actions ----------
  // run: one action at a time per key; errors become a toast; the topic reloads after (the SSE event follows too)
  async function run(key, fn) {
    if (st.busy.has(key)) return;
    st.busy.add(key);
    try {
      await fn();
    } catch (err) {
      toast(err.message);
    }
    st.busy.delete(key);
    await loadTopic();
  }
  const post = (path) => api(path, { method: "POST" });
  // actBtn: a button that runs an action under a busy key
  function actBtn(key, label, fn, cls = "btn small", disabled = false) {
    return el("button", {
      type: "button", class: cls, disabled: disabled || st.busy.has(key) || null, "data-focus-key": key,
      onclick: (e) => { e.stopPropagation(); run(key, fn); },
    }, label);
  }

  // ---------- new round ----------
  function addPending(files) {
    for (const f of Array.from(files || [])) st.pending.push(f);
    renderPending();
  }
  function renderPending() {
    syncSend(); // the hint on Send depends on the files
    chips.replaceChildren(...st.pending.map((f, i) => el("span", { class: "chip" }, fileThumb(f), f.name,
      el("button", {
        type: "button", "aria-label": `Remove ${f.name}`,
        onclick: () => { releaseThumb(f); st.pending.splice(i, 1); renderPending(); },
      }, "×"))));
  }

  // sendRound: the composer's message with its files; selection = a "Work only on the selection" round (the
  // composer's text is optional then)
  async function sendRound({ selection = false }) {
    const t = st.data?.topic;
    const msg = input.value.trim();
    if (!t || st.sending || t.archived) return;
    if (!msg && !selection) {
      if (st.pending.length) toast("Write a message to send with the files.");
      return;
    }
    st.sending = true;
    syncSend();
    const files = st.pending;
    try {
      if (files.length) {
        const fd = new FormData();
        fd.append("text", msg);
        if (selection) fd.append("selection", "true");
        for (const f of files) fd.append("files", f, f.name);
        await upload(`/api/brainstorm/${t.id}/rounds`, fd);
      } else {
        await api(`/api/brainstorm/${t.id}/rounds`, { method: "POST", body: { text: msg, selection } });
      }
      input.value = "";
      grow();
      st.pending.forEach(releaseThumb);
      st.pending = [];
      renderPending();
      st.sending = false;
      await loadTopic();
      thread.scrollTop = thread.scrollHeight;
      loadList();
    } catch (err) {
      toast(err.message);
    }
    st.sending = false;
    syncSend();
  }

  // ---------- topic files ----------
  async function uploadFiles(files) {
    const t = st.data?.topic;
    files = Array.from(files || []);
    if (!t || !files.length) return;
    const fd = new FormData();
    for (const f of files) fd.append("files", f, f.name);
    try {
      await upload(`/api/brainstorm/${t.id}/files`, fd);
      await loadTopic();
    } catch (err) { toast(err.message); }
  }

  async function removeFile(f) {
    const t = st.data?.topic;
    if (!t || !(await confirmDialog(`Remove ${f.name} from this topic?`, { ok: "Remove", danger: true }))) return;
    try {
      await api(`/api/brainstorm/${t.id}/files/${f.id}`, { method: "DELETE" });
      await loadTopic();
    } catch (err) { toast(err.message); }
  }

  // ---------- the form: new topic / edit ----------
  // Delete: for good, after a confirmation; the tasks created from an accepted verdict stay on the board
  async function deleteTopic(t) {
    if (!(await confirmDialog(`Delete "${t.name}" for good? Its rounds, answers, consensus, verdicts and files are removed. Tasks already created from it stay on the board.`, { ok: "Delete", danger: true }))) return;
    try {
      await api(`/api/brainstorm/${t.id}`, { method: "DELETE" });
    } catch (err) { toast(err.message); return; }
    st.mode = "thread";
    st.topicId = null;
    st.data = null;
    toast(`Deleted "${t.name}".`, "ok");
    location.hash = `#/p/${projectId}/brainstorm`;
    await loadList();
    await loadTopic();
  }

  function openForm(mode) {
    st.mode = mode;
    const t = mode === "edit" ? st.data?.topic : null;
    const people = agentsNow();
    const chosen = new Set(t ? t.participants : people.filter((a) => !a.detached).map((a) => a.id));
    const name = el("input", { type: "text", maxlength: 60, placeholder: "e.g. Checkout ideas", value: t?.name || "", required: true });
    const desc = el("textarea", {
      rows: 3, maxlength: 4000, value: t?.description || "",
      placeholder: t ? "What the topic is about" : "What should the team decide? Goals, limits, what you already tried.",
    });
    const faces = el("div", { class: "bs-people" });
    const paintPeople = () => faces.replaceChildren(...people.map((a) => el("button", {
      type: "button", class: "bs-person", "aria-pressed": String(chosen.has(a.id)),
      onclick: () => { chosen.has(a.id) ? chosen.delete(a.id) : chosen.add(a.id); paintPeople(); },
    }, face(a.name, a.id, 22), el("span", {}, a.name), a.detached ? el("span", { class: "bs-person-note" }, "not linked") : null)));
    paintPeople();
    // Automatic rounds: 1-5, the first answers count as one
    const rounds = el("select", { class: "select-small bs-rounds", id: "bs-auto-rounds" },
      [1, 2, 3, 4, 5].map((n) => el("option", { value: n }, String(n))));
    rounds.value = String(t?.autoRounds || 3);
    const rounds0 = rounds.value;
    const save = el("button", { type: "submit", class: "btn primary" }, t ? "Save" : "Create topic");
    const cancel = el("button", {
      type: "button", class: "btn ghost",
      onclick: () => { st.mode = "thread"; render(); },
    }, "Cancel");
    const archive = t ? el("button", {
      type: "button", class: "btn ghost",
      onclick: async () => { await patchTopic({ archived: !t.archived }); st.mode = "thread"; render(); },
    }, t.archived ? "Unarchive" : "Archive") : null;
    const f = el("form", {
      class: "section bs-form",
      onsubmit: async (e) => {
        e.preventDefault();
        save.disabled = true;
        const body = { name: name.value.trim(), description: desc.value.trim(), participants: [...chosen] };
        // only a changed value is sent on edit: a finished automatic sequence refuses any change
        if (!t || rounds.value !== rounds0) body.autoRounds = Number(rounds.value);
        try {
          if (t) {
            await api(`/api/brainstorm/${t.id}`, { method: "PATCH", body });
            st.mode = "thread";
            await loadList();
            await loadTopic();
          } else {
            const created = await api(`/api/projects/${projectId}/brainstorm`, { method: "POST", body });
            st.mode = "thread";
            st.topics.push({ ...created, openQuestions: 0, waiting: 0 });
            location.hash = topicHref(created.id); // workspace -> open(created.id)
          }
        } catch (err) {
          toast(err.message);
          save.disabled = false;
        }
      },
    },
    el("h2", { class: "bs-form-title" }, t ? `Edit # ${t.name}` : "New topic"),
    el("div", { class: "field" }, el("label", {}, "Name"), name),
    el("div", { class: "field" }, el("label", {}, t ? "Description" : "Question"), desc,
      t ? null : el("span", { class: "hint" }, "The team answers it when you create the topic.")),
    el("div", { class: "field" }, el("span", { class: "label" }, "Participants"), faces,
      el("span", { class: "hint" }, "Each participant answers; then they react to each other.")),
    el("div", { class: "field" }, el("label", { for: "bs-auto-rounds" }, "Automatic rounds"), rounds,
      el("span", { class: "hint" }, "The first answers count as one: 3 = the answers and up to 2 rounds of reactions. After the first question only.")),
    el("div", { class: "bs-form-actions" }, archive, el("span", { class: "grow" }), cancel, save));
    form.replaceChildren(f);
    render();
    name.focus();
  }

  async function patchTopic(body) {
    const t = st.data?.topic;
    if (!t) return;
    try {
      await api(`/api/brainstorm/${t.id}`, { method: "PATCH", body });
      await loadList();
      await loadTopic();
    } catch (err) { toast(err.message); }
  }

  // ---------- entry and events ----------
  let timer = null;
  let full = false;
  async function reloadAll() {
    await loadList();
    st.loaded = true;
    if (st.mode === "edit") return; // the open form is not redrawn
    if (current()?.id !== st.data?.topic.id) st.data = null;
    if (st.mode === "thread") await loadTopic();
    else render();
  }

  return {
    el: root,
    async open(topicId, sub = null) {
      const subChanged = (sub || null) !== st.sub;
      st.sub = sub || null;
      if (st.loaded && topicId === st.topicId && st.mode === "thread" && st.data) {
        if (subChanged) render(st.sub ? "top" : "bottom");
        else thread.scrollTop = thread.scrollHeight; // the data is already here (loaded for the badge)
        return;
      }
      st.topicId = topicId ?? null;
      if (st.mode === "new" || topicId != null) st.mode = "thread";
      await reloadAll();
      if (st.data && !st.sub) thread.scrollTop = thread.scrollHeight;
    },
    // refresh: after the "brainstorm" event; the open topic (or 0) is reloaded, otherwise only the list
    refresh(topicId) {
      if (!topicId || topicId === st.data?.topic.id) full = true;
      clearTimeout(timer);
      timer = setTimeout(() => {
        const all = full;
        full = false;
        if (all) reloadAll(); else loadList();
      }, 120);
    },
    // destroy: on leaving the project (workspace cleanup)
    destroy() {
      clearTimeout(timer);
      closeReadAll();
      document.removeEventListener("pointerdown", closeMenus);
    },
  };
}

// fill: like replaceChildren, but skips null (replaceChildren would write "null")
function fill(node, ...kids) {
  node.replaceChildren(...kids.flat(Infinity).filter((k) => k != null && k !== false));
}

// dropZone: files dragged over the node; the counter accounts for dragenter/dragleave on children
function dropZone(node, onFiles) {
  const hasFiles = (e) => Array.from(e.dataTransfer?.types || []).includes("Files");
  let depth = 0;
  node.addEventListener("dragenter", (e) => { if (hasFiles(e)) { depth++; node.classList.add("dropping"); } });
  node.addEventListener("dragover", (e) => { if (hasFiles(e)) e.preventDefault(); });
  node.addEventListener("dragleave", () => { if (--depth <= 0) { depth = 0; node.classList.remove("dropping"); } });
  node.addEventListener("drop", (e) => {
    depth = 0;
    node.classList.remove("dropping");
    if (!hasFiles(e)) return;
    e.preventDefault();
    e.stopPropagation();
    onFiles(e.dataTransfer.files);
  });
}

# Brainstorm as a debate (design)

Mockup: `2026-12-16-hobstack-brainstorm-debate-mockup.html` next to this file (the user's "varianta 1: dezbatere"; its
texts are Romanian, the product's texts are English: translate every label).

## Why

Today's Brainstorm tab collects separate cards (idea / wild / question) from agents that never see each other, the
user picks or combines two at a time, and a topic never ends in a decision. The user wants it to work like the
mockup: agents answer in pieces the user can select, they react to each other, HobStack shows what they all agree on
and what is disputed, the user settles the dispute, and the topic ends in a verdict that the agents sign and that
becomes tasks on the board.

## Goals

- Each agent's answer is a stance, a title, a summary and labelled fragments; the user selects fragments across agents.
- After the user's question, agents react to each other automatically for a limited number of rounds.
- A neutral moderator (HobStack, not a participant) writes the consensus after each round: common points, points
  only one agent made, disputed points, and the open dispute with its options.
- The user decides the dispute (or asks for one more round), then asks for a verdict.
- A verdict: written by one agent from the selection and the decision; every participant signs it (agree, or agree
  with a reserve that can propose a task); proposed tasks the user can untick; Accept creates them in Queued and
  marks the topic decided, with Undo.
- Save to Memory (from the selection and from the verdict), Make a task from the selection, Save to Files and Send to
  lead keep working.

## Non-goals

- Ideas / wild ideas / questions to the user / Combine / Pick / Edit combined disappear from the UI and from new runs.
- No voting, no per-agent weighting, no live streaming of an agent's text while it writes (the card shows "working").
- Brainstorm runs still change nothing in the project (read-only, as today).

## Anti-goals

- The consensus must not come from a participant: a lead writing "we all agree with me" defeats the point.
- Automatic rounds must not loop or burn money: a hard limit per topic, and nothing automatic after the limit.
- No silent data loss: old topics stay readable and can continue in the new format.

## Approaches (the user picked A)

- **A. Automatic rounds + a HobStack moderator (picked).** Question -> answers -> moderator -> automatic reaction rounds
  up to the limit -> the user decides -> verdict. Closest to the mockup; costs one extra run per agent per reaction
  round and one moderator run per round.
- B. Rounds only on the user's message, plus the moderator. Cheaper, but agents never contradict each other on their own.
- C. No moderator: the root lead writes the consensus. Least infrastructure, but the consensus is not neutral and the
  lead blocks the round.

## Flow

1. **New topic**: name, the question (it becomes the first round's text), participants, optional files, and
   "Automatic rounds" (1-5, default 3; it counts the first answers, so 3 = answers + up to 2 reaction rounds).
2. **Answer round** (kind `ask`): one card per participant, run in parallel as today. Each run has the tool
   `brainstorm_answer` only. Old card kinds are not produced anymore.
3. When every card of a round is terminal (done / failed / stopped / skipped), the **moderator** runs on the round.
4. After the moderator: if the round was part of the automatic sequence, the topic has used fewer rounds than its
   limit (only `auto` rounds count), and the moderator reported at least one disputed or single-agent point, a **reaction round** (kind `react`)
   starts by itself. Reaction cards run **one agent after another** in team order (the root first, then by depth in the hierarchy, then by agent id; no new column) (each sees the reactions
   already written in that round), so agents can answer each other within a round. Each run has `brainstorm_react` only.
   After the reaction round, the moderator again; repeat until the limit or nothing is disputed.
5. The **user's message** (the composer, a suggested prompt chip, or the per-agent buttons) starts a new `ask` round:
   all participants, or only the agents `@`-mentioned in it. A user round runs answers + moderator but starts no
   automatic reaction rounds. "One more round" (on the dispute box and on the verdict page) starts one `react` round
   on demand, beyond the limit. So the automatic sequence happens once per topic, after its first question;
   `autoRounds` can be changed while that sequence has not ended (or before it starts). Old topics get none.
6. **Selection**: the user ticks fragments (on the "Read all" modal). "Work only on the selection" starts an `ask`
   round whose turn lists only the selected fragments (with authors) as the basis to continue from, plus the
   composer's text if any.
7. **Dispute**: the latest moderation's dispute (a question + 2-4 options, each attributed to an agent) shows as
   "You decide"; the user picks one option (toggle). The choice is saved on that moderation.
8. **Ask for the verdict**: enabled when the latest moderation has no dispute or the user picked an option. The
   verdict is written by the author: the root lead if it participates, otherwise the participant highest in the team
   hierarchy, otherwise the first participant (the same team order as the reactions); a small "Written by" select next to the button can change it. Its run
   is an agent card (kind `verdict`, in the topic's latest round) that goes through Reconcile like every card: the
   author's brainstorm session, model and effort, Stop / Run now / Retry, its cost in the project like other
   brainstorm runs. It has `brainstorm_verdict` only and sees: the question, every round's answers and reactions, the moderations, the
   selected fragments and the user's dispute choices.
9. **Sign-off**: when the verdict is saved, each participant gets a sign-off card (parallel) with `brainstorm_signoff`
   only: `agree` or `reserve` with a note, and with a reserve optionally one proposed task. Verdict and sign-off cards
   carry `verdict_id` and never count toward a round being complete (they do not trigger the moderator).
   Accept is enabled once the verdict is done; sign-offs still running show as "waiting", failed ones as failed with
   Retry; Accept does not wait for them. Editing the verdict after sign-offs marks it edited and the existing
   sign-offs "signed before your edit"; nothing re-runs.
10. **Accept**: creates the ticked tasks (verdict tasks + reserve tasks the user accepted with "Add as a separate
    task") in Queued, each assigned to its owner agent, created by the user (ByUser), the description carrying the
    decision lines and a link `#/p/<pid>/brainstorm/<tid>`. The topic becomes `decided`. "Undo" in the banner
    archives those tasks and reopens the topic, refused (with a message) once any of them left Queued.
    A decided topic still takes messages, One more round and a new verdict; any of these sets it back to `open`
    (the tasks already created stay).

## Data (migration 064)

- `brainstorm_topics`: `auto_rounds INTEGER NOT NULL DEFAULT 3`, `status TEXT NOT NULL DEFAULT 'open'`
  (`open | decided`), `decided_at TEXT`.
- `brainstorm_rounds`: `kind TEXT NOT NULL DEFAULT 'ask'` (`ask | react`), `auto INTEGER NOT NULL DEFAULT 0`
  (part of the automatic sequence), `selection INTEGER NOT NULL DEFAULT 0` (a "work only on the selection" round).
- `brainstorm_cards`: new kinds `answer | reaction | verdict | signoff`; `verdict_id INTEGER` (verdict / sign-off
  cards), `superseded INTEGER NOT NULL DEFAULT 0` (an answer replaced by Another answer); columns `stance TEXT` (answer: short
  stance, max 40; signoff: `agree | reserve`), `summary TEXT` (max 240), `data TEXT NOT NULL DEFAULT '{}'` (JSON per
  kind: reaction = `{items:[{to, tone, text}]}`; signoff = `{note, task?:{title, description, accepted}}`).
  Existing columns `title`, `text`, `basis`, `status`, `run_id`, `error` keep their meaning.
- `brainstorm_fragments`: `id, card_id (FK cascade), pos, label (max 60), text (max 600), selected INTEGER`.
  Max 8 per answer, min 1.
- `brainstorm_moderations`: `id, topic_id, round_id, status (waiting|running|done|failed), headline (max 160),
  points JSON [{text, kind: common|single|disputed, agents:[agent ids]}] (max 15), dispute JSON null |
  {question, options:[{agent, title, text}]} (2-4), prompts JSON [string] (max 3, each max 80), choice INTEGER
  (option index, null = none), stale INTEGER (an answer of the round changed after it ran: the box says "Answers
  changed" with Refresh = re-run), run_id, error, cost_usd, created_at, updated_at`. Counts in the UI come from points.
- `brainstorm_verdicts`: `id, topic_id, author_id, card_id (the verdict card: status, run, error live there), headline (max 200),
  decisions JSON [{text, sources:[agent id | 0 = the user]}] (max 10), excluded JSON [{agent, text, why}] (max 10),
  tasks JSON [{key, owner, title, description, off}] (max 8), edited, edited_at, accepted_at, task_ids JSON,
  created_at`. A topic can have several verdicts (one more round, then a new one); the latest is shown.
- Old cards (idea / wild / question / combined) stay; the UI shows each done one as an answer with no stance, its
  title, its text as the single fragment (no migration of rows; a view-time mapping). Old questions show their
  answer under them, read-only.

## MCP tools (one fixed schema each; the set varies by card kind)

- `brainstorm_answer {stance, title, summary, fragments:[{label, text}], basis}`.
- `brainstorm_react {items:[{to: agent name, tone: agree|partial|dispute, text}] (1-3), stance}`; `to` must be another
  participant.
- `brainstorm_signoff {status: agree|reserve, note, task: {title, description}}`; note required with reserve.
- `brainstorm_verdict {headline, decisions:[{text, sources:[names or "you"]}], excluded:[{agent, text, why}],
  tasks:[{owner: agent name, title, description}]}`; owners must be participants.
- `brainstorm_moderate {headline, points:[{text, kind, agents}], dispute, prompts}` (the moderator only).
- `brainstorm_reply` is removed from every tool set. Validation returns every problem in one error, so the agent can
  call again. A run that ends without its tool: answer = the final text as one fragment (as today's fallback);
  reaction / signoff / verdict / moderation = failed with Retry.
- Sessions: the per-(topic, agent) brainstorm sessions continue (the tool set changes, schemas never do).

## The moderator

A HobStack run, not an agent (modeled on internal/codenotes / internal/cartograph): package `internal/moderator`,
sonnet, no built-in tools (all denied, like the assistant), only `brainstorm_moderate` (mcp Caller `ModerationID`),
the project's Claude account, no session (each run gets the whole topic in its turn, trimmed: the latest 3 rounds in
full, older ones as their moderation headlines), timeout 5 min, its cost not in the project's Total cost. It works
with the team stopped, like brainstorm cards. A failure leaves the moderation failed with Retry in the consensus box
and stops the automatic sequence. One moderation per round; a round's moderation re-runs only on Retry.

## Scheduling

Cards go ahead of the agent's queued tasks and notes (the user's choice): a waiting brainstorm card (answer,
reaction, verdict, sign-off) starts as soon as its agent has no active run, never interrupting one; the agent's
queued tasks and notes wait until its brainstorm cards of the moment are done. Otherwise cards keep today's
scheduling ( Run now; Stop / Retry; team.cardHold
after an account failure; works with the team stopped; Recover requeues running cards and running moderations /
verdicts). Reaction cards of a round are released one at a time (the next waits until the previous is terminal).
The moderator and the verdict start from the same place that notices a round / the sign-offs are complete.

## UI (static/js/brainstorm.js rewritten; brainstorm-idea.js becomes the "Read all" modal)

Layout as the mockup, inside the existing tab (topics list on the left stays):
- Head: `# <topic>`, a pill "Round N of M: answers | reactions | verdict", Save to Files, Send to lead.
- The question bubble, then the **Consensus** box (headline, a 3-part bar, legend "N common points · N proposed by one
  · N disputed"; while the moderator runs, "Reading the answers…"; failed: the error + Retry).
- **Agent cards** (a grid, the agent's color on top): avatar, name, role, stance pill, title, summary, "N fragments
  selected", buttons Agree / Dispute / Ask (prefill the composer with `@<name> ` and a lead-in: "I agree: ",
  "I disagree: ", nothing), Read all. Working / waiting / failed states as today's cards (Stop, Run now, Retry).
- **Your selection** box (only with a selection): count and authors, Clear, a summary line built in the page
  ("Going forward with: <labels, lowercased first letter>."), chips with ×, Work only on the selection,
  Make a task from the selection (the New task modal prefilled: title = the topic, description = the fragments
  with authors), Save to Memory (a small form: key `decision.<topic slug>`, summary = the summary line, text = the
  fragments; the existing memory API).
- **Reactions** per reaction round ("Round N: they answer each other"): avatar, name, tone pill ("disputes Atlas",
  "partly agrees", "agrees with both"), text; a reaction to the author of an earlier reaction in the same round is
  indented.
- **You decide** box (dispute present): the question, one button per option (the agent's color), One more round.
- Footer: suggested prompts (chips from the latest moderation), the composer ("Reply to them, or tag an agent with @"
  / with a selection "What should the team do with the N selected fragments?"), Send, Ask for the verdict (disabled
  with a tooltip until the dispute is decided) with "Written by <agent>".
- **Read all** modal: as the mockup (fragments as toggles, Select all / Deselect all, arrows between agents, Basis,
  Another answer, Done). Another answer adds a new answer card for that agent in the same round; when it is done it
  replaces the old one (marked superseded, its selected fragments unselected) and the round's moderation, if done,
  becomes stale. A card added to a round that is already moderated does not start the moderator nor hold back the
  automatic sequence.
- **Verdict view** (`#/p/<pid>/brainstorm/<tid>/verdict`; "See the debate" goes back): the steps line (Question,
  Round 1: N answers, Round 2: reactions, Your decision: <option>, Your selection: N fragments, Verdict), the
  Verdict box (headline, numbered decisions with source chips, "N / M agents sign"), Sign-offs (reserve -> "Add as a
  separate task"), Not now (excluded), Proposed tasks (toggles), footer: Accept the verdict and create N tasks /
  Save to Memory / Edit the verdict (inline edit of headline and decision lines, sets edited) / One more round;
  after Accept the banner "Verdict accepted. N tasks added to Queued. The topic is marked decided." with Undo.
- Topic badges in the list: amber "1 to decide" (dispute without a choice), amber "ready for a verdict", green
  "verdict ready", faded green "decided". The tab badge counts topics waiting on the user (a dispute without a
  choice, or a verdict done and not accepted), replacing the old open-questions count.

## API (existing routes stay where they still make sense)

- `POST /api/projects/{id}/brainstorm` takes `autoRounds`; `PATCH /api/brainstorm/{id}` too.
- `GET /api/brainstorm/{id}`: topic, rounds, cards (with fragments), moderations, latest verdict.
- `POST /api/brainstorm/{id}/rounds {text, agents?, selection?}`; `POST /api/brainstorm/{id}/more` (one react round).
- `PUT /api/brainstorm/fragments/{id} {selected}`; `POST /api/brainstorm/cards/{id}/select-all {on}`;
  `POST /api/brainstorm/{id}/clear-selection`.
- `PUT /api/brainstorm/moderations/{id}/choice {choice|null}`; `POST /api/brainstorm/moderations/{id}/retry`.
- `POST /api/brainstorm/{id}/verdict {authorId}`; `PUT /api/brainstorm/verdicts/{id}` (edit; task toggles; reserve
  task accept); `POST /api/brainstorm/verdicts/{id}/accept`, `/undo`, `/retry`.
- Removed: `/combine`, card actions `pick`, `answer`, `edit`; `another` stays (re-run an answer).
- SSE: the existing `brainstorm {topicId}` event for every change.

## Save to Files / Send to lead

The markdown: the question, then the latest verdict if any (headline, decisions, tasks), otherwise the latest
moderation headline + the selected fragments by author; then every round (answers with fragments, reactions).
Send to lead sends the same summary as today's message with the link.

## Help and docs

internal/assistant/help (the Brainstorm page: every new label), routes.json if the verdict route is added
(TestRoutesMatchTheRouter), CLAUDE.md's Brainstorm entries replaced by this one.

## Left to the builder

Exact CSS (reuse app.css tokens; the mockup's purple accent maps to the theme's accent, amber stays for warnings),
the moderator's prompt wording, the markdown layout of Save to Files, how the topic list orders decided topics.

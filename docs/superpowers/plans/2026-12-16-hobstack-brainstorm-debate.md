# Brainstorm as a debate Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the Brainstorm tab's idea cards with a debate: answers in selectable fragments, automatic reaction
rounds, a neutral HobStack moderator, a user decision, and a signed verdict that becomes tasks.

**Architecture:** The existing brainstorm tables grow (migration 064) and gain fragments, moderations and verdicts.
Agent runs stay brainstorm cards scheduled by team.Reconcile (now ahead of queued work), each card kind with its own
MCP tool. A new package internal/moderator (modeled on internal/cartograph) runs the moderator; team drives the
round pipeline (round complete -> moderator -> maybe an automatic reaction round). The UI is rewritten after the
mockup.

**Tech Stack:** Go (modernc sqlite), vanilla JS modules, node --test for pure logic.

**Spec:** docs/superpowers/specs/2026-12-16-hobstack-brainstorm-debate-design.md (mockup next to it). Read both.

## Global Constraints

- Everything in the project in English (UI text, errors, prompts, comments, commits). The mockup is Romanian: translate.
- An MCP tool keeps one schema whatever the caller; vary the tool set, never a schema. Validation errors list every problem in one error.
- `go vet ./...`, `go test ./...`, `go build -race ./...` pass; JS checked as module (`cp f.js x.mjs && node --check x.mjs`); `node --test scripts/jstest/*.test.mjs` passes.
- Cross builds: `GOOS=windows go build ./cmd/hobstack` and `GOOS=darwin GOARCH=arm64 go build ./cmd/hobstack`.
- Limits (from the spec): stance 40, summary 240, fragment label 60 / text 600, 1-8 fragments per answer; reaction items 1-3; moderation headline 160, points max 15, dispute options 2-4, prompts max 3 x 80; verdict headline 200, decisions max 10, excluded max 10, tasks max 8; autoRounds 1-5 (default 3).
- Automatic rounds: only after a topic's first question, only `auto` rounds count toward `auto_rounds`; continue only while the latest moderation has a disputed or single point.
- Reaction cards of a round run one at a time in team order (root first, then hierarchy depth, then agent id).
- Brainstorm cards start as soon as their agent has no active run, ahead of its queued tasks and notes; never interrupt a run.
- The moderator: sonnet, no built-in tools, only `brainstorm_moderate`, the project's account, no session, 5 min timeout, cost not in Total cost, works with the team stopped.
- A feature that adds or renames a page, tab or label updates internal/assistant/help (TestRoutesMatchTheRouter).
- Another session edits internal/web/static/app.css concurrently: commit only your own hunks of that file.

## Review Focus

1. A participant deleted or removed mid-debate: its waiting cards become Skipped (SkipOrphanCards) and the round must still complete and moderate (test in Task 5).
2. A reaction round where an agent's card fails: the next agent's reaction must still start (failed is terminal) (test in Task 2).
3. An agent ignoring its tool (plain text): answer falls back to one fragment; reaction / verdict / sign-off fail with Retry, and the pipeline does not hang (test in Task 4).
4. Restart mid-pipeline: running cards, moderations and verdict cards go back to waiting / are re-run by Recover; a round complete before the restart with no moderation gets one (test in Task 5).
5. Old topics (idea / wild / question / combined cards) open in the new view without errors and accept a new question (test in Task 7).

---

### Task 1: Migration 064 and store model

**Files:**
- Create: `internal/store/migrations/064_brainstorm_debate.sql`
- Modify: `internal/store/brainstorm.go`, `internal/store/store_test.go` (user_version 64)
- Create: `internal/store/brainstorm_debate.go`, `internal/store/brainstorm_debate_test.go`

**Interfaces (Produces):**
- Constants: `CardAnswer="answer"`, `CardReaction="reaction"`, `CardVerdict="verdict"`, `CardSignoff="signoff"`; `RoundAsk="ask"`, `RoundReact="react"`; `TopicOpen="open"`, `TopicDecided="decided"`.
- `BrainstormTopic` += `AutoRounds int`, `Status string`, `DecidedAt *time.Time`. `BrainstormRound` += `Kind string`, `Auto bool`, `Selection bool`. `BrainstormCard` += `Stance, Summary string`, `Data json.RawMessage` (always valid JSON, default `{}`), `VerdictID *int64`, `Superseded bool`, `Fragments []BrainstormFragment` (filled by TopicCards / GetCard).
- `type BrainstormFragment struct{ ID, CardID int64; Pos int; Label, Text string; Selected bool }`
- `type ModPoint struct{ Text, Kind string; Agents []int64 }`; `type ModOption struct{ Agent int64; Title, Text string }`; `type ModDispute struct{ Question string; Options []ModOption }`
- `type BrainstormModeration struct{ ID, TopicID, RoundID int64; Status, Headline string; Points []ModPoint; Dispute *ModDispute; Prompts []string; Choice *int; Stale bool; RunID, Error string; CostUSD float64; CreatedAt, UpdatedAt time.Time }`
- `type VerdictDecision struct{ Text string; Sources []int64 }` (0 = the user); `type VerdictExcluded struct{ Agent int64; Text, Why string }`; `type VerdictTask struct{ Key string; Owner int64; Title, Description string; Off bool }`
- `type BrainstormVerdict struct{ ID, TopicID, AuthorID, CardID int64; Headline string; Decisions []VerdictDecision; Excluded []VerdictExcluded; Tasks []VerdictTask; Edited bool; EditedAt, AcceptedAt *time.Time; TaskIDs []int64; CreatedAt time.Time }`
- Store funcs: `AddRoundKind(r *BrainstormRound, agentIDs []int64, cardKind string) ([]BrainstormCard, error)` (AddRound keeps working = ask/answer), `FinishAnswer(cardID int64, stance, title, summary, basis string, frags []BrainstormFragment) error` (ErrConflict unless running), `FinishCardData(cardID int64, stance, text string, data json.RawMessage) error`, `SetFragmentSelected(id int64, on bool) error`, `SelectCardFragments(cardID int64, on bool) error`, `ClearSelection(topicID int64) error`, `SelectedFragments(topicID int64) ([]BrainstormFragment, error)`, `SupersedeCard(oldID int64) error` (marks superseded and unselects its fragments), `AddModeration(topicID, roundID int64) (BrainstormModeration, error)`, `GetModeration(id)`, `RoundModeration(roundID int64) (BrainstormModeration, bool, error)`, `TopicModerations(topicID)`, `SetModerationState(id int64, status, runID, errText string) error`, `FinishModeration(id int64, m BrainstormModeration) error`, `SetModerationChoice(id int64, choice *int) error`, `MarkModerationStale(roundID int64) error`, `AddVerdict(v *BrainstormVerdict, card *BrainstormCard) error` (one transaction: the verdict card + the row), `GetVerdict(id)`, `LatestVerdict(topicID int64) (BrainstormVerdict, bool, error)`, `SaveVerdict(v BrainstormVerdict) error`, `SetTopicStatus(id int64, status string) error`, `RequeueRunningModerations() error` (running -> waiting).

- [ ] **Step 1: Write failing tests** in brainstorm_debate_test.go: `TestDebateSchema` (a topic defaults to auto_rounds 3 / status open; an old-style card reads with Data `{}` and no fragments); `TestFinishAnswerFragments` (fragments saved in pos order, a second FinishAnswer = ErrConflict); `TestSelection` (select, select-all on a card, clear, SelectedFragments in card/pos order, SupersedeCard unselects); `TestModerationRoundTrip` (points / dispute / prompts / choice / stale survive a read); `TestVerdictRoundTrip` (AddVerdict creates card kind verdict with VerdictID set; LatestVerdict returns the newest).
- [ ] **Step 2:** `go test ./internal/store -run 'Debate|FinishAnswer|Selection|Moderation|Verdict'` -> FAIL.
- [ ] **Step 3:** Write the migration (columns and tables exactly as the spec's Data section, plus `brainstorm_fragments` index on card_id) and the store code. JSON columns are marshalled with non-nil empty slices.
- [ ] **Step 4:** Tests pass; `go test ./internal/store` all pass.
- [ ] **Step 5:** Commit `store: brainstorm debate schema (migration 064)`.

### Task 2: Scheduling: cards first, reactions in order, round completeness

**Files:**
- Modify: `internal/store/brainstorm.go` (NextCardAfter), `internal/team/reconcile.go`, `internal/team/brainstorm_test.go`
- Create: `internal/store/brainstorm_rounds.go` (+ tests in brainstorm_debate_test.go)

**Interfaces (Produces):**
- `NextCardAfter` skips a `reaction` card while any reaction card of the same round with a lower id is not terminal (waiting / running). Terminal = done, failed, stopped, skipped.
- `RoundComplete(roundID int64) (bool, error)`: every non-verdict, non-signoff, non-superseded card of the round is terminal, and the round has at least one card.
- `TeamOrder(agents []Agent) []Agent` in store (root first, then depth, then id) — used when creating reaction cards and picking the verdict author.
- Reconcile: brainstorm cards move from step 3 to right after step 0 (decisions) for every agent that is not active, regardless of queued tasks and notes; an agent that started a card takes nothing else in that pass.

- [ ] **Step 1: Failing tests:** store `TestReactionCardsInOrder` (3 reaction cards: only the first is next for its agent... each agent's NextCard returns its card only when the earlier ones are terminal; a failed earlier card releases the next); `TestRoundComplete` (superseded and sign-off cards ignored; skipped counts as terminal); `TestTeamOrder`. team `TestBrainstormCardAheadOfQueuedTask` (agent with a queued task and a waiting answer card: Reconcile starts the card run first; the task starts after the card is done).
- [ ] **Step 2:** Run -> FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/store ./internal/team` pass (adjust existing tests that assumed brainstorm waits for queued tasks; keep their intent where still valid).
- [ ] **Step 5:** Commit `team: brainstorm cards ahead of queued work; reactions one at a time`.

### Task 3: MCP tools

**Files:**
- Modify: `internal/mcp/tools.go`, `internal/mcp/server.go`, `internal/mcp/server_test.go`

**Interfaces (Produces):**
- `Caller.BrainstormKind string` (card kind of a brainstorm run); `Caller.ModerationID int64` (!= 0 = the moderator run).
- toolsFor: `ModerationID != 0` -> `[brainstormModerateTool]`; `BrainstormCardID != 0` -> by kind: answer -> `brainstorm_answer`, reaction -> `brainstorm_react`, verdict -> `brainstorm_verdict`, signoff -> `brainstorm_signoff`. `brainstorm_reply` removed everywhere (tool, input type, Backend method, fake).
- Inputs: `BrainstormAnswerInput{Stance, Title, Summary, Basis string; Fragments []FragmentInput{Label, Text}}`, `BrainstormReactInput{Stance string; Items []ReactItem{To, Tone, Text}}`, `BrainstormSignoffInput{Status, Note string; Task *TaskProposal{Title, Description}}`, `BrainstormVerdictInput{Headline string; Decisions []VerdictDecisionIn{Text string; Sources []string}; Excluded []ExcludedIn{Agent, Text, Why}; Tasks []VerdictTaskIn{Owner, Title, Description}}`, `ModerateInput{Headline string; Points []PointIn{Text, Kind string; Agents []string}; Dispute *DisputeIn{Question; Options []OptionIn{Agent, Title, Text}}; Prompts []string}`.
- Backend methods: `BrainstormAnswer(c, BrainstormAnswerInput)`, `BrainstormReact(c, ...)`, `BrainstormSignoff(c, ...)`, `BrainstormVerdict(c, ...)`, `BrainstormModerate(c, ModerateInput)`; each `(string, error)`.
- Schemas: required fields as in the spec; enums `tone: agree|partial|dispute`, `status: agree|reserve`, `kind: common|single|disputed`. Wrong shapes (a string for a list, non-object items) are refused by the parser with every problem in one error (follow argHow / strictList).

- [ ] **Step 1: Failing tests:** `TestBrainstormToolsByKind` (each kind sees exactly its tool; moderation sees only moderate; no caller sees brainstorm_reply); `TestBrainstormArgsParsed` (each tool call reaches the fake backend with typed input); `TestBrainstormArgsRejected` (fragments as a string, an item without label -> one error naming both).
- [ ] **Step 2:** FAIL. **Step 3:** Implement (team gets stub methods returning an error so the build passes; Task 4 fills them).
- [ ] **Step 4:** `go test ./internal/mcp ./internal/team` pass. **Step 5:** Commit `mcp: debate tools per brainstorm card kind`.

### Task 4: Turns and tool handlers for agent cards

**Files:**
- Modify: `internal/prompt/brainstorm.go` (+ test), `internal/team/brainstorm.go` (+ test), `internal/team/run.go` (Caller.BrainstormKind)

**Interfaces (Produces):**
- prompt: `DebateContext{Topic, Description, Question string; Files []FileRef; Rounds []DebateRound; Selected []DebateFragment; Choices []string; Message string; OnlySelection, Another bool}`, `DebateRound{N int; Kind string; Answers []DebateAnswer; Reactions []DebateReaction; Consensus string}`, `DebateAnswer{Author, Stance, Title, Summary string; Fragments []DebateFragment}`, `DebateFragment{Author, Label, Text string}`, `DebateReaction{Author, To, Tone, Text string}`; turns `AnswerTurn(DebateContext) string`, `ReactTurn(DebateContext) string` (asks to react to others by name, 1-3 items, never to itself), `VerdictTurn(DebateContext, participants []string) string` (decisions with sources, excluded with why, tasks with owners from participants), `SignoffTurn(DebateContext, VerdictText string) string`. Each ends with "Reply with exactly one <tool> call." The rules "It is not work: do not modify any files..." stay.
- team: `debateContext(topic, cards, rounds, mods, card) prompt.DebateContext` (latest 3 rounds in full, older ones as their moderation headline; old idea/wild cards appear as answers with one fragment); brainstormTurn dispatches by card kind (old kinds never run again: a waiting old card is turned into an answer card on start).
- Handlers `BrainstormAnswer / React / Signoff / Verdict` validate (limits from Global Constraints; names resolve to participants; `to` is not the caller; sources "you" -> 0) and save via Task 1 store funcs; a done answer with a superseded predecessor calls SupersedeCard and MarkModerationStale. finishCard fallback: answer -> final text as one fragment (title = first line, label "Answer"); others -> failed "The agent did not call <tool>." with Retry.

- [ ] **Step 1: Failing tests:** prompt `TestAnswerTurn` / `TestReactTurn` / `TestVerdictTurn` / `TestSignoffTurn` (contain the question, other agents' fragments, the consensus, the selection when OnlySelection, the exact tool line). team `TestBrainstormAnswerSaves`, `TestBrainstormReactRejectsSelfAndUnknown`, `TestVerdictSourcesAndOwners`, `TestFinishCardFallbacks` (answer -> one fragment; reaction -> failed).
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `go test ./internal/prompt ./internal/team` pass.
- [ ] **Step 5:** Commit `team: debate turns and tool handlers`.

### Task 5: Moderator and the round pipeline

**Files:**
- Create: `internal/moderator/moderator.go`, `internal/moderator/prompt.go`, `internal/moderator/moderator_test.go`
- Create: `internal/team/debate.go`, `internal/team/debate_test.go`
- Modify: `cmd/hobstack/main.go` (wire), `internal/team/reconcile.go` / recover path

**Interfaces (Produces):**
- `moderator.New(st Starter, db *store.Store, publish func(projectID, topicID int64), baseURL, tempRoot string) *Manager`; `(*Manager).Start(in Input) error` with `Input{ProjectID, TopicID, ModerationID int64; Env []string; Turn string}`; `Stop(moderationID int64) error`; `Wrap(inner mcp.Backend) mcp.Backend` (Resolve gives Caller{ProjectID, RunID, ModerationID}; BrainstormModerate validates against the topic's participants and calls FinishModeration); `OnDone(func(projectID, topicID, moderationID int64))` callback set by team. Model sonnet, timeout 5 min, all built-in tools denied, `--strict-mcp-config`, no session; its outcome sets the moderation failed when the tool was not called.
- `moderator.Turn(c prompt.DebateContext, participants []string) string`: neutral role, lists every answer and reaction, asks for common / single / disputed points with agent names, at most one dispute (the most important) with 2-4 options each attributed to an agent, and up to 3 suggested user prompts.
- team: `SetModerator(m ModeratorStarter)`; `checkRound(projectID, roundID)` called after any card of a round becomes terminal (finishCard, skip, stop): when RoundComplete and no moderation exists -> AddModeration + Start. `ModerationDone(projectID, topicID, modID)` -> if the round is `auto` (or the first ask round), the topic's auto rounds used < auto_rounds, and the moderation has a disputed or single point -> create the next reaction round (`Kind react, Auto true`, cards in TeamOrder) and Kick. `RetryModeration(modID)`, `RefreshModeration(roundID)` (stale -> re-run). Recover: RequeueRunningModerations, then for each topic whose latest round is complete without a done/running moderation, start one.

- [ ] **Step 1: Failing tests:** moderator `TestModerateValidates` (unknown agent name, 5 options -> one error), `TestModeratorArgs` (sonnet, strict MCP, no --resume). team `TestRoundCompleteStartsModerator` (fake ModeratorStarter records starts; skipped card counts), `TestAutoReactionRounds` (auto_rounds 3: ask -> mod with disputed -> react -> mod with disputed -> react -> mod -> stop; all-common moderation stops early; a user round never starts a react round), `TestRecoverModeration`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement and wire in main.go next to cartograph (Wrap the MCP backend like cm / nm).
- [ ] **Step 4:** `go test ./internal/moderator ./internal/team ./cmd/...` pass; cross builds pass.
- [ ] **Step 5:** Commit `moderator: neutral consensus run; automatic reaction rounds`.

### Task 6: User actions: rounds, selection, decision, verdict, accept

**Files:**
- Modify: `internal/team/debate.go` (+ test), `internal/team/brainstorm.go` (remove Combine / EditCombined / PickCard / AnswerCardQuestion and their tests; BrainstormMarkdown and sendToLead updated)

**Interfaces (Produces):**
- `NewRound(topicID int64, text string, agentIDs []int64, selection bool) (store.BrainstormRound, []store.BrainstormCard, error)` (agentIDs empty = all; `@`-mentions resolved by the web layer; a decided topic goes back to open; the first round of a topic is `Auto`).
- `MoreRound(topicID int64) error` (one react round, not auto). `AnotherAnswer(cardID int64) error` (new answer card, same round). `SetChoice(modID int64, choice *int) error` (index in range).
- `RequestVerdict(topicID, authorID int64) (store.BrainstormVerdict, error)`: refused while the latest moderation has a dispute without a choice or while any round card is not terminal; authorID 0 = default author (TeamOrder first participant). On verdict done (handler in Task 4): sign-off cards for every participant (`VerdictID` set, parallel).
- `EditVerdict(id int64, headline string, decisions []string) error` (sets Edited, EditedAt). `SetVerdictTask(id int64, key string, off bool) error`; `AcceptReserveTask(signoffCardID int64) error` (adds the reserve task to the verdict tasks).
- `AcceptVerdict(id int64) ([]int64, error)`: creates the non-off tasks via the user task path (Queued, assignee = owner, ByUser, description = the decisions + `#/p/<pid>/brainstorm/<tid>`), saves TaskIDs / AcceptedAt, topic decided. `UndoVerdict(id int64) error`: refused ("T-N already started") unless every task is still Queued; archives them, clears AcceptedAt, topic open.
- `WaitingOnUser(projectID int64) (map[int64]int, error)`: per topic 1 when its latest moderation has a dispute without a choice or its latest verdict is done and not accepted (replaces OpenQuestions for the tab badge).
- BrainstormMarkdown per the spec's "Save to Files" section.

- [ ] **Step 1: Failing tests:** `TestNewRoundMentionsAndReopen`, `TestRequestVerdictGates`, `TestVerdictCreatesSignoffs`, `TestAcceptAndUndo` (tasks Queued assigned to owners; undo refused after one starts), `TestEditVerdictMarksSignoffs`, `TestWaitingOnUser`, `TestDebateMarkdown`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `go test ./internal/team` pass.
- [ ] **Step 5:** Commit `team: debate actions, verdict accept and undo`.

### Task 7: Web API

**Files:**
- Modify: `internal/web/api_brainstorm.go`, `internal/web/server.go` (routes), `internal/web/api_brainstorm_test.go`

**Interfaces (Produces):** routes exactly as the spec's API section; `GET /api/brainstorm/{id}` -> `{topic, rounds, cards (with fragments, old kinds mapped to kind "answer" with one fragment, fields stance "" / summary first 240 chars of text), moderations, verdict (latest or null), files, agents order}`; list view's per-topic `waiting` (from WaitingOnUser) and `status` replace `openQuestions` (keep the JSON key `openQuestions` = the same count so the tab badge code keeps working until Task 8). `@Name` in a round's text -> agentIDs (case-insensitive, participants only). Errors: BrainstormError / CardStateError -> 400, conflicts -> 409.

- [ ] **Step 1: Failing tests:** `TestDebateAPIFlow` (create topic with autoRounds, post round, select fragment, choice, verdict request 409 while dispute open, accept), `TestOldTopicView` (an old idea card served as an answer with one fragment), `TestMentionRound`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement; remove /combine and the removed card actions. **Step 4:** `go test ./internal/web` pass.
- [ ] **Step 5:** Commit `web: debate API`.

### Task 8: UI: debate page

**Files:**
- Rewrite: `internal/web/static/js/brainstorm.js`
- Create: `internal/web/static/js/brainstorm-logic.js`, `scripts/jstest/brainstorm-logic.test.mjs`
- Modify: `internal/web/static/app.css` (own hunks only), `internal/web/static/js/workspace.js` (badge + `/verdict` sub-route)

**Interfaces (Produces):** brainstorm-logic.js (pure, tested): `selectionSummary(frags) -> "Going forward with: a; b."`, `consensusCounts(moderation) -> {common, single, disputed}`, `topicBadge(topicView) -> {kind: "warn"|"ok"|"done"|null, text}` ("1 to decide", "ready for a verdict", "verdict ready", "decided"), `nestReactions(cards) -> [{card, item, nested}]` (nested when it answers the author of an earlier reaction in the same round), `roundPill(view) -> "Round 2 of 3: reactions"`, `verdictSteps(view) -> [{label, now}]`, `mentionPrefill(agent, kind)` ("@Atlas I agree: ", "@Atlas I disagree: ", "@Atlas ").

- [ ] **Step 1: Failing tests** for each logic function (including empty / old-topic inputs).
- [ ] **Step 2:** `node --test scripts/jstest/*.test.mjs` FAIL. **Step 3:** Implement logic + the page as the spec's UI section (head, question, consensus box with Retry / Refresh, agent cards with states and Stop / Run now / Retry, selection box and its three actions — New task modal via the existing openTaskForm prefill, Save to Memory via the memory API —, reaction rounds, You decide box, footer prompts / composer with @ picker of participants / Ask for the verdict + Written by select). Topic list badges. Theme tokens from app.css; no new fonts.
- [ ] **Step 4:** node tests pass, node --check on every touched file.
- [ ] **Step 5:** Commit `ui: brainstorm debate page`.

### Task 9: UI: Read all modal and the verdict view

**Files:**
- Rewrite: `internal/web/static/js/brainstorm-idea.js` -> `internal/web/static/js/brainstorm-read.js` (delete the old file)
- Create: `internal/web/static/js/brainstorm-verdict.js`
- Modify: `internal/web/static/app.css` (own hunks), `internal/web/static/js/brainstorm.js`

**Interfaces:** `openReadAll(view, agentIndex, {onToggle, onAll, onAnother})` (arrows / Esc / focus return as the mockup); `verdictView(view, actions) -> Element` (steps, verdict box with source chips and "N / M agents sign", Sign-offs with "Add as a separate task", Not now, Proposed tasks toggles, footer Accept and create N tasks / Save to Memory / Edit the verdict inline / One more round, accepted banner with Undo).

- [ ] **Step 1:** Add logic tests for any new pure helpers (in brainstorm-logic.test.mjs). **Step 2:** FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** node tests + node --check pass. Verify with headless Chrome screenshots on a scratch HOME instance (never :7777 / ~/.hobstack): a seeded topic with answers, a reaction round, a dispute, a verdict; screenshots of the debate, the modal, the verdict, and 760 px width.
- [ ] **Step 5:** Commit `ui: brainstorm read-all modal and verdict view`.

### Task 10: Docs and help

**Files:**
- Modify: `internal/assistant/help/` (the Brainstorm page), `internal/assistant/help/routes.json` (the verdict sub-route if routed), `CLAUDE.md` (replace the two Brainstorm "Done" entries with the debate one)

- [ ] **Step 1:** Update texts with every new label. **Step 2:** `go test ./internal/assistant` (TestRoutesMatchTheRouter) passes; full `go vet ./... && go test ./...`, node tests, cross builds.
- [ ] **Step 3:** Commit `docs: brainstorm debate`.

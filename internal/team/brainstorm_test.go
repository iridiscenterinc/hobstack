package team

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"hobstack/internal/config"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// the Brainstorm tests run with the feature on (it is off in releases until it is ready)
func init() { config.Brainstorm = true }

// topicWith creates a brainstorming topic with the given agents as participants.
func topicWith(t *testing.T, f *fixture, agents ...store.Agent) store.BrainstormTopic {
	t.Helper()
	tp := store.BrainstormTopic{ProjectID: f.p.ID, Name: "Netcode", Description: "How do we sync players?"}
	for _, a := range agents {
		tp.Participants = append(tp.Participants, a.ID)
	}
	if err := f.st.CreateTopic(&tp); err != nil {
		t.Fatal(err)
	}
	return tp
}

// roundFor adds a round with a waiting card for the agent and returns it.
func roundFor(t *testing.T, f *fixture, tp store.BrainstormTopic, a store.Agent) store.BrainstormCard {
	t.Helper()
	r := store.BrainstormRound{TopicID: tp.ID, Text: "Ideas for multiplayer?"}
	cards, err := f.st.AddRound(&r, []int64{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	return cards[0]
}

// startCard starts the brainstorming run for the card (like Reconcile, with t.work held).
func startCard(t *testing.T, f *fixture, a store.Agent, card store.BrainstormCard) runner.Spec {
	t.Helper()
	agents, err := f.st.ListAgents(f.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err = f.st.GetAgent(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.tm.work.Lock()
	err = f.tm.brainstormRun(f.p, a, agents, card)
	f.tm.work.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	return f.fs.last(t, a)
}

func cardOf(t *testing.T, f *fixture, id int64) store.BrainstormCard {
	t.Helper()
	c, err := f.st.GetCard(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBrainstormRunIsReadOnlyAndSeparate(t *testing.T) {
	f := setup(t)
	if err := f.st.SetSession(f.rook.ID, "chat-session", "h"); err != nil {
		t.Fatal(err)
	}
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	if hasFlag(run.Args, "--resume") {
		t.Fatalf("the brainstorming run resumes the chat session: %v", run.Args)
	}
	for _, a := range allowOf(t, run) {
		if strings.HasPrefix(a, "Write") || strings.HasPrefix(a, "Edit") {
			t.Fatalf("%s in allow for a brainstorming run", a)
		}
	}
	c := f.caller(t, run)
	if c.BrainstormCardID != card.ID || c.TaskID != 0 || c.IsLead {
		t.Fatalf("caller: %+v", c)
	}
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning || got.RunID != run.ID {
		t.Fatalf("card: %+v", got)
	}
	if !strings.Contains(run.Prompt, "Netcode") {
		t.Fatal("the turn does not have the topic")
	}
}

func TestBrainstormFallbackToResult(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	before, _ := f.st.ListMessages(f.rook.ID)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Use rollback netcode\nbecause...", SessionID: "bs-1"})
	got := cardOf(t, f, card.ID)
	if got.Status != store.CardDone || got.Kind != store.CardAnswer || got.Title != "Use rollback netcode" {
		t.Fatalf("card: %+v", got)
	}
	if sid, _, _ := f.st.BrainstormSession(tp.ID, f.rook.ID); sid != "bs-1" {
		t.Fatalf("brainstorming session: %q", sid)
	}
	if a, _ := f.st.GetAgent(f.rook.ID); a.SessionID != "" {
		t.Fatalf("the chat session changed: %q", a.SessionID)
	}
	if after, _ := f.st.ListMessages(f.rook.ID); len(after) != len(before) {
		t.Fatalf("new messages in chat: %d -> %d", len(before), len(after))
	}

	// the next run on the same topic resumes the brainstorming session
	r := store.BrainstormRound{TopicID: tp.ID, Text: "More?"}
	cards, err := f.st.AddRound(&r, []int64{f.rook.ID})
	if err != nil {
		t.Fatal(err)
	}
	next := startCard(t, f, f.rook, cards[0])
	if argValue(next.Args, "--resume") != "bs-1" {
		t.Fatalf("resume: %q", argValue(next.Args, "--resume"))
	}
	if !strings.Contains(next.Prompt, "Use rollback netcode") {
		t.Fatal("the turn does not have the idea already given")
	}
}

func TestBrainstormStoppedRun(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunStopped})
	if got := cardOf(t, f, card.ID); got.Status != store.CardStopped {
		t.Fatalf("card: %+v", got)
	}
}

func TestBrainstormFailedRun(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunFailed, Error: "boom"})
	if got := cardOf(t, f, card.ID); got.Status != store.CardFailed || got.Error != "boom" {
		t.Fatalf("card: %+v", got)
	}
	if f.hasMessage(f.rook.ID, "Run failed") {
		t.Fatal("the Run failed note in chat")
	}
}

// Fix: a card with a failed account becomes Failed (with Retry); on pause it is not retried endlessly.
func TestBrainstormAuthFailedNoLoop(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunFailed, Error: "Invalid API key · Please run /login"})
	if got := cardOf(t, f, card.ID); got.Status != store.CardFailed || !strings.Contains(got.Error, "Invalid API key") {
		t.Fatalf("card: %+v", got)
	}
	if p, _ := f.st.GetProject(f.p.ID); !p.Paused {
		t.Fatal("the project is not paused")
	}
	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("the card started again after the account error")
	}
}

// After an account error, the waiting cards do not start by themselves (each would fail the same way):
// only those touched by the user after the error start (Retry, Run now, new message), and Start team releases them all.
func TestBrainstormAuthFailureHoldsWaitingCards(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	rookCard := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, rookCard)
	veraCard := roundFor(t, f, tp, f.vera)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunFailed, Error: "Invalid API key · Please run /login"})

	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a waiting card started after the account error")
	}

	// Retry on Rook's card: only it starts, Vera's keeps waiting
	if err := f.tm.RetryCard(rookCard.ID); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if f.fs.count() != n+1 || !cardRunOf(t, f, f.fs.last(t, f.rook), rookCard.ID) {
		t.Fatalf("Retry did not start Rook's card (runs %d -> %d)", n, f.fs.count())
	}
	if got := cardOf(t, f, veraCard.ID); got.Status != store.CardWaiting {
		t.Fatalf("Vera's card: %s", got.Status)
	}

	// Run now on Vera's card starts it
	if err := f.tm.RunNow(veraCard.ID); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if !cardRunOf(t, f, f.fs.last(t, f.vera), veraCard.ID) {
		t.Fatal("Run now did not start Vera's card")
	}
}

// Start team releases the cards held after the account error.
func TestBrainstormResumeReleasesHeldCards(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	run := startCard(t, f, f.rook, roundFor(t, f, tp, f.rook))
	veraCard := roundFor(t, f, tp, f.vera)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunFailed, Error: "Invalid API key · Please run /login"})
	mustReconcile(t, f)
	if got := cardOf(t, f, veraCard.ID); got.Status != store.CardWaiting {
		t.Fatalf("Vera's card: %s", got.Status)
	}
	if err := f.tm.Resume(f.p.ID); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if !cardRunOf(t, f, f.fs.last(t, f.vera), veraCard.ID) {
		t.Fatal("after Start team Vera's card did not start")
	}
}

// Fix: Stop team does not stop brainstorming (it runs on pause, like chat).
func TestBrainstormSurvivesStopTeam(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	if !cardRunOf(t, f, f.fs.last(t, f.rook), card.ID) {
		t.Fatal("the card did not start")
	}
	if err := f.tm.Stop(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.fs.stopped) != 0 {
		t.Fatalf("stopped run: %v", f.fs.stopped)
	}
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning {
		t.Fatalf("card: %s", got.Status)
	}
}

// Fix: on pause, an undelivered note from another agent does not block the cards.
func TestBrainstormPausedWithAgentNote(t *testing.T) {
	f := setup(t)
	if err := f.st.SetPaused(f.p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.note(f.p.ID, f.rook.ID, "Vera finished T-1.", false); err != nil {
		t.Fatal(err)
	}
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning {
		t.Fatalf("card: %s", got.Status)
	}
}

// Fix: on an archived topic the cards do not start and the actions that add new cards are refused.
func TestBrainstormArchivedTopic(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	idea := doneAnswer(t, f, tp, card.RoundID, f.rook, "Rollback netcode", "Predict inputs.")
	failed := store.BrainstormCard{TopicID: tp.ID, RoundID: card.RoundID, AgentID: f.rook.ID, Status: store.CardFailed}
	if err := f.st.AddCard(&failed); err != nil {
		t.Fatal(err)
	}
	tp.Archived = true
	if err := f.st.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if got := cardOf(t, f, card.ID); got.Status != store.CardWaiting {
		t.Fatalf("card: %s", got.Status)
	}
	if _, ok := f.fs.lastOK(f.rook); ok {
		t.Fatal("run on an archived topic")
	}
	for name, fn := range map[string]func() error{
		"Another answer": func() error { return f.tm.AnotherAnswer(idea.ID) },
		"Run now":        func() error { return f.tm.RunNow(card.ID) },
		"Retry":          func() error { return f.tm.RetryCard(failed.ID) },
	} {
		var cse CardStateError
		if err := fn(); !errors.As(err, &cse) || !strings.Contains(err.Error(), "archived") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// cardRunOf: true if the run is the card's brainstorming run.
func cardRunOf(t *testing.T, f *fixture, run runner.Spec, cardID int64) bool {
	t.Helper()
	return f.caller(t, run).BrainstormCardID == cardID
}

// A waiting card goes ahead of the agent's queued task and notes; the task starts once the card is done.
func TestBrainstormCardAheadOfQueuedTask(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Build page", f.rook, store.StatusQueued)
	if err := f.tm.note(f.p.ID, f.rook.ID, "Vera finished T-9.", false); err != nil {
		t.Fatal(err)
	}
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	run := f.fs.last(t, f.rook)
	if !cardRunOf(t, f, run, card.ID) {
		t.Fatalf("first run: %+v", f.caller(t, run))
	}
	f.wantStatus(t, task.Number, store.StatusQueued)
	// a second pass while the card runs starts nothing else for the agent
	mustReconcile(t, f)
	if again := f.fs.last(t, f.rook); again.ID != run.ID {
		t.Fatal("another run started while the card was running")
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Rollback netcode\nPredict, then correct."})
	if got := cardOf(t, f, card.ID); got.Status != store.CardDone {
		t.Fatalf("card: %s", got.Status)
	}
	mustReconcile(t, f)
	if c := f.caller(t, f.fs.last(t, f.rook)); c.TaskID != task.ID {
		t.Fatalf("after the card: %+v", c)
	}
	f.wantStatus(t, task.Number, store.StatusInProgress)
}

// Run now: the card starts before the next task in the queue, after the current run.
func TestBrainstormRunNowBeforeQueue(t *testing.T) {
	f := setup(t)
	f.task(t, "Build page", f.rook, store.StatusQueued)
	second := f.task(t, "Write docs", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	run := f.fs.last(t, f.rook)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	if err := f.tm.RunNow(card.ID); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Done."})
	mustReconcile(t, f)
	if next := f.fs.last(t, f.rook); !cardRunOf(t, f, next, card.ID) {
		t.Fatal("the next run is not the card's")
	}
	f.wantStatus(t, second.Number, store.StatusQueued)
	if err := f.tm.RunNow(card.ID); err == nil {
		t.Fatal("Run now on a running card")
	}
}

// On pause brainstorming runs, like chat.
func TestBrainstormOnPausedTeam(t *testing.T) {
	f := setup(t)
	if err := f.st.SetPaused(f.p.ID, true); err != nil {
		t.Fatal(err)
	}
	f.task(t, "Build page", f.rook, store.StatusQueued)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning {
		t.Fatalf("card: %s", got.Status)
	}
}

// Stop on a card: the card stays Stopped (does not resume by itself) until Retry.
func TestBrainstormStopStays(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	run := f.fs.last(t, f.rook)
	if err := f.tm.StopCard(card.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.fs.stopped) != 1 || f.fs.stopped[0] != run.ID {
		t.Fatalf("run not stopped: %v", f.fs.stopped)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunStopped})
	if got := cardOf(t, f, card.ID); got.Status != store.CardStopped {
		t.Fatalf("card: %s", got.Status)
	}
	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a stopped card started a run")
	}
	if err := f.tm.RetryCard(card.ID); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning {
		t.Fatalf("after Retry: %s", got.Status)
	}
	if err := f.tm.RetryCard(card.ID); err == nil {
		t.Fatal("Retry on a running card")
	}

	// a waiting card stops directly
	waiting := roundFor(t, f, tp, f.rook)
	if err := f.tm.StopCard(waiting.ID); err != nil {
		t.Fatal(err)
	}
	if got := cardOf(t, f, waiting.ID); got.Status != store.CardStopped {
		t.Fatalf("waiting card: %s", got.Status)
	}
}

// An agent removed from participants: its waiting card becomes Skipped, without a run.
func TestBrainstormRemovedParticipantSkipped(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	card := roundFor(t, f, tp, f.vera)
	tp.Participants = []int64{f.rook.ID}
	if err := f.st.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if got := cardOf(t, f, card.ID); got.Status != store.CardSkipped {
		t.Fatalf("card: %s", got.Status)
	}
	if _, ok := f.fs.lastOK(f.vera); ok {
		t.Fatal("run for Vera")
	}
}

func TestBrainstormRecoverRequeues(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	startCard(t, f, f.rook, card)
	if err := f.tm.Recover(); err != nil {
		t.Fatal(err)
	}
	if got := cardOf(t, f, card.ID); got.Status != store.CardWaiting {
		t.Fatalf("card: %s", got.Status)
	}
}

func TestBrainstormNewRound(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	if _, _, err := f.tm.NewRound(tp.ID, "  ", nil, false); err == nil {
		t.Fatal("round with no text")
	}
	r, cards, err := f.tm.NewRound(tp.ID, "Ideas for multiplayer?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == 0 || len(cards) != 2 {
		t.Fatalf("round: %+v, cards: %d", r, len(cards))
	}
	tp.Archived = true
	if err := f.st.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.tm.NewRound(tp.ID, "More?", nil, false); err == nil {
		t.Fatal("round on an archived topic")
	}
}

// Fix: an error saving the session does not leave the card running without a run.
func TestBrainstormSessionErrorStillFinishes(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	db, err := sql.Open("sqlite", "file:"+f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER no_sessions BEFORE INSERT ON brainstorm_sessions BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Use rollback netcode", SessionID: "bs-1"})
	if got := cardOf(t, f, card.ID); got.Status != store.CardDone {
		t.Fatalf("card: %s", got.Status)
	}
}

// StopCard with an invalid id does not stop anyone else's work (runs without a card have cardID 0).
func TestBrainstormStopCardInvalidID(t *testing.T) {
	f := setup(t)
	f.task(t, "Build page", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	f.fs.last(t, f.rook)
	if err := f.tm.StopCard(0); err == nil {
		t.Fatal("StopCard(0) succeeded")
	}
	if len(f.fs.stopped) != 0 {
		t.Fatalf("stopped run: %v", f.fs.stopped)
	}
}

// doneIdea adds a finished (unpicked) idea in a given round.
func doneIdea(t *testing.T, f *fixture, tp store.BrainstormTopic, roundID int64, a store.Agent, title string) store.BrainstormCard {
	t.Helper()
	c := store.BrainstormCard{TopicID: tp.ID, RoundID: roundID, AgentID: a.ID, Status: store.CardDone,
		Kind: store.CardIdea, Title: title, Text: title + " in detail.", Basis: "net/sync.go"}
	if err := f.st.AddCard(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOldCombinedRunsWithoutSession(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Use rollback netcode", SessionID: "S"})
	// the answer above saved the session; an old combined card (from before the debate) of two old ideas
	a := doneIdea(t, f, tp, card.RoundID, f.rook, "Rollback netcode")
	b := doneIdea(t, f, tp, card.RoundID, f.vera, "Lockstep replays")

	c := oldCombined(t, f, a, b, f.rook)
	run = startCard(t, f, f.rook, c)
	if hasFlag(run.Args, "--resume") {
		t.Fatalf("the combine resumes the session: %v", run.Args)
	}
	turn := run.Prompt
	if !strings.Contains(turn, "Combine these two answers") || !strings.Contains(turn, "Lockstep replays") {
		t.Fatalf("turn: %q", turn)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Merged", SessionID: "OTHER"})
	if sid, _, _ := f.st.BrainstormSession(tp.ID, f.rook.ID); sid != "S" {
		t.Fatalf("the session changed: %q", sid)
	}
	if got := cardOf(t, f, c.ID); got.Status != store.CardDone {
		t.Fatalf("card: %+v", got)
	}
}

// A finished combined idea does not count as "another answer" for the same agent's normal card in the round.
func TestCombinedCardNotAnotherIdea(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	// the sources: Rook's idea in an earlier round, Vera's in the round of the combined card
	a := doneIdea(t, f, tp, roundFor(t, f, tp, f.rook).RoundID, f.rook, "Rollback netcode")
	b := doneIdea(t, f, tp, roundFor(t, f, tp, f.rook).RoundID, f.vera, "Lockstep replays")
	c := oldCombined(t, f, a, b, f.rook)
	if err := f.st.FinishCard(c.ID, store.CardIdea, "Both", "Mixed.", "", nil); err != nil {
		t.Fatal(err)
	}
	normal := store.BrainstormCard{TopicID: tp.ID, RoundID: c.RoundID, AgentID: f.rook.ID}
	if err := f.st.AddCard(&normal); err != nil {
		t.Fatal(err)
	}
	run := startCard(t, f, f.rook, normal)
	if turn := run.Prompt; strings.Contains(turn, "different answer") {
		t.Fatalf("the turn asks for another answer: %q", turn)
	}
}

// oldCombined adds a waiting combined card of a and b, as Combine made them before the debate.
func oldCombined(t *testing.T, f *fixture, a, b store.BrainstormCard, by store.Agent) store.BrainstormCard {
	t.Helper()
	c := store.BrainstormCard{TopicID: a.TopicID, RoundID: max(a.RoundID, b.RoundID), AgentID: by.ID, SourceA: &a.ID, SourceB: &b.ID}
	if err := f.st.AddCard(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

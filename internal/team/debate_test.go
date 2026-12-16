package team

import (
	"strings"
	"sync"
	"testing"

	"hobstack/internal/moderator"
	"hobstack/internal/store"
)

// fakeModerator records the moderations started; like the real one, a start sets the moderation running.
type fakeModerator struct {
	mu     sync.Mutex
	st     *store.Store
	starts []moderator.Input
}

func (m *fakeModerator) Start(in moderator.Input) error {
	m.mu.Lock()
	m.starts = append(m.starts, in)
	m.mu.Unlock()
	return m.st.SetModerationState(in.ModerationID, "running", "mod-run", "")
}

func (m *fakeModerator) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.starts)
}

func withModerator(f *fixture) *fakeModerator {
	fm := &fakeModerator{st: f.st}
	f.tm.SetModerator(fm)
	return fm
}

// finishRoundCards ends every waiting card of the round as done (an answer or a reaction) straight in the store,
// then lets the team notice the round, as a tool handler does.
func finishRoundCards(t *testing.T, f *fixture, topicID, roundID int64) {
	t.Helper()
	cards, err := f.st.TopicCards(topicID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		if c.RoundID != roundID || c.Status != store.CardWaiting {
			continue
		}
		if err := f.st.SetCardState(c.ID, store.CardRunning, "r", ""); err != nil {
			t.Fatal(err)
		}
		if c.Kind == store.CardReaction {
			err = f.st.FinishCardData(c.ID, "agree", "", []byte(`{"items":[]}`))
		} else {
			err = f.st.FinishAnswer(c.ID, "s", "Answer of "+f.tm.authorOf(c.AgentID), "sum", "", []store.BrainstormFragment{{Label: "L", Text: "T"}})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	f.tm.work.Lock()
	f.tm.checkRound(topicID, roundID)
	f.tm.work.Unlock()
}

// moderate finishes the round's running moderation with the given point kinds, then tells the team.
func moderate(t *testing.T, f *fixture, roundID int64, kinds ...string) store.BrainstormModeration {
	t.Helper()
	m, ok, err := f.st.RoundModeration(roundID)
	if err != nil || !ok || m.Status != "running" {
		t.Fatalf("moderation of round %d: %+v ok=%v err=%v", roundID, m, ok, err)
	}
	for _, k := range kinds {
		m.Points = append(m.Points, store.ModPoint{Text: k + " point", Kind: k, Agents: []int64{f.rook.ID}})
	}
	m.Headline = "where we stand"
	if err := f.st.FinishModeration(m.ID, m); err != nil {
		t.Fatal(err)
	}
	f.tm.ModerationDone(f.p.ID, m.TopicID, m.ID)
	return m
}

func roundsOf(t *testing.T, f *fixture, topicID int64) []store.BrainstormRound {
	t.Helper()
	rounds, err := f.st.TopicRounds(topicID)
	if err != nil {
		t.Fatal(err)
	}
	return rounds
}

func TestRoundCompleteStartsModerator(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, cards, err := f.tm.NewRound(tp.ID, "How do we sync?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var rookCard, veraCard store.BrainstormCard
	for _, c := range cards {
		if c.AgentID == f.rook.ID {
			rookCard = c
		} else {
			veraCard = c
		}
	}
	c := f.caller(t, startCard(t, f, f.rook, rookCard))
	if _, err := f.tm.BrainstormAnswer(c, goodAnswer()); err != nil {
		t.Fatal(err)
	}
	if fm.count() != 0 {
		t.Fatal("moderator before the round is complete")
	}
	// Vera leaves the topic: her waiting card is skipped, which completes the round
	tp.Participants = []int64{f.rook.ID}
	if err := f.st.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if got := cardOf(t, f, veraCard.ID); got.Status != store.CardSkipped {
		t.Fatalf("vera's card: %s", got.Status)
	}
	if fm.count() != 1 {
		t.Fatalf("moderator starts: %d", fm.count())
	}
	in := fm.starts[0]
	m, ok, _ := f.st.RoundModeration(r.ID)
	if !ok || in.ModerationID != m.ID || in.TopicID != tp.ID || in.ProjectID != f.p.ID || m.Status != "running" {
		t.Fatalf("start %+v, moderation %+v", in, m)
	}
	for _, want := range []string{"neutral", "Rollback netcode", "Participants: Rook", "brainstorm_moderate"} {
		if !strings.Contains(in.Turn, want) {
			t.Errorf("turn lacks %q:\n%s", want, in.Turn)
		}
	}
	// one moderation per round
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	f.tm.work.Lock()
	f.tm.checkRound(tp.ID, r.ID)
	f.tm.work.Unlock()
	if fm.count() != 1 {
		t.Fatalf("started again: %d", fm.count())
	}
}

func TestRoundStoppedCardStartsModerator(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, cards, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	// Rook answers, Vera's waiting card is stopped by the user
	finishOne := func(c store.BrainstormCard) {
		if err := f.st.SetCardState(c.ID, store.CardRunning, "r", ""); err != nil {
			t.Fatal(err)
		}
		if err := f.st.FinishAnswer(c.ID, "s", "t", "sum", "", []store.BrainstormFragment{{Label: "L", Text: "T"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range cards {
		if c.AgentID == f.rook.ID {
			finishOne(c)
		} else if err := f.tm.StopCard(c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if fm.count() != 1 {
		t.Fatalf("moderator starts: %d", fm.count())
	}
	if _, ok, _ := f.st.RoundModeration(r.ID); !ok {
		t.Fatal("no moderation")
	}
}

func TestRoundWithNoAnswerHasNoModerator(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook)
	_, cards, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.tm.StopCard(cards[0].ID); err != nil {
		t.Fatal(err)
	}
	if fm.count() != 0 {
		t.Fatal("a moderator on a round with no answer")
	}
}

func TestAutoReactionRounds(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.vera, f.rook, f.lead) // auto rounds: 3 (the default)
	r1, _, err := f.tm.NewRound(tp.ID, "How do we sync?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if rounds := roundsOf(t, f, tp.ID); !rounds[0].Auto {
		t.Fatal("the topic's first question starts the automatic sequence")
	}
	finishRoundCards(t, f, tp.ID, r1.ID)
	moderate(t, f, r1.ID, "common", "disputed")

	rounds := roundsOf(t, f, tp.ID)
	if len(rounds) != 2 || rounds[1].Kind != store.RoundReact || !rounds[1].Auto {
		t.Fatalf("after round 1: %+v", rounds)
	}
	cards, _ := f.st.TopicCards(tp.ID)
	var order []int64
	for _, c := range cards {
		if c.RoundID == rounds[1].ID {
			if c.Kind != store.CardReaction || c.Status != store.CardWaiting {
				t.Fatalf("reaction card: %+v", c)
			}
			order = append(order, c.AgentID)
		}
	}
	if len(order) != 3 || order[0] != f.lead.ID || order[1] != f.rook.ID || order[2] != f.vera.ID {
		t.Fatalf("reaction cards not in team order: %v", order)
	}

	finishRoundCards(t, f, tp.ID, rounds[1].ID)
	moderate(t, f, rounds[1].ID, "single")
	rounds = roundsOf(t, f, tp.ID)
	if len(rounds) != 3 || rounds[2].Kind != store.RoundReact || !rounds[2].Auto {
		t.Fatalf("after round 2: %+v", rounds)
	}

	finishRoundCards(t, f, tp.ID, rounds[2].ID)
	moderate(t, f, rounds[2].ID, "disputed")
	if rounds = roundsOf(t, f, tp.ID); len(rounds) != 3 {
		t.Fatalf("past the limit: %d rounds", len(rounds))
	}

	// a user round never starts a reaction round, even with something disputed
	r4, _, err := f.tm.NewRound(tp.ID, "And the costs?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if rounds = roundsOf(t, f, tp.ID); rounds[3].Auto {
		t.Fatal("a user round is not automatic")
	}
	finishRoundCards(t, f, tp.ID, r4.ID)
	moderate(t, f, r4.ID, "disputed")
	if rounds = roundsOf(t, f, tp.ID); len(rounds) != 4 {
		t.Fatalf("a user round started reactions: %d rounds", len(rounds))
	}
}

func TestAutoRoundsStopWhenAllCommon(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r1, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r1.ID)
	moderate(t, f, r1.ID, "common", "common")
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 1 {
		t.Fatalf("all common: %d rounds", len(rounds))
	}
}

func TestFailedModerationStopsSequence(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r1, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r1.ID)
	m, _, _ := f.st.RoundModeration(r1.ID)
	if err := f.st.SetModerationState(m.ID, "failed", "mod-run", "The moderator gave no answer."); err != nil {
		t.Fatal(err)
	}
	f.tm.ModerationDone(f.p.ID, tp.ID, m.ID)
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 1 {
		t.Fatalf("a failed moderation went on: %d rounds", len(rounds))
	}
	if err := f.tm.RefreshModeration(r1.ID); err == nil {
		t.Fatal("refresh on a failed moderation")
	}
	// Retry runs it again; its reading continues the sequence
	if err := f.tm.RetryModeration(m.ID); err != nil {
		t.Fatal(err)
	}
	if fm.count() != 2 {
		t.Fatalf("retry starts: %d", fm.count())
	}
	if err := f.tm.RetryModeration(m.ID); err == nil {
		t.Fatal("retry on a running moderation")
	}
	moderate(t, f, r1.ID, "disputed")
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 2 {
		t.Fatalf("after retry: %d rounds", len(rounds))
	}
}

func TestRefreshStaleModeration(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook)
	r1, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r1.ID)
	moderate(t, f, r1.ID, "single")
	if err := f.tm.RefreshModeration(r1.ID); err == nil {
		t.Fatal("refresh of a moderation that is not stale")
	}
	if err := f.st.MarkModerationStale(r1.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.RefreshModeration(r1.ID); err != nil {
		t.Fatal(err)
	}
	if fm.count() != 2 {
		t.Fatalf("refresh starts: %d", fm.count())
	}
}

func TestRecoverModeration(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	// a moderation left running by the restart
	tp1 := topicWith(t, f, f.rook)
	r1, _, err := f.tm.NewRound(tp1.ID, "One?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp1.ID, r1.ID)
	// a complete round whose moderation was never created (the restart came in between)
	tp2 := store.BrainstormTopic{ProjectID: f.p.ID, Name: "Two", Participants: []int64{f.rook.ID}}
	if err := f.st.CreateTopic(&tp2); err != nil {
		t.Fatal(err)
	}
	r2 := store.BrainstormRound{TopicID: tp2.ID, Text: "Two?"}
	if _, err := f.st.AddRound(&r2, []int64{f.rook.ID}); err != nil {
		t.Fatal(err)
	}
	cards, _ := f.st.TopicCards(tp2.ID)
	_ = f.st.SetCardState(cards[0].ID, store.CardRunning, "r", "")
	if err := f.st.FinishAnswer(cards[0].ID, "s", "t", "sum", "", []store.BrainstormFragment{{Label: "L", Text: "T"}}); err != nil {
		t.Fatal(err)
	}
	// an old topic (idea cards from before the debate) gets no moderation
	tp3 := store.BrainstormTopic{ProjectID: f.p.ID, Name: "Old", Participants: []int64{f.rook.ID}}
	if err := f.st.CreateTopic(&tp3); err != nil {
		t.Fatal(err)
	}
	doneIdea(t, f, tp3, kindCard(t, f, tp3, f.rook, store.RoundAsk, store.CardIdea).RoundID, f.rook, "old idea")
	old, _ := f.st.TopicCards(tp3.ID)
	_ = f.st.SetCardState(old[0].ID, store.CardSkipped, "", "")

	if err := f.tm.Recover(); err != nil {
		t.Fatal(err)
	}
	m1, _, _ := f.st.RoundModeration(r1.ID)
	m2, ok, _ := f.st.RoundModeration(r2.ID)
	if m1.Status != "waiting" || !ok || m2.Status != "waiting" {
		t.Fatalf("after recover: %+v / %+v ok=%v", m1, m2, ok)
	}
	rounds3 := roundsOf(t, f, tp3.ID)
	if _, ok, _ := f.st.RoundModeration(rounds3[0].ID); ok {
		t.Fatal("an old topic got a moderation")
	}
	before := fm.count()
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if fm.count() != before+2 {
		t.Fatalf("reconcile starts: %d", fm.count()-before)
	}
}

package team

import (
	"errors"
	"testing"

	"hobstack/internal/config"
	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// splitCards returns Rook's and Vera's card among the given cards.
func splitCards(f *fixture, cards []store.BrainstormCard) (rook, vera store.BrainstormCard) {
	for _, c := range cards {
		if c.AgentID == f.rook.ID {
			rook = c
		} else if c.AgentID == f.vera.ID {
			vera = c
		}
	}
	return rook, vera
}

// roundCards returns the cards of one round.
func roundCards(t *testing.T, f *fixture, topicID, roundID int64) []store.BrainstormCard {
	t.Helper()
	all, err := f.st.TopicCards(topicID)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.BrainstormCard
	for _, c := range all {
		if c.RoundID == roundID {
			out = append(out, c)
		}
	}
	return out
}

func staleOf(t *testing.T, f *fixture, roundID int64) bool {
	t.Helper()
	m, ok, err := f.st.RoundModeration(roundID)
	if err != nil || !ok {
		t.Fatalf("moderation of round %d: ok=%v err=%v", roundID, ok, err)
	}
	return m.Stale
}

// A card that finishes after its round was moderated (a Retry) marks the consensus stale, for an answer and for a
// reaction; the first answers of a round never do.
func TestLateCardMarksModerationStale(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, cards, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	rc, vc := splitCards(f, cards)
	run := startCard(t, f, f.rook, rc)
	if _, err := f.tm.BrainstormAnswer(f.caller(t, run), goodAnswer()); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	run = startCard(t, f, f.vera, vc)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunFailed, Error: "boom"})
	moderate(t, f, r.ID, "common")
	if staleOf(t, f, r.ID) {
		t.Fatal("first answers marked the moderation stale")
	}
	// Vera's answer comes after the reading
	if err := f.tm.RetryCard(vc.ID); err != nil {
		t.Fatal(err)
	}
	run = startCard(t, f, f.vera, cardOf(t, f, vc.ID))
	if _, err := f.tm.BrainstormAnswer(f.caller(t, run), goodAnswer()); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	if !staleOf(t, f, r.ID) {
		t.Fatal("a late answer left the moderation fresh")
	}

	// the same for a reaction
	if err := f.tm.MoreRound(tp.ID); err != nil {
		t.Fatal(err)
	}
	rounds := roundsOf(t, f, tp.ID)
	r2 := rounds[len(rounds)-1]
	rr, vr := splitCards(f, roundCards(t, f, tp.ID, r2.ID))
	run = startCard(t, f, f.rook, rr)
	if _, err := f.tm.BrainstormReact(f.caller(t, run), mcp.BrainstormReactInput{Stance: "agree",
		Items: []mcp.ReactItem{{To: "Vera", Tone: "agree", Text: "ok"}}}); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	run = startCard(t, f, f.vera, vr)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunStopped})
	moderate(t, f, r2.ID, "common")
	if staleOf(t, f, r2.ID) {
		t.Fatal("first reactions marked the moderation stale")
	}
	if err := f.tm.RetryCard(vr.ID); err != nil {
		t.Fatal(err)
	}
	run = startCard(t, f, f.vera, cardOf(t, f, vr.ID))
	if _, err := f.tm.BrainstormReact(f.caller(t, run), mcp.BrainstormReactInput{Stance: "partial",
		Items: []mcp.ReactItem{{To: "Rook", Tone: "partial", Text: "partly"}}}); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	if !staleOf(t, f, r2.ID) {
		t.Fatal("a late reaction left the moderation fresh")
	}
}

// One more round is refused while the round's cards or its reading are still running.
func TestMoreRoundRefusedInFlight(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var cse CardStateError
	if err := f.tm.MoreRound(tp.ID); !errors.As(err, &cse) {
		t.Fatalf("more round while answers run: %v", err)
	}
	finishRoundCards(t, f, tp.ID, r.ID) // the moderator is reading now
	if err := f.tm.MoreRound(tp.ID); !errors.As(err, &cse) {
		t.Fatalf("more round while the moderator reads: %v", err)
	}
	moderate(t, f, r.ID, "common")
	if err := f.tm.MoreRound(tp.ID); err != nil {
		t.Fatal(err)
	}
	// a second click while the new reactions wait
	if err := f.tm.MoreRound(tp.ID); !errors.As(err, &cse) {
		t.Fatalf("a second more round: %v", err)
	}
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 2 {
		t.Fatalf("rounds: %d", len(rounds))
	}
}

// A verdict asked between a finished reading and ModerationDone stops the automatic sequence.
func TestNoAutoRoundAfterVerdict(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	m, _, _ := f.st.RoundModeration(r.ID)
	if err := f.st.FinishModeration(m.ID, store.BrainstormModeration{Headline: "h",
		Points: []store.ModPoint{{Text: "x", Kind: "disputed", Agents: []int64{f.rook.ID}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tm.RequestVerdict(tp.ID, 0); err != nil {
		t.Fatal(err)
	}
	f.tm.ModerationDone(f.p.ID, tp.ID, m.ID)
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 1 {
		t.Fatalf("an automatic round after the verdict: %d rounds", len(rounds))
	}
}

// With Brainstorm off, no moderation starts and Recover leaves them as they are.
func TestModerationsOffWithoutBrainstorm(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook)
	r := store.BrainstormRound{TopicID: tp.ID, Text: "One?"}
	if _, err := f.st.AddRound(&r, []int64{f.rook.ID}); err != nil {
		t.Fatal(err)
	}
	waiting, err := f.st.AddModeration(tp.ID, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	config.Brainstorm = false
	t.Cleanup(func() { config.Brainstorm = true })
	f.tm.work.Lock()
	err = f.tm.startWaitingModerations(f.p.ID)
	f.tm.work.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if fm.count() != 0 {
		t.Fatal("a moderation started with Brainstorm off")
	}
	if err := f.st.SetModerationState(waiting.ID, modRunning, "mod-run", ""); err != nil {
		t.Fatal(err)
	}
	f.tm.work.Lock()
	err = f.tm.recoverModerations([]store.Project{f.p})
	f.tm.work.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := f.st.GetModeration(waiting.ID); m.Status != modRunning {
		t.Fatalf("recover touched a moderation with Brainstorm off: %s", m.Status)
	}
}

// Unarchiving a topic resumes it: a round completed while archived gets its moderation, and a reading done while
// archived continues the automatic sequence.
func TestUnarchiveResumesTopic(t *testing.T) {
	f := setup(t)
	fm := withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	setArchived := func(on bool) {
		t.Helper()
		cur, err := f.st.GetTopic(tp.ID)
		if err != nil {
			t.Fatal(err)
		}
		cur.Archived = on
		if err := f.tm.UpdateTopic(cur); err != nil {
			t.Fatal(err)
		}
	}
	setArchived(true)
	finishRoundCards(t, f, tp.ID, r.ID)
	if fm.count() != 0 {
		t.Fatal("a moderation started on an archived topic")
	}
	setArchived(false)
	if fm.count() != 1 {
		t.Fatalf("unarchive did not start the moderation: %d", fm.count())
	}
	m, _, _ := f.st.RoundModeration(r.ID)
	// the reading ends while the topic is archived: no automatic round then
	setArchived(true)
	if err := f.st.FinishModeration(m.ID, store.BrainstormModeration{Headline: "h",
		Points: []store.ModPoint{{Text: "x", Kind: "disputed", Agents: []int64{f.rook.ID}}}}); err != nil {
		t.Fatal(err)
	}
	f.tm.ModerationDone(f.p.ID, tp.ID, m.ID)
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 1 {
		t.Fatalf("an automatic round on an archived topic: %d", len(rounds))
	}
	setArchived(false)
	if rounds := roundsOf(t, f, tp.ID); len(rounds) != 2 || !rounds[1].Auto || rounds[1].Kind != store.RoundReact {
		t.Fatalf("unarchive did not continue the sequence: %+v", rounds)
	}
}

// UpdateTopic changes the automatic rounds only while the sequence has not ended, under the team's lock.
func TestUpdateTopicAutoRounds(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := f.st.GetTopic(tp.ID)
	cur.AutoRounds = 4
	if err := f.tm.UpdateTopic(cur); err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	moderate(t, f, r.ID, "common") // nothing open: the sequence ends here
	cur, _ = f.st.GetTopic(tp.ID)
	if cur.AutoRounds != 4 {
		t.Fatalf("autoRounds: %d", cur.AutoRounds)
	}
	cur.AutoRounds = 5
	var bse BrainstormError
	if err := f.tm.UpdateTopic(cur); !errors.As(err, &bse) || err.Error() != "The automatic rounds already ended." {
		t.Fatalf("after the end: %v", err)
	}
	// other fields still change
	cur.AutoRounds = 4
	cur.Name = "Renamed"
	if err := f.tm.UpdateTopic(cur); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetTopic(tp.ID); got.Name != "Renamed" || got.AutoRounds != 4 {
		t.Fatalf("topic: %+v", got)
	}
}

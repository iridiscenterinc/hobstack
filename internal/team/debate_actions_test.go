package team

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// finishModeration saves the round's running moderation as given (points, dispute), then tells the team.
func finishModeration(t *testing.T, f *fixture, roundID int64, m store.BrainstormModeration) store.BrainstormModeration {
	t.Helper()
	cur, ok, err := f.st.RoundModeration(roundID)
	if err != nil || !ok {
		t.Fatalf("moderation of round %d: ok=%v err=%v", roundID, ok, err)
	}
	if m.Headline == "" {
		m.Headline = "where we stand"
	}
	if err := f.st.FinishModeration(cur.ID, m); err != nil {
		t.Fatal(err)
	}
	f.tm.ModerationDone(f.p.ID, cur.TopicID, cur.ID)
	got, err := f.st.GetModeration(cur.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// dispute is a moderation with only common points and a dispute between Rook and Vera.
func dispute(f *fixture) store.BrainstormModeration {
	return store.BrainstormModeration{Points: []store.ModPoint{{Text: "sync", Kind: "common", Agents: []int64{f.rook.ID, f.vera.ID}}},
		Dispute: &store.ModDispute{Question: "Rollback or lockstep?", Options: []store.ModOption{
			{Agent: f.rook.ID, Title: "Rollback", Text: "Predict."}, {Agent: f.vera.ID, Title: "Lockstep", Text: "Wait."}}}}
}

// debatedTopic: a topic with Rook and Vera whose first round is answered and moderated (all common).
func debatedTopic(t *testing.T, f *fixture) (store.BrainstormTopic, store.BrainstormRound) {
	t.Helper()
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How do we sync?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	finishModeration(t, f, r.ID, store.BrainstormModeration{Points: []store.ModPoint{{Text: "sync", Kind: "common", Agents: []int64{f.rook.ID}}}})
	return tp, r
}

// doneVerdict asks for the verdict and lets its author write it with the given tasks.
func doneVerdict(t *testing.T, f *fixture, tp store.BrainstormTopic, tasks ...mcp.VerdictTaskIn) store.BrainstormVerdict {
	t.Helper()
	v, err := f.tm.RequestVerdict(tp.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	author, _ := f.st.GetAgent(v.AuthorID)
	run := startCard(t, f, author, cardOf(t, f, v.CardID))
	in := mcp.BrainstormVerdictInput{Headline: "Go lockstep",
		Decisions: []mcp.VerdictDecisionIn{{Text: "Use lockstep", Sources: []string{"Vera"}}, {Text: "Keep replays", Sources: []string{"you"}}},
		Tasks:     tasks}
	if _, err := f.tm.BrainstormVerdict(f.caller(t, run), in); err != nil {
		t.Fatal(err)
	}
	v, err = f.st.GetVerdict(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNewRoundMentionsAndReopen(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	r, cards, err := f.tm.NewRound(tp.ID, "How do we sync?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Auto || len(cards) != 2 {
		t.Fatalf("first round: %+v, %d cards", r, len(cards))
	}
	if err := f.st.SetTopicStatus(tp.ID, store.TopicDecided); err != nil {
		t.Fatal(err)
	}
	r, cards, err = f.tm.NewRound(tp.ID, "@Vera and the costs?", []int64{f.vera.ID}, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Auto || len(cards) != 1 || cards[0].AgentID != f.vera.ID {
		t.Fatalf("mention round: %+v %+v", r, cards)
	}
	if got, _ := f.st.GetTopic(tp.ID); got.Status != store.TopicOpen || got.DecidedAt != nil {
		t.Fatalf("topic not reopened: %+v", got)
	}
	var be BrainstormError
	if _, _, err := f.tm.NewRound(tp.ID, "x", []int64{f.lead.ID}, false); !errors.As(err, &be) {
		t.Fatalf("a non-participant: %v", err)
	}
	if _, _, err := f.tm.NewRound(tp.ID, " ", nil, false); !errors.As(err, &be) {
		t.Fatalf("no text: %v", err)
	}
	// a selection round needs a selection; its text is optional
	if _, _, err := f.tm.NewRound(tp.ID, "", nil, true); !errors.As(err, &be) {
		t.Fatalf("selection with nothing selected: %v", err)
	}
	a := doneAnswer(t, f, tp, r.ID, f.vera, "Lockstep", "Wait for all inputs.")
	if err := f.st.SetFragmentSelected(a.Fragments[0].ID, true); err != nil {
		t.Fatal(err)
	}
	r, _, err = f.tm.NewRound(tp.ID, "", nil, true)
	if err != nil || !r.Selection || r.Auto {
		t.Fatalf("selection round: %+v %v", r, err)
	}
}

func TestMoreRoundAndAnotherAnswer(t *testing.T) {
	f := setup(t)
	withModerator(f)
	// One more round (after the round was read: TestMoreRoundRefusedInFlight)
	done := topicWith(t, f, f.rook, f.vera)
	r0, _, err := f.tm.NewRound(done.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, done.ID, r0.ID)
	moderate(t, f, r0.ID, "common")
	tp := done
	if err := f.st.SetTopicStatus(tp.ID, store.TopicDecided); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.MoreRound(tp.ID); err != nil {
		t.Fatal(err)
	}
	rounds := roundsOf(t, f, tp.ID)
	if len(rounds) != 2 || rounds[1].Kind != store.RoundReact || rounds[1].Auto {
		t.Fatalf("rounds: %+v", rounds)
	}
	if got, _ := f.st.GetTopic(tp.ID); got.Status != store.TopicOpen {
		t.Fatal("more round left the topic decided")
	}
	// Another answer, on a topic whose round is still answering
	tp = store.BrainstormTopic{ProjectID: f.p.ID, Name: "Another", Participants: []int64{f.rook.ID, f.vera.ID}}
	if err := f.st.CreateTopic(&tp); err != nil {
		t.Fatal(err)
	}
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	cards, _ := f.st.TopicCards(tp.ID)
	var waiting store.BrainstormCard
	for _, c := range cards {
		if c.RoundID == r.ID {
			waiting = c
		}
	}
	var cse CardStateError
	if err := f.tm.AnotherAnswer(waiting.ID); !errors.As(err, &cse) {
		t.Fatalf("another on a waiting card: %v", err)
	}
	a := doneAnswerFor(t, f, waiting)
	if err := f.tm.AnotherAnswer(a.ID); err != nil {
		t.Fatal(err)
	}
	cards, _ = f.st.TopicCards(tp.ID)
	last := cards[len(cards)-1]
	if last.Status != store.CardWaiting || last.Kind != store.CardAnswer || last.AgentID != a.AgentID || last.RoundID != r.ID {
		t.Fatalf("new card: %+v", last)
	}
	if err := f.tm.AnotherAnswer(a.ID); !errors.As(err, &cse) {
		t.Fatalf("a second pending answer: %v", err)
	}
}

func TestSetChoice(t *testing.T) {
	f := setup(t)
	tp, r := debatedTopic(t, f)
	m, _, _ := f.st.RoundModeration(r.ID)
	var be BrainstormError
	one := 1
	if err := f.tm.SetChoice(m.ID, &one); !errors.As(err, &be) {
		t.Fatalf("no dispute: %v", err)
	}
	r2, _, err := f.tm.NewRound(tp.ID, "And?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r2.ID)
	m = finishModeration(t, f, r2.ID, dispute(f))
	five := 5
	if err := f.tm.SetChoice(m.ID, &five); !errors.As(err, &be) {
		t.Fatalf("out of range: %v", err)
	}
	if err := f.tm.SetChoice(m.ID, &one); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetModeration(m.ID); got.Choice == nil || *got.Choice != 1 {
		t.Fatalf("choice: %+v", got.Choice)
	}
	if err := f.tm.SetChoice(m.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetModeration(m.ID); got.Choice != nil {
		t.Fatal("choice not cleared")
	}
}

func TestRequestVerdictGates(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How do we sync?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var cse CardStateError
	if _, err := f.tm.RequestVerdict(tp.ID, 0); !errors.As(err, &cse) {
		t.Fatalf("with cards still waiting: %v", err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	if _, err := f.tm.RequestVerdict(tp.ID, 0); !errors.As(err, &cse) {
		t.Fatalf("with the moderator still reading: %v", err)
	}
	m := finishModeration(t, f, r.ID, dispute(f))
	if _, err := f.tm.RequestVerdict(tp.ID, 0); !errors.As(err, &cse) || !strings.Contains(err.Error(), "dispute") {
		t.Fatalf("with a dispute to decide: %v", err)
	}
	zero := 0
	if err := f.tm.SetChoice(m.ID, &zero); err != nil {
		t.Fatal(err)
	}
	var be BrainstormError
	if _, err := f.tm.RequestVerdict(tp.ID, f.lead.ID); !errors.As(err, &be) {
		t.Fatalf("an author who is not a participant: %v", err)
	}
	if err := f.st.SetTopicStatus(tp.ID, store.TopicDecided); err != nil {
		t.Fatal(err)
	}
	v, err := f.tm.RequestVerdict(tp.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	// the default author: the first participant in team order (Rook and Vera are at the same depth, Rook is older)
	card := cardOf(t, f, v.CardID)
	if v.AuthorID != f.rook.ID || card.Kind != store.CardVerdict || card.Status != store.CardWaiting || card.RoundID != r.ID ||
		card.VerdictID == nil || *card.VerdictID != v.ID {
		t.Fatalf("verdict %+v card %+v", v, card)
	}
	if got, _ := f.st.GetTopic(tp.ID); got.Status != store.TopicOpen {
		t.Fatal("asking for a verdict leaves the topic decided")
	}
	if _, err := f.tm.RequestVerdict(tp.ID, f.vera.ID); !errors.As(err, &cse) {
		t.Fatalf("a second verdict while one is being written: %v", err)
	}
	// a failed verdict card makes room for a new one, by another author
	if err := f.st.SetCardState(v.CardID, store.CardFailed, "", "x"); err != nil {
		t.Fatal(err)
	}
	v2, err := f.tm.RequestVerdict(tp.ID, f.vera.ID)
	if err != nil || v2.AuthorID != f.vera.ID {
		t.Fatalf("by Vera: %+v %v", v2, err)
	}
}

func TestVerdictCreatesSignoffs(t *testing.T) {
	f := setup(t)
	tp, _ := debatedTopic(t, f)
	v := doneVerdict(t, f, tp)
	cards, _ := f.st.TopicCards(tp.ID)
	signed := map[int64]int{}
	for _, c := range cards {
		if c.Kind == store.CardSignoff {
			if c.VerdictID == nil || *c.VerdictID != v.ID || c.Status != store.CardWaiting || c.RoundID != cardOf(t, f, v.CardID).RoundID {
				t.Fatalf("sign-off card: %+v", c)
			}
			signed[c.AgentID]++
		}
	}
	if len(signed) != 2 || signed[f.rook.ID] != 1 || signed[f.vera.ID] != 1 {
		t.Fatalf("sign-offs: %v", signed)
	}
	// a second call (a retried verdict) adds no duplicates
	f.tm.work.Lock()
	f.tm.onVerdictDone(v)
	f.tm.work.Unlock()
	cards, _ = f.st.TopicCards(tp.ID)
	n := 0
	for _, c := range cards {
		if c.Kind == store.CardSignoff {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("sign-offs after a second call: %d", n)
	}
	if !f.kicked() {
		t.Fatal("the sign-offs do not wake the project")
	}
}

// The verdict sees every round in full (the other cards see only the latest 3).
func TestVerdictSeesAllRounds(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	var last int64
	for i := 1; i <= 5; i++ {
		r := store.BrainstormRound{TopicID: tp.ID, Text: fmt.Sprintf("Question %d", i)}
		if _, err := f.st.AddRoundKind(&r, nil, store.CardAnswer); err != nil {
			t.Fatal(err)
		}
		doneAnswer(t, f, tp, r.ID, f.vera, fmt.Sprintf("Answer %d", i), fmt.Sprintf("Fragment %d", i))
		last = r.ID
	}
	_, vc := verdictFor(t, f, tp, last, f.rook)
	run := startCard(t, f, f.rook, vc)
	if !strings.Contains(run.Prompt, "Fragment 1") || !strings.Contains(run.Prompt, "Answer 2") {
		t.Fatalf("the verdict does not see the first rounds:\n%s", run.Prompt)
	}
	react := store.BrainstormCard{TopicID: tp.ID, RoundID: last, AgentID: f.rook.ID, Kind: store.CardReaction}
	if err := f.st.AddCard(&react); err != nil {
		t.Fatal(err)
	}
	run = startCard(t, f, f.rook, react)
	if strings.Contains(run.Prompt, "Fragment 1") {
		t.Fatalf("a reaction sees old rounds in full:\n%s", run.Prompt)
	}
}

// Selected fragments of later rounds do not reach a card of an earlier round.
func TestSelectionUpToCardRound(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	r1 := roundFor(t, f, tp, f.rook)
	early := doneAnswer(t, f, tp, r1.RoundID, f.vera, "Early", "Early piece")
	r2 := roundFor(t, f, tp, f.rook)
	late := doneAnswer(t, f, tp, r2.RoundID, f.vera, "Late", "Late piece")
	for _, c := range []store.BrainstormCard{early, late} {
		if err := f.st.SetFragmentSelected(c.Fragments[0].ID, true); err != nil {
			t.Fatal(err)
		}
	}
	cards, _ := f.st.TopicCards(tp.ID)
	rounds := roundsOf(t, f, tp.ID)
	view := store.BrainstormCard{TopicID: tp.ID, RoundID: r1.RoundID, AgentID: f.rook.ID, Kind: store.CardAnswer}
	c := f.tm.debateContext(tp, cards, rounds, nil, view, map[int64]string{})
	if len(c.Selected) != 1 || c.Selected[0].Text != "Early piece" {
		t.Fatalf("selected: %+v", c.Selected)
	}
}

func TestAcceptAndUndo(t *testing.T) {
	f := setup(t)
	ghost := f.agent(t, "Ghost", &f.lead, nil)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera, ghost)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	finishModeration(t, f, r.ID, store.BrainstormModeration{Points: []store.ModPoint{{Text: "x", Kind: "common", Agents: []int64{f.rook.ID}}}})
	v := doneVerdict(t, f, tp,
		mcp.VerdictTaskIn{Owner: "Vera", Title: "Build lockstep", Description: "Deterministic sim."},
		mcp.VerdictTaskIn{Owner: "Rook", Title: "Not now"},
		mcp.VerdictTaskIn{Owner: "Ghost", Title: "Ghost work"})
	if err := f.tm.SetVerdictTask(v.ID, v.Tasks[1].Key, true); err != nil {
		t.Fatal(err)
	}
	var be BrainstormError
	if err := f.tm.SetVerdictTask(v.ID, "nope", true); !errors.As(err, &be) {
		t.Fatalf("unknown key: %v", err)
	}
	// Ghost leaves the project: its task goes to the root lead (the project has no stages to leave it in)
	if err := f.st.DeleteAgent(ghost.ID); err != nil {
		t.Fatal(err)
	}
	f.clearKick()
	ids, err := f.tm.AcceptVerdict(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 {
		t.Fatalf("tasks: %v", ids)
	}
	link := fmt.Sprintf("#/p/%d/brainstorm/%d", f.p.ID, tp.ID)
	for i, want := range []int64{f.vera.ID, f.lead.ID} {
		task, err := f.st.GetTask(ids[i])
		if err != nil {
			t.Fatal(err)
		}
		if task.Status != store.StatusQueued || task.AssigneeID != want || !task.ByUser ||
			!strings.Contains(task.Description, "Use lockstep") || !strings.Contains(task.Description, link) {
			t.Fatalf("task %d: %+v", i, task)
		}
	}
	if !f.kicked() {
		t.Fatal("accept does not wake the project")
	}
	got, _ := f.st.GetVerdict(v.ID)
	if got.AcceptedAt == nil || len(got.TaskIDs) != 2 {
		t.Fatalf("verdict: %+v", got)
	}
	if tpc, _ := f.st.GetTopic(tp.ID); tpc.Status != store.TopicDecided {
		t.Fatal("the topic is not decided")
	}
	var cse CardStateError
	if _, err := f.tm.AcceptVerdict(v.ID); !errors.As(err, &cse) {
		t.Fatalf("a second accept: %v", err)
	}
	if err := f.tm.SetVerdictTask(v.ID, v.Tasks[0].Key, true); !errors.As(err, &cse) {
		t.Fatalf("a task toggle after accept: %v", err)
	}

	if err := f.tm.UndoVerdict(v.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if task, _ := f.st.GetTask(id); task.Status != store.StatusArchived {
			t.Fatalf("task %d after undo: %s", id, task.Status)
		}
	}
	got, _ = f.st.GetVerdict(v.ID)
	if got.AcceptedAt != nil || len(got.TaskIDs) != 0 {
		t.Fatalf("verdict after undo: %+v", got)
	}
	if tpc, _ := f.st.GetTopic(tp.ID); tpc.Status != store.TopicOpen {
		t.Fatal("undo leaves the topic decided")
	}
	if err := f.tm.UndoVerdict(v.ID); !errors.As(err, &cse) {
		t.Fatalf("undo of a verdict not accepted: %v", err)
	}

	// once a task left Queued, undo is refused
	ids, err = f.tm.AcceptVerdict(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	task, _ := f.st.GetTask(ids[0])
	task.Status = store.StatusInProgress
	if err := f.st.SaveTask(&task); err != nil {
		t.Fatal(err)
	}
	err = f.tm.UndoVerdict(v.ID)
	if !errors.As(err, &cse) || !strings.Contains(err.Error(), task.Ref()+" already started") {
		t.Fatalf("undo after a start: %v", err)
	}
	if other, _ := f.st.GetTask(ids[1]); other.Status != store.StatusQueued {
		t.Fatalf("a refused undo archived %s", other.Ref())
	}
}

func TestAcceptReserveTask(t *testing.T) {
	f := setup(t)
	tp, _ := debatedTopic(t, f)
	v := doneVerdict(t, f, tp)
	cards, _ := f.st.TopicCards(tp.ID)
	var sign store.BrainstormCard
	for _, c := range cards {
		if c.Kind == store.CardSignoff && c.AgentID == f.vera.ID {
			sign = c
		}
	}
	var cse CardStateError
	if err := f.tm.AcceptReserveTask(sign.ID); !errors.As(err, &cse) {
		t.Fatalf("a sign-off not done: %v", err)
	}
	run := startCard(t, f, f.vera, sign)
	in := mcp.BrainstormSignoffInput{Status: "reserve", Note: "Needs a fallback.", Task: &mcp.TaskProposal{Title: "Add fallback", Description: "Rollback on desync."}}
	if _, err := f.tm.BrainstormSignoff(f.caller(t, run), in); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.AcceptReserveTask(sign.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetVerdict(v.ID)
	if len(got.Tasks) != 1 || got.Tasks[0].Owner != f.vera.ID || got.Tasks[0].Title != "Add fallback" || got.Tasks[0].Off {
		t.Fatalf("tasks: %+v", got.Tasks)
	}
	if c := cardOf(t, f, sign.ID); !strings.Contains(string(c.Data), `"accepted":true`) {
		t.Fatalf("sign-off data: %s", c.Data)
	}
	if err := f.tm.AcceptReserveTask(sign.ID); !errors.As(err, &cse) {
		t.Fatalf("added twice: %v", err)
	}
	ids, err := f.tm.AcceptVerdict(v.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("accept: %v %v", ids, err)
	}
}

func TestEditVerdictMarksSignoffs(t *testing.T) {
	f := setup(t)
	tp, _ := debatedTopic(t, f)
	v := doneVerdict(t, f, tp)
	var be BrainstormError
	if err := f.tm.EditVerdict(v.ID, " ", []string{"x"}); !errors.As(err, &be) {
		t.Fatalf("empty headline: %v", err)
	}
	if err := f.tm.EditVerdict(v.ID, "x", nil); !errors.As(err, &be) {
		t.Fatalf("no decisions: %v", err)
	}
	if err := f.tm.EditVerdict(v.ID, "x", []string{strings.Repeat("a", 301)}); !errors.As(err, &be) {
		t.Fatalf("a long decision: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := f.tm.EditVerdict(v.ID, " Go lockstep now ", []string{"Use lockstep everywhere", "Keep replays", "Write docs"}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetVerdict(v.ID)
	if !got.Edited || got.EditedAt == nil || got.Headline != "Go lockstep now" || len(got.Decisions) != 3 {
		t.Fatalf("verdict: %+v", got)
	}
	// the sources of the lines that stay keep theirs; a new line has none
	if len(got.Decisions[0].Sources) != 1 || got.Decisions[0].Sources[0] != f.vera.ID || len(got.Decisions[2].Sources) != 0 {
		t.Fatalf("sources: %+v", got.Decisions)
	}
	// the sign-offs were created before the edit: the UI shows them "signed before your edit"
	cards, _ := f.st.TopicCards(tp.ID)
	for _, c := range cards {
		if c.Kind == store.CardSignoff && !c.UpdatedAt.Before(*got.EditedAt) {
			t.Fatalf("sign-off %d updated %v, edit %v", c.ID, c.UpdatedAt, got.EditedAt)
		}
	}
}

func TestWaitingOnUser(t *testing.T) {
	f := setup(t)
	withModerator(f)
	// a dispute without a choice
	tp1 := topicWith(t, f, f.rook, f.vera)
	r1, _, err := f.tm.NewRound(tp1.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp1.ID, r1.ID)
	m := finishModeration(t, f, r1.ID, dispute(f))
	// a verdict ready, not accepted
	tp2 := store.BrainstormTopic{ProjectID: f.p.ID, Name: "Two", Participants: []int64{f.rook.ID, f.vera.ID}}
	if err := f.st.CreateTopic(&tp2); err != nil {
		t.Fatal(err)
	}
	r2, _, err := f.tm.NewRound(tp2.ID, "Two?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp2.ID, r2.ID)
	finishModeration(t, f, r2.ID, store.BrainstormModeration{Points: []store.ModPoint{{Text: "x", Kind: "common", Agents: []int64{f.rook.ID}}}})
	v := doneVerdict(t, f, tp2)
	// nothing waiting
	tp3 := store.BrainstormTopic{ProjectID: f.p.ID, Name: "Three", Participants: []int64{f.rook.ID}}
	if err := f.st.CreateTopic(&tp3); err != nil {
		t.Fatal(err)
	}

	got, err := f.tm.WaitingOnUser(f.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got[tp1.ID] != 1 || got[tp2.ID] != 1 || got[tp3.ID] != 0 {
		t.Fatalf("waiting: %v", got)
	}
	zero := 0
	if err := f.tm.SetChoice(m.ID, &zero); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tm.AcceptVerdict(v.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.tm.WaitingOnUser(f.p.ID); got[tp1.ID] != 0 || got[tp2.ID] != 0 {
		t.Fatalf("after deciding: %v", got)
	}
}

func TestDebateMarkdown(t *testing.T) {
	f := setup(t)
	tp, r := debatedTopic(t, f)
	cards, _ := f.st.TopicCards(tp.ID)
	for _, c := range cards {
		if c.AgentID == f.vera.ID && len(c.Fragments) > 0 {
			if err := f.st.SetFragmentSelected(c.Fragments[0].ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	react := kindCard(t, f, tp, f.rook, store.RoundReact, store.CardReaction)
	if err := f.st.SetCardState(react.ID, store.CardRunning, "r", ""); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf(`{"items":[{"to":%d,"tone":"dispute","text":"Lockstep stalls on lag."}]}`, f.vera.ID)
	if err := f.st.FinishCardData(react.ID, "for rollback", "", []byte(data)); err != nil {
		t.Fatal(err)
	}
	_ = r

	name, body, err := f.tm.BrainstormMarkdown(tp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("brainstorm-%d-netcode.md", tp.ID); name != want {
		t.Fatalf("name: %q", name)
	}
	md := string(body)
	for _, want := range []string{"# Netcode", "How do we sync?", "where we stand", "Answer of Vera", "Lockstep stalls on lag.", "Vera", "Rook"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q:\n%s", want, md)
		}
	}
	if !strings.Contains(md, "## Selected fragments") {
		t.Fatalf("no selection section:\n%s", md)
	}
	m, err := f.tm.SendToLead(tp.ID, f.lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	if link := fmt.Sprintf("Topic: #/p/%d/brainstorm/%d", f.p.ID, tp.ID); !strings.Contains(m.Text, link) || !strings.Contains(m.Text, "Answer of Vera") {
		t.Fatalf("message: %q", m.Text)
	}

	// with a verdict, the summary is the verdict
	doneVerdict(t, f, tp, mcp.VerdictTaskIn{Owner: "Vera", Title: "Build lockstep"})
	_, body, err = f.tm.BrainstormMarkdown(tp.ID)
	if err != nil {
		t.Fatal(err)
	}
	md = string(body)
	for _, want := range []string{"## Verdict", "Go lockstep", "Use lockstep", "Build lockstep"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "## Selected fragments") {
		t.Fatalf("the selection shows next to the verdict:\n%s", md)
	}
	if _, err := f.tm.SendToLead(tp.ID, f.rook.ID); err == nil {
		t.Fatal("a worker received the summary")
	}
}

func TestSendToLeadNeedsSomething(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	roundFor(t, f, tp, f.rook)
	var be BrainstormError
	if _, err := f.tm.SendToLead(tp.ID, f.lead.ID); !errors.As(err, &be) {
		t.Fatalf("nothing to send: %v", err)
	}
}

// A crash between a moderation done and the next automatic round: Recover starts that round, once.
func TestRecoverContinuesAutoSequence(t *testing.T) {
	f := setup(t)
	withModerator(f)
	tp := topicWith(t, f, f.rook, f.vera)
	r, _, err := f.tm.NewRound(tp.ID, "How?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	finishRoundCards(t, f, tp.ID, r.ID)
	cur, _, _ := f.st.RoundModeration(r.ID)
	// the moderation is saved, but ModerationDone never ran
	if err := f.st.FinishModeration(cur.ID, store.BrainstormModeration{Headline: "h",
		Points: []store.ModPoint{{Text: "x", Kind: "disputed", Agents: []int64{f.rook.ID}}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.Recover(); err != nil {
		t.Fatal(err)
	}
	rounds := roundsOf(t, f, tp.ID)
	if len(rounds) != 2 || rounds[1].Kind != store.RoundReact || !rounds[1].Auto {
		t.Fatalf("rounds after recover: %+v", rounds)
	}
	if err := f.tm.Recover(); err != nil {
		t.Fatal(err)
	}
	if rounds = roundsOf(t, f, tp.ID); len(rounds) != 2 {
		t.Fatalf("a second recover added a round: %d", len(rounds))
	}
}

// The moderator may name an agent that answered the round and then left the topic.
func TestModerationNamesRoundAuthors(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	r := roundFor(t, f, tp, f.rook)
	doneAnswer(t, f, tp, r.RoundID, f.vera, "Lockstep", "Wait.")
	tp.Participants = []int64{f.rook.ID}
	if err := f.st.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	m, err := f.st.AddModeration(tp.ID, r.RoundID)
	if err != nil {
		t.Fatal(err)
	}
	in, err := f.tm.moderationInput(tp, m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(in.Turn, "Participants: Rook, Vera") {
		t.Fatalf("turn:\n%s", in.Turn)
	}
}

// trigger installs a SQLite trigger that makes the given statement fail (a write that breaks on purpose).
func trigger(t *testing.T, f *fixture, ddl string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(ddl); err != nil {
		t.Fatal(err)
	}
}

// acceptReady: a topic with Rook and Vera and a written verdict with the given tasks.
func acceptReady(t *testing.T, f *fixture, tasks ...mcp.VerdictTaskIn) (store.BrainstormTopic, store.BrainstormVerdict) {
	t.Helper()
	tp, _ := debatedTopic(t, f)
	return tp, doneVerdict(t, f, tp, tasks...)
}

func liveTasks(t *testing.T, f *fixture) []store.Task {
	t.Helper()
	tasks, err := f.st.ListTasks(f.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Task
	for _, x := range tasks {
		if x.Status != store.StatusArchived {
			out = append(out, x)
		}
	}
	return out
}

// An owner that left: the task goes to the root lead, in Queued, even on a project with stages.
func TestAcceptOwnerLeftGoesToRoot(t *testing.T) {
	f := setup(t)
	if _, err := f.st.SaveStages(f.p.ID, []store.Stage{{Name: "Build", Kind: store.KindWork, AgentIDs: []int64{f.rook.ID}}}); err != nil {
		t.Fatal(err)
	}
	_, v := acceptReady(t, f, mcp.VerdictTaskIn{Owner: "Vera", Title: "Build lockstep"})
	vera := f.vera
	vera.Detached, vera.ParentID = true, nil
	if err := f.st.UpdateAgent(vera); err != nil {
		t.Fatal(err)
	}
	ids, err := f.tm.AcceptVerdict(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	task, _ := f.st.GetTask(ids[0])
	if task.AssigneeID != f.lead.ID || task.StageID != nil || task.Status != store.StatusQueued {
		t.Fatalf("task: %+v", task)
	}
}

// With no root to take it, accept refuses before it creates anything.
func TestAcceptRefusesWithNobodyToTakeIt(t *testing.T) {
	f := setup(t)
	_, v := acceptReady(t, f, mcp.VerdictTaskIn{Owner: "Rook", Title: "Fine"}, mcp.VerdictTaskIn{Owner: "Vera", Title: "Build lockstep"})
	for _, a := range []store.Agent{f.vera, f.lead} {
		a.Detached, a.ParentID = true, nil
		if err := f.st.UpdateAgent(a); err != nil {
			t.Fatal(err)
		}
	}
	before := len(liveTasks(t, f))
	_, err := f.tm.AcceptVerdict(v.ID)
	var be BrainstormError
	if !errors.As(err, &be) || !strings.Contains(err.Error(), `Nobody can take "Build lockstep"`) {
		t.Fatalf("accept: %v", err)
	}
	if n := len(liveTasks(t, f)); n != before {
		t.Fatalf("tasks created: %d -> %d", before, n)
	}
}

// A task that cannot be created undoes the ones made before it, through the delete path (history, notes).
func TestAcceptRollsBackThroughArchive(t *testing.T) {
	f := setup(t)
	_, v := acceptReady(t, f, mcp.VerdictTaskIn{Owner: "Vera", Title: "First"}, mcp.VerdictTaskIn{Owner: "Rook", Title: "Boom"})
	trigger(t, f, `CREATE TRIGGER no_boom BEFORE INSERT ON tasks WHEN NEW.title = 'Boom' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	if _, err := f.tm.AcceptVerdict(v.ID); err == nil {
		t.Fatal("accept went through")
	}
	assertRolledBack(t, f, v)
}

// A topic that cannot be marked decided after the tasks were made undoes them and the accept.
func TestAcceptRollsBackWhenTheTopicFails(t *testing.T) {
	f := setup(t)
	_, v := acceptReady(t, f, mcp.VerdictTaskIn{Owner: "Vera", Title: "First"})
	trigger(t, f, `CREATE TRIGGER no_decide BEFORE UPDATE OF status ON brainstorm_topics WHEN NEW.status = 'decided' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	if _, err := f.tm.AcceptVerdict(v.ID); err == nil {
		t.Fatal("accept went through")
	}
	assertRolledBack(t, f, v)
}

func assertRolledBack(t *testing.T, f *fixture, v store.BrainstormVerdict) {
	t.Helper()
	var tasks []store.Task // ListTasks leaves the archived ones out: read them one by one
	for id := int64(1); ; id++ {
		x, err := f.st.GetTask(id)
		if err != nil {
			break
		}
		tasks = append(tasks, x)
	}
	if len(tasks) == 0 {
		t.Fatal("no task was made")
	}
	for _, x := range tasks {
		if x.Status != store.StatusArchived {
			t.Fatalf("%s left %s", x.Ref(), x.Status)
		}
		evs, _ := f.st.ListTaskEvents(x.ID)
		if !slices.ContainsFunc(evs, func(e store.TaskEvent) bool { return e.Kind == "deleted" }) {
			t.Fatalf("%s archived outside the delete path: %+v", x.Ref(), evs)
		}
	}
	if got, _ := f.st.GetVerdict(v.ID); got.AcceptedAt != nil || len(got.TaskIDs) != 0 {
		t.Fatalf("verdict left accepted: %+v", got)
	}
}

func TestReserveTaskCap(t *testing.T) {
	f := setup(t)
	var tasks []mcp.VerdictTaskIn
	for i := 0; i < 8; i++ {
		tasks = append(tasks, mcp.VerdictTaskIn{Owner: "Rook", Title: fmt.Sprintf("Task %d", i+1)})
	}
	tp, _ := acceptReady(t, f, tasks...)
	sign := reserveSignoff(t, f, tp)
	var be BrainstormError
	if err := f.tm.AcceptReserveTask(sign.ID); !errors.As(err, &be) || !strings.Contains(err.Error(), "8 tasks") {
		t.Fatalf("a ninth task: %v", err)
	}
	if c := cardOf(t, f, sign.ID); strings.Contains(string(c.Data), `"accepted":true`) {
		t.Fatal("refused, but marked accepted")
	}
}

func TestReserveTaskNotMarkedWhenVerdictFails(t *testing.T) {
	f := setup(t)
	tp, _ := acceptReady(t, f)
	sign := reserveSignoff(t, f, tp)
	trigger(t, f, `CREATE TRIGGER no_verdict BEFORE UPDATE ON brainstorm_verdicts BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	if err := f.tm.AcceptReserveTask(sign.ID); err == nil {
		t.Fatal("accepted with the verdict unsaved")
	}
	if c := cardOf(t, f, sign.ID); strings.Contains(string(c.Data), `"accepted":true`) {
		t.Fatal("the sign-off says accepted, the verdict does not have the task")
	}
}

// reserveSignoff: Vera signs the topic's latest verdict with a reserve and a proposed task.
func reserveSignoff(t *testing.T, f *fixture, tp store.BrainstormTopic) store.BrainstormCard {
	t.Helper()
	cards, _ := f.st.TopicCards(tp.ID)
	for _, c := range cards {
		if c.Kind == store.CardSignoff && c.AgentID == f.vera.ID && c.Status == store.CardWaiting {
			run := startCard(t, f, f.vera, c)
			in := mcp.BrainstormSignoffInput{Status: "reserve", Note: "Needs a fallback.", Task: &mcp.TaskProposal{Title: "Add fallback"}}
			if _, err := f.tm.BrainstormSignoff(f.caller(t, run), in); err != nil {
				t.Fatal(err)
			}
			return cardOf(t, f, c.ID)
		}
	}
	t.Fatal("no sign-off for Vera")
	return store.BrainstormCard{}
}

// Only the topic's latest verdict can be edited, ticked, extended or undone.
func TestOnlyLatestVerdict(t *testing.T) {
	f := setup(t)
	tp, old := acceptReady(t, f, mcp.VerdictTaskIn{Owner: "Vera", Title: "Build lockstep"})
	sign := reserveSignoff(t, f, tp)
	if _, err := f.tm.AcceptVerdict(old.ID); err != nil {
		t.Fatal(err)
	}
	doneVerdict(t, f, tp) // a newer verdict (One more round, then a new verdict)
	var cse CardStateError
	for name, fn := range map[string]func() error{
		"edit":    func() error { return f.tm.EditVerdict(old.ID, "x", []string{"y"}) },
		"task":    func() error { return f.tm.SetVerdictTask(old.ID, old.Tasks[0].Key, true) },
		"reserve": func() error { return f.tm.AcceptReserveTask(sign.ID) },
		"undo":    func() error { return f.tm.UndoVerdict(old.ID) },
	} {
		if err := fn(); !errors.As(err, &cse) || !strings.Contains(err.Error(), "newer verdict") {
			t.Fatalf("%s on an older verdict: %v", name, err)
		}
	}
}

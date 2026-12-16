package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// debateSetup makes a topic with two agents and one answer round.
func debateSetup(t *testing.T) (*Store, BrainstormTopic, BrainstormRound, []BrainstormCard) {
	t.Helper()
	s := newStore(t)
	p, lead := newProject(t, s)
	w := newWorker(t, s, p.ID, "Rook")
	tp := newTopic(t, s, p.ID, "Debate", lead.ID, w.ID)
	r := BrainstormRound{TopicID: tp.ID, Text: "what do we do?"}
	cards, err := s.AddRound(&r, tp.Participants)
	if err != nil {
		t.Fatal(err)
	}
	return s, tp, r, cards
}

func fragsOf(labels ...string) []BrainstormFragment {
	out := []BrainstormFragment{}
	for _, l := range labels {
		out = append(out, BrainstormFragment{Label: l, Text: "text of " + l})
	}
	return out
}

func TestDebateSchema(t *testing.T) {
	s, tp, r, cards := debateSetup(t)
	got, err := s.GetTopic(tp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AutoRounds != 3 || got.Status != TopicOpen || got.DecidedAt != nil {
		t.Fatalf("topic = %+v", got)
	}
	rounds, _ := s.TopicRounds(tp.ID)
	if len(rounds) != 1 || rounds[0].Kind != RoundAsk || rounds[0].Auto || rounds[0].Selection {
		t.Fatalf("rounds = %+v", rounds)
	}
	c, err := s.GetCard(cards[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(c.Data) != `{}` || len(c.Fragments) != 0 || c.Fragments == nil || c.Superseded || c.VerdictID != nil {
		t.Fatalf("card = %+v", c)
	}
	if c.Kind != CardAnswer || c.RoundID != r.ID {
		t.Fatalf("kind = %q", c.Kind)
	}
	// a card added directly with no Data still reads as valid JSON
	extra := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[0].AgentID}
	if err := s.AddCard(&extra); err != nil {
		t.Fatal(err)
	}
	all, _ := s.TopicCards(tp.ID)
	for _, c := range all {
		if !json.Valid(c.Data) {
			t.Fatalf("invalid data %q", c.Data)
		}
	}
}

func TestAddRoundKind(t *testing.T) {
	s, tp, _, _ := debateSetup(t)
	r := BrainstormRound{TopicID: tp.ID, Text: "react", Kind: RoundReact, Auto: true, Selection: true}
	cards, err := s.AddRoundKind(&r, tp.Participants, CardReaction)
	if err != nil || len(cards) != 2 || cards[0].Kind != CardReaction {
		t.Fatalf("cards=%+v err=%v", cards, err)
	}
	rounds, _ := s.TopicRounds(tp.ID)
	last := rounds[len(rounds)-1]
	if last.Kind != RoundReact || !last.Auto || !last.Selection {
		t.Fatalf("round = %+v", last)
	}
}

func TestFinishAnswerFragments(t *testing.T) {
	s, _, _, cards := debateSetup(t)
	id := cards[0].ID
	if err := s.FinishAnswer(id, "stance", "Title", "sum", "basis", fragsOf("A", "B", "C")); !errors.Is(err, ErrConflict) {
		t.Fatalf("not running: err = %v", err)
	}
	if err := s.SetCardState(id, CardRunning, "run1", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAnswer(id, "for it", "Title", "sum", "basis", fragsOf("A", "B", "C")); err != nil {
		t.Fatal(err)
	}
	c, _ := s.GetCard(id)
	if c.Status != CardDone || c.Kind != CardAnswer || c.Stance != "for it" || c.Title != "Title" || c.Summary != "sum" || c.Basis != "basis" {
		t.Fatalf("card = %+v", c)
	}
	if len(c.Fragments) != 3 || c.Fragments[0].Label != "A" || c.Fragments[2].Label != "C" || c.Fragments[1].Pos != 1 || c.Fragments[0].CardID != id {
		t.Fatalf("fragments = %+v", c.Fragments)
	}
	if err := s.FinishAnswer(id, "x", "x", "x", "x", fragsOf("Z")); !errors.Is(err, ErrConflict) {
		t.Fatalf("second finish: err = %v", err)
	}
	if c2, _ := s.GetCard(id); len(c2.Fragments) != 3 {
		t.Fatalf("fragments changed: %+v", c2.Fragments)
	}
}

func TestFinishCardData(t *testing.T) {
	s, _, _, cards := debateSetup(t)
	id := cards[0].ID
	if err := s.FinishCardData(id, "agree", "text", json.RawMessage(`{"note":"ok"}`)); err != nil {
		t.Fatal(err)
	}
	c, _ := s.GetCard(id)
	if c.Status != CardDone || c.Stance != "agree" || c.Text != "text" || string(c.Data) != `{"note":"ok"}` {
		t.Fatalf("card = %+v", c)
	}
}

func TestSelection(t *testing.T) {
	s, tp, _, cards := debateSetup(t)
	for i, c := range cards {
		if err := s.SetCardState(c.ID, CardRunning, "r", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishAnswer(c.ID, "s", "t", "m", "b", fragsOf("a"+string(rune('0'+i)), "b"+string(rune('0'+i)))); err != nil {
			t.Fatal(err)
		}
	}
	c0, _ := s.GetCard(cards[0].ID)
	c1, _ := s.GetCard(cards[1].ID)
	if err := s.SetFragmentSelected(c1.Fragments[1].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SelectCardFragments(c0.ID, true); err != nil {
		t.Fatal(err)
	}
	sel, err := s.SelectedFragments(tp.ID)
	if err != nil || len(sel) != 3 {
		t.Fatalf("sel = %+v err=%v", sel, err)
	}
	if sel[0].CardID != c0.ID || sel[0].Pos != 0 || sel[1].Pos != 1 || sel[2].CardID != c1.ID {
		t.Fatalf("order = %+v", sel)
	}
	sel0 := sel[0].ID
	if err := s.SupersedeCard(c0.ID); err != nil {
		t.Fatal(err)
	}
	sel, _ = s.SelectedFragments(tp.ID)
	if len(sel) != 1 {
		t.Fatalf("after supersede: %+v", sel)
	}
	if got, _ := s.GetCard(c0.ID); !got.Superseded {
		t.Fatal("not superseded")
	}
	// a fragment of a superseded answer is never part of the selection, even when it is ticked again
	if err := s.SetFragmentSelected(sel0, true); err != nil {
		t.Fatal(err)
	}
	if sel, _ = s.SelectedFragments(tp.ID); len(sel) != 1 {
		t.Fatalf("superseded fragment selected: %+v", sel)
	}
	if err := s.SetFragmentSelected(sel0, false); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSelection(tp.ID); err != nil {
		t.Fatal(err)
	}
	if sel, _ = s.SelectedFragments(tp.ID); len(sel) != 0 {
		t.Fatalf("after clear: %+v", sel)
	}
	if err := s.SelectCardFragments(c1.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SelectCardFragments(c1.ID, false); err != nil {
		t.Fatal(err)
	}
	if sel, _ = s.SelectedFragments(tp.ID); len(sel) != 0 {
		t.Fatalf("after deselect all: %+v", sel)
	}
	if err := s.SetFragmentSelected(99999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestModerationRoundTrip(t *testing.T) {
	s, tp, r, _ := debateSetup(t)
	m, err := s.AddModeration(tp.ID, r.ID)
	if err != nil || m.Status != "waiting" || m.Points == nil || m.Prompts == nil {
		t.Fatalf("m = %+v err=%v", m, err)
	}
	if err := s.SetModerationState(m.ID, "running", "run9", ""); err != nil {
		t.Fatal(err)
	}
	m.Headline = "Mostly aligned"
	m.Points = []ModPoint{{Text: "p1", Kind: "common", Agents: []int64{1, 2}}, {Text: "p2", Kind: "disputed", Agents: []int64{1}}}
	m.Dispute = &ModDispute{Question: "which?", Options: []ModOption{{Agent: 1, Title: "A", Text: "ta"}, {Agent: 2, Title: "B", Text: "tb"}}}
	m.Prompts = []string{"why?", "how?"}
	m.CostUSD = 0.012
	if err := s.FinishModeration(m.ID, m); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModerationChoice(m.ID, intPtr(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkModerationStale(r.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetModeration(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "done" || got.Headline != "Mostly aligned" || len(got.Points) != 2 || got.Points[0].Agents[1] != 2 ||
		got.Dispute == nil || len(got.Dispute.Options) != 2 || got.Dispute.Options[1].Title != "B" ||
		len(got.Prompts) != 2 || got.Choice == nil || *got.Choice != 1 || !got.Stale || got.CostUSD != 0.012 {
		t.Fatalf("got = %+v", got)
	}
	byRound, ok, err := s.RoundModeration(r.ID)
	if err != nil || !ok || byRound.ID != m.ID {
		t.Fatalf("round moderation = %+v ok=%v err=%v", byRound, ok, err)
	}
	if _, ok, _ := s.RoundModeration(99999); ok {
		t.Fatal("unexpected moderation")
	}
	if all, _ := s.TopicModerations(tp.ID); len(all) != 1 {
		t.Fatalf("all = %+v", all)
	}
	if err := s.SetModerationChoice(m.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetModeration(m.ID); got.Choice != nil {
		t.Fatal("choice not cleared")
	}
	// no dispute: reads as nil, empty lists stay non-nil
	m2, _ := s.AddModeration(tp.ID, r.ID)
	if err := s.FinishModeration(m2.ID, BrainstormModeration{Headline: "h"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetModeration(m2.ID); got.Dispute != nil || got.Points == nil || got.Prompts == nil {
		t.Fatalf("got = %+v", got)
	}
	// requeue
	_ = s.SetModerationState(m2.ID, "running", "r", "")
	if err := s.RequeueRunningModerations(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetModeration(m2.ID); got.Status != "waiting" || got.RunID != "" {
		t.Fatalf("got = %+v", got)
	}
}

func intPtr(i int) *int { return &i }

func TestWaitingModerationsAndCost(t *testing.T) {
	s, tp, r, _ := debateSetup(t)
	a, _ := s.AddModeration(tp.ID, r.ID)
	b, _ := s.AddModeration(tp.ID, r.ID)
	if err := s.SetModerationState(b.ID, "running", "r", ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.WaitingModerations(tp.ProjectID)
	if err != nil || len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("waiting = %+v err=%v", got, err)
	}
	if got, _ := s.WaitingModerations(tp.ProjectID + 1); len(got) != 0 {
		t.Fatalf("other project = %+v", got)
	}
	for _, c := range []float64{0.01, 0.02} {
		if err := s.AddModerationCost(a.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.GetModeration(a.ID); got.CostUSD < 0.0299 || got.CostUSD > 0.0301 {
		t.Fatalf("cost = %v", got.CostUSD)
	}
	if err := s.AddModerationCost(99999, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v", err)
	}
	tp.Archived = true
	if err := s.UpdateTopic(tp); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WaitingModerations(tp.ProjectID); len(got) != 0 {
		t.Fatalf("archived topic = %+v", got)
	}
}

func TestVerdictRoundTrip(t *testing.T) {
	s, tp, r, cards := debateSetup(t)
	v1 := BrainstormVerdict{TopicID: tp.ID, AuthorID: cards[0].AgentID, Headline: "first",
		Decisions: []VerdictDecision{{Text: "d", Sources: []int64{0, cards[1].AgentID}}},
		Tasks:     []VerdictTask{{Key: "k1", Owner: cards[1].AgentID, Title: "t", Description: "dd"}}}
	card := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[0].AgentID}
	if err := s.AddVerdict(&v1, &card); err != nil {
		t.Fatal(err)
	}
	if v1.ID == 0 || card.ID == 0 || card.Kind != CardVerdict || card.VerdictID == nil || *card.VerdictID != v1.ID || v1.CardID != card.ID {
		t.Fatalf("v=%+v card=%+v", v1, card)
	}
	gc, _ := s.GetCard(card.ID)
	if gc.Kind != CardVerdict || gc.VerdictID == nil || *gc.VerdictID != v1.ID {
		t.Fatalf("stored card = %+v", gc)
	}
	v2 := BrainstormVerdict{TopicID: tp.ID, AuthorID: cards[0].AgentID, Headline: "second"}
	card2 := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[0].AgentID}
	if err := s.AddVerdict(&v2, &card2); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.LatestVerdict(tp.ID)
	if err != nil || !ok || got.ID != v2.ID || got.Headline != "second" || got.Decisions == nil || got.Excluded == nil || got.Tasks == nil || got.TaskIDs == nil {
		t.Fatalf("latest = %+v ok=%v err=%v", got, ok, err)
	}
	first, err := s.GetVerdict(v1.ID)
	if err != nil || len(first.Decisions) != 1 || first.Decisions[0].Sources[0] != 0 || first.Tasks[0].Key != "k1" {
		t.Fatalf("first = %+v err=%v", first, err)
	}
	first.Edited = true
	first.Tasks[0].Off = true
	first.Excluded = []VerdictExcluded{{Agent: 2, Text: "x", Why: "y"}}
	first.TaskIDs = []int64{5, 6}
	if err := s.SaveVerdict(first); err != nil {
		t.Fatal(err)
	}
	back, _ := s.GetVerdict(v1.ID)
	if !back.Edited || back.EditedAt == nil || !back.Tasks[0].Off || len(back.Excluded) != 1 || len(back.TaskIDs) != 2 {
		t.Fatalf("back = %+v", back)
	}
	if _, ok, _ := s.LatestVerdict(99999); ok {
		t.Fatal("unexpected verdict")
	}
}

func TestSetTopicStatus(t *testing.T) {
	s, tp, _, _ := debateSetup(t)
	if err := s.SetTopicStatus(tp.ID, TopicDecided); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTopic(tp.ID)
	if got.Status != TopicDecided || got.DecidedAt == nil {
		t.Fatalf("got = %+v", got)
	}
	if err := s.SetTopicStatus(tp.ID, TopicOpen); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTopic(tp.ID)
	if got.Status != TopicOpen || got.DecidedAt != nil {
		t.Fatalf("got = %+v", got)
	}
}

// reactionRound makes a topic with three agents and a reaction round with one card each, in that order.
func reactionRound(t *testing.T) (*Store, []Agent, []BrainstormCard) {
	t.Helper()
	s := newStore(t)
	p, lead := newProject(t, s)
	a := newWorker(t, s, p.ID, "Rook")
	b := newWorker(t, s, p.ID, "Vera")
	tp := newTopic(t, s, p.ID, "Debate", lead.ID, a.ID, b.ID)
	r := BrainstormRound{TopicID: tp.ID, Text: "answer each other", Kind: RoundReact}
	cards, err := s.AddRoundKind(&r, []int64{lead.ID, a.ID, b.ID}, CardReaction)
	if err != nil {
		t.Fatal(err)
	}
	return s, []Agent{lead, a, b}, cards
}

// nextID returns the id of the agent's next card, 0 when none.
func nextID(t *testing.T, s *Store, agentID int64) int64 {
	t.Helper()
	c, ok, err := s.NextCard(agentID, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return 0
	}
	return c.ID
}

// The reaction cards of a round are released one at a time: each waits until the earlier ones are terminal.
func TestReactionCardsInOrder(t *testing.T) {
	s, agents, cards := reactionRound(t)
	want := func(first, second, third int64) {
		t.Helper()
		got := []int64{nextID(t, s, agents[0].ID), nextID(t, s, agents[1].ID), nextID(t, s, agents[2].ID)}
		if got[0] != first || got[1] != second || got[2] != third {
			t.Fatalf("next cards: %v, want [%d %d %d]", got, first, second, third)
		}
	}
	want(cards[0].ID, 0, 0)
	// running is not terminal: the second still waits
	if err := s.SetCardState(cards[0].ID, CardRunning, "r1", ""); err != nil {
		t.Fatal(err)
	}
	want(0, 0, 0)
	if err := s.FinishCardData(cards[0].ID, "agrees", "fine", nil); err != nil {
		t.Fatal(err)
	}
	want(0, cards[1].ID, 0)
	// a failed earlier card releases the next one
	if err := s.SetCardState(cards[1].ID, CardFailed, "", "boom"); err != nil {
		t.Fatal(err)
	}
	want(0, 0, cards[2].ID)
	// answer cards are not ordered: an answer round starts for everyone at once
	r := BrainstormRound{TopicID: cards[0].TopicID, Text: "next"}
	answers, err := s.AddRound(&r, []int64{agents[0].ID, agents[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := nextID(t, s, agents[1].ID); got != answers[1].ID {
		t.Fatalf("answer card: %d, want %d", got, answers[1].ID)
	}
}

func TestRoundComplete(t *testing.T) {
	s, tp, r, cards := debateSetup(t)
	complete := func(roundID int64, want bool) {
		t.Helper()
		got, err := s.RoundComplete(roundID)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("RoundComplete(%d) = %v, want %v", roundID, got, want)
		}
	}
	complete(r.ID, false)
	if err := s.SetCardState(cards[0].ID, CardRunning, "r1", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAnswer(cards[0].ID, "for", "Yes", "sum", "", fragsOf("a")); err != nil {
		t.Fatal(err)
	}
	complete(r.ID, false)
	// skipped counts as terminal
	if err := s.SetCardState(cards[1].ID, CardSkipped, "", ""); err != nil {
		t.Fatal(err)
	}
	complete(r.ID, true)
	// a waiting sign-off card and a waiting verdict card are ignored
	signoff := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[0].AgentID, Kind: CardSignoff}
	if err := s.AddCard(&signoff); err != nil {
		t.Fatal(err)
	}
	v := BrainstormVerdict{TopicID: tp.ID, AuthorID: cards[0].AgentID}
	vc := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[0].AgentID}
	if err := s.AddVerdict(&v, &vc); err != nil {
		t.Fatal(err)
	}
	complete(r.ID, true)
	// a waiting answer counts; once superseded it no longer does
	again := BrainstormCard{TopicID: tp.ID, RoundID: r.ID, AgentID: cards[1].AgentID, Kind: CardAnswer}
	if err := s.AddCard(&again); err != nil {
		t.Fatal(err)
	}
	complete(r.ID, false)
	if err := s.SupersedeCard(again.ID); err != nil {
		t.Fatal(err)
	}
	complete(r.ID, true)
	// a round with no cards is not complete
	empty := BrainstormRound{TopicID: tp.ID, Text: "nobody"}
	if _, err := s.AddRound(&empty, nil); err != nil {
		t.Fatal(err)
	}
	complete(empty.ID, false)
}

func TestTeamOrder(t *testing.T) {
	id := func(i int64) *int64 { return &i }
	// 1 and 4 are roots; 5 -> 1, 3 -> 5, 2 -> 1; 9's lead is not in the list (depth 0)
	in := []Agent{
		{ID: 3, ParentID: id(5)},
		{ID: 9, ParentID: id(42)},
		{ID: 5, ParentID: id(1)},
		{ID: 1},
		{ID: 2, ParentID: id(1)},
		{ID: 4},
	}
	got := []int64{}
	for _, a := range TeamOrder(in) {
		got = append(got, a.ID)
	}
	if want := []int64{1, 4, 9, 2, 5, 3}; !slices.Equal(got, want) {
		t.Fatalf("TeamOrder = %v, want %v", got, want)
	}
	if in[0].ID != 3 {
		t.Fatal("TeamOrder changed its input")
	}
}

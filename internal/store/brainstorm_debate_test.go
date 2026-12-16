package store

import (
	"encoding/json"
	"errors"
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

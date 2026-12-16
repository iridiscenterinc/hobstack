package team

import (
	"encoding/json"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// kindCard adds a waiting card of the given kind for the agent in a new round of the topic.
func kindCard(t *testing.T, f *fixture, tp store.BrainstormTopic, a store.Agent, roundKind, cardKind string) store.BrainstormCard {
	t.Helper()
	r := store.BrainstormRound{TopicID: tp.ID, Kind: roundKind}
	cards, err := f.st.AddRoundKind(&r, []int64{a.ID}, cardKind)
	if err != nil {
		t.Fatal(err)
	}
	return cards[0]
}

// doneAnswer adds a finished answer card with one fragment.
func doneAnswer(t *testing.T, f *fixture, tp store.BrainstormTopic, roundID int64, a store.Agent, title, frag string) store.BrainstormCard {
	t.Helper()
	c := store.BrainstormCard{TopicID: tp.ID, RoundID: roundID, AgentID: a.ID, Status: store.CardRunning, Kind: store.CardAnswer}
	if err := f.st.AddCard(&c); err != nil {
		t.Fatal(err)
	}
	if err := f.st.FinishAnswer(c.ID, "stance", title, "summary", "", []store.BrainstormFragment{{Label: "Main", Text: frag}}); err != nil {
		t.Fatal(err)
	}
	return cardOf(t, f, c.ID)
}

func goodAnswer() mcp.BrainstormAnswerInput {
	return mcp.BrainstormAnswerInput{Stance: " for rollback ", Title: "Rollback netcode", Summary: "Predict and roll back.",
		Basis: "net/sync.go", Fragments: []mcp.FragmentInput{{Label: "Predict", Text: "Predict inputs."}, {Label: "Roll back", Text: "Rewind on mismatch."}}}
}

func TestBrainstormAnswerSaves(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	c := f.caller(t, startCard(t, f, f.rook, card))
	if c.BrainstormKind != store.CardAnswer {
		t.Fatalf("caller kind: %q", c.BrainstormKind)
	}

	// every problem in one error
	bad := goodAnswer()
	bad.Stance = strings.Repeat("s", 41)
	bad.Summary = strings.Repeat("y", 241)
	bad.Fragments[1].Text = strings.Repeat("x", 601)
	_, err := f.tm.BrainstormAnswer(c, bad)
	if err == nil || !strings.Contains(err.Error(), "stance") || !strings.Contains(err.Error(), "summary") ||
		!strings.Contains(err.Error(), "fragments[2].text") {
		t.Fatalf("limits: %v", err)
	}
	if got := cardOf(t, f, card.ID); got.Status != store.CardRunning {
		t.Fatalf("a refused call finished the card: %+v", got)
	}

	if _, err := f.tm.BrainstormAnswer(c, goodAnswer()); err != nil {
		t.Fatal(err)
	}
	got := cardOf(t, f, card.ID)
	if got.Status != store.CardDone || got.Kind != store.CardAnswer || got.Stance != "for rollback" || got.Title != "Rollback netcode" ||
		got.Summary != "Predict and roll back." || got.Basis != "net/sync.go" || len(got.Fragments) != 2 || got.Fragments[1].Label != "Roll back" {
		t.Fatalf("card: %+v", got)
	}
	// answer once
	if _, err := f.tm.BrainstormAnswer(c, goodAnswer()); err == nil || !strings.Contains(err.Error(), "already answered") {
		t.Fatalf("second call: %v", err)
	}
	// the wrong tool for the card
	if _, err := f.tm.BrainstormReact(c, mcp.BrainstormReactInput{Stance: "x", Items: []mcp.ReactItem{{To: "Vera", Tone: "agree", Text: "ok"}}}); err == nil {
		t.Fatal("brainstorm_react on an answer card")
	}
}

// Another answer: when the new answer of the same agent and round is done, the old one is superseded
// and the round's moderation is marked stale.
func TestBrainstormAnswerSupersedes(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	first := roundFor(t, f, tp, f.rook)
	old := doneAnswerFor(t, f, first)
	mod, err := f.st.AddModeration(tp.ID, first.RoundID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.FinishModeration(mod.ID, store.BrainstormModeration{Headline: "All agree"}); err != nil {
		t.Fatal(err)
	}
	next := store.BrainstormCard{TopicID: tp.ID, RoundID: first.RoundID, AgentID: f.rook.ID, Kind: store.CardAnswer}
	if err := f.st.AddCard(&next); err != nil {
		t.Fatal(err)
	}
	run := startCard(t, f, f.rook, next)
	if !strings.Contains(run.Prompt, "different answer") {
		t.Fatalf("the turn does not ask for a different answer:\n%s", run.Prompt)
	}
	if _, err := f.tm.BrainstormAnswer(f.caller(t, run), goodAnswer()); err != nil {
		t.Fatal(err)
	}
	if got := cardOf(t, f, old.ID); !got.Superseded {
		t.Fatalf("old answer: %+v", got)
	}
	if m, _ := f.st.GetModeration(mod.ID); !m.Stale {
		t.Fatal("moderation not stale")
	}
}

// doneAnswerFor finishes a waiting answer card through a run and the tool.
func doneAnswerFor(t *testing.T, f *fixture, card store.BrainstormCard) store.BrainstormCard {
	t.Helper()
	a, err := f.st.GetAgent(card.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	run := startCard(t, f, a, card)
	if _, err := f.tm.BrainstormAnswer(f.caller(t, run), goodAnswer()); err != nil {
		t.Fatal(err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	return cardOf(t, f, card.ID)
}

func TestBrainstormReactRejectsSelfAndUnknown(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	first := roundFor(t, f, tp, f.rook)
	doneAnswer(t, f, tp, first.RoundID, f.vera, "Lockstep", "Same inputs everywhere.")
	card := kindCard(t, f, tp, f.rook, store.RoundReact, store.CardReaction)
	run := startCard(t, f, f.rook, card)
	for _, w := range []string{"Lockstep", "Same inputs everywhere.", "Never react to yourself (Rook)", "brainstorm_react"} {
		if !strings.Contains(run.Prompt, w) {
			t.Fatalf("missing %q in the turn:\n%s", w, run.Prompt)
		}
	}
	c := f.caller(t, run)
	if c.BrainstormKind != store.CardReaction {
		t.Fatalf("caller kind: %q", c.BrainstormKind)
	}
	in := mcp.BrainstormReactInput{Stance: "mostly agree", Items: []mcp.ReactItem{
		{To: "Rook", Tone: "agree", Text: "Me"},
		{To: "Nobody", Tone: "dispute", Text: "Who?"},
		{To: f.lead.Name, Tone: "partial", Text: "Not a participant"},
	}}
	_, err := f.tm.BrainstormReact(c, in)
	if err == nil || !strings.Contains(err.Error(), "yourself") || !strings.Contains(err.Error(), `"Nobody"`) ||
		!strings.Contains(err.Error(), `"`+f.lead.Name+`"`) {
		t.Fatalf("react: %v", err)
	}
	in = mcp.BrainstormReactInput{Stance: "mostly agree", Items: []mcp.ReactItem{{To: " vera ", Tone: "partial", Text: "Lockstep needs determinism."}}}
	if _, err := f.tm.BrainstormReact(c, in); err != nil {
		t.Fatal(err)
	}
	got := cardOf(t, f, card.ID)
	var data struct {
		Items []struct {
			To   int64  `json:"to"`
			Tone string `json:"tone"`
			Text string `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal(got.Data, &data); err != nil {
		t.Fatal(err)
	}
	if got.Status != store.CardDone || got.Stance != "mostly agree" || len(data.Items) != 1 || data.Items[0].To != f.vera.ID ||
		data.Items[0].Tone != "partial" {
		t.Fatalf("card: %+v %s", got, got.Data)
	}
	if _, err := f.tm.BrainstormReact(c, in); err == nil {
		t.Fatal("second reaction")
	}
}

// verdictFor adds a verdict (and its waiting card) written by the agent, in a new round.
func verdictFor(t *testing.T, f *fixture, tp store.BrainstormTopic, roundID int64, a store.Agent) (store.BrainstormVerdict, store.BrainstormCard) {
	t.Helper()
	v := store.BrainstormVerdict{TopicID: tp.ID, AuthorID: a.ID}
	card := store.BrainstormCard{TopicID: tp.ID, RoundID: roundID, AgentID: a.ID}
	if err := f.st.AddVerdict(&v, &card); err != nil {
		t.Fatal(err)
	}
	return v, card
}

func TestVerdictSourcesAndOwners(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	first := roundFor(t, f, tp, f.rook)
	doneAnswer(t, f, tp, first.RoundID, f.vera, "Lockstep", "Same inputs everywhere.")
	v, card := verdictFor(t, f, tp, first.RoundID, f.rook)
	run := startCard(t, f, f.rook, card)
	for _, w := range []string{"Participants: Rook, Vera", "Lockstep", "brainstorm_verdict"} {
		if !strings.Contains(run.Prompt, w) {
			t.Fatalf("missing %q in the turn:\n%s", w, run.Prompt)
		}
	}
	c := f.caller(t, run)
	bad := mcp.BrainstormVerdictInput{Headline: "Go lockstep",
		Decisions: []mcp.VerdictDecisionIn{{Text: "Use lockstep", Sources: []string{"Vera", "Ghost"}}},
		Excluded:  []mcp.ExcludedIn{{Agent: "Nobody", Text: "Rollback", Why: "Too complex"}},
		Tasks:     []mcp.VerdictTaskIn{{Owner: f.lead.Name, Title: "Build lockstep"}}}
	_, err := f.tm.BrainstormVerdict(c, bad)
	if err == nil || !strings.Contains(err.Error(), `"Ghost"`) || !strings.Contains(err.Error(), `"Nobody"`) ||
		!strings.Contains(err.Error(), `"`+f.lead.Name+`"`) {
		t.Fatalf("verdict: %v", err)
	}
	good := mcp.BrainstormVerdictInput{Headline: "Go lockstep",
		Decisions: []mcp.VerdictDecisionIn{{Text: "Use lockstep", Sources: []string{"vera", "you", "Vera"}}},
		Excluded:  []mcp.ExcludedIn{{Agent: "Rook", Text: "Rollback", Why: "Too complex"}},
		Tasks:     []mcp.VerdictTaskIn{{Owner: "Vera", Title: "Build lockstep", Description: "Deterministic sim."}}}
	if _, err := f.tm.BrainstormVerdict(c, good); err != nil {
		t.Fatal(err)
	}
	got, err := f.st.GetVerdict(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Headline != "Go lockstep" || len(got.Decisions) != 1 || len(got.Decisions[0].Sources) != 2 ||
		got.Decisions[0].Sources[0] != f.vera.ID || got.Decisions[0].Sources[1] != 0 ||
		len(got.Excluded) != 1 || got.Excluded[0].Agent != f.rook.ID ||
		len(got.Tasks) != 1 || got.Tasks[0].Owner != f.vera.ID || got.Tasks[0].Key == "" || got.Tasks[0].Off {
		t.Fatalf("verdict: %+v", got)
	}
	if cc := cardOf(t, f, card.ID); cc.Status != store.CardDone {
		t.Fatalf("verdict card: %+v", cc)
	}
	if _, err := f.tm.BrainstormVerdict(c, good); err == nil {
		t.Fatal("second verdict")
	}
}

func TestBrainstormSignoff(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	first := roundFor(t, f, tp, f.rook)
	v, _ := verdictFor(t, f, tp, first.RoundID, f.rook)
	v.Headline = "Go lockstep"
	v.Decisions = []store.VerdictDecision{{Text: "Use lockstep", Sources: []int64{f.vera.ID}}}
	if err := f.st.SaveVerdict(v); err != nil {
		t.Fatal(err)
	}
	card := store.BrainstormCard{TopicID: tp.ID, RoundID: first.RoundID, AgentID: f.vera.ID, Kind: store.CardSignoff, VerdictID: &v.ID}
	if err := f.st.AddCard(&card); err != nil {
		t.Fatal(err)
	}
	run := startCard(t, f, f.vera, card)
	for _, w := range []string{"Go lockstep", "Use lockstep (Vera)", "brainstorm_signoff"} {
		if !strings.Contains(run.Prompt, w) {
			t.Fatalf("missing %q in the turn:\n%s", w, run.Prompt)
		}
	}
	c := f.caller(t, run)
	if _, err := f.tm.BrainstormSignoff(c, mcp.BrainstormSignoffInput{Status: "agree", Task: &mcp.TaskProposal{Title: "x"}}); err == nil {
		t.Fatal("a task with agree")
	}
	in := mcp.BrainstormSignoffInput{Status: "reserve", Note: "Needs a fallback.", Task: &mcp.TaskProposal{Title: "Add fallback", Description: "Rollback when desync."}}
	if _, err := f.tm.BrainstormSignoff(c, in); err != nil {
		t.Fatal(err)
	}
	got := cardOf(t, f, card.ID)
	var data struct {
		Note string `json:"note"`
		Task *struct {
			Title, Description string
			Accepted           bool
		} `json:"task"`
	}
	if err := json.Unmarshal(got.Data, &data); err != nil {
		t.Fatal(err)
	}
	if got.Status != store.CardDone || got.Stance != "reserve" || data.Note != "Needs a fallback." || data.Task == nil ||
		data.Task.Title != "Add fallback" || data.Task.Accepted {
		t.Fatalf("card: %+v %s", got, got.Data)
	}
}

// A run that ends without its tool: an answer takes the final text as one fragment; the others fail with Retry.
func TestFinishCardFallbacks(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook, f.vera)
	card := roundFor(t, f, tp, f.rook)
	run := startCard(t, f, f.rook, card)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "Use rollback netcode\nbecause it hides lag."})
	got := cardOf(t, f, card.ID)
	if got.Status != store.CardDone || got.Kind != store.CardAnswer || got.Title != "Use rollback netcode" ||
		len(got.Fragments) != 1 || got.Fragments[0].Label != "Answer" || !strings.Contains(got.Fragments[0].Text, "hides lag") {
		t.Fatalf("answer: %+v", got)
	}

	_, vc := verdictFor(t, f, tp, card.RoundID, f.vera)
	run = startCard(t, f, f.vera, vc)
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "We go lockstep."})
	if got := cardOf(t, f, vc.ID); got.Status != store.CardFailed || got.Error != "The agent did not call brainstorm_verdict." {
		t.Fatalf("verdict: %+v", got)
	}
	react := kindCard(t, f, tp, f.vera, store.RoundReact, store.CardReaction)
	sign := store.BrainstormCard{TopicID: tp.ID, RoundID: card.RoundID, AgentID: f.rook.ID, Kind: store.CardSignoff, VerdictID: vc.VerdictID}
	if err := f.st.AddCard(&sign); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		card  store.BrainstormCard
		agent store.Agent
		tool  string
	}{{react, f.vera, "brainstorm_react"}, {sign, f.rook, "brainstorm_signoff"}} {
		run := startCard(t, f, x.agent, x.card)
		f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone, Result: "I agree with everyone."})
		if got := cardOf(t, f, x.card.ID); got.Status != store.CardFailed || got.Error != "The agent did not call "+x.tool+"." {
			t.Fatalf("%s: %+v", x.card.Kind, got)
		}
	}
}

// An old waiting card (idea kind) runs as an answer card.
func TestOldWaitingCardRunsAsAnswer(t *testing.T) {
	f := setup(t)
	tp := topicWith(t, f, f.rook)
	first := roundFor(t, f, tp, f.rook)
	old := store.BrainstormCard{TopicID: tp.ID, RoundID: first.RoundID, AgentID: f.rook.ID, Kind: store.CardIdea}
	if err := f.st.AddCard(&old); err != nil {
		t.Fatal(err)
	}
	run := startCard(t, f, f.rook, old)
	if c := f.caller(t, run); c.BrainstormKind != store.CardAnswer || !strings.Contains(run.Prompt, "brainstorm_answer") {
		t.Fatalf("caller %q, turn:\n%s", c.BrainstormKind, run.Prompt)
	}
	if _, err := f.tm.BrainstormAnswer(f.caller(t, run), goodAnswer()); err != nil {
		t.Fatal(err)
	}
	if got := cardOf(t, f, old.ID); got.Kind != store.CardAnswer {
		t.Fatalf("kind: %q", got.Kind)
	}
}

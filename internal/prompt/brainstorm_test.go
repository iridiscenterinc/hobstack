package prompt

import (
	"strings"
	"testing"
)

// debate is a context with two rounds: answers (with a consensus) and reactions.
func debate() DebateContext {
	return DebateContext{
		Topic: "Faster checkout", Description: "Make checkout quicker", Question: "How do we cut checkout time?", Self: "Rook",
		Files: []FileRef{{Name: "mock.png", Path: "/tmp/p/mock.png"}},
		Rounds: []DebateRound{
			{N: 1, Kind: "ask", Consensus: "Everyone wants one-tap pay; storage is disputed.", Answers: []DebateAnswer{
				{Author: "Ada", Stance: "for wallets", Title: "One-tap pay", Summary: "Use wallets.",
					Fragments: []DebateFragment{{Label: "Wallets", Text: "Apple Pay and Google Pay"}}},
				{Author: "Rook", Stance: "server side", Title: "Saved carts", Summary: "Keep carts.",
					Fragments: []DebateFragment{{Label: "Carts", Text: "Store carts in Redis"}}},
			}},
			{N: 2, Kind: "react", Reactions: []DebateReaction{{Author: "Ada", To: "Rook", Tone: "dispute", Text: "Redis is overkill"}}},
		},
		Choices: []string{"Where do carts live? Chosen: In the database (Vera)"},
	}
}

func mustHave(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func mustEnd(t *testing.T, got, tool string) {
	t.Helper()
	if want := "Reply with exactly one " + tool + " call."; !strings.HasSuffix(got, want) {
		t.Errorf("the turn does not end with %q:\n%s", want, got)
	}
}

func TestAnswerTurn(t *testing.T) {
	c := debate()
	c.Message = "Think about mobile"
	got := AnswerTurn(c)
	mustHave(t, got, "Faster checkout", "Make checkout quicker", "How do we cut checkout time?", "/tmp/p/mock.png",
		"It is not work: do not modify any files", "You are Rook", "Apple Pay and Google Pay", "Ada", "One-tap pay",
		"Everyone wants one-tap pay", "Redis is overkill", "In the database (Vera)", "Think about mobile", "1-8 fragments")
	mustEnd(t, got, "brainstorm_answer")
	if strings.Contains(got, "different answer") {
		t.Error("without Another there should be no 'different answer'")
	}

	c.Another = true
	mustHave(t, AnswerTurn(c), "different answer")

	// work only on the selection: the selected fragments with authors, not the whole debate
	c = debate()
	c.OnlySelection = true
	c.Selected = []DebateFragment{{Author: "Ada", Label: "Wallets", Text: "Apple Pay and Google Pay"}}
	got = AnswerTurn(c)
	mustHave(t, got, "Wallets (Ada)", "Apple Pay and Google Pay", "only from the fragments the user selected")
	if strings.Contains(got, "Redis is overkill") {
		t.Errorf("a selection turn lists the whole debate:\n%s", got)
	}
	mustEnd(t, got, "brainstorm_answer")
}

func TestReactTurn(t *testing.T) {
	got := ReactTurn(debate())
	mustHave(t, got, "How do we cut checkout time?", "Apple Pay and Google Pay", "Everyone wants one-tap pay",
		"Redis is overkill", "1-3", "by name", "Never react to yourself (Rook)", "agree, partial or dispute")
	mustEnd(t, got, "brainstorm_react")
}

func TestVerdictTurn(t *testing.T) {
	c := debate()
	c.Selected = []DebateFragment{{Author: "Ada", Label: "Wallets", Text: "Apple Pay and Google Pay"}}
	got := VerdictTurn(c, []string{"Ada", "Rook", "Vera"})
	mustHave(t, got, "How do we cut checkout time?", "Apple Pay and Google Pay", "Everyone wants one-tap pay",
		"Redis is overkill", "In the database (Vera)", "Wallets (Ada)", "Participants: Ada, Rook, Vera",
		"sources", `"you"`, "why", "owner")
	mustEnd(t, got, "brainstorm_verdict")
}

func TestSignoffTurn(t *testing.T) {
	got := SignoffTurn(debate(), "Headline: Wallets first\n- Ship one-tap pay (Ada)")
	mustHave(t, got, "How do we cut checkout time?", "Everyone wants one-tap pay", "Wallets first", "Ship one-tap pay (Ada)",
		"agree", "reserve", "note")
	mustEnd(t, got, "brainstorm_signoff")
}

// Older rounds come with only their consensus; a round without one shows no empty heading.
func TestDebateOlderRoundsAndEmpty(t *testing.T) {
	c := DebateContext{Topic: "T", Question: "Q?", Rounds: []DebateRound{{N: 1, Kind: "ask", Consensus: "Old agreement"}}}
	got := AnswerTurn(c)
	mustHave(t, got, "Round 1", "Old agreement")
	got = AnswerTurn(DebateContext{Topic: "T", Question: "Q?"})
	if strings.Contains(got, "The debate so far") {
		t.Errorf("an empty debate has a heading:\n%s", got)
	}
}

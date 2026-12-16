package prompt

import (
	"fmt"
	"strings"
)

// The turns of a brainstorm debate (spec: Brainstorm as a debate). Each card kind has its turn and its one tool:
// answer -> brainstorm_answer, reaction -> brainstorm_react, verdict -> brainstorm_verdict, signoff -> brainstorm_signoff.

// DebateFragment is one selectable piece of an answer (Author is set where the answer is not around it).
type DebateFragment struct {
	Author, Label, Text string
}

// DebateAnswer is an agent's answer in a round.
type DebateAnswer struct {
	Author, Stance, Title, Summary string
	Fragments                      []DebateFragment
}

// DebateReaction is one reaction item: Author reacts To another participant.
type DebateReaction struct {
	Author, To, Tone, Text string
}

// DebateRound is a round of the debate. A round with no answers and no reactions is an older one,
// shown by its consensus (the moderator's headline) only.
type DebateRound struct {
	N         int
	Kind      string // ask | react
	Text      string // the user's message that opened the round ("" for the first question and for reaction rounds)
	Answers   []DebateAnswer
	Reactions []DebateReaction
	Consensus string
}

// DebateContext is everything an agent sees of a topic in a debate turn.
type DebateContext struct {
	Topic, Description, Question string
	Self                         string // the name of the agent the turn is for
	Files                        []FileRef
	Rounds                       []DebateRound
	Selected                     []DebateFragment // the fragments the user selected
	Choices                      []string         // the user's decisions on disputes, one line each
	Message                      string           // the user's message for this round (an answer turn)
	OnlySelection                bool             // work only from Selected
	Another                      bool             // the agent already answered this round: give a different answer
}

// AnswerTurn writes the turn of an answer card.
func AnswerTurn(c DebateContext) string {
	var b strings.Builder
	if c.OnlySelection {
		// "work only on the selection": the selected fragments are the basis, not the whole debate
		writeDebateBase(&b, c, false)
	} else {
		writeDebateBase(&b, c, true)
	}
	if m := strings.TrimSpace(c.Message); m != "" {
		fmt.Fprintf(&b, "\nCurrent message from the user:\n%s\n", m)
	}
	b.WriteString("\nRules:\n")
	b.WriteString("- Start from the project and the attachments.\n")
	b.WriteString("- Answer from your own role.\n")
	if c.OnlySelection {
		b.WriteString("- Work only from the fragments the user selected: continue from them, do not bring back what was left out.\n")
	}
	if c.Another {
		b.WriteString("- Give a different answer from the one you already gave in this round.\n")
	}
	b.WriteString("- Split your answer into 1-8 fragments the user can select one by one: each a short label (max 60 characters) and its text (max 600).\n")
	b.WriteString("- stance is your position in a few words (max 40 characters), title max 120, summary one or two sentences (max 240).\n")
	b.WriteString("- Say in basis what you rely on (files, attachments, what you found in the project), max 500 characters.\n")
	b.WriteString("- Reply with exactly one brainstorm_answer call.")
	return b.String()
}

// ReactTurn writes the turn of a reaction card: the agent reacts to the others by name.
func ReactTurn(c DebateContext) string {
	var b strings.Builder
	writeDebateBase(&b, c, true)
	b.WriteString("\nRules:\n")
	b.WriteString("- React to the other participants' answers: 1-3 items, each to one other participant by name (to), with a tone: agree, partial or dispute.\n")
	if c.Self != "" {
		fmt.Fprintf(&b, "- Never react to yourself (%s).\n", c.Self)
	} else {
		b.WriteString("- Never react to yourself.\n")
	}
	b.WriteString("- If someone already reacted to you in this round, you may answer them.\n")
	b.WriteString("- Be concrete: what you agree with, what you would change and why (max 600 characters per item).\n")
	b.WriteString("- stance is your position after reading them (max 40 characters).\n")
	b.WriteString("- Reply with exactly one brainstorm_react call.")
	return b.String()
}

// VerdictTurn writes the turn of the verdict card: decisions with sources, what was left out and why,
// and the tasks that follow, each with an owner among the participants.
func VerdictTurn(c DebateContext, participants []string) string {
	var b strings.Builder
	writeDebateBase(&b, c, true)
	b.WriteString("\nYou write the verdict of this debate for the user.\n")
	if len(participants) > 0 {
		fmt.Fprintf(&b, "Participants: %s\n", strings.Join(participants, ", "))
	}
	b.WriteString("\nRules:\n")
	b.WriteString("- headline: the verdict in one line (max 200 characters).\n")
	b.WriteString("- decisions: 1-10, each max 300 characters; sources = the names of the participants it comes from, or \"you\" for the user's choice.\n")
	b.WriteString("- Follow the user's decisions on the disputes and build on the fragments the user selected.\n")
	b.WriteString("- excluded: up to 10 things proposed and left out: whose it was (agent), what (text, max 300 characters) and why (max 300).\n")
	b.WriteString("- tasks: up to 8 tasks that follow, each with an owner from the participants, a title (max 120) and a description (max 2000).\n")
	b.WriteString("- Reply with exactly one brainstorm_verdict call.")
	return b.String()
}

// SignoffTurn writes the turn of a sign-off card: the agent agrees with the verdict or signs with a reserve.
func SignoffTurn(c DebateContext, verdictText string) string {
	var b strings.Builder
	writeDebateBase(&b, c, true)
	fmt.Fprintf(&b, "\nThe verdict:\n%s\n", strings.TrimSpace(verdictText))
	b.WriteString("\nRules:\n")
	b.WriteString("- Sign off the verdict from your own role: status agree, or reserve when you would change something.\n")
	b.WriteString("- With reserve the note is required: say what you would change (max 600 characters).\n")
	b.WriteString("- With reserve you may propose one task (title max 120, description max 2000).\n")
	b.WriteString("- Reply with exactly one brainstorm_signoff call.")
	return b.String()
}

// writeDebateBase writes the common blocks: the topic, the question, the attachments, the debate (when withRounds),
// the user's decisions and the selected fragments.
func writeDebateBase(b *strings.Builder, c DebateContext, withRounds bool) {
	fmt.Fprintf(b, "This is a brainstorming session on the topic: %s\n", c.Topic)
	b.WriteString("It is not work: do not modify any files and do not start tasks. You may read the code and the documents.\n")
	if c.Self != "" {
		fmt.Fprintf(b, "You are %s.\n", c.Self)
	}
	if d := strings.TrimSpace(c.Description); d != "" {
		fmt.Fprintf(b, "\nTopic description:\n%s\n", d)
	}
	if q := strings.TrimSpace(c.Question); q != "" {
		fmt.Fprintf(b, "\nThe question:\n%s\n", q)
	}
	if len(c.Files) > 0 {
		b.WriteString("\nAttachments (read them, including images):")
		for i, f := range c.Files {
			if i == maxFiles {
				fmt.Fprintf(b, "\n- ... and %d more files", len(c.Files)-maxFiles)
				break
			}
			fmt.Fprintf(b, "\n- %s (%s)", f.Path, f.Name)
		}
		b.WriteString("\n")
	}
	if withRounds && len(c.Rounds) > 0 {
		b.WriteString("\nThe debate so far:\n")
		for _, r := range c.Rounds {
			writeRound(b, r)
		}
	}
	if len(c.Choices) > 0 {
		b.WriteString("\nThe user decided:\n")
		for _, ch := range c.Choices {
			fmt.Fprintf(b, "- %s\n", ch)
		}
	}
	if len(c.Selected) > 0 {
		b.WriteString("\nFragments the user selected:\n")
		for _, f := range c.Selected {
			writeFragment(b, f, "- ")
		}
	}
}

// DebateRoundsText writes the rounds as the agents see them (for the moderator's turn).
func DebateRoundsText(rounds []DebateRound) string {
	var b strings.Builder
	for _, r := range rounds {
		writeRound(&b, r)
	}
	return b.String()
}

func writeRound(b *strings.Builder, r DebateRound) {
	if len(r.Answers) == 0 && len(r.Reactions) == 0 {
		if r.Consensus != "" {
			fmt.Fprintf(b, "\nRound %d: %s\n", r.N, r.Consensus)
		}
		return
	}
	kind := "answers"
	if r.Kind == "react" {
		kind = "reactions"
	}
	fmt.Fprintf(b, "\nRound %d (%s):\n", r.N, kind)
	if t := strings.TrimSpace(r.Text); t != "" {
		fmt.Fprintf(b, "The user asked: %s\n", t)
	}
	for _, a := range r.Answers {
		head := a.Author + ": " + a.Title
		if a.Stance != "" {
			head += " [" + a.Stance + "]"
		}
		fmt.Fprintf(b, "- %s\n", head)
		if a.Summary != "" {
			fmt.Fprintf(b, "  %s\n", a.Summary)
		}
		for _, f := range a.Fragments {
			writeFragment(b, f, "  - ")
		}
	}
	for _, x := range r.Reactions {
		fmt.Fprintf(b, "- %s -> %s (%s): %s\n", x.Author, x.To, x.Tone, x.Text)
	}
	if r.Consensus != "" {
		fmt.Fprintf(b, "Moderator: %s\n", r.Consensus)
	}
}

func writeFragment(b *strings.Builder, f DebateFragment, prefix string) {
	head := f.Label
	if f.Author != "" {
		head += " (" + f.Author + ")"
	}
	fmt.Fprintf(b, "%s%s: %s\n", prefix, head, f.Text)
}

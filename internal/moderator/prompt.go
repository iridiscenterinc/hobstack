package moderator

import (
	"fmt"
	"strings"

	"hobstack/internal/prompt"
)

// systemPrompt: the moderator's role; the turn carries the debate.
const systemPrompt = `You are HobStack's moderator for a brainstorming debate between AI agents.
You are neutral: you take no side and add no ideas of your own; you only read what the participants said.
You have exactly one tool, brainstorm_moderate. You cannot read files or run commands.`

// Turn writes the moderator's turn: the topic, the debate (the latest rounds in full, older ones by their
// consensus) and how to read the latest round. participants are the names the points may use.
func Turn(c prompt.DebateContext, participants []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are the neutral moderator of a brainstorming debate on the topic: %s\n", c.Topic)
	if d := strings.TrimSpace(c.Description); d != "" {
		fmt.Fprintf(&b, "\nTopic description:\n%s\n", d)
	}
	if q := strings.TrimSpace(c.Question); q != "" {
		fmt.Fprintf(&b, "\nThe question:\n%s\n", q)
	}
	if len(participants) > 0 {
		fmt.Fprintf(&b, "\nParticipants: %s\n", strings.Join(participants, ", "))
	}
	if len(c.Rounds) > 0 {
		b.WriteString("\nThe debate so far:\n")
		b.WriteString(prompt.DebateRoundsText(c.Rounds))
	}
	if len(c.Choices) > 0 {
		b.WriteString("\nThe user decided:\n")
		for _, ch := range c.Choices {
			fmt.Fprintf(&b, "- %s\n", ch)
		}
	}
	latest := "the latest round"
	if n := len(c.Rounds); n > 0 {
		latest = fmt.Sprintf("Round %d", c.Rounds[n-1].N)
	}
	fmt.Fprintf(&b, "\nRead %s against what came before and say where the team stands.\n", latest)
	b.WriteString("\nRules:\n")
	b.WriteString("- Stay neutral: report what the participants hold, never your own opinion, and do not invent positions.\n")
	b.WriteString("- headline: where the team stands now, in one line (max 160 characters).\n")
	b.WriteString("- points: up to 15, each max 300 characters, with a kind: common (two or more participants hold it), " +
		"single (only one participant proposed it) or disputed (participants disagree on it).\n")
	b.WriteString("- agents: the names of the participants behind each point, written exactly as in the Participants line.\n")
	b.WriteString("- dispute: only when something is disputed, the single most important disagreement, as a question for the user " +
		"with 2-4 options; each option is held by one participant (agent), with a short title (max 120) and its text (max 600). " +
		"Leave dispute out when nothing is disputed.\n")
	b.WriteString("- prompts: up to 3 short messages the user could send next to move the debate on (max 80 characters each).\n")
	b.WriteString("- Reply with exactly one brainstorm_moderate call, then stop.")
	return b.String()
}

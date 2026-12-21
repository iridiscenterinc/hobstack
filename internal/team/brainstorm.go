package team

import (
	"log"
	"strings"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// brainstormRun starts the brainstorming run for the card: builds the turn from the topic,
// sets the card to running and starts the run (read-only, separate session). Called with t.work held.
func (t *Team) brainstormRun(p store.Project, a store.Agent, agents []store.Agent, card store.BrainstormCard) error {
	// old kinds (idea / wild / question / a combined card) never run again: the card runs as an answer
	// (brainstorm_answer, then FinishAnswer writes the kind)
	card.Kind = cardKind(card)
	turn, err := t.brainstormTurn(p, a, agents, card)
	if err == nil {
		err = t.startRunOpts(p, a, agents, runOpts{Turn: turn, Card: &card})
	}
	if err != nil {
		// the run did not start: the card stays failed (with Retry), it is not retried endlessly
		if serr := t.st.SetCardState(card.ID, store.CardFailed, "", err.Error()); serr != nil {
			log.Printf("brainstorm card %d: %v", card.ID, serr)
		} else {
			t.cardEnded(card)
		}
		t.emit(p.ID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	}
	return err
}

// finishCard is the end of a brainstorming run (from recordOutcome, after FinishRun and tokens):
// the topic's session, then the card's state. Nothing in the agent's chat.
func (t *Team) finishCard(ar activeRun, agentID int64, hash string, o runner.Outcome) error {
	defer t.emit(ar.projectID, "brainstorm", map[string]int64{"topicId": ar.topicID})
	// an unsaved session only starts a new one next time; the card must still be closed,
	// otherwise it stays running with no run behind it
	card, err := t.st.GetCard(ar.cardID)
	if err != nil {
		log.Printf("brainstorm card %d: %v", ar.cardID, err)
		return nil // the emit above still goes out: the UI rereads the topic
	}
	// whatever state the card ends in, its round may be complete now (runs before the emit above)
	defer t.cardEnded(card)
	// combining starts without a session and does not save it: the topic's session stays that of the ideas
	if o.SessionID != "" && !card.Combined() {
		if err := t.st.SetBrainstormSession(ar.topicID, agentID, o.SessionID, hash); err != nil {
			log.Printf("brainstorm card %d: saving session: %v", ar.cardID, err)
		}
	}
	if card.Status == store.CardDone {
		return nil // it replied with its tool
	}
	switch {
	case o.Status == store.RunStopped:
		return t.st.SetCardState(card.ID, store.CardStopped, o.RunID, "")
	case o.Status == store.RunFailed && (runner.IsAuthError(o.Error) || runner.IsLimitError(o.Error)):
		// the account failed: the card is Failed (with Retry), the project goes on pause as with any run.
		// Not waiting: on pause brainstorming keeps going, the card would restart endlessly with the account down
		if err := t.st.SetCardState(card.ID, store.CardFailed, o.RunID, o.Error); err != nil {
			return err
		}
		a, err := t.st.GetAgent(agentID)
		if err != nil {
			return err
		}
		if runner.IsLimitError(o.Error) {
			return t.limitHit(ar, a, o.Error)
		}
		return t.authFailed(ar, a, o.Error)
	case o.Status == store.RunFailed:
		return t.st.SetCardState(card.ID, store.CardFailed, o.RunID, o.Error)
	}
	// it finished without its tool: a reaction, verdict or sign-off fails (with Retry),
	// an answer takes the final text as one fragment (first line = title)
	if kind := cardKind(card); kind != store.CardAnswer {
		return t.st.SetCardState(card.ID, store.CardFailed, o.RunID, "The agent did not call "+toolOf(kind)+".")
	}
	text := strings.TrimSpace(o.Result)
	if text == "" {
		return t.st.SetCardState(card.ID, store.CardFailed, o.RunID, "The agent gave no answer.")
	}
	title, _, _ := strings.Cut(text, "\n")
	title = strings.TrimSpace(title)
	if r := []rune(title); len(r) > 120 {
		title = string(r[:120])
	}
	// the text is kept whole: the length limits are for the tool, the agent's words are not cut here
	if err := t.st.FinishAnswer(card.ID, "", title, "", "", []store.BrainstormFragment{{Label: "Answer", Text: text}}); err != nil {
		return err
	}
	t.answerDone(card)
	return nil
}

// BrainstormError: a rejected brainstorming request (bad data), with the reason for the user.
type BrainstormError string

func (e BrainstormError) Error() string { return string(e) }

// CardStateError: the action does not match the state of the card, round or verdict (e.g. Retry on a running card).
type CardStateError string

func (e CardStateError) Error() string { return string(e) }

// cardAction is the common path of actions on a card: under t.work it reads the card and applies fn,
// then notifies the UI and wakes the project (a new or resumed card may start).
// With active, the action is refused on an archived topic (it adds or resumes cards that would not start).
func (t *Team) cardAction(cardID int64, active bool, fn func(card store.BrainstormCard) error) error {
	t.work.Lock()
	card, err := t.st.GetCard(cardID)
	var topic store.BrainstormTopic
	if err == nil {
		topic, err = t.st.GetTopic(card.TopicID)
	}
	if err == nil && active && topic.Archived {
		err = CardStateError("The topic is archived.")
	}
	if err == nil {
		err = fn(card)
	}
	projectID := topic.ProjectID
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.emit(projectID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	t.Kick(projectID)
	return nil
}

// RunNow: the card starts ahead of the agent's next queued task (after the current run).
func (t *Team) RunNow(cardID int64) error {
	return t.cardAction(cardID, true, func(card store.BrainstormCard) error {
		if card.Status != store.CardWaiting {
			return CardStateError("Run now works only on a waiting card.")
		}
		return t.st.SetCardPriority(card.ID, true)
	})
}

// RetryCard puts a stopped or failed card back to waiting.
func (t *Team) RetryCard(cardID int64) error {
	return t.cardAction(cardID, true, func(card store.BrainstormCard) error {
		if card.Status != store.CardStopped && card.Status != store.CardFailed {
			return CardStateError("Retry works only on a stopped or failed card.")
		}
		return t.st.SetCardState(card.ID, store.CardWaiting, "", "")
	})
}

// authorOf: the name of the agent that gave the card, also for a deleted agent.
func (t *Team) authorOf(agentID int64) string {
	if a, err := t.st.GetAgent(agentID); err == nil {
		return a.Name
	}
	return "Unknown agent"
}

// topicSlug turns the topic name into a file name: lowercase letters, digits and "-".
func topicSlug(name string) string {
	var b strings.Builder
	dash := true // true at the start: we do not start with "-"
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 60 {
		slug = strings.Trim(slug[:60], "-")
	}
	if slug == "" {
		return "topic"
	}
	return slug
}

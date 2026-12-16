package team

import (
	"errors"
	"log"
	"slices"

	"hobstack/internal/config"
	"hobstack/internal/moderator"
	"hobstack/internal/store"
)

// The round pipeline of a brainstorm debate (spec: Brainstorm as a debate, Flow 3-5): when every card of a round
// has ended, the moderator reads the round (checkRound); after its reading, a round of the automatic sequence
// may start the next reaction round (ModerationDone).

// ModeratorStarter starts a moderator run (internal/moderator in production). Start sets the moderation
// running, or failed with the reason, before it returns.
type ModeratorStarter interface {
	Start(in moderator.Input) error
}

// SetModerator ties the moderator to the rounds; without it, moderations stay waiting.
func (t *Team) SetModerator(m ModeratorStarter) { t.moderator = m }

const (
	modWaiting = "waiting"
	modRunning = "running"
	modFailed  = "failed"
)

// checkRound starts the moderator on the round when every card of it has ended and it has no moderation yet.
// Called with t.work held, after any card of the round became terminal (never for verdict or sign-off cards).
func (t *Team) checkRound(topicID, roundID int64) {
	if err := t.checkRoundErr(topicID, roundID); err != nil {
		log.Printf("brainstorm round %d: %v", roundID, err)
	}
}

func (t *Team) checkRoundErr(topicID, roundID int64) error {
	complete, err := t.st.RoundComplete(roundID)
	if err != nil || !complete {
		return err
	}
	if _, ok, err := t.st.RoundModeration(roundID); err != nil || ok {
		return err // one moderation per round: it runs again only on Retry / Refresh
	}
	topic, err := t.st.GetTopic(topicID)
	if err != nil || topic.Archived {
		return err
	}
	if ok, err := t.hasDebateCard(topicID, roundID); err != nil || !ok {
		return err
	}
	m, err := t.st.AddModeration(topicID, roundID)
	if err != nil {
		return err
	}
	t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topicID})
	t.startModeration(topic, m)
	return nil
}

// checkProjectRounds checks every round of the project's open topics (after cards were skipped in bulk).
// Called with t.work held.
func (t *Team) checkProjectRounds(projectID int64) error {
	topics, err := t.st.ListTopics(projectID)
	if err != nil {
		return err
	}
	for _, tp := range topics {
		if tp.Archived {
			continue
		}
		rounds, err := t.st.TopicRounds(tp.ID)
		if err != nil {
			return err
		}
		for _, r := range rounds {
			t.checkRound(tp.ID, r.ID)
		}
	}
	return nil
}

// cardEnded is checkRound for a card that just became terminal; verdict and sign-off cards never count.
// Called with t.work held.
func (t *Team) cardEnded(card store.BrainstormCard) {
	if k := cardKind(card); k == store.CardVerdict || k == store.CardSignoff || card.VerdictID != nil {
		return
	}
	t.checkRound(card.TopicID, card.RoundID)
}

// hasDebateCard: the round has a finished answer or reaction to read. A round where every card failed or was
// skipped has nothing to moderate, and the rounds of old topics (idea / wild / question cards) get none.
func (t *Team) hasDebateCard(topicID, roundID int64) (bool, error) {
	cards, err := t.st.TopicCards(topicID)
	if err != nil {
		return false, err
	}
	for _, c := range cards {
		if c.RoundID == roundID && c.Status == store.CardDone && !c.Superseded &&
			(c.Kind == store.CardAnswer || c.Kind == store.CardReaction) {
			return true, nil
		}
	}
	return false, nil
}

// startModeration starts the moderator on the moderation (waiting, failed or stale). Without a moderator, or while
// new runs are held (an update, Claude Code missing), it stays waiting: Reconcile starts it later. Called with t.work held.
func (t *Team) startModeration(topic store.BrainstormTopic, m store.BrainstormModeration) {
	if t.moderator == nil {
		return
	}
	t.mu.Lock()
	held := t.held > 0
	if held {
		t.pending[topic.ProjectID] = true
	}
	t.mu.Unlock()
	if held {
		if m.Status != modWaiting {
			_ = t.st.SetModerationState(m.ID, modWaiting, "", "")
		}
		return
	}
	in, err := t.moderationInput(topic, m)
	if err != nil {
		if serr := t.st.SetModerationState(m.ID, modFailed, "", err.Error()); serr != nil {
			log.Printf("moderation %d: %v", m.ID, serr)
		}
		t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topic.ID})
		return
	}
	// the moderator records a failure to start on the moderation itself
	if err := t.moderator.Start(in); err != nil {
		log.Printf("moderation %d: %v", m.ID, err)
	}
}

// moderationInput builds the moderator's turn: the debate up to the round, as a reaction card of that round
// would see it (every answer and reaction of the round), and the project's Claude account.
func (t *Team) moderationInput(topic store.BrainstormTopic, m store.BrainstormModeration) (moderator.Input, error) {
	rounds, err := t.st.TopicRounds(topic.ID)
	if err != nil {
		return moderator.Input{}, err
	}
	cards, err := t.st.TopicCards(topic.ID)
	if err != nil {
		return moderator.Input{}, err
	}
	mods, err := t.st.TopicModerations(topic.ID)
	if err != nil {
		return moderator.Input{}, err
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return moderator.Input{}, err
	}
	names := map[int64]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	// a reaction card sees the whole round, the other participants' answers included
	view := store.BrainstormCard{TopicID: topic.ID, RoundID: m.RoundID, Kind: store.CardReaction}
	c := t.debateContext(topic, cards, rounds, mods, view, names)
	if n := len(c.Rounds); n > 0 {
		c.Rounds[n-1].Consensus = "" // a re-run (Retry / Refresh) reads the round afresh
	}
	var participants []string
	for _, a := range participantsOf(topic, agents) {
		participants = append(participants, a.Name)
	}
	// an agent that answered the round and then left the topic (or the project) can still be named
	for _, x := range cards {
		if x.RoundID != m.RoundID || x.Status != store.CardDone || x.Superseded || x.VerdictID != nil {
			continue
		}
		name, ok := names[x.AgentID]
		if !ok { // a deleted agent: ListAgents leaves it out
			a, err := t.st.GetAgent(x.AgentID)
			if err != nil {
				continue
			}
			name = a.Name
		}
		if !slices.Contains(participants, name) {
			participants = append(participants, name)
		}
	}
	acct, err := t.st.ProjectAccount(topic.ProjectID)
	if err != nil {
		return moderator.Input{}, errors.New("Claude account: " + err.Error())
	}
	var env []string
	if acct != nil {
		env = acct.Env()
	}
	return moderator.Input{ProjectID: topic.ProjectID, TopicID: topic.ID, ModerationID: m.ID, Env: env,
		Turn: moderator.Turn(c, participants)}, nil
}

// startWaitingModerations starts the project's waiting moderations (after a restart, a hold, or a start that
// had no moderator yet). Called from Reconcile with t.work held.
func (t *Team) startWaitingModerations(projectID int64) error {
	if !config.Brainstorm { // Brainstorm is off: moderations stay as they are, like the cards
		return nil
	}
	mods, err := t.st.WaitingModerations(projectID)
	if err != nil {
		return err
	}
	for _, m := range mods {
		topic, err := t.st.GetTopic(m.TopicID)
		if err != nil {
			return err
		}
		t.startModeration(topic, m)
	}
	return nil
}

// ModerationDone runs after every moderator run (done or failed; called by the moderator, outside its locks).
// A finished reading of the latest round of the automatic sequence starts the next reaction round while the
// topic has automatic rounds left and something is still disputed or held by one agent only.
func (t *Team) ModerationDone(projectID, topicID, moderationID int64) {
	t.work.Lock()
	started, err := t.nextAutoRound(topicID, moderationID)
	t.work.Unlock()
	if err != nil {
		log.Printf("moderation %d: %v", moderationID, err)
	}
	t.emit(projectID, "brainstorm", map[string]int64{"topicId": topicID})
	if started {
		t.Kick(projectID)
	}
}

// nextAutoRound creates the next automatic reaction round when the moderation calls for one. Called with t.work held.
func (t *Team) nextAutoRound(topicID, moderationID int64) (bool, error) {
	m, err := t.st.GetModeration(moderationID)
	if err != nil || m.Status != modDone {
		return false, err // a failure stops the automatic sequence (Retry continues it)
	}
	topic, err := t.st.GetTopic(topicID)
	if err != nil || topic.Archived {
		return false, err
	}
	rounds, err := t.st.TopicRounds(topicID)
	if err != nil || len(rounds) == 0 {
		return false, err
	}
	latest := rounds[len(rounds)-1]
	// a newer round (the user wrote meanwhile) ends the sequence; a user round never starts one
	if latest.ID != m.RoundID || !latest.Auto {
		return false, nil
	}
	used := 0
	for _, r := range rounds {
		if r.Auto {
			used++
		}
	}
	if used >= topic.AutoRounds || !openPoints(m) {
		return false, nil
	}
	// a verdict asked between the finished reading and this call (it sits in the latest round) ends the sequence
	cards, err := t.st.TopicCards(topicID)
	if err != nil {
		return false, err
	}
	for _, c := range cards {
		if c.RoundID == latest.ID && (c.VerdictID != nil || cardKind(c) == store.CardVerdict) {
			return false, nil
		}
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return false, err
	}
	var ids []int64
	for _, a := range participantsOf(topic, agents) { // team order: the reactions run one at a time in it
		ids = append(ids, a.ID)
	}
	if len(ids) < 2 {
		return false, nil // a reaction is to another participant
	}
	r := store.BrainstormRound{TopicID: topicID, Kind: store.RoundReact, Auto: true}
	if _, err := t.st.AddRoundKind(&r, ids, store.CardReaction); err != nil {
		return false, err
	}
	return true, nil
}

// openPoints: the moderation found something disputed or proposed by one agent only.
func openPoints(m store.BrainstormModeration) bool {
	for _, p := range m.Points {
		if p.Kind == "disputed" || p.Kind == "single" {
			return true
		}
	}
	return false
}

// RetryModeration runs a failed moderation again.
func (t *Team) RetryModeration(moderationID int64) error {
	return t.rerunModeration(moderationID, func(m store.BrainstormModeration) error {
		if m.Status != modFailed {
			return CardStateError("Retry works only on a failed moderation.")
		}
		return nil
	})
}

// RefreshModeration runs the round's moderation again after its answers changed (stale).
func (t *Team) RefreshModeration(roundID int64) error {
	m, ok, err := t.st.RoundModeration(roundID)
	if err != nil {
		return err
	}
	if !ok {
		return CardStateError("This round has no moderation.")
	}
	return t.rerunModeration(m.ID, func(m store.BrainstormModeration) error {
		if m.Status != modDone || !m.Stale {
			return CardStateError("Refresh works only when the answers changed after the moderation.")
		}
		return nil
	})
}

// rerunModeration checks the moderation with ok, then starts it again.
func (t *Team) rerunModeration(moderationID int64, ok func(store.BrainstormModeration) error) error {
	t.work.Lock()
	m, err := t.st.GetModeration(moderationID)
	var topic store.BrainstormTopic
	if err == nil {
		err = ok(m)
	}
	if err == nil {
		topic, err = t.st.GetTopic(m.TopicID)
	}
	if err == nil && topic.Archived {
		err = CardStateError("The topic is archived.")
	}
	if err == nil {
		t.startModeration(topic, m)
	}
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topic.ID})
	return nil
}

// recoverModerations: at restart, running moderations go back to waiting, the latest round of each topic that ended
// without one gets one (waiting; Reconcile starts them), and a finished reading of the latest round that should have
// started the next automatic round starts it. Called with t.work held.
func (t *Team) recoverModerations(projects []store.Project) error {
	if !config.Brainstorm { // Brainstorm is off: nothing of it starts or changes
		return nil
	}
	if err := t.st.RequeueRunningModerations(); err != nil {
		return err
	}
	for _, p := range projects {
		topics, err := t.st.ListTopics(p.ID)
		if err != nil {
			return err
		}
		for _, tp := range topics {
			if tp.Archived {
				continue
			}
			rounds, err := t.st.TopicRounds(tp.ID)
			if err != nil {
				return err
			}
			if len(rounds) == 0 {
				continue
			}
			last := rounds[len(rounds)-1].ID
			complete, err := t.st.RoundComplete(last)
			if err != nil {
				return err
			}
			if !complete {
				continue
			}
			if m, ok, err := t.st.RoundModeration(last); err != nil {
				return err
			} else if ok {
				// a restart between a finished reading and the next automatic round would end the sequence:
				// continue it (nextAutoRound adds nothing when a later round exists or nothing is open)
				if m.Status == modDone {
					if _, err := t.nextAutoRound(tp.ID, m.ID); err != nil {
						return err
					}
				}
				continue
			}
			if ok, err := t.hasDebateCard(tp.ID, last); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			if _, err := t.st.AddModeration(tp.ID, last); err != nil {
				return err
			}
		}
	}
	return nil
}

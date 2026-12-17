package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"hobstack/internal/store"
)

// The user's actions on a brainstorm debate (spec: Brainstorm as a debate, Flow 5-10): new rounds, the dispute
// choice, the verdict and its sign-offs, accepting the verdict as tasks (and undoing it), and the summary
// written to Files or sent to a lead.

// reopenTopic sets a decided topic back to open (a new round or a new verdict). Called with t.work held.
func (t *Team) reopenTopic(topic store.BrainstormTopic) error {
	if topic.Status != store.TopicDecided {
		return nil
	}
	return t.st.SetTopicStatus(topic.ID, store.TopicOpen)
}

// activeTopic reads a topic that can take new work (not archived). Called with t.work held.
func (t *Team) activeTopic(topicID int64) (store.BrainstormTopic, error) {
	topic, err := t.st.GetTopic(topicID)
	if err == nil && topic.Archived {
		err = BrainstormError("The topic is archived.")
	}
	return topic, err
}

// topicChanged tells the UI and wakes the project (new cards may start).
func (t *Team) topicChanged(projectID, topicID int64) {
	t.emit(projectID, "brainstorm", map[string]int64{"topicId": topicID})
	t.Kick(projectID)
}

// NewRound saves the user's message as an "ask" round with one waiting answer card per agent: agentIDs (the agents
// @-mentioned, resolved by the web layer), or every participant when empty. selection makes it a "work only on the
// selection" round, whose text may be empty. The topic's first round opens the automatic sequence; a decided topic
// goes back to open.
func (t *Team) NewRound(topicID int64, text string, agentIDs []int64, selection bool) (store.BrainstormRound, []store.BrainstormCard, error) {
	text = strings.TrimSpace(text)
	if n := utf8.RuneCountInString(text); n > 4000 || (n == 0 && !selection) {
		return store.BrainstormRound{}, nil, BrainstormError("The message must have 1-4000 characters.")
	}
	t.work.Lock()
	r, cards, projectID, err := t.newRoundLocked(topicID, text, agentIDs, selection)
	t.work.Unlock()
	if err != nil {
		return store.BrainstormRound{}, nil, err
	}
	t.topicChanged(projectID, topicID)
	return r, cards, nil
}

func (t *Team) newRoundLocked(topicID int64, text string, agentIDs []int64, selection bool) (store.BrainstormRound, []store.BrainstormCard, int64, error) {
	topic, err := t.activeTopic(topicID)
	if err != nil {
		return store.BrainstormRound{}, nil, 0, err
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return store.BrainstormRound{}, nil, 0, err
	}
	var ids []int64
	for _, a := range participantsOf(topic, agents) {
		if len(agentIDs) == 0 || slices.Contains(agentIDs, a.ID) {
			ids = append(ids, a.ID)
		}
	}
	for _, id := range agentIDs {
		if !slices.Contains(ids, id) {
			return store.BrainstormRound{}, nil, 0, BrainstormError("Only the topic's participants can be asked.")
		}
	}
	if len(ids) == 0 {
		return store.BrainstormRound{}, nil, 0, BrainstormError("The topic has no participants.")
	}
	if selection {
		sel, err := t.st.SelectedFragments(topic.ID)
		if err != nil {
			return store.BrainstormRound{}, nil, 0, err
		}
		if len(sel) == 0 {
			return store.BrainstormRound{}, nil, 0, BrainstormError("Select at least one fragment first.")
		}
	}
	rounds, err := t.st.TopicRounds(topic.ID)
	if err != nil {
		return store.BrainstormRound{}, nil, 0, err
	}
	// the topic's first question opens the automatic sequence (answers, then reaction rounds while
	// something is disputed); later user messages never start one
	r := store.BrainstormRound{TopicID: topic.ID, Text: text, Auto: len(rounds) == 0, Selection: selection}
	cards, err := t.st.AddRound(&r, ids)
	if err != nil {
		return store.BrainstormRound{}, nil, 0, err
	}
	return r, cards, topic.ProjectID, t.reopenTopic(topic)
}

// MoreRound starts one reaction round on demand ("One more round"), outside the automatic sequence.
func (t *Team) MoreRound(topicID int64) error {
	t.work.Lock()
	projectID, err := t.moreRoundLocked(topicID)
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.topicChanged(projectID, topicID)
	return nil
}

func (t *Team) moreRoundLocked(topicID int64) (int64, error) {
	topic, err := t.activeTopic(topicID)
	if err != nil {
		return 0, err
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for _, a := range participantsOf(topic, agents) { // team order: the reactions run one at a time in it
		ids = append(ids, a.ID)
	}
	if len(ids) < 2 {
		return 0, BrainstormError("One more round needs at least two participants.")
	}
	// repeated clicks would stack paid rounds: one at a time, after the moderator read the latest one
	if err := t.roundInFlight(topic.ID); err != nil {
		return 0, err
	}
	r := store.BrainstormRound{TopicID: topic.ID, Kind: store.RoundReact}
	if _, err := t.st.AddRoundKind(&r, ids, store.CardReaction); err != nil {
		return 0, err
	}
	return topic.ProjectID, t.reopenTopic(topic)
}

// roundInFlight refuses (CardStateError) while an answer or a reaction of the topic has not ended or the moderator
// is reading: the same checks as the verdict's, without the verdict and its sign-offs. Called with t.work held.
func (t *Team) roundInFlight(topicID int64) error {
	cards, err := t.st.TopicCards(topicID)
	if err != nil {
		return err
	}
	for _, c := range cards {
		if c.Superseded || c.VerdictID != nil || (c.Status != store.CardWaiting && c.Status != store.CardRunning) {
			continue
		}
		if k := cardKind(c); k != store.CardVerdict && k != store.CardSignoff {
			return CardStateError("Wait until every agent has answered.")
		}
	}
	mods, err := t.st.TopicModerations(topicID)
	if err != nil {
		return err
	}
	if m, ok := latestModeration(mods); ok && (m.Status == modWaiting || m.Status == modRunning) {
		return CardStateError("The moderator is still reading the round.")
	}
	return nil
}

// UpdateTopic saves the topic's name, description, participants, archived flag and automatic rounds (validated by
// the caller). The automatic rounds change only while the sequence has not ended, checked with the write under
// t.work. Unarchiving resumes the topic: a round that ended while archived gets its moderation, and a reading that
// finished meanwhile continues the automatic sequence.
func (t *Team) UpdateTopic(next store.BrainstormTopic) error {
	t.work.Lock()
	err := t.updateTopicLocked(next)
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.topicChanged(next.ProjectID, next.ID) // removed participants: their waiting cards are skipped at the reconciliation
	return nil
}

func (t *Team) updateTopicLocked(next store.BrainstormTopic) error {
	cur, err := t.st.GetTopic(next.ID)
	if err != nil {
		return err
	}
	if next.AutoRounds != 0 && next.AutoRounds != cur.AutoRounds {
		ended, err := t.autoRoundsEnded(cur.ID)
		if err != nil {
			return err
		}
		if ended {
			return BrainstormError("The automatic rounds already ended.")
		}
	}
	if err := t.st.UpdateTopic(next); err != nil {
		return err
	}
	if cur.Archived && !next.Archived {
		return t.resumeTopic(cur.ID)
	}
	return nil
}

// resumeTopic picks an unarchived topic up where it stopped: the latest round's moderation when the round ended
// while archived, then the next automatic round when its reading is done. Called with t.work held.
func (t *Team) resumeTopic(topicID int64) error {
	rounds, err := t.st.TopicRounds(topicID)
	if err != nil || len(rounds) == 0 {
		return err
	}
	last := rounds[len(rounds)-1].ID
	if err := t.checkRoundErr(topicID, last); err != nil {
		return err
	}
	m, ok, err := t.st.RoundModeration(last)
	if err != nil || !ok || m.Status != modDone {
		return err
	}
	_, err = t.nextAutoRound(topicID, m.ID)
	return err
}

// autoRoundsEnded says whether the topic's automatic sequence is over, so its length can no longer change. It is
// over once a user round followed the first one, or the latest round is automatic and its moderation is done (when
// that reading calls for another automatic round, the round is created at once, so it is the latest instead). Before
// the first round, while answers or the reading are running, and after a failed reading (Retry continues) it is not.
// A topic whose first round was not automatic (made before the debate) never had a sequence. Called with t.work held.
func (t *Team) autoRoundsEnded(topicID int64) (bool, error) {
	rounds, err := t.st.TopicRounds(topicID)
	if err != nil || len(rounds) == 0 {
		return false, err
	}
	if !rounds[0].Auto {
		return true, nil
	}
	for _, r := range rounds[1:] {
		if !r.Auto {
			return true, nil
		}
	}
	m, ok, err := t.st.RoundModeration(rounds[len(rounds)-1].ID)
	return ok && m.Status == modDone, err
}

// AnotherAnswer asks the agent for a different answer in the same round: a new answer card that replaces the old
// one when it is done (answerDone).
func (t *Team) AnotherAnswer(cardID int64) error {
	return t.cardAction(cardID, true, func(card store.BrainstormCard) error {
		if card.Status != store.CardDone || cardKind(card) != store.CardAnswer || card.Kind == store.CardQuestion ||
			card.Combined() || card.Superseded || card.VerdictID != nil {
			return CardStateError("Another answer works only on a finished answer.")
		}
		cards, err := t.st.TopicCards(card.TopicID)
		if err != nil {
			return err
		}
		for _, x := range cards {
			if x.RoundID == card.RoundID && x.AgentID == card.AgentID && cardKind(x) == store.CardAnswer &&
				(x.Status == store.CardWaiting || x.Status == store.CardRunning) {
				return CardStateError("Another answer from this agent is already on its way.")
			}
		}
		next := store.BrainstormCard{TopicID: card.TopicID, RoundID: card.RoundID, AgentID: card.AgentID, Kind: store.CardAnswer}
		return t.st.AddCard(&next)
	})
}

// SetChoice saves the user's pick on the moderation's dispute (nil clears it).
func (t *Team) SetChoice(modID int64, choice *int) error {
	t.work.Lock()
	m, err := t.st.GetModeration(modID)
	var topic store.BrainstormTopic
	if err == nil {
		topic, err = t.activeTopic(m.TopicID)
	}
	if err == nil && (m.Status != modDone || m.Dispute == nil) {
		err = BrainstormError("This reading has no dispute to decide.")
	}
	if err == nil && choice != nil && (*choice < 0 || *choice >= len(m.Dispute.Options)) {
		err = BrainstormError("Pick one of the dispute's options.")
	}
	if err == nil {
		err = t.st.SetModerationChoice(m.ID, choice)
	}
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topic.ID})
	return nil
}

// latestModeration is the topic's newest moderation; ok is false when it has none.
func latestModeration(mods []store.BrainstormModeration) (store.BrainstormModeration, bool) {
	if len(mods) == 0 {
		return store.BrainstormModeration{}, false
	}
	return mods[len(mods)-1], true
}

// openDispute: the moderation is done and has a dispute the user has not decided.
func openDispute(m store.BrainstormModeration) bool {
	return m.Status == modDone && m.Dispute != nil && m.Choice == nil
}

// RequestVerdict asks authorID (0 = the first participant in team order) to write the verdict: a verdict and its
// card in the topic's latest round. Refused while a round card has not ended, while the moderator is reading,
// while the latest dispute is undecided, and while another verdict is being written.
func (t *Team) RequestVerdict(topicID, authorID int64) (store.BrainstormVerdict, error) {
	t.work.Lock()
	v, projectID, err := t.requestVerdictLocked(topicID, authorID)
	t.work.Unlock()
	if err != nil {
		return store.BrainstormVerdict{}, err
	}
	t.topicChanged(projectID, topicID)
	return v, nil
}

func (t *Team) requestVerdictLocked(topicID, authorID int64) (store.BrainstormVerdict, int64, error) {
	topic, err := t.activeTopic(topicID)
	if err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	cards, err := t.st.TopicCards(topic.ID)
	if err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	for _, c := range cards {
		if c.Superseded || (c.Status != store.CardWaiting && c.Status != store.CardRunning) {
			continue
		}
		switch cardKind(c) {
		case store.CardVerdict:
			return store.BrainstormVerdict{}, 0, CardStateError("A verdict is already being written.")
		case store.CardSignoff:
			// the sign-offs of an earlier verdict do not hold back a new one
		default:
			return store.BrainstormVerdict{}, 0, CardStateError("Wait until every agent has answered.")
		}
	}
	mods, err := t.st.TopicModerations(topic.ID)
	if err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	if m, ok := latestModeration(mods); ok {
		if m.Status == modWaiting || m.Status == modRunning {
			return store.BrainstormVerdict{}, 0, CardStateError("The moderator is still reading the round.")
		}
		if openDispute(m) {
			return store.BrainstormVerdict{}, 0, CardStateError("Decide the dispute first, or ask for one more round.")
		}
	}
	rounds, err := t.st.TopicRounds(topic.ID)
	if err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	if len(rounds) == 0 {
		return store.BrainstormVerdict{}, 0, BrainstormError("The topic has no question yet.")
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	parts := participantsOf(topic, agents)
	if len(parts) == 0 {
		return store.BrainstormVerdict{}, 0, BrainstormError("The topic has no participants.")
	}
	author := parts[0] // the root lead if it takes part, otherwise the highest in the hierarchy
	if authorID != 0 {
		i := slices.IndexFunc(parts, func(a store.Agent) bool { return a.ID == authorID })
		if i < 0 {
			return store.BrainstormVerdict{}, 0, BrainstormError("The verdict's author must be a participant of this topic.")
		}
		author = parts[i]
	}
	v := store.BrainstormVerdict{TopicID: topic.ID, AuthorID: author.ID}
	card := store.BrainstormCard{TopicID: topic.ID, RoundID: rounds[len(rounds)-1].ID, AgentID: author.ID}
	if err := t.st.AddVerdict(&v, &card); err != nil {
		return store.BrainstormVerdict{}, 0, err
	}
	return v, topic.ProjectID, t.reopenTopic(topic)
}

// onVerdictDone runs when a verdict card saved its verdict: every participant gets a sign-off card (they run in
// parallel). A participant that already has one for this verdict gets no second. Called with t.work held.
func (t *Team) onVerdictDone(v store.BrainstormVerdict) {
	if err := t.addSignoffs(v); err != nil {
		log.Printf("verdict %d: sign-offs: %v", v.ID, err)
	}
}

func (t *Team) addSignoffs(v store.BrainstormVerdict) error {
	vc, err := t.st.GetCard(v.CardID)
	if err != nil {
		return err
	}
	topic, err := t.st.GetTopic(v.TopicID)
	if err != nil {
		return err
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return err
	}
	cards, err := t.st.TopicCards(topic.ID)
	if err != nil {
		return err
	}
	signed := map[int64]bool{}
	for _, c := range cards {
		if c.Kind == store.CardSignoff && c.VerdictID != nil && *c.VerdictID == v.ID {
			signed[c.AgentID] = true
		}
	}
	for _, a := range participantsOf(topic, agents) {
		if signed[a.ID] {
			continue
		}
		c := store.BrainstormCard{TopicID: topic.ID, RoundID: vc.RoundID, AgentID: a.ID, Kind: store.CardSignoff, VerdictID: &v.ID}
		if err := t.st.AddCard(&c); err != nil {
			return err
		}
	}
	t.Kick(topic.ProjectID)
	return nil
}

// latestVerdict refuses a verdict that a newer one of its topic replaced: the user acts only on the latest.
// Called with t.work held.
func (t *Team) latestVerdict(v store.BrainstormVerdict) error {
	latest, ok, err := t.st.LatestVerdict(v.TopicID)
	if err != nil {
		return err
	}
	if ok && latest.ID != v.ID {
		return CardStateError("A newer verdict replaced this one.")
	}
	return nil
}

// editableVerdict reads a verdict the user may still change: the topic's latest, written (its card done) and
// not accepted. Called with t.work held.
func (t *Team) editableVerdict(id int64) (store.BrainstormVerdict, store.BrainstormTopic, error) {
	v, err := t.st.GetVerdict(id)
	if err != nil {
		return v, store.BrainstormTopic{}, err
	}
	topic, err := t.activeTopic(v.TopicID)
	if err != nil {
		return v, topic, err
	}
	if err := t.latestVerdict(v); err != nil {
		return v, topic, err
	}
	card, err := t.st.GetCard(v.CardID)
	if err != nil {
		return v, topic, err
	}
	if card.Status != store.CardDone {
		return v, topic, CardStateError("The verdict is not written yet.")
	}
	if v.AcceptedAt != nil {
		return v, topic, CardStateError("The verdict is accepted; undo it first.")
	}
	return v, topic, nil
}

// verdictAction runs fn on an editable verdict under t.work, saves it and tells the UI.
func (t *Team) verdictAction(id int64, fn func(v *store.BrainstormVerdict) error) error {
	t.work.Lock()
	v, topic, err := t.editableVerdict(id)
	if err == nil {
		err = fn(&v)
	}
	if err == nil {
		err = t.st.SaveVerdict(v)
	}
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topic.ID})
	return nil
}

// EditVerdict replaces the verdict's headline and decision lines (the user's edit). A line keeps the sources of the
// line at the same position; a new line has none. The verdict becomes edited: the sign-offs made before EditedAt
// show as "signed before your edit", nothing runs again.
func (t *Team) EditVerdict(id int64, headline string, decisions []string) error {
	var p problems
	headline = p.text("The headline", headline, 1, maxHeadline)
	if n := len(decisions); n < 1 || n > 10 {
		p.add("The verdict needs 1-10 decisions, got %d", n)
	}
	lines := make([]string, len(decisions))
	for i, d := range decisions {
		lines[i] = p.text(fmt.Sprintf("Decision %d", i+1), d, 1, maxDecisionText)
	}
	if err := p.err(); err != nil {
		return BrainstormError(err.Error())
	}
	return t.verdictAction(id, func(v *store.BrainstormVerdict) error {
		out := make([]store.VerdictDecision, len(lines))
		for i, text := range lines {
			out[i] = store.VerdictDecision{Text: text, Sources: []int64{}}
			if i < len(v.Decisions) {
				out[i].Sources = v.Decisions[i].Sources
			}
		}
		now := time.Now()
		v.Headline, v.Decisions, v.Edited, v.EditedAt = headline, out, true, &now
		return nil
	})
}

// SetVerdictTask ticks (off = false) or unticks a proposed task of the verdict.
func (t *Team) SetVerdictTask(id int64, key string, off bool) error {
	return t.verdictAction(id, func(v *store.BrainstormVerdict) error {
		for i := range v.Tasks {
			if v.Tasks[i].Key == key {
				v.Tasks[i].Off = off
				return nil
			}
		}
		return BrainstormError("The verdict has no such task.")
	})
}

// AcceptReserveTask adds the task an agent proposed with its reserve to the verdict's tasks ("Add as a separate task").
// The verdict is saved first; the sign-off is marked accepted only once it holds the task.
func (t *Team) AcceptReserveTask(signoffCardID int64) error {
	t.work.Lock()
	topic, err := t.acceptReserveLocked(signoffCardID)
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.emit(topic.ProjectID, "brainstorm", map[string]int64{"topicId": topic.ID})
	return nil
}

func (t *Team) acceptReserveLocked(signoffCardID int64) (store.BrainstormTopic, error) {
	card, err := t.st.GetCard(signoffCardID)
	if err != nil {
		return store.BrainstormTopic{}, err
	}
	var d signoffData
	_ = json.Unmarshal(card.Data, &d)
	if card.Kind != store.CardSignoff || card.Status != store.CardDone || card.VerdictID == nil || d.Task == nil {
		return store.BrainstormTopic{}, CardStateError("Only a finished sign-off with a proposed task can be added.")
	}
	v, topic, err := t.editableVerdict(*card.VerdictID)
	if err != nil {
		return topic, err
	}
	key := fmt.Sprintf("r%d", card.ID) // the reserve's own key: never one of the verdict's t1..t8
	if d.Task.Accepted || slices.ContainsFunc(v.Tasks, func(x store.VerdictTask) bool { return x.Key == key }) {
		return topic, CardStateError("This task is already added to the verdict.")
	}
	if len(v.Tasks) >= maxVerdictTasks {
		return topic, BrainstormError(fmt.Sprintf("The verdict already has %d tasks, the most it can have.", maxVerdictTasks))
	}
	v.Tasks = append(v.Tasks, store.VerdictTask{Key: key, Owner: card.AgentID, Title: d.Task.Title, Description: d.Task.Description})
	if err := t.st.SaveVerdict(v); err != nil {
		return topic, err
	}
	d.Task.Accepted = true
	data, err := json.Marshal(d)
	if err != nil {
		return topic, err
	}
	return topic, t.st.SetCardData(card.ID, data)
}

// AcceptVerdict creates the verdict's ticked tasks on the user's path (Queued, each assigned to its owner, decided by
// the user), saves them on the verdict and marks the topic decided. The task of an owner that left the project
// (deleted or detached) goes to the first root lead that is not detached, still in Queued (never into a stage);
// with no such root, nothing is created. Any failure after a task was created deletes the created ones again
// (the delete path), so an accept happens whole or not at all. Returns the new task ids, in the verdict's order.
func (t *Team) AcceptVerdict(id int64) ([]int64, error) {
	t.work.Lock()
	ids, topic, err := t.acceptVerdictLocked(id)
	t.work.Unlock()
	if err != nil {
		return nil, err
	}
	t.topicChanged(topic.ProjectID, topic.ID)
	return ids, nil
}

func (t *Team) acceptVerdictLocked(id int64) ([]int64, store.BrainstormTopic, error) {
	v, topic, err := t.editableVerdict(id)
	if err != nil {
		return nil, topic, err
	}
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return nil, topic, err
	}
	// every owner is resolved before anything is created
	type planned struct {
		task  store.VerdictTask
		owner int64
	}
	var plan []planned
	root := rootOwner(agents)
	for _, tk := range v.Tasks {
		if tk.Off {
			continue
		}
		owner := tk.Owner
		if a, ok := store.FindAgent(agents, owner); !ok || a.Detached {
			if root == 0 {
				return nil, topic, BrainstormError(fmt.Sprintf("Nobody can take %q: its owner left the project.", tk.Title))
			}
			owner = root
		}
		plan = append(plan, planned{tk, owner})
	}
	decisions := verdictDecisions(topic, v)
	ids := []int64{}
	undo := func(cause error) ([]int64, store.BrainstormTopic, error) {
		t.dropTasks(v.ID, ids)
		return nil, topic, cause
	}
	for _, pl := range plan {
		desc := decisions
		if d := strings.TrimSpace(pl.task.Description); d != "" {
			desc = d + "\n\n" + decisions
		}
		// stage 0 with an agent: the standard path, so the task is Queued even on a project with stages
		task, err := t.userCreateTask(topic.ProjectID, pl.task.Title, desc, pl.owner, taskOrigin{})
		if err != nil {
			return undo(err)
		}
		ids = append(ids, task.ID)
	}
	now := time.Now()
	v.TaskIDs, v.AcceptedAt = ids, &now
	if err := t.st.SaveVerdict(v); err != nil {
		return undo(err)
	}
	if err := t.st.SetTopicStatus(topic.ID, store.TopicDecided); err != nil {
		v.TaskIDs, v.AcceptedAt = []int64{}, nil
		if serr := t.st.SaveVerdict(v); serr != nil {
			log.Printf("verdict %d: clearing the accept: %v", v.ID, serr)
		}
		return undo(err)
	}
	return ids, topic, nil
}

// dropTasks deletes the tasks an accept that failed had created, through the delete path (history, notes to the
// assignees, the board). Errors are only logged: the accept already failed. Called with t.work held.
func (t *Team) dropTasks(verdictID int64, ids []int64) {
	for _, id := range ids {
		if _, err := t.archiveTaskLocked(id); err != nil {
			log.Printf("verdict %d: removing task %d: %v", verdictID, id, err)
		}
	}
}

// rootOwner takes the task of an owner that left: the first root lead of the team that is not detached
// (0 when there is none).
func rootOwner(agents []store.Agent) int64 {
	for _, a := range store.TeamOrder(agents) {
		if a.ParentID == nil && !a.Detached {
			return a.ID
		}
	}
	return 0
}

// verdictDecisions is the part of a created task's description that comes from the verdict: the headline,
// the decision lines and the link to the topic.
func verdictDecisions(topic store.BrainstormTopic, v store.BrainstormVerdict) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From the brainstorm %q: %s\n", topic.Name, v.Headline)
	if len(v.Decisions) > 0 {
		b.WriteString("Decisions:\n")
		for i, d := range v.Decisions {
			fmt.Fprintf(&b, "%d. %s\n", i+1, d.Text)
		}
	}
	fmt.Fprintf(&b, "\nTopic: #/p/%d/brainstorm/%d", topic.ProjectID, topic.ID)
	return b.String()
}

// UndoVerdict archives the tasks the accept created and reopens the topic. Refused once any of them left Queued
// (or is running); tasks the user already deleted are left as they are.
func (t *Team) UndoVerdict(id int64) error {
	t.work.Lock()
	topic, err := t.undoVerdictLocked(id)
	t.work.Unlock()
	if err != nil {
		return err
	}
	t.topicChanged(topic.ProjectID, topic.ID)
	return nil
}

func (t *Team) undoVerdictLocked(id int64) (store.BrainstormTopic, error) {
	v, err := t.st.GetVerdict(id)
	if err != nil {
		return store.BrainstormTopic{}, err
	}
	topic, err := t.st.GetTopic(v.TopicID)
	if err != nil {
		return topic, err
	}
	if err := t.latestVerdict(v); err != nil {
		return topic, err
	}
	if v.AcceptedAt == nil {
		return topic, CardStateError("This verdict is not accepted.")
	}
	var live []store.Task
	for _, taskID := range v.TaskIDs {
		task, err := t.st.GetTask(taskID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return topic, err
		}
		if task.Status == store.StatusArchived {
			continue
		}
		if task.Status != store.StatusQueued || t.taskRunning(task.ID) {
			return topic, CardStateError(task.Ref() + " already started; the verdict can no longer be undone.")
		}
		live = append(live, task)
	}
	for _, task := range live {
		if _, err := t.archiveTaskLocked(task.ID); err != nil {
			return topic, err
		}
	}
	v.AcceptedAt, v.TaskIDs = nil, []int64{}
	if err := t.st.SaveVerdict(v); err != nil {
		return topic, err
	}
	return topic, t.st.SetTopicStatus(topic.ID, store.TopicOpen)
}

// taskRunning: an agent has an active run on the task.
func (t *Team) taskRunning(taskID int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, ar := range t.active {
		if ar.taskID == taskID {
			return true
		}
	}
	return false
}

// WaitingOnUser returns, per topic of the project, 1 when the topic waits on the user: its latest moderation has a
// dispute without a choice, or its latest verdict is written and not accepted (the Brainstorm tab's badge).
func (t *Team) WaitingOnUser(projectID int64) (map[int64]int, error) {
	topics, err := t.st.ListTopics(projectID)
	if err != nil {
		return nil, err
	}
	out := map[int64]int{}
	for _, tp := range topics {
		if tp.Archived {
			continue
		}
		mods, err := t.st.TopicModerations(tp.ID)
		if err != nil {
			return nil, err
		}
		if m, ok := latestModeration(mods); ok && openDispute(m) {
			out[tp.ID] = 1
			continue
		}
		v, ok, err := t.st.LatestVerdict(tp.ID)
		if err != nil {
			return nil, err
		}
		if !ok || v.AcceptedAt != nil {
			continue
		}
		card, err := t.st.GetCard(v.CardID)
		if err != nil {
			return nil, err
		}
		if card.Status == store.CardDone {
			out[tp.ID] = 1
		}
	}
	return out, nil
}

// ---- the summary: Save to Files and Send to lead ----

// topicDoc is what the summary of a topic is written from.
type topicDoc struct {
	topic   store.BrainstormTopic
	rounds  []store.BrainstormRound
	cards   []store.BrainstormCard
	mods    []store.BrainstormModeration
	verdict *store.BrainstormVerdict // the latest verdict, when it is written
	author  func(int64) string
}

// loadDoc reads the topic for its summary. Called with t.work held.
func (t *Team) loadDoc(topicID int64) (topicDoc, error) {
	var d topicDoc
	var err error
	if d.topic, err = t.st.GetTopic(topicID); err != nil {
		return d, err
	}
	if d.rounds, err = t.st.TopicRounds(topicID); err != nil {
		return d, err
	}
	if d.cards, err = t.st.TopicCards(topicID); err != nil {
		return d, err
	}
	if d.mods, err = t.st.TopicModerations(topicID); err != nil {
		return d, err
	}
	agents, err := t.st.ListAgents(d.topic.ProjectID)
	if err != nil {
		return d, err
	}
	names := map[int64]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	d.author = t.authorFn(names)
	v, ok, err := t.st.LatestVerdict(topicID)
	if err != nil {
		return d, err
	}
	if ok {
		for _, c := range d.cards {
			if c.ID == v.CardID && c.Status == store.CardDone {
				d.verdict = &v
			}
		}
	}
	return d, nil
}

// sources names a decision's sources ("you" for the user).
func (d topicDoc) sources(ids []int64) string {
	var out []string
	for _, id := range ids {
		if id == 0 {
			out = append(out, "you")
		} else {
			out = append(out, d.author(id))
		}
	}
	return strings.Join(out, ", ")
}

// selected lists the selected fragments by author, under the title of their answer.
func (d topicDoc) selected(b *strings.Builder) int {
	n := 0
	for _, c := range d.cards {
		if c.Superseded {
			continue
		}
		head := false
		for _, f := range c.Fragments {
			if !f.Selected {
				continue
			}
			if !head {
				fmt.Fprintf(b, "\n### %s: %s\n\n", d.author(c.AgentID), c.Title)
				head = true
			}
			fmt.Fprintf(b, "- **%s**: %s\n", f.Label, f.Text)
			n++
		}
	}
	return n
}

// summary writes the verdict when there is one, otherwise the moderator's latest reading and the selection.
// ok is false when there is neither a verdict nor a selection.
func (d topicDoc) summary(b *strings.Builder) bool {
	if v := d.verdict; v != nil {
		b.WriteString("\n## Verdict\n\n")
		fmt.Fprintf(b, "**%s**", v.Headline)
		if v.Edited {
			b.WriteString(" (edited)")
		}
		b.WriteString("\n\n")
		for i, dec := range v.Decisions {
			fmt.Fprintf(b, "%d. %s", i+1, dec.Text)
			if s := d.sources(dec.Sources); s != "" {
				fmt.Fprintf(b, " (%s)", s)
			}
			b.WriteString("\n")
		}
		head := false
		for _, tk := range v.Tasks {
			if tk.Off {
				continue
			}
			if !head {
				b.WriteString("\n### Tasks\n\n")
				head = true
			}
			fmt.Fprintf(b, "- %s (%s)", tk.Title, d.author(tk.Owner))
			if tk.Description != "" {
				fmt.Fprintf(b, ": %s", tk.Description)
			}
			b.WriteString("\n")
		}
		if len(v.Excluded) > 0 {
			b.WriteString("\n### Left out\n\n")
			for _, e := range v.Excluded {
				fmt.Fprintf(b, "- %s (%s): %s\n", e.Text, d.author(e.Agent), e.Why)
			}
		}
		return true
	}
	for i := len(d.mods) - 1; i >= 0; i-- {
		if d.mods[i].Status == modDone {
			fmt.Fprintf(b, "\n## Where the team stands\n\n%s\n", d.mods[i].Headline)
			break
		}
	}
	var sel strings.Builder
	if d.selected(&sel) == 0 {
		return false
	}
	b.WriteString("\n## Selected fragments\n")
	b.WriteString(sel.String())
	return true
}

// roundsText writes every round: the answers with their fragments, the reactions.
func (d topicDoc) roundsText(b *strings.Builder) {
	for i, r := range d.rounds {
		kind := "answers"
		if r.Kind == store.RoundReact {
			kind = "reactions"
		}
		fmt.Fprintf(b, "\n## Round %d: %s\n", i+1, kind)
		if i > 0 && strings.TrimSpace(r.Text) != "" {
			fmt.Fprintf(b, "\nYou asked: %s\n", r.Text)
		}
		for _, c := range d.cards {
			if c.RoundID != r.ID || c.Status != store.CardDone || c.Superseded {
				continue
			}
			switch c.Kind {
			case store.CardVerdict, store.CardSignoff:
				// the verdict is in its own section
			case store.CardReaction:
				var data reactionData
				_ = json.Unmarshal(c.Data, &data)
				for _, it := range data.Items {
					fmt.Fprintf(b, "\n- **%s** to **%s** (%s): %s\n", d.author(c.AgentID), d.author(it.To), it.Tone, it.Text)
				}
			default:
				ans, ok := asAnswer(c, d.author)
				if !ok {
					continue
				}
				fmt.Fprintf(b, "\n### %s: %s\n", ans.Author, ans.Title)
				if ans.Stance != "" {
					fmt.Fprintf(b, "\n*%s*\n", ans.Stance)
				}
				if ans.Summary != "" {
					fmt.Fprintf(b, "\n%s\n", ans.Summary)
				}
				b.WriteString("\n")
				for _, f := range ans.Fragments {
					fmt.Fprintf(b, "- **%s**: %s\n", f.Label, f.Text)
				}
				if c.Basis != "" {
					fmt.Fprintf(b, "\nBased on: %s\n", c.Basis)
				}
			}
		}
	}
}

// BrainstormMarkdown writes the topic for Files: the question, the verdict (or the moderator's latest reading and
// the selection), then every round. The name is fixed per topic (with the id, so two topics with the same slug do
// not overwrite each other), so a new save replaces it.
func (t *Team) BrainstormMarkdown(topicID int64) (string, []byte, error) {
	t.work.Lock()
	defer t.work.Unlock()
	d, err := t.loadDoc(topicID)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", d.topic.Name)
	if d.topic.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", d.topic.Description)
	}
	if len(d.rounds) > 0 && strings.TrimSpace(d.rounds[0].Text) != "" {
		fmt.Fprintf(&b, "\n## Question\n\n%s\n", d.rounds[0].Text)
	}
	d.summary(&b)
	d.roundsText(&b)
	return fmt.Sprintf("brainstorm-%d-%s.md", d.topic.ID, topicSlug(d.topic.Name)), []byte(b.String()), nil
}

// SendToLead sends the topic's summary (the verdict, or the selection) to the chosen lead as a user message: it is
// a chat request, so the lead can start tasks from it (start_task / create_task).
func (t *Team) SendToLead(topicID, leadID int64) (store.Message, error) {
	t.work.Lock()
	m, projectID, err := t.sendToLeadLocked(topicID, leadID)
	t.work.Unlock()
	if err != nil {
		return store.Message{}, err
	}
	t.Kick(projectID)
	return m, nil
}

func (t *Team) sendToLeadLocked(topicID, leadID int64) (store.Message, int64, error) {
	d, err := t.loadDoc(topicID)
	if err != nil {
		return store.Message{}, 0, err
	}
	agents, err := t.st.ListAgents(d.topic.ProjectID)
	if err != nil {
		return store.Message{}, 0, err
	}
	lead, ok := store.FindAgent(agents, leadID)
	if !ok {
		return store.Message{}, 0, BrainstormError("The lead is not in this project.")
	}
	if r := store.RolesOf(lead, agents); !r.IsLead && !r.IsRoot {
		return store.Message{}, 0, BrainstormError(lead.Name + " is not a lead.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From the brainstorm %q: turn this into tasks.", d.topic.Name)
	// link to the topic (UI route), so the user can get back from chat
	fmt.Fprintf(&b, "\nTopic: #/p/%d/brainstorm/%d\n", d.topic.ProjectID, d.topic.ID)
	if len(d.rounds) > 0 && strings.TrimSpace(d.rounds[0].Text) != "" {
		fmt.Fprintf(&b, "\nQuestion: %s\n", d.rounds[0].Text)
	}
	if !d.summary(&b) {
		return store.Message{}, 0, BrainstormError("Nothing to send yet: select fragments or ask for a verdict.")
	}
	m, err := t.addUserMessage(lead, b.String(), nil, false, false)
	return m, d.topic.ProjectID, err
}

// DeleteTopic deletes a brainstorm topic for good (the user's Delete): its running card runs and its moderator run
// are stopped first (each ends against a missing row and changes nothing), then the rows go. Tasks already created
// from an accepted verdict stay on the board. It returns the topic's project, so the caller removes the files.
func (t *Team) DeleteTopic(topicID int64) (int64, error) {
	t.work.Lock()
	tp, err := t.st.GetTopic(topicID)
	if err != nil {
		t.work.Unlock()
		return 0, err
	}
	cards, err := t.st.TopicCards(topicID)
	if err != nil {
		t.work.Unlock()
		return 0, err
	}
	mods, err := t.st.TopicModerations(topicID)
	if err != nil {
		t.work.Unlock()
		return 0, err
	}
	err = t.st.DeleteTopic(topicID)
	t.work.Unlock()
	if err != nil {
		return 0, err
	}
	running := map[int64]bool{}
	for _, c := range cards {
		if c.Status == store.CardRunning {
			running[c.ID] = true
		}
	}
	for len(running) > 0 && t.stopRun(func(_ int64, ar activeRun) bool {
		if running[ar.cardID] {
			delete(running, ar.cardID)
			return true
		}
		return false
	}) {
	}
	// the moderator stops only through moderator.Manager.Stop (ModeratorStarter has only Start)
	if s, ok := t.moderator.(interface{ Stop(int64) error }); ok {
		for _, m := range mods {
			if m.Status == modRunning {
				if err := s.Stop(m.ID); err != nil {
					log.Printf("brainstorm topic %d: stopping moderation %d: %v", topicID, m.ID, err)
				}
			}
		}
	}
	t.topicChanged(tp.ProjectID, topicID)
	return tp.ProjectID, nil
}

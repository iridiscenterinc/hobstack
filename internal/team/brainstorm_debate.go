package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hobstack/internal/config"
	"hobstack/internal/mcp"
	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// The debate side of brainstorming (spec: Brainstorm as a debate): the turn of each card kind and the
// tools the agents answer with. The moderator has its own run (not an agent card).

// Length limits checked by the tool handlers (the mcp parser checks shapes and counts only).
const (
	maxStance       = 40
	maxAnswerTitle  = 120
	maxSummary      = 240
	maxBasis        = 500
	maxFragLabel    = 60
	maxFragText     = 600
	maxReactText    = 600
	maxNote         = 600
	maxHeadline     = 200
	maxDecisionText = 300
	maxExcludedText = 300 // excluded text and why: not in the spec's limits, the same as a decision
	maxTaskTitle    = 120
	maxTaskDesc     = 2000
	maxVerdictTasks = 8      // the verdict's tasks, the reserve tasks the user added included
	modDone         = "done" // a finished moderation (its states are waiting / running / done / failed)
	fullRounds      = 3      // the latest rounds a turn shows in full; older ones only by their consensus
)

// reactionData is the JSON of a reaction card: To is the agent id it answers.
type reactionData struct {
	Items []reactionItem `json:"items"`
}

type reactionItem struct {
	To   int64  `json:"to"`
	Tone string `json:"tone"`
	Text string `json:"text"`
}

// signoffData is the JSON of a sign-off card; Task is the task proposed with a reserve.
type signoffData struct {
	Note string       `json:"note"`
	Task *signoffTask `json:"task,omitempty"`
}

type signoffTask struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Accepted    bool   `json:"accepted"` // the user added it as a separate task (Task 6)
}

// cardKind is the kind a card runs as: reaction / verdict / signoff, everything else (answer and the
// old idea / wild / question / combined cards) is an answer.
func cardKind(c store.BrainstormCard) string {
	switch c.Kind {
	case store.CardReaction, store.CardVerdict, store.CardSignoff:
		return c.Kind
	}
	return store.CardAnswer
}

// toolOf is the one tool of a card kind.
func toolOf(kind string) string {
	switch kind {
	case store.CardReaction:
		return "brainstorm_react"
	case store.CardVerdict:
		return "brainstorm_verdict"
	case store.CardSignoff:
		return "brainstorm_signoff"
	}
	return "brainstorm_answer"
}

// predecessor is the answer an "Another answer" card replaces: an older finished answer of the same agent in
// the same round that is not superseded yet (combined cards never count). ok is false for a first answer.
func predecessor(cards []store.BrainstormCard, card store.BrainstormCard) (store.BrainstormCard, bool) {
	if card.Combined() || cardKind(card) != store.CardAnswer {
		return store.BrainstormCard{}, false
	}
	var prev store.BrainstormCard
	found := false
	for _, x := range cards {
		if x.ID < card.ID && x.RoundID == card.RoundID && x.AgentID == card.AgentID && x.Status == store.CardDone &&
			!x.Superseded && !x.Combined() && cardKind(x) == store.CardAnswer && x.Kind != store.CardQuestion {
			prev, found = x, true
		}
	}
	return prev, found
}

// answerDone runs after an answer card is done: the answer it replaces (Another answer) is superseded and the
// round's moderation goes stale. Errors are only logged: the answer itself is saved. Called with t.work held.
func (t *Team) answerDone(card store.BrainstormCard) {
	defer t.roundChanged(card)
	cards, err := t.st.TopicCards(card.TopicID)
	if err != nil {
		log.Printf("brainstorm card %d: %v", card.ID, err)
		return
	}
	prev, ok := predecessor(cards, card)
	if !ok {
		return
	}
	if err := t.st.SupersedeCard(prev.ID); err != nil {
		log.Printf("brainstorm card %d: superseding %d: %v", card.ID, prev.ID, err)
	}
}

// roundChanged runs after an answer or a reaction of the round is done: a reading of the round that already
// finished (the card came late: a Retry, Another answer) goes stale. A round's first cards end before its
// moderation exists, so they never mark it. Called with t.work held.
func (t *Team) roundChanged(card store.BrainstormCard) {
	if err := t.st.MarkModerationStale(card.RoundID); err != nil {
		log.Printf("brainstorm card %d: %v", card.ID, err)
	}
}

// brainstormTurn writes the agent's turn for the card, by its kind, with what it may see of the topic.
func (t *Team) brainstormTurn(p store.Project, a store.Agent, agents []store.Agent, card store.BrainstormCard) (string, error) {
	topic, err := t.st.GetTopic(card.TopicID)
	if err != nil {
		return "", err
	}
	rounds, err := t.st.TopicRounds(topic.ID)
	if err != nil {
		return "", err
	}
	cards, err := t.st.TopicCards(topic.ID)
	if err != nil {
		return "", err
	}
	mods, err := t.st.TopicModerations(topic.ID)
	if err != nil {
		return "", err
	}
	files, err := t.st.ListTopicFiles(topic.ID)
	if err != nil {
		return "", err
	}
	names := map[int64]string{}
	for _, ag := range agents {
		names[ag.ID] = ag.Name
	}
	c := t.debateContext(topic, cards, rounds, mods, card, names)
	c.Self = a.Name
	// attachments: <ProjectBrainstormDir>/<topic>/<stored>
	dir := ""
	if t.filesRoot != "" {
		dir = filepath.Join(config.ProjectBrainstormDir(t.filesRoot, p.ID), strconv.FormatInt(topic.ID, 10))
	}
	for _, f := range files {
		c.Files = append(c.Files, prompt.FileRef{Name: f.Name, Path: filepath.Join(dir, f.Stored)})
	}

	switch cardKind(card) {
	case store.CardReaction:
		return prompt.ReactTurn(c), nil
	case store.CardVerdict:
		var participants []string
		for _, ag := range participantsOf(topic, agents) {
			participants = append(participants, ag.Name)
		}
		return prompt.VerdictTurn(c, participants), nil
	case store.CardSignoff:
		v, err := t.cardVerdict(card)
		if err != nil {
			return "", err
		}
		return prompt.SignoffTurn(c, verdictText(v, t.authorFn(names))), nil
	}
	if card.Combined() {
		// a combined card (Combine goes away with the debate UI): an answer that continues from its two sources
		c.Rounds, c.Another, c.OnlySelection = nil, false, true
		c.Selected = nil
		for _, x := range cards {
			if x.ID == *card.SourceA || x.ID == *card.SourceB {
				if ans, ok := asAnswer(x, t.authorFn(names)); ok {
					for _, f := range ans.Fragments {
						c.Selected = append(c.Selected, prompt.DebateFragment{Author: ans.Author, Label: f.Label, Text: f.Text})
					}
				}
			}
		}
		c.Message = "Combine these two answers into one: keep the best of both and resolve where they conflict. Say briefly what you left out and why."
	}
	return prompt.AnswerTurn(c), nil
}

// authorFn names an agent, a deleted one included.
func (t *Team) authorFn(names map[int64]string) func(int64) string {
	return func(id int64) string {
		if n, ok := names[id]; ok {
			return n
		}
		return t.authorOf(id)
	}
}

// participantsOf returns the topic's participants that still exist, in team order (the whole team is ordered,
// then filtered, so an agent whose lead is not a participant keeps its depth).
func participantsOf(topic store.BrainstormTopic, agents []store.Agent) []store.Agent {
	var out []store.Agent
	for _, a := range store.TeamOrder(agents) {
		if slices.Contains(topic.Participants, a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// cardVerdict is the verdict a sign-off card signs: its own, or the topic's latest.
func (t *Team) cardVerdict(card store.BrainstormCard) (store.BrainstormVerdict, error) {
	if card.VerdictID != nil {
		return t.st.GetVerdict(*card.VerdictID)
	}
	v, ok, err := t.st.LatestVerdict(card.TopicID)
	if err == nil && !ok {
		err = errors.New("the topic has no verdict to sign")
	}
	return v, err
}

// verdictText writes the verdict for a sign-off turn.
func verdictText(v store.BrainstormVerdict, author func(int64) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Headline: %s\n", v.Headline)
	if len(v.Decisions) > 0 {
		b.WriteString("Decisions:\n")
		for _, d := range v.Decisions {
			var src []string
			for _, id := range d.Sources {
				if id == 0 {
					src = append(src, "you")
				} else {
					src = append(src, author(id))
				}
			}
			if len(src) > 0 {
				fmt.Fprintf(&b, "- %s (%s)\n", d.Text, strings.Join(src, ", "))
			} else {
				fmt.Fprintf(&b, "- %s\n", d.Text)
			}
		}
	}
	if len(v.Excluded) > 0 {
		b.WriteString("Left out:\n")
		for _, e := range v.Excluded {
			fmt.Fprintf(&b, "- %s (%s): %s\n", e.Text, author(e.Agent), e.Why)
		}
	}
	if len(v.Tasks) > 0 {
		b.WriteString("Tasks:\n")
		for _, tk := range v.Tasks {
			if tk.Off {
				continue
			}
			fmt.Fprintf(&b, "- %s (%s)", tk.Title, author(tk.Owner))
			if tk.Description != "" {
				fmt.Fprintf(&b, ": %s", tk.Description)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// asAnswer shows a finished card as an answer in a turn: the new answers as they are, the old idea / wild /
// combined cards as an answer with one fragment, an old question with the user's answer as its fragment.
func asAnswer(x store.BrainstormCard, author func(int64) string) (prompt.DebateAnswer, bool) {
	a := prompt.DebateAnswer{Author: author(x.AgentID), Stance: x.Stance, Title: x.Title, Summary: x.Summary}
	switch x.Kind {
	case store.CardAnswer:
		for _, f := range x.Fragments {
			a.Fragments = append(a.Fragments, prompt.DebateFragment{Label: f.Label, Text: f.Text})
		}
	case store.CardQuestion:
		if x.Answer == "" {
			return a, false
		}
		a.Stance = "asked the user"
		if x.Text != "" && x.Text != x.Title {
			a.Title += " " + x.Text
		}
		a.Fragments = []prompt.DebateFragment{{Label: "The user's answer", Text: x.Answer}}
	default: // idea, wild, combined
		label := "Idea"
		if x.Kind == store.CardWild {
			label = "Wild idea"
		}
		a.Fragments = []prompt.DebateFragment{{Label: label, Text: x.Text}}
	}
	return a, true
}

// debateContext is what the card's agent sees of the topic: the question, the rounds up to the card's (the latest 3
// in full, older ones as their moderation headline; the verdict sees every round in full), the user's dispute choices
// and the fragments selected in those rounds.
// The answers of the card's own round are left out for an answer card (answers run in parallel and stay
// independent), except the agent's own earlier answer (Another answer). Self and Files are set by the caller.
func (t *Team) debateContext(topic store.BrainstormTopic, cards []store.BrainstormCard, rounds []store.BrainstormRound,
	mods []store.BrainstormModeration, card store.BrainstormCard, names map[int64]string) prompt.DebateContext {
	author := t.authorFn(names)
	answerCard := cardKind(card) == store.CardAnswer
	allRounds := cardKind(card) == store.CardVerdict // the verdict weighs the whole debate
	c := prompt.DebateContext{Topic: topic.Name, Description: topic.Description}
	if len(rounds) > 0 {
		c.Question = rounds[0].Text
	}
	// the latest finished moderation per round (mods come oldest first)
	done := map[int64]store.BrainstormModeration{}
	for _, m := range mods {
		if m.Status == modDone {
			done[m.RoundID] = m
		}
	}
	var upto []store.BrainstormRound
	for _, r := range rounds {
		if r.ID <= card.RoundID {
			upto = append(upto, r)
		}
	}
	for i, r := range upto {
		dr := prompt.DebateRound{N: i + 1, Kind: r.Kind, Consensus: done[r.ID].Headline}
		current := r.ID == card.RoundID
		if i > 0 && r.Kind == store.RoundAsk && !(current && answerCard) {
			dr.Text = r.Text
		}
		if current && answerCard && i > 0 {
			c.Message = r.Text
		}
		if current {
			c.OnlySelection = answerCard && r.Selection
		}
		if allRounds || i >= len(upto)-fullRounds {
			for _, x := range cards {
				if x.RoundID != r.ID || x.Status != store.CardDone || x.Superseded || x.ID == card.ID {
					continue
				}
				if current && answerCard && x.AgentID != card.AgentID {
					continue
				}
				switch x.Kind {
				case store.CardVerdict, store.CardSignoff:
					// the verdict and the sign-offs are not part of the debate
				case store.CardReaction:
					var d reactionData
					_ = json.Unmarshal(x.Data, &d)
					for _, it := range d.Items {
						dr.Reactions = append(dr.Reactions, prompt.DebateReaction{Author: author(x.AgentID), To: author(it.To), Tone: it.Tone, Text: it.Text})
					}
				default:
					if ans, ok := asAnswer(x, author); ok {
						dr.Answers = append(dr.Answers, ans)
					}
				}
			}
		}
		c.Rounds = append(c.Rounds, dr)
	}
	for _, m := range mods {
		if m.Status != modDone || m.RoundID > card.RoundID || m.Dispute == nil || m.Choice == nil {
			continue
		}
		if i := *m.Choice; i >= 0 && i < len(m.Dispute.Options) {
			o := m.Dispute.Options[i]
			line := fmt.Sprintf("%s Chosen: %s (%s)", m.Dispute.Question, o.Title, author(o.Agent))
			if o.Text != "" {
				line += ": " + o.Text
			}
			c.Choices = append(c.Choices, line)
		}
	}
	for _, x := range cards {
		if x.Superseded || x.RoundID > card.RoundID {
			continue // a later round's fragments are not part of what this card answers
		}
		for _, f := range x.Fragments {
			if f.Selected {
				c.Selected = append(c.Selected, prompt.DebateFragment{Author: author(x.AgentID), Label: f.Label, Text: f.Text})
			}
		}
	}
	_, c.Another = predecessor(cards, card)
	return c
}

// ---- the tools ----

// problems collects every problem of a tool call, so the agent fixes them in one go.
type problems []string

func (p *problems) add(format string, a ...any) { *p = append(*p, fmt.Sprintf(format, a...)) }

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return errors.New(strings.Join(p, "; "))
}

// text trims a field and checks its length in characters (min 0 = optional).
func (p *problems) text(field, v string, min, max int) string {
	v = strings.TrimSpace(v)
	n := utf8.RuneCountInString(v)
	switch {
	case n < min:
		p.add("%s is required", field)
	case n > max:
		p.add("%s is too long: %d characters, at most %d", field, n, max)
	}
	return v
}

// debateCard returns the running card of the caller's brainstorm run, when the tool fits its kind.
// Called with t.work held.
func (t *Team) debateCard(c mcp.Caller, kind string) (store.BrainstormCard, error) {
	tool := toolOf(kind)
	if c.BrainstormCardID == 0 {
		return store.BrainstormCard{}, errors.New(tool + " is only available in a brainstorming run")
	}
	card, err := t.st.GetCard(c.BrainstormCardID)
	if err != nil {
		return store.BrainstormCard{}, err
	}
	if cardKind(card) != kind {
		return store.BrainstormCard{}, fmt.Errorf("%s does not fit this card; use %s", tool, toolOf(cardKind(card)))
	}
	if card.Status != store.CardRunning || card.RunID != c.RunID {
		return store.BrainstormCard{}, errors.New("You already answered this card.")
	}
	return card, nil
}

// resolver finds the topic's participants by name (case and spaces ignored).
type resolver struct {
	ids   map[string]int64
	names []string
}

func (t *Team) participants(topic store.BrainstormTopic) (resolver, error) {
	agents, err := t.st.ListAgents(topic.ProjectID)
	if err != nil {
		return resolver{}, err
	}
	r := resolver{ids: map[string]int64{}}
	for _, a := range participantsOf(topic, agents) {
		r.ids[strings.ToLower(a.Name)] = a.ID
		r.names = append(r.names, a.Name)
	}
	return r, nil
}

// find resolves a name; a problem is added (under field) when it is not a participant.
func (r resolver) find(p *problems, field, name string) (int64, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, false // reported as required by the parser
	}
	id, ok := r.ids[strings.ToLower(name)]
	if !ok {
		p.add("%s: %q is not a participant of this topic (participants: %s)", field, name, strings.Join(r.names, ", "))
	}
	return id, ok
}

// BrainstormAnswer is the brainstorm_answer tool: the answer becomes the run's card, in fragments.
func (t *Team) BrainstormAnswer(c mcp.Caller, in mcp.BrainstormAnswerInput) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	card, err := t.debateCard(c, store.CardAnswer)
	if err != nil {
		return "", err
	}
	var p problems
	stance := p.text("stance", in.Stance, 1, maxStance)
	title := p.text("title", in.Title, 1, maxAnswerTitle)
	summary := p.text("summary", in.Summary, 1, maxSummary)
	basis := p.text("basis", in.Basis, 0, maxBasis)
	if n := len(in.Fragments); n < 1 || n > 8 {
		p.add("fragments needs 1-8 items, got %d", n)
	}
	var frags []store.BrainstormFragment
	for i, f := range in.Fragments {
		path := fmt.Sprintf("fragments[%d].", i+1)
		frags = append(frags, store.BrainstormFragment{Label: p.text(path+"label", f.Label, 1, maxFragLabel), Text: p.text(path+"text", f.Text, 1, maxFragText)})
	}
	if err := p.err(); err != nil {
		return "", err
	}
	if err := t.st.FinishAnswer(card.ID, stance, title, summary, basis, frags); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "", errors.New("You already answered this card.")
		}
		return "", err
	}
	t.answerDone(card)
	t.cardEnded(card)
	t.emit(c.ProjectID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	return "Your answer is on the topic. Stop here.", nil
}

// BrainstormReact is the brainstorm_react tool: 1-3 reactions, each to another participant.
func (t *Team) BrainstormReact(c mcp.Caller, in mcp.BrainstormReactInput) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	card, err := t.debateCard(c, store.CardReaction)
	if err != nil {
		return "", err
	}
	topic, err := t.st.GetTopic(card.TopicID)
	if err != nil {
		return "", err
	}
	who, err := t.participants(topic)
	if err != nil {
		return "", err
	}
	var p problems
	stance := p.text("stance", in.Stance, 1, maxStance)
	if n := len(in.Items); n < 1 || n > 3 {
		p.add("items needs 1-3 items, got %d", n)
	}
	var d reactionData
	for i, it := range in.Items {
		path := fmt.Sprintf("items[%d].", i+1)
		text := p.text(path+"text", it.Text, 1, maxReactText)
		id, ok := who.find(&p, path+"to", it.To)
		if ok && id == card.AgentID {
			p.add("%sto: you cannot react to yourself; react to another participant", path)
		}
		d.Items = append(d.Items, reactionItem{To: id, Tone: strings.TrimSpace(it.Tone), Text: text})
	}
	if err := p.err(); err != nil {
		return "", err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	if err := t.st.FinishCardData(card.ID, stance, "", data); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "", errors.New("You already answered this card.")
		}
		return "", err
	}
	t.roundChanged(card)
	t.cardEnded(card)
	t.emit(c.ProjectID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	return "Your reaction is on the topic. Stop here.", nil
}

// BrainstormSignoff is the brainstorm_signoff tool: agree, or reserve with a note (and optionally one task).
func (t *Team) BrainstormSignoff(c mcp.Caller, in mcp.BrainstormSignoffInput) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	card, err := t.debateCard(c, store.CardSignoff)
	if err != nil {
		return "", err
	}
	var p problems
	status := strings.TrimSpace(in.Status)
	d := signoffData{Note: p.text("note", in.Note, 0, maxNote)}
	if status == "reserve" && d.Note == "" {
		p.add("note is required with reserve")
	}
	if in.Task != nil {
		if status != "reserve" {
			p.add("task goes only with reserve")
		}
		d.Task = &signoffTask{Title: p.text("task.title", in.Task.Title, 1, maxTaskTitle),
			Description: p.text("task.description", in.Task.Description, 0, maxTaskDesc)}
	}
	if err := p.err(); err != nil {
		return "", err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	if err := t.st.FinishCardData(card.ID, status, d.Note, data); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "", errors.New("You already answered this card.")
		}
		return "", err
	}
	t.emit(c.ProjectID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	return "Your sign-off is on the verdict. Stop here.", nil
}

// BrainstormVerdict is the brainstorm_verdict tool: it fills the card's verdict (created when the user asked for it)
// and finishes the card.
func (t *Team) BrainstormVerdict(c mcp.Caller, in mcp.BrainstormVerdictInput) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	card, err := t.debateCard(c, store.CardVerdict)
	if err != nil {
		return "", err
	}
	if card.VerdictID == nil {
		return "", errors.New("this card has no verdict to write")
	}
	v, err := t.st.GetVerdict(*card.VerdictID)
	if err != nil {
		return "", err
	}
	topic, err := t.st.GetTopic(card.TopicID)
	if err != nil {
		return "", err
	}
	who, err := t.participants(topic)
	if err != nil {
		return "", err
	}
	var p problems
	v.Headline = p.text("headline", in.Headline, 1, maxHeadline)
	if n := len(in.Decisions); n < 1 || n > 10 {
		p.add("decisions needs 1-10 items, got %d", n)
	}
	v.Decisions = []store.VerdictDecision{}
	for i, d := range in.Decisions {
		path := fmt.Sprintf("decisions[%d].", i+1)
		dec := store.VerdictDecision{Text: p.text(path+"text", d.Text, 1, maxDecisionText), Sources: []int64{}}
		for j, s := range d.Sources {
			id := int64(0) // "you" = the user
			if !strings.EqualFold(strings.TrimSpace(s), "you") {
				var ok bool
				if id, ok = who.find(&p, fmt.Sprintf("%ssources[%d]", path, j+1), s); !ok {
					continue
				}
			}
			if !slices.Contains(dec.Sources, id) {
				dec.Sources = append(dec.Sources, id)
			}
		}
		v.Decisions = append(v.Decisions, dec)
	}
	if len(in.Excluded) > 10 {
		p.add("excluded has %d items, at most 10", len(in.Excluded))
	}
	v.Excluded = []store.VerdictExcluded{}
	for i, e := range in.Excluded {
		path := fmt.Sprintf("excluded[%d].", i+1)
		id, _ := who.find(&p, path+"agent", e.Agent)
		v.Excluded = append(v.Excluded, store.VerdictExcluded{Agent: id,
			Text: p.text(path+"text", e.Text, 1, maxExcludedText), Why: p.text(path+"why", e.Why, 1, maxExcludedText)})
	}
	if len(in.Tasks) > maxVerdictTasks {
		p.add("tasks has %d items, at most %d", len(in.Tasks), maxVerdictTasks)
	}
	v.Tasks = []store.VerdictTask{}
	for i, tk := range in.Tasks {
		path := fmt.Sprintf("tasks[%d].", i+1)
		id, _ := who.find(&p, path+"owner", tk.Owner)
		v.Tasks = append(v.Tasks, store.VerdictTask{Key: fmt.Sprintf("t%d", i+1), Owner: id,
			Title: p.text(path+"title", tk.Title, 1, maxTaskTitle), Description: p.text(path+"description", tk.Description, 0, maxTaskDesc)})
	}
	if err := p.err(); err != nil {
		return "", err
	}
	if err := t.st.SaveVerdict(v); err != nil {
		return "", err
	}
	if err := t.st.FinishCardData(card.ID, "", v.Headline, nil); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "", errors.New("You already answered this card.")
		}
		return "", err
	}
	t.onVerdictDone(v)
	t.emit(c.ProjectID, "brainstorm", map[string]int64{"topicId": card.TopicID})
	return "Your verdict is saved. Stop here.", nil
}

// BrainstormModerate is only served by the moderator's own backend (a wrapper around this one).
func (t *Team) BrainstormModerate(c mcp.Caller, in mcp.ModerateInput) (string, error) {
	return "", errors.New("brainstorm_moderate is only for the moderator run")
}

package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// finishAnswer makes the card a finished answer with the given fragments.
func (e *env) finishAnswer(t *testing.T, cardID int64, labels ...string) {
	t.Helper()
	if err := e.st.SetCardState(cardID, store.CardRunning, "run", ""); err != nil {
		t.Fatal(err)
	}
	var frags []store.BrainstormFragment
	for _, l := range labels {
		frags = append(frags, store.BrainstormFragment{Label: l, Text: l + " text"})
	}
	if err := e.st.FinishAnswer(cardID, "propose", "Title", "Summary", "", frags); err != nil {
		t.Fatal(err)
	}
}

type topicBody struct {
	Topic       store.BrainstormTopic        `json:"topic"`
	Rounds      []store.BrainstormRound      `json:"rounds"`
	Cards       []cardView                   `json:"cards"`
	Moderations []store.BrainstormModeration `json:"moderations"`
	Verdict     *store.BrainstormVerdict     `json:"verdict"`
	AgentsOrder []int64                      `json:"agentsOrder"`
}

func (e *env) topicBody(t *testing.T, id int64) topicBody {
	t.Helper()
	code, raw := e.do(t, "GET", "/api/brainstorm/"+itoa(id), nil)
	if code != http.StatusOK {
		t.Fatalf("get: %d %s", code, raw)
	}
	var b topicBody
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDebateAPIFlow(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	a := e.addWorker(t, p.ID, "Ana")
	b := e.addWorker(t, p.ID, "Bob")
	code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/brainstorm",
		map[string]any{"name": "Pricing", "description": "How do we price?", "participants": []int64{a.ID, b.ID}, "autoRounds": 2})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, raw)
	}
	var tp store.BrainstormTopic
	json.Unmarshal(raw, &tp)
	if tp.AutoRounds != 2 {
		t.Fatalf("autoRounds: %d", tp.AutoRounds)
	}
	if code, _ := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/brainstorm",
		map[string]any{"name": "Bad", "participants": []int64{a.ID}, "autoRounds": 9}); code != http.StatusBadRequest {
		t.Fatalf("autoRounds 9: %d", code)
	}
	body := e.topicBody(t, tp.ID)
	if len(body.Rounds) != 1 || len(body.Cards) != 2 || len(body.AgentsOrder) != 2 || body.Verdict != nil {
		t.Fatalf("shape: %+v", body)
	}
	// the sequence is still running: autoRounds can change
	if code, raw := e.do(t, "PATCH", "/api/brainstorm/"+itoa(tp.ID), map[string]any{"autoRounds": 4}); code != http.StatusOK {
		t.Fatalf("patch autoRounds: %d %s", code, raw)
	}
	for _, c := range body.Cards {
		e.finishAnswer(t, c.ID, "One", "Two")
	}
	// select a fragment, a whole card, then clear
	frag := e.topicBody(t, tp.ID).Cards[0].Fragments[0]
	if code, raw := e.do(t, "PUT", "/api/brainstorm/fragments/"+itoa(frag.ID), map[string]any{"selected": true}); code != http.StatusNoContent {
		t.Fatalf("select: %d %s", code, raw)
	}
	if sel, _ := e.st.SelectedFragments(tp.ID); len(sel) != 1 {
		t.Fatalf("selected: %+v", sel)
	}
	cardID := body.Cards[1].ID
	if code, _ := e.do(t, "POST", "/api/brainstorm/cards/"+itoa(cardID)+"/select-all", map[string]any{"on": true}); code != http.StatusNoContent {
		t.Fatalf("select-all: %d", code)
	}
	if sel, _ := e.st.SelectedFragments(tp.ID); len(sel) != 3 {
		t.Fatalf("selected: %+v", sel)
	}
	if code, _ := e.do(t, "POST", "/api/brainstorm/"+itoa(tp.ID)+"/clear-selection", nil); code != http.StatusNoContent {
		t.Fatalf("clear: %d", code)
	}
	if sel, _ := e.st.SelectedFragments(tp.ID); len(sel) != 0 {
		t.Fatalf("selected after clear: %+v", sel)
	}
	if code, _ := e.do(t, "PUT", "/api/brainstorm/fragments/99999", map[string]any{"selected": true}); code != http.StatusNotFound {
		t.Fatalf("missing fragment: %d", code)
	}
	// a finished moderation with a dispute
	rid := body.Rounds[0].ID
	m, err := e.st.AddModeration(tp.ID, rid)
	if err != nil {
		t.Fatal(err)
	}
	dispute := &store.ModDispute{Question: "Which?", Options: []store.ModOption{{Agent: a.ID, Title: "A", Text: "a"}, {Agent: b.ID, Title: "B", Text: "b"}}}
	if err := e.st.FinishModeration(m.ID, store.BrainstormModeration{Headline: "h", Dispute: dispute}); err != nil {
		t.Fatal(err)
	}
	// the user waits on the dispute: the list says so, and a verdict is refused
	var list struct {
		OpenQuestions int `json:"openQuestions"`
		Topics        []struct {
			ID            int64  `json:"id"`
			Waiting       int    `json:"waiting"`
			OpenQuestions int    `json:"openQuestions"`
			Status        string `json:"status"`
		} `json:"topics"`
	}
	code, raw = e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/brainstorm", nil)
	json.Unmarshal(raw, &list)
	if code != http.StatusOK || len(list.Topics) != 1 || list.Topics[0].Waiting != 1 || list.Topics[0].OpenQuestions != 1 ||
		list.Topics[0].Status != "open" || list.OpenQuestions != 1 {
		t.Fatalf("list: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", "/api/brainstorm/"+itoa(tp.ID)+"/verdict", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("verdict with an open dispute: %d", code)
	}
	for _, bad := range []int{5, -1} {
		if code, _ := e.do(t, "PUT", "/api/brainstorm/moderations/"+itoa(m.ID)+"/choice", map[string]any{"choice": bad}); code != http.StatusBadRequest {
			t.Fatalf("choice %v: %d", bad, code)
		}
	}
	if code, raw := e.do(t, "PUT", "/api/brainstorm/moderations/"+itoa(m.ID)+"/choice", map[string]any{"choice": 1}); code != http.StatusNoContent {
		t.Fatalf("choice: %d %s", code, raw)
	}
	if got := e.topicBody(t, tp.ID).Moderations; len(got) != 1 || got[0].Choice == nil || *got[0].Choice != 1 {
		t.Fatalf("moderations: %+v", got)
	}
	// the sequence ended (the moderation is done and no further round followed): autoRounds is fixed
	if code, raw := e.do(t, "PATCH", "/api/brainstorm/"+itoa(tp.ID), map[string]any{"autoRounds": 5}); code != http.StatusBadRequest ||
		!strings.Contains(string(raw), "The automatic rounds already ended.") {
		t.Fatalf("patch after the end: %d %s", code, raw)
	}
	// the verdict
	code, raw = e.do(t, "POST", "/api/brainstorm/"+itoa(tp.ID)+"/verdict", map[string]any{"authorId": a.ID})
	if code != http.StatusCreated {
		t.Fatalf("verdict: %d %s", code, raw)
	}
	var v store.BrainstormVerdict
	json.Unmarshal(raw, &v)
	if v.ID == 0 || v.AuthorID != a.ID {
		t.Fatalf("verdict: %s", raw)
	}
	if got := e.topicBody(t, tp.ID); got.Verdict == nil || got.Verdict.ID != v.ID {
		t.Fatalf("topic verdict: %+v", got.Verdict)
	}
	// not written yet: it cannot be accepted
	if code, _ := e.do(t, "POST", "/api/brainstorm/verdicts/"+itoa(v.ID)+"/accept", nil); code != http.StatusConflict {
		t.Fatalf("accept before it is written: %d", code)
	}
	// written: edit, toggle a task, accept and undo
	vc, _ := e.st.GetVerdict(v.ID)
	if err := e.st.FinishCardData(vc.CardID, "", "Verdict", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	vc.Headline = "Ship it"
	vc.Decisions = []store.VerdictDecision{{Text: "Do X", Sources: []int64{}}}
	vc.Tasks = []store.VerdictTask{{Key: "t1", Owner: b.ID, Title: "Do X", Description: "x"}}
	if err := e.st.SaveVerdict(vc); err != nil {
		t.Fatal(err)
	}
	vurl := "/api/brainstorm/verdicts/" + itoa(v.ID)
	if code, raw := e.do(t, "PUT", vurl, map[string]any{"headline": "Ship it now", "decisions": []string{"Do X first"}}); code != http.StatusNoContent {
		t.Fatalf("edit: %d %s", code, raw)
	}
	if code, raw := e.do(t, "PUT", vurl, map[string]any{"task": map[string]any{"key": "t1", "off": true}}); code != http.StatusNoContent {
		t.Fatalf("task off: %d %s", code, raw)
	}
	if code, raw := e.do(t, "PUT", vurl, map[string]any{"task": map[string]any{"key": "t1", "off": false}}); code != http.StatusNoContent {
		t.Fatalf("task on: %d %s", code, raw)
	}
	if code, _ := e.do(t, "PUT", vurl, map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("empty edit: %d", code)
	}
	if got := e.topicBody(t, tp.ID).Verdict; got == nil || got.Headline != "Ship it now" || !got.Edited || got.Tasks[0].Off {
		t.Fatalf("edited verdict: %+v", got)
	}
	code, raw = e.do(t, "POST", vurl+"/accept", nil)
	if code != http.StatusOK {
		t.Fatalf("accept: %d %s", code, raw)
	}
	var acc struct {
		TaskIDs []int64 `json:"taskIds"`
	}
	json.Unmarshal(raw, &acc)
	if len(acc.TaskIDs) != 1 {
		t.Fatalf("accept result: %s", raw)
	}
	if got := e.topicBody(t, tp.ID); got.Topic.Status != "decided" || got.Verdict.AcceptedAt == nil {
		t.Fatalf("decided: %+v", got.Topic)
	}
	if code, raw := e.do(t, "POST", vurl+"/undo", nil); code != http.StatusNoContent {
		t.Fatalf("undo: %d %s", code, raw)
	}
	if got := e.topicBody(t, tp.ID); got.Topic.Status != "open" || got.Verdict.AcceptedAt != nil {
		t.Fatalf("after undo: %+v", got.Topic)
	}
}

// an idea, a wild idea, a question and a combined card made before the debate come out as answers with one fragment
func TestOldTopicView(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	a := e.addWorker(t, p.ID, "Ana")
	b := e.addWorker(t, p.ID, "Bob")
	tp := e.makeTopic(t, p.ID, "Old", a.ID, b.ID)
	_, cards, err := e.tm.NewRound(tp.ID, "go", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 300)
	if err := e.st.FinishCard(cards[0].ID, store.CardIdea, "Alpha", long, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.st.FinishCard(cards[1].ID, store.CardQuestion, "Which?", "A or B?", "", []string{"A", "B"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AnswerCard(cards[1].ID, "A"); err != nil {
		t.Fatal(err)
	}
	body := e.topicBody(t, tp.ID)
	if len(body.Cards) != 2 {
		t.Fatalf("cards: %+v", body.Cards)
	}
	for _, c := range body.Cards {
		if c.Kind != store.CardAnswer || len(c.Fragments) != 1 || c.Stance != "" {
			t.Fatalf("card: %+v", c)
		}
	}
	idea, question := body.Cards[0], body.Cards[1]
	if f := idea.Fragments[0]; f.Label != "Answer" || f.Text != long || f.Selected {
		t.Fatalf("idea fragment: %+v", f)
	}
	if n := len([]rune(idea.Summary)); n != 240 {
		t.Fatalf("summary length: %d", n)
	}
	if f := question.Fragments[0]; f.Text != "A or B? — A" || question.Summary != "A or B? — A" {
		t.Fatalf("question: %+v", question)
	}
	if idea.AgentName == "" {
		t.Fatalf("agent name missing")
	}
}

func TestMentionRound(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	ana := e.addWorker(t, p.ID, "Ana")
	am := e.addWorker(t, p.ID, "Ana Maria")
	bob := e.addWorker(t, p.ID, "Bob")
	out := e.addWorker(t, p.ID, "Zed") // not a participant
	tp := e.makeTopic(t, p.ID, "M", ana.ID, am.ID, bob.ID)
	post := func(body map[string]any) (int, []store.BrainstormCard) {
		code, raw := e.do(t, "POST", "/api/brainstorm/"+itoa(tp.ID)+"/rounds", body)
		var got struct {
			Cards []store.BrainstormCard `json:"cards"`
		}
		json.Unmarshal(raw, &got)
		if code != http.StatusCreated && code != http.StatusBadRequest {
			t.Fatalf("%v: %d %s", body, code, raw)
		}
		return code, got.Cards
	}
	ids := func(cards []store.BrainstormCard) map[int64]bool {
		m := map[int64]bool{}
		for _, c := range cards {
			m[c.AgentID] = true
		}
		return m
	}
	_, cards := post(map[string]any{"text": "@ana maria, what do you think?"})
	if got := ids(cards); len(got) != 1 || !got[am.ID] {
		t.Fatalf("longest name: %v", got)
	}
	_, cards = post(map[string]any{"text": "@Ana and @bob?"})
	if got := ids(cards); len(got) != 2 || !got[ana.ID] || !got[bob.ID] {
		t.Fatalf("two mentions: %v", got)
	}
	_, cards = post(map[string]any{"text": "mail me@Ana.test or @Zed"})
	if got := ids(cards); len(got) != 3 {
		t.Fatalf("no participant mentioned asks everyone: %v (zed %d)", got, out.ID)
	}
	_, cards = post(map[string]any{"text": "@Anabel who?"})
	if got := ids(cards); len(got) != 3 {
		t.Fatalf("not a whole name: %v", got)
	}
	// explicit agents win over the text
	code, cards := post(map[string]any{"text": "@Bob", "agents": []int64{ana.ID}})
	if code != http.StatusCreated || len(cards) != 1 || cards[0].AgentID != ana.ID {
		t.Fatalf("explicit agents: %d %+v", code, cards)
	}
	if code, _ := post(map[string]any{"text": "x", "agents": []int64{out.ID}}); code != http.StatusBadRequest {
		t.Fatalf("agent outside the topic: %d", code)
	}
}

// The topic list carries the facts the topic badges are drawn from: an open dispute, a moderated latest round
// and the state of a verdict not accepted yet.
func TestTopicListFacts(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	a := e.addWorker(t, p.ID, "Ana")
	code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/brainstorm",
		map[string]any{"name": "Pricing", "description": "How?", "participants": []int64{a.ID}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, raw)
	}
	var tp store.BrainstormTopic
	json.Unmarshal(raw, &tp)
	type facts struct {
		OpenDispute bool   `json:"openDispute"`
		Moderated   bool   `json:"moderated"`
		Verdict     string `json:"verdict"`
	}
	read := func() facts {
		t.Helper()
		var list struct {
			Topics []facts `json:"topics"`
		}
		code, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/brainstorm", nil)
		if code != http.StatusOK || json.Unmarshal(raw, &list) != nil || len(list.Topics) != 1 {
			t.Fatalf("list: %d %s", code, raw)
		}
		return list.Topics[0]
	}
	if got := read(); got != (facts{}) {
		t.Fatalf("fresh topic: %+v", got)
	}
	body := e.topicBody(t, tp.ID)
	e.finishAnswer(t, body.Cards[0].ID, "One")
	rid := body.Rounds[0].ID
	m, ok, err := e.st.RoundModeration(rid)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		if m, err = e.st.AddModeration(tp.ID, rid); err != nil {
			t.Fatal(err)
		}
	}
	dispute := &store.ModDispute{Question: "Which?", Options: []store.ModOption{{Agent: a.ID, Title: "A", Text: "a"}, {Agent: a.ID, Title: "B", Text: "b"}}}
	if err := e.st.FinishModeration(m.ID, store.BrainstormModeration{Headline: "h", Dispute: dispute}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != (facts{OpenDispute: true, Moderated: true}) {
		t.Fatalf("open dispute: %+v", got)
	}
	if code, _ := e.do(t, "PUT", "/api/brainstorm/moderations/"+itoa(m.ID)+"/choice", map[string]any{"choice": 0}); code != http.StatusNoContent {
		t.Fatalf("choice: %d", code)
	}
	if got := read(); got != (facts{Moderated: true}) {
		t.Fatalf("decided dispute: %+v", got)
	}
	if code, raw := e.do(t, "POST", "/api/brainstorm/"+itoa(tp.ID)+"/verdict", map[string]any{}); code != http.StatusCreated {
		t.Fatalf("verdict: %d %s", code, raw)
	}
	if got := read(); got.Verdict != "waiting" {
		t.Fatalf("verdict asked: %+v", got)
	}
}

// Refresh re-runs a stale moderation;a moderation that is not stale is refused with 400.
func TestRefreshModeration(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	a := e.addWorker(t, p.ID, "Ana")
	code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/brainstorm",
		map[string]any{"name": "Pricing", "description": "How?", "participants": []int64{a.ID}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, raw)
	}
	var tp store.BrainstormTopic
	json.Unmarshal(raw, &tp)
	body := e.topicBody(t, tp.ID)
	e.finishAnswer(t, body.Cards[0].ID, "One")
	rid := body.Rounds[0].ID
	m, ok, err := e.st.RoundModeration(rid)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		if m, err = e.st.AddModeration(tp.ID, rid); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.FinishModeration(m.ID, store.BrainstormModeration{Headline: "h"}); err != nil {
		t.Fatal(err)
	}
	url := "/api/brainstorm/moderations/" + itoa(m.ID) + "/refresh"
	if code, raw := e.do(t, "POST", url, nil); code != http.StatusBadRequest {
		t.Fatalf("refresh of a fresh moderation: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", "/api/brainstorm/moderations/99999/refresh", nil); code != http.StatusNotFound {
		t.Fatalf("refresh of a missing moderation: %d", code)
	}
	if err := e.st.MarkModerationStale(rid); err != nil {
		t.Fatal(err)
	}
	// the web tests run without a moderator, so the reading itself does not start here (team tests cover it)
	if code, raw := e.do(t, "POST", url, nil); code != http.StatusNoContent {
		t.Fatalf("refresh: %d %s", code, raw)
	}
}

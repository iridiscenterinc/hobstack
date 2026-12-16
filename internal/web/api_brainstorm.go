package web

import (
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"hobstack/internal/config"
	"hobstack/internal/store"
	"hobstack/internal/taskfiles"
	"hobstack/internal/team"
)

const maxTopicFiles = 50

// topicDir: the folder with a topic's files.
func (s *Server) topicDir(projectID, topicID int64) string {
	return filepath.Join(config.ProjectBrainstormDir(s.dirs.Projects, projectID), strconv.FormatInt(topicID, 10))
}

func (s *Server) publishTopic(projectID, topicID int64) {
	s.hub.Publish(projectID, "brainstorm", map[string]int64{"topicId": topicID})
}

// topicOf reads the topic from the id in the path (404 if it does not exist).
func (s *Server) topicOf(w http.ResponseWriter, r *http.Request) (store.BrainstormTopic, bool) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return store.BrainstormTopic{}, false
	}
	t, err := s.st.GetTopic(id)
	if err != nil {
		fail(w, err)
		return store.BrainstormTopic{}, false
	}
	return t, true
}

// checkParticipants: at least one, all existing agents of the project.
func (s *Server) checkParticipants(projectID int64, ids []int64) ([]int64, error) {
	agents, err := s.st.ListAgents(projectID) // without the deleted agents
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for _, id := range ids {
		if !slices.ContainsFunc(agents, func(a store.Agent) bool { return a.ID == id }) {
			return nil, badRequest("a participant is not an agent of this project")
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, badRequest("choose at least one participant")
	}
	return out, nil
}

func checkTopicText(name, desc string) (string, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return "", "", badRequest("the name must have 1-60 characters")
	}
	if err := maxLen("description", desc, 4000); err != nil {
		return "", "", err
	}
	return name, desc, nil
}

type topicView struct {
	store.BrainstormTopic
	// Waiting: 1 when the topic waits on the user (a dispute without a choice, or a verdict written and not accepted)
	Waiting int `json:"waiting"`
	// OpenQuestions: the same count under the old key, which the tab badge still reads
	OpenQuestions int `json:"openQuestions"`
	// the facts the topic badge is drawn from (brainstorm-logic.js topicBadge):
	// OpenDispute: the latest moderation is done with a dispute the user has not decided;
	// Moderated: the latest round has a done moderation; Verdict: the status of the latest verdict's card
	// while that verdict is not accepted ("" = none, or accepted)
	OpenDispute bool   `json:"openDispute"`
	Moderated   bool   `json:"moderated"`
	Verdict     string `json:"verdict"`
}

// debateFacts fills the badge facts of a topic (archived topics get none).
func (s *Server) debateFacts(v *topicView) error {
	if v.Archived {
		return nil
	}
	mods, err := s.st.TopicModerations(v.ID)
	if err != nil {
		return err
	}
	rounds, err := s.st.TopicRounds(v.ID)
	if err != nil {
		return err
	}
	if n := len(mods); n > 0 {
		m := mods[n-1]
		v.OpenDispute = m.Status == "done" && m.Dispute != nil && m.Choice == nil
		v.Moderated = m.Status == "done" && len(rounds) > 0 && m.RoundID == rounds[len(rounds)-1].ID
	}
	vd, ok, err := s.st.LatestVerdict(v.ID)
	if err != nil || !ok || vd.AcceptedAt != nil {
		return err
	}
	card, err := s.st.GetCard(vd.CardID)
	if err != nil {
		return err
	}
	v.Verdict = card.Status
	return nil
}

func (s *Server) listBrainstorm(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	topics, err := s.st.ListTopics(pid)
	if err != nil {
		fail(w, err)
		return
	}
	waiting, err := s.team.WaitingOnUser(pid)
	if err != nil {
		fail(w, err)
		return
	}
	out := struct {
		Topics        []topicView `json:"topics"`
		OpenQuestions int         `json:"openQuestions"`
	}{Topics: []topicView{}}
	for _, t := range topics {
		v := topicView{BrainstormTopic: t, Waiting: waiting[t.ID], OpenQuestions: waiting[t.ID]}
		if err := s.debateFacts(&v); err != nil { // one topic's facts do not fail the list: it shows no badge
			log.Printf("brainstorm topic %d: badge facts: %v", t.ID, err)
			v.OpenDispute, v.Moderated, v.Verdict = false, false, ""
		}
		out.Topics = append(out.Topics, v)
		out.OpenQuestions += v.Waiting
	}
	writeJSON(w, http.StatusOK, out)
}

// checkAutoRounds: the automatic rounds are 1-5.
func checkAutoRounds(n int) error {
	if n < 1 || n > 5 {
		return badRequest("The automatic rounds must be 1-5.")
	}
	return nil
}

func (s *Server) createTopic(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Name         string  `json:"name"`
		Description  string  `json:"description"`
		Participants []int64 `json:"participants"`
		AutoRounds   *int    `json:"autoRounds"` // missing = 3
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	auto := 3
	if in.AutoRounds != nil {
		auto = *in.AutoRounds
	}
	if err := checkAutoRounds(auto); err != nil {
		fail(w, err)
		return
	}
	name, desc, err := checkTopicText(in.Name, in.Description)
	if err != nil {
		fail(w, err)
		return
	}
	parts, err := s.checkParticipants(pid, in.Participants)
	if err != nil {
		fail(w, err)
		return
	}
	t := store.BrainstormTopic{ProjectID: pid, Name: name, Description: desc, Participants: parts, AutoRounds: auto}
	if err := s.st.CreateTopic(&t); errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "a topic with this name already exists")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	// the first round starts by itself: the description (or an invitation) is the first message, so the user does not have to
	// write anything for the agents to start
	kickoff := desc
	if kickoff == "" {
		kickoff = fmt.Sprintf("Share your first ideas on %q.", name)
	}
	if _, _, err := s.team.NewRound(t.ID, kickoff, nil, false); err != nil {
		log.Printf("brainstorm: first round of topic %d: %v", t.ID, err) // the topic stays; the round is started from chat
	}
	s.publishTopic(pid, t.ID)
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) patchTopic(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Name         *string  `json:"name"`
		Description  *string  `json:"description"`
		Participants *[]int64 `json:"participants"`
		Archived     *bool    `json:"archived"`
		AutoRounds   *int     `json:"autoRounds"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if in.AutoRounds != nil && *in.AutoRounds != t.AutoRounds {
		if err := checkAutoRounds(*in.AutoRounds); err != nil {
			fail(w, err)
			return
		}
		ended, err := s.autoRoundsEnded(t.ID)
		if err != nil {
			fail(w, err)
			return
		}
		if ended {
			fail(w, badRequest("The automatic rounds already ended."))
			return
		}
		t.AutoRounds = *in.AutoRounds
	}
	if in.Name != nil {
		t.Name = *in.Name
	}
	if in.Description != nil {
		t.Description = *in.Description
	}
	var err error
	if t.Name, t.Description, err = checkTopicText(t.Name, t.Description); err != nil {
		fail(w, err)
		return
	}
	if in.Participants != nil {
		if t.Participants, err = s.checkParticipants(t.ProjectID, *in.Participants); err != nil {
			fail(w, err)
			return
		}
	}
	if in.Archived != nil {
		t.Archived = *in.Archived
	}
	if err := s.st.UpdateTopic(t); errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "a topic with this name already exists")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	s.publishTopic(t.ProjectID, t.ID)
	// removed participants: their waiting cards become skipped at the reconciliation now
	s.team.Kick(t.ProjectID)
	writeJSON(w, http.StatusOK, t)
}

// autoRoundsEnded says whether the topic's automatic sequence is over, so its length can no longer change. It is
// over once a user round followed the first one, or the latest round is automatic and its moderation is done (when
// that reading calls for another automatic round, the round is created at once, so it is the latest instead). Before
// the first round, while answers or the reading are running, and after a failed reading (Retry continues) it is not.
// A topic whose first round was not automatic (made before the debate) never had a sequence.
func (s *Server) autoRoundsEnded(topicID int64) (bool, error) {
	rounds, err := s.st.TopicRounds(topicID)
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
	m, ok, err := s.st.RoundModeration(rounds[len(rounds)-1].ID)
	return ok && m.Status == "done", err
}

// cardView is a card as the page reads it. Cards made before the debate (idea / wild / question / combined) come
// out as answers: kind "answer", one fragment (label "Answer", id 0, so it cannot be selected), no stance.
type cardView struct {
	store.BrainstormCard
	AgentName string `json:"agentName"`
	Busy      string `json:"busy"` // T-N when the card is waiting and the agent works on a task
}

const summaryRunes = 240

// asAnswer maps a card made before the debate to the answer shape. A card of the debate is left as it is.
func asAnswer(c store.BrainstormCard) store.BrainstormCard {
	switch c.Kind {
	case store.CardIdea, store.CardWild, store.CardQuestion, "":
	default:
		return c
	}
	c.Kind = store.CardAnswer
	if c.Status != store.CardDone || len(c.Fragments) > 0 {
		return c
	}
	text := c.Text
	if c.Answer != "" {
		text += " — " + c.Answer // an answered question reads "Q? — answer"
	}
	c.Fragments = []store.BrainstormFragment{{CardID: c.ID, Label: "Answer", Text: text}}
	if c.Summary == "" {
		c.Summary = firstRunes(text, summaryRunes)
	}
	return c
}

func firstRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func (s *Server) getTopic(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	files, err := s.st.ListTopicFiles(t.ID)
	if err != nil {
		fail(w, err)
		return
	}
	rounds, err := s.st.TopicRounds(t.ID)
	if err != nil {
		fail(w, err)
		return
	}
	cards, err := s.st.TopicCards(t.ID)
	if err != nil {
		fail(w, err)
		return
	}
	mods, err := s.st.TopicModerations(t.ID)
	if err != nil {
		fail(w, err)
		return
	}
	var verdict *store.BrainstormVerdict
	if v, ok, err := s.st.LatestVerdict(t.ID); err != nil {
		fail(w, err)
		return
	} else if ok {
		verdict = &v
	}
	agents, err := s.st.ListAgents(t.ProjectID)
	if err != nil {
		fail(w, err)
		return
	}
	tasks, err := s.st.ListTasks(t.ProjectID)
	if err != nil {
		fail(w, err)
		return
	}
	byID := map[int64]store.Agent{}
	for _, a := range agents {
		byID[a.ID] = a
	}
	order := []int64{} // the participants in team order
	for _, a := range store.TeamOrder(agents) {
		if slices.Contains(t.Participants, a.ID) {
			order = append(order, a.ID)
		}
	}
	views := make([]cardView, len(cards))
	for i, c := range cards {
		v := cardView{BrainstormCard: asAnswer(c)}
		if a, ok := byID[c.AgentID]; ok {
			v.AgentName = a.Name
			if c.Status == store.CardWaiting {
				if status, cur := s.team.AgentStatus(a, tasks); status == team.StatusWorking && cur != nil {
					v.Busy = cur.Ref()
				}
			}
		} else if ag, err := s.st.GetAgent(c.AgentID); err == nil {
			v.AgentName = ag.Name // deleted agent: the name stays on the card
		}
		views[i] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{"topic": t, "files": files, "rounds": rounds, "cards": views,
		"moderations": mods, "verdict": verdict, "agentsOrder": order})
}

// addTopicFiles puts the files in the topic: first in a staging area in the topic's folder, then
// rename; on any error nothing is left on disk or in the database.
func (s *Server) addTopicFiles(t store.BrainstormTopic, files []*multipart.FileHeader) ([]store.BrainstormFile, error) {
	if len(files) == 0 {
		return []store.BrainstormFile{}, nil
	}
	have, err := s.st.ListTopicFiles(t.ID)
	if err != nil {
		return nil, err
	}
	if len(have)+len(files) > maxTopicFiles {
		return nil, badRequest("a topic can have at most 50 files")
	}
	dir := s.topicDir(t.ProjectID, t.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(dir, ".staging-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	var saved []store.BrainstormFile
	undo := func() {
		for _, f := range saved {
			os.Remove(filepath.Join(dir, f.Stored))
			if f.ID != 0 {
				s.st.DeleteTopicFile(f.ID)
			}
		}
	}
	for _, fh := range files {
		src, err := fh.Open()
		if err != nil {
			undo()
			return nil, err
		}
		c, err := taskfiles.Save(src, store.CleanFileName(fh.Filename), stage)
		src.Close()
		if err != nil {
			undo()
			return nil, err
		}
		if err := os.Rename(filepath.Join(stage, c.Stored), filepath.Join(dir, c.Stored)); err != nil {
			undo()
			return nil, err
		}
		f := store.BrainstormFile{TopicID: t.ID, Name: c.Name, Stored: c.Stored, Mime: normalizeMime(c.Mime), Size: c.Size}
		saved = append(saved, f)
		if err := s.st.AddTopicFile(&saved[len(saved)-1]); err != nil {
			saved[len(saved)-1].ID = 0
			undo()
			return nil, err
		}
	}
	return saved, nil
}

func (s *Server) uploadTopicFiles(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	files, err := s.readUploads(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if len(files) == 0 {
		fail(w, badRequest("choose at least one file"))
		return
	}
	saved, err := s.addTopicFiles(t, files)
	if err != nil {
		fail(w, err)
		return
	}
	s.publishTopic(t.ProjectID, t.ID)
	writeJSON(w, http.StatusCreated, saved)
}

// mentionedAgents returns the ids of the agents @-mentioned in the text: case-insensitive, whole names only (the
// name is not followed by a letter or digit, and the @ is not part of a word, as in an e-mail address). The longest
// names are tried first, and a matched span is used up, so "@Ana Maria" mentions Ana Maria and not Ana.
func mentionedAgents(text string, agents []store.Agent) []int64 {
	sorted := slices.Clone(agents)
	slices.SortStableFunc(sorted, func(a, b store.Agent) int {
		return utf8.RuneCountInString(b.Name) - utf8.RuneCountInString(a.Name)
	})
	lower := func(rs []rune) []rune {
		out := make([]rune, len(rs))
		for i, r := range rs {
			out[i] = unicode.ToLower(r)
		}
		return out
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	hay := lower([]rune(text))
	var ids []int64
	for _, a := range sorted {
		name := lower([]rune(a.Name))
		if len(name) == 0 {
			continue
		}
		for i := 0; i+1+len(name) <= len(hay); i++ {
			if hay[i] != '@' || (i > 0 && word(hay[i-1])) {
				continue
			}
			end := i + 1 + len(name)
			if string(hay[i+1:end]) != string(name) || (end < len(hay) && word(hay[end])) {
				continue
			}
			if !slices.Contains(ids, a.ID) {
				ids = append(ids, a.ID)
			}
			for j := i; j < end; j++ {
				hay[j] = ' ' // used up
			}
		}
	}
	return ids
}

// roundInput is the body of POST /rounds: JSON, or a multipart form (text, agents as ids separated by commas,
// selection, files) when the message comes with files.
type roundInput struct {
	Text      string  `json:"text"`
	Agents    []int64 `json:"agents"`
	Selection bool    `json:"selection"`
}

func (s *Server) readRound(w http.ResponseWriter, r *http.Request) (roundInput, []*multipart.FileHeader, error) {
	var in roundInput
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return in, nil, decode(r, &in)
	}
	files, err := s.readUploads(w, r)
	if err != nil {
		return in, nil, err
	}
	in.Text = r.FormValue("text")
	in.Selection = r.FormValue("selection") == "true" || r.FormValue("selection") == "1"
	for _, v := range r.Form["agents"] {
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f == "" {
				continue
			}
			id, err := strconv.ParseInt(f, 10, 64)
			if err != nil {
				return in, nil, badRequest("invalid agent id")
			}
			in.Agents = append(in.Agents, id)
		}
	}
	return in, files, nil
}

func (s *Server) newRound(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	in, files, err := s.readRound(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if len(in.Agents) == 0 { // @Name in the text asks only those agents
		agents, err := s.st.ListAgents(t.ProjectID)
		if err != nil {
			fail(w, err)
			return
		}
		var parts []store.Agent
		for _, a := range agents {
			if slices.Contains(t.Participants, a.ID) {
				parts = append(parts, a)
			}
		}
		in.Agents = mentionedAgents(in.Text, parts)
	}
	saved, err := s.addTopicFiles(t, files)
	if err != nil {
		fail(w, err)
		return
	}
	round, cards, err := s.team.NewRound(t.ID, in.Text, in.Agents, in.Selection)
	if err != nil {
		// the round did not happen: the files added now are removed
		for _, f := range saved {
			os.Remove(filepath.Join(s.topicDir(t.ProjectID, t.ID), f.Stored))
			if derr := s.st.DeleteTopicFile(f.ID); derr != nil {
				log.Printf("brainstorm: cleaning up file %d: %v", f.ID, derr)
			}
		}
		fail(w, err)
		return
	}
	if len(saved) > 0 {
		s.publishTopic(t.ProjectID, t.ID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"round": round, "cards": cards})
}

// topicFileOf: the file from the path, only if it belongs to the topic in the path.
func (s *Server) topicFileOf(w http.ResponseWriter, r *http.Request) (store.BrainstormTopic, store.BrainstormFile, bool) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return t, store.BrainstormFile{}, false
	}
	fid, err := strconv.ParseInt(r.PathValue("fid"), 10, 64)
	if err != nil {
		fail(w, badRequest("invalid id"))
		return t, store.BrainstormFile{}, false
	}
	f, err := s.st.GetTopicFile(fid)
	if err == nil && f.TopicID != t.ID {
		err = store.ErrNotFound
	}
	if err != nil {
		fail(w, err)
		return t, f, false
	}
	return t, f, true
}

func (s *Server) serveTopicFile(w http.ResponseWriter, r *http.Request) {
	t, bf, ok := s.topicFileOf(w, r)
	if !ok {
		return
	}
	f, err := os.Open(filepath.Join(s.topicDir(t.ProjectID, t.ID), bf.Stored))
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "the file is missing from disk")
			return
		}
		fail(w, err)
		return
	}
	defer f.Close()
	serveStored(w, r, f, bf.Name, bf.Mime, bf.CreatedAt, r.URL.Query().Get("download") == "1")
}

func (s *Server) deleteTopicFile(w http.ResponseWriter, r *http.Request) {
	t, bf, ok := s.topicFileOf(w, r)
	if !ok {
		return
	}
	path := filepath.Join(s.topicDir(t.ProjectID, t.ID), bf.Stored)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Printf("cannot delete %s: %v", path, err)
	}
	if err := s.st.DeleteTopicFile(bf.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		fail(w, err)
		return
	}
	s.publishTopic(t.ProjectID, t.ID)
	w.WriteHeader(http.StatusNoContent)
}

// cardAction: another / run-now / stop / retry on a card.
func (s *Server) cardAction(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	switch r.PathValue("action") {
	case "another":
		err = s.team.AnotherAnswer(id)
	case "run-now":
		err = s.team.RunNow(id)
	case "stop":
		err = s.team.StopCard(id)
	case "retry":
		err = s.team.RetryCard(id)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// done answers 204, or the error.
func done(w http.ResponseWriter, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// A fragment's selection is not a team action: it only changes what the user marked, so the store is called here
// and the page is told through the same event as every other change.

// selectFragment ticks or unticks one fragment.
func (s *Server) selectFragment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Selected bool `json:"selected"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	cardID, err := s.st.FragmentCard(id)
	if err != nil {
		fail(w, err)
		return
	}
	card, topic, err := s.selectableCard(cardID, in.Selected)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.st.SetFragmentSelected(id, in.Selected); err != nil {
		fail(w, err)
		return
	}
	s.publishTopic(topic.ProjectID, card.TopicID)
	w.WriteHeader(http.StatusNoContent)
}

// selectAll ticks or unticks every fragment of a card.
func (s *Server) selectAll(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	card, topic, err := s.selectableCard(id, in.On)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.st.SelectCardFragments(id, in.On); err != nil {
		fail(w, err)
		return
	}
	s.publishTopic(topic.ProjectID, card.TopicID)
	w.WriteHeader(http.StatusNoContent)
}

// selectableCard reads the card a selection touches; a superseded answer cannot be selected (it can be cleared).
func (s *Server) selectableCard(cardID int64, on bool) (store.BrainstormCard, store.BrainstormTopic, error) {
	card, err := s.st.GetCard(cardID)
	if err != nil {
		return card, store.BrainstormTopic{}, err
	}
	topic, err := s.st.GetTopic(card.TopicID)
	if err == nil && on && card.Superseded {
		err = team.CardStateError("This answer was replaced by another one.")
	}
	return card, topic, err
}

func (s *Server) clearSelection(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	if err := s.st.ClearSelection(t.ID); err != nil {
		fail(w, err)
		return
	}
	s.publishTopic(t.ProjectID, t.ID)
	w.WriteHeader(http.StatusNoContent)
}

// moreRound starts one reaction round on demand.
func (s *Server) moreRound(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	done(w, s.team.MoreRound(id))
}

// setChoice saves (or, with null, clears) the user's pick on a moderation's dispute.
func (s *Server) setChoice(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Choice *int `json:"choice"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	done(w, s.team.SetChoice(id, in.Choice))
}

func (s *Server) retryModeration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	done(w, s.team.RetryModeration(id))
}

// refreshModeration runs a round's moderation again after its answers changed ("Answers changed · Refresh").
// A moderation that is not stale (or not done) is refused with 400.
func (s *Server) refreshModeration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	m, err := s.st.GetModeration(id)
	if err != nil {
		fail(w, err)
		return
	}
	if m.Status != "done" || !m.Stale {
		fail(w, badRequest("Refresh works only when the answers changed after the moderation."))
		return
	}
	done(w, s.team.RefreshModeration(m.RoundID))
}

// requestVerdict asks a participant (the default: the first in team order) to write the verdict.
func (s *Server) requestVerdict(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		AuthorID int64 `json:"authorId"`
	}
	if r.ContentLength != 0 { // the body is optional
		if err := decode(r, &in); err != nil {
			fail(w, err)
			return
		}
	}
	v, err := s.team.RequestVerdict(id, in.AuthorID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// editVerdict changes a written verdict. The body holds any of: headline + decisions (together: the user's edit),
// task {key, off} (a proposed task ticked on or off), reserveCardId (add the task a sign-off proposed).
func (s *Server) editVerdict(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Headline  *string   `json:"headline"`
		Decisions *[]string `json:"decisions"`
		Task      *struct {
			Key string `json:"key"`
			Off bool   `json:"off"`
		} `json:"task"`
		ReserveCardID int64 `json:"reserveCardId"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if (in.Headline == nil) != (in.Decisions == nil) {
		fail(w, badRequest("Send the headline and the decisions together."))
		return
	}
	if in.Headline == nil && in.Task == nil && in.ReserveCardID == 0 {
		fail(w, badRequest("Nothing to change."))
		return
	}
	if in.Headline != nil {
		err = s.team.EditVerdict(id, *in.Headline, *in.Decisions)
	}
	if err == nil && in.Task != nil {
		err = s.team.SetVerdictTask(id, in.Task.Key, in.Task.Off)
	}
	if err == nil && in.ReserveCardID != 0 {
		err = s.team.AcceptReserveTask(in.ReserveCardID)
	}
	done(w, err)
}

// acceptVerdict creates the verdict's tasks and marks the topic decided.
func (s *Server) acceptVerdict(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	ids, err := s.team.AcceptVerdict(id)
	if err != nil {
		fail(w, err)
		return
	}
	if ids == nil {
		ids = []int64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"taskIds": ids})
}

func (s *Server) undoVerdict(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	done(w, s.team.UndoVerdict(id))
}

// retryVerdict runs the verdict's card again when it failed or was stopped.
func (s *Server) retryVerdict(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	v, err := s.st.GetVerdict(id)
	if err != nil {
		fail(w, err)
		return
	}
	done(w, s.team.RetryCard(v.CardID))
}

// saveBrainstorm puts the topic's summary in Files; a new save overwrites the file with the same name.
func (s *Server) saveBrainstorm(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	name, data, err := s.team.BrainstormMarkdown(t.ID)
	if err != nil {
		fail(w, err)
		return
	}
	dir := config.ProjectFilesDir(s.dirs.Projects, t.ProjectID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(w, err)
		return
	}
	a, err := s.st.FindProjectFile(t.ProjectID, name)
	switch {
	case err == nil:
		if err := replaceFile(filepath.Join(dir, a.Stored), data); err != nil {
			fail(w, err)
			return
		}
		if err := s.st.SetAttachmentSize(a.ID, int64(len(data))); err != nil {
			fail(w, err)
			return
		}
	case errors.Is(err, store.ErrNotFound):
		a = store.Attachment{ProjectID: t.ProjectID, Kind: store.KindProjectFile, Name: name, Stored: store.StoredName(name),
			Mime: "text/markdown; charset=utf-8", Size: int64(len(data))}
		path := filepath.Join(dir, a.Stored)
		if err := replaceFile(path, data); err != nil {
			fail(w, err)
			return
		}
		if err := s.st.AddAttachment(&a); err != nil {
			os.Remove(path)
			fail(w, err)
			return
		}
	default:
		fail(w, err)
		return
	}
	s.hub.Publish(t.ProjectID, "files", map[string]int64{"id": t.ProjectID})
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// replaceFile writes data to a temporary file in the same folder and moves it over path:
// whoever reads the file (preview, agent) sees the old version or the new one, never a half one.
func replaceFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".save-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644) // CreateTemp makes 0600
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func (s *Server) sendBrainstorm(w http.ResponseWriter, r *http.Request) {
	t, ok := s.topicOf(w, r)
	if !ok {
		return
	}
	var in struct {
		LeadID int64 `json:"leadId"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	m, err := s.team.SendToLead(t.ID, in.LeadID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"messageId": m.ID})
}

// brainstormOn: the Brainstorm routes answer 404 while config.Brainstorm is off (not ready for release).
func brainstormOn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !config.Brainstorm {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

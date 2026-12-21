package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	wizard "hobstack/internal/setup"
	"hobstack/internal/store"
)

// setupFail translates the wizard's validation errors into 400.
func setupFail(w http.ResponseWriter, err error) {
	var ve wizard.ValidationError
	if errors.As(err, &ve) {
		writeErr(w, http.StatusBadRequest, ve.Error())
		return
	}
	if errors.Is(err, wizard.ErrNotFound) {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if errors.Is(err, wizard.ErrBusy) || errors.Is(err, wizard.ErrNotReady) || errors.Is(err, wizard.ErrNothingToUndo) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	fail(w, err)
}

func (s *Server) startSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotImplemented, "the wizard is not available")
		return
	}
	var in struct {
		Workdir     string   `json:"workdir"` // old: a single folder
		Workdirs    []string `json:"workdirs"`
		Description string   `json:"description"`
		Model       string   `json:"model"`
		AccountID   int64    `json:"accountId"` // 0 = Default
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if len(in.Workdirs) == 0 && in.Workdir != "" {
		in.Workdirs = []string{in.Workdir} // the old API: a single folder
	}
	acct, err := s.setupAccount(in.AccountID)
	if err != nil {
		fail(w, err)
		return
	}
	sess, err := s.wizard.StartAs(acct, in.Workdirs, in.Description, in.Model)
	if err != nil {
		setupFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

// setupAccount: the Claude account chosen at step 1 (0 = Default).
func (s *Server) setupAccount(id int64) (wizard.Account, error) {
	if id == 0 {
		return wizard.Account{}, nil
	}
	a, err := s.st.Account(id)
	if errors.Is(err, store.ErrNotFound) {
		return wizard.Account{}, badRequest("unknown Claude account; reload the page")
	} else if err != nil {
		return wizard.Account{}, err
	}
	return wizard.Account{ID: a.ID, Env: a.Env()}, nil
}

func (s *Server) getSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	sess, ok := s.wizard.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) listSetups(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeJSON(w, http.StatusOK, []wizard.Session{})
		return
	}
	writeJSON(w, http.StatusOK, s.wizard.List())
}

func (s *Server) dismissSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	if err := s.wizard.Dismiss(r.PathValue("id")); err != nil {
		setupFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stopSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	if err := s.wizard.Stop(r.PathValue("id")); err != nil {
		setupFail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// maxSetupLinks: the most projects the wizard links a new project to.
const maxSetupLinks = 50

// createProjectFromSetup creates the project and the team from the (edited) proposal
// of the wizard, in a single transaction.
func (s *Server) createProjectFromSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SetupID string `json:"setupId"` // the session it comes from; it disappears from the list after creation
		Workdir string `json:"workdir"`
		// AccountID: the account chosen at step 1, also sent by the page; matters when the session is gone (restart, expired)
		AccountID int64           `json:"accountId"`
		Proposal  wizard.Proposal `json:"proposal"`
		// Category: the category chosen at step 3 (not part of the analyst's proposal)
		Category string `json:"category"`
		// Links: existing projects to link the new one to (step 3's Linked projects)
		Links []int64 `json:"links"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	// the user can also tick shell/web, so no strictTools
	if err := wizard.ValidateProposal(&in.Proposal, false, nil); err != nil {
		setupFail(w, err)
		return
	}
	var sess wizard.Session
	hasSession := false
	if s.wizard != nil && in.SetupID != "" {
		sess, hasSession = s.wizard.Get(in.SetupID)
	}
	folders := slices.Clone(in.Proposal.Folders) // copy: we do not modify the proposal
	if len(folders) == 0 {
		folders = []wizard.ProposedFolder{{Path: in.Workdir}} // empty = new folder in ~/HobStack
	} else if len(folders) == 1 && folders[0].Path == "" {
		folders[0].Path = in.Workdir // the analyst left the path empty: the folder chosen by the user
	}
	// the projects to link, checked before anything is created: each one exists, no duplicates
	var linkTo []store.Project
	if len(in.Links) > maxSetupLinks {
		fail(w, badRequest(fmt.Sprintf("at most %d linked projects", maxSetupLinks)))
		return
	}
	for _, id := range in.Links {
		if slices.ContainsFunc(linkTo, func(o store.Project) bool { return o.ID == id }) {
			continue
		}
		o, err := s.st.GetProject(id)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, badRequest(fmt.Sprintf("the project to link (id %d) no longer exists", id)))
			return
		} else if err != nil {
			fail(w, err)
			return
		}
		linkTo = append(linkTo, o)
	}
	p := store.Project{Name: in.Proposal.Name, Goal: in.Proposal.Goal, Context: in.Proposal.Context, Category: strings.TrimSpace(in.Category)}
	if err := maxLen("category", p.Category, 40); err != nil {
		fail(w, err)
		return
	}
	seen := map[string]bool{}
	for i, f := range folders {
		hint := in.Proposal.Name
		if i > 0 {
			hint += " " + f.Name
		}
		dir, err := resolveWorkdir(f.Path, hint, s.dirs.Workspaces)
		if err != nil {
			fail(w, err)
			return
		}
		if seen[dir] {
			fail(w, badRequest("two folders with the path "+dir))
			return
		}
		seen[dir] = true
		if err := checkNotNested(p.Folders, dir); err != nil {
			fail(w, err)
			return
		}
		name := f.Name
		if name == "" {
			name = store.FolderName(dir)
		}
		p.Folders = append(p.Folders, store.Folder{Name: name, Path: dir, Context: f.Context})
	}
	// the account chosen at step 1: from the session (also when the wizard page was reopened); without a session
	// (restart, expired) from the body, so the project does not end up on Default without you knowing
	accountID := in.AccountID
	if hasSession {
		accountID = sess.AccountID
	}
	ref, err := s.accountRef(accountID)
	if err != nil {
		fail(w, err)
		return
	}
	p.AccountID = ref
	_, err = s.st.CreateProjectWithTeam(&p, in.Proposal.Members())
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusBadRequest, "an agent with this name already exists in the project")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	// as in createProject: a folder left over from an old project with the same id
	if err := os.RemoveAll(filepath.Join(s.dirs.Projects, strconv.FormatInt(p.ID, 10))); err != nil {
		log.Printf("cleaning up old project folder %d: %v", p.ID, err)
	}
	// the links: the project exists now; a link that fails is logged and the project stays (it can be linked later
	// in Settings > Linked projects)
	for _, o := range linkTo {
		if err := s.st.LinkProjects(p.ID, o.ID); err != nil {
			log.Printf("setup: link project %d to %d: %v", p.ID, o.ID, err)
			continue
		}
		s.hub.Publish(o.ID, "project", map[string]int64{"id": o.ID})
	}
	if s.wizard != nil && in.SetupID != "" {
		s.wizard.Dismiss(in.SetupID) // the session may have expired; it does not matter
	}
	s.autoMapCode(p)
	writeJSON(w, http.StatusCreated, p)
}

// projectFolder loads the project and the folder {fid} from it (404 if missing).
func (s *Server) projectFolder(w http.ResponseWriter, r *http.Request, folderID int64) (store.Project, store.Folder, bool) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return store.Project{}, store.Folder{}, false
	}
	p, err := s.st.GetProject(pid)
	if err != nil {
		fail(w, err)
		return store.Project{}, store.Folder{}, false
	}
	for _, f := range p.Folders {
		if f.ID == folderID {
			return p, f, true
		}
	}
	writeErr(w, http.StatusNotFound, "the folder no longer exists in this project")
	return store.Project{}, store.Folder{}, false
}

// startFolderSetup: the analyst proposes agents for a folder of an existing project.
func (s *Server) startFolderSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotImplemented, "the wizard is not available")
		return
	}
	fid, err := strconv.ParseInt(r.PathValue("fid"), 10, 64)
	if err != nil {
		fail(w, badRequest("invalid folder id"))
		return
	}
	p, folder, ok := s.projectFolder(w, r, fid)
	if !ok {
		return
	}
	var in struct {
		Description string `json:"description"`
		Model       string `json:"model"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	team, err := s.st.ListAgents(p.ID)
	if err != nil {
		fail(w, err)
		return
	}
	env, err := s.projectEnv(p.ID)
	if err != nil {
		fail(w, err)
		return
	}
	sess, err := s.wizard.StartFolder(wizard.FolderInput{Project: p, Folder: folder, Team: team, Env: env}, in.Description, in.Model)
	if err != nil {
		setupFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

// addAgentsFromSetup adds the proposed (edited) agents to the existing project.
func (s *Server) addAgentsFromSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SetupID       string          `json:"setupId"`
		FolderID      int64           `json:"folderId"`
		UpdateContext bool            `json:"updateContext"`
		Proposal      wizard.Proposal `json:"proposal"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	p, folder, ok := s.projectFolder(w, r, in.FolderID)
	if !ok {
		return
	}
	team, err := s.st.ListAgents(p.ID)
	if err != nil {
		fail(w, err)
		return
	}
	names := make([]string, 0, len(team))
	for _, a := range team {
		names = append(names, a.Name)
	}
	// in folder mode "agents[].folder" is ignored
	for i := range in.Proposal.Agents {
		in.Proposal.Agents[i].Folder = ""
	}
	// the user can also tick shell/web, so no strictTools
	if err := wizard.ValidateProposal(&in.Proposal, false, names); err != nil {
		setupFail(w, err)
		return
	}
	var ctx *string
	if in.UpdateContext {
		c := ""
		if len(in.Proposal.Folders) > 0 {
			c = in.Proposal.Folders[0].Context
		}
		ctx = &c
	}
	agents, err := s.st.AddAgents(p.ID, folder.ID, in.Proposal.MembersIn(team), ctx)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "an agent with this name already exists in the project")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	if s.wizard != nil && in.SetupID != "" {
		s.wizard.Dismiss(in.SetupID) // the session may have expired; it does not matter
	}
	s.hub.Publish(p.ID, "agent", map[string]int64{"id": agents[0].ID})
	s.hub.Publish(p.ID, "project", map[string]int64{"id": p.ID})
	writeJSON(w, http.StatusCreated, agents)
}

// chatSetup sends a message to HobStack, together with the current proposal (with the user's edits).
func (s *Server) chatSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	var in struct {
		Message  string          `json:"message"`
		Proposal wizard.Proposal `json:"proposal"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess, err := s.wizard.Chat(r.PathValue("id"), in.Message, in.Proposal)
	if err != nil {
		setupFail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, sess)
}

// undoSetup brings back the proposal from before HobStack's last change.
func (s *Server) undoSetup(w http.ResponseWriter, r *http.Request) {
	if s.wizard == nil {
		writeErr(w, http.StatusNotFound, wizard.ErrNotFound.Error())
		return
	}
	sess, err := s.wizard.Undo(r.PathValue("id"))
	if err != nil {
		setupFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

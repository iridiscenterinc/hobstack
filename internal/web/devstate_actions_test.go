package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// clonedRepo: a work clone of a bare origin (so pull / push have a remote).
func clonedRepo(t *testing.T) (work, origin string) {
	t.Helper()
	seed := gitRepo(t)
	root := t.TempDir()
	origin = filepath.Join(root, "origin.git")
	gitIn(t, root, "clone", "-q", "--bare", seed, origin)
	work = filepath.Join(root, "work")
	gitIn(t, root, "clone", "-q", origin, work)
	return work, origin
}

type actionResult struct {
	OK      bool   `json:"ok"`
	Output  string `json:"output"`
	Command string `json:"command"`
	Error   string `json:"error"`
}

func (e *env) action(t *testing.T, path string, body any) (int, actionResult) {
	t.Helper()
	code, raw := e.do(t, "POST", path, body)
	var r actionResult
	json.Unmarshal(raw, &r)
	return code, r
}

func gitPath(p store.Project, action string) string {
	return "/api/projects/" + itoa(p.ID) + "/git/" + itoa(p.Folders[0].ID) + "/" + action
}

func dockerPath(p store.Project, action string) string {
	return "/api/projects/" + itoa(p.ID) + "/docker/" + itoa(p.Folders[0].ID) + "/" + action
}

// working makes an agent of the project work in its folder (an active run).
func (e *env) working(t *testing.T, p store.Project) {
	t.Helper()
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "Login", AssigneeID: w.ID, Status: store.StatusQueued}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := e.tm.Reconcile(p.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPullRefusedWhileAgentWorks(t *testing.T) {
	e := setup(t)
	work, _ := clonedRepo(t)
	p := e.createProject(t, work)
	e.working(t, p)
	code, r := e.action(t, gitPath(p, "pull"), nil)
	want := "An agent is working in " + p.Folders[0].Name + ": wait until it finishes (or Stop it)."
	if code != http.StatusConflict || r.Error != want {
		t.Fatalf("%d %+v", code, r)
	}
	if code, r := e.action(t, gitPath(p, "fetch"), nil); code != http.StatusOK || !r.OK {
		t.Fatalf("fetch while working: %d %+v", code, r)
	}
}

func TestPullFastForward(t *testing.T) {
	e := setup(t)
	work, origin := clonedRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	os.WriteFile(filepath.Join(other, "b.txt"), []byte("b\n"), 0o644)
	gitIn(t, other, "add", "-A")
	gitIn(t, other, "commit", "-q", "-m", "b")
	gitIn(t, other, "push", "-q")
	p := e.createProject(t, work)
	if code, r := e.action(t, gitPath(p, "pull"), nil); code != http.StatusOK || !r.OK {
		t.Fatalf("pull: %d %+v", code, r)
	}
	if _, err := os.Stat(filepath.Join(work, "b.txt")); err != nil {
		t.Fatal("pull did not bring b.txt")
	}
}

func TestPullFFOnlyFails(t *testing.T) {
	e := setup(t)
	work, origin := clonedRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	os.WriteFile(filepath.Join(other, "b.txt"), []byte("b\n"), 0o644)
	gitIn(t, other, "add", "-A")
	gitIn(t, other, "commit", "-q", "-m", "b")
	gitIn(t, other, "push", "-q")
	os.WriteFile(filepath.Join(work, "c.txt"), []byte("c\n"), 0o644)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "-m", "c")
	p := e.createProject(t, work)
	code, r := e.action(t, gitPath(p, "pull"), nil)
	if code != http.StatusOK || r.OK || r.Output == "" {
		t.Fatalf("diverged pull: %d %+v", code, r)
	}
	if n := gitIn(t, work, "rev-list", "--count", "HEAD"); n != "2" {
		t.Fatalf("a merge commit was made: %s commits", n)
	}
}

func TestSwitchDirty(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	gitIn(t, dir, "branch", "feat/a")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("changed\n"), 0o644)
	p := e.createProject(t, dir)
	code, r := e.action(t, gitPath(p, "switch"), map[string]string{"branch": "feat/a"})
	if code != http.StatusConflict || r.Error != "Commit or stash the 1 changed file first." {
		t.Fatalf("%d %+v", code, r)
	}
}

func TestSwitchRejectsUnknownBranch(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	p := e.createProject(t, dir)
	for _, b := range []string{"-x", "--orphan=x", "nope", ""} {
		if code, r := e.action(t, gitPath(p, "switch"), map[string]string{"branch": b}); code != http.StatusBadRequest {
			t.Errorf("branch %q: %d %+v", b, code, r)
		}
	}
}

func TestSwitchSlashBranch(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	gitIn(t, dir, "branch", "feat/a")
	p := e.createProject(t, dir)
	if code, r := e.action(t, gitPath(p, "switch"), map[string]string{"branch": "feat/a"}); code != http.StatusOK || !r.OK {
		t.Fatalf("%d %+v", code, r)
	}
	if b := gitIn(t, dir, "symbolic-ref", "--short", "HEAD"); b != "feat/a" {
		t.Fatalf("on %q", b)
	}
}

func TestPushNoUpstream(t *testing.T) {
	e := setup(t)
	work, origin := clonedRepo(t)
	gitIn(t, work, "switch", "-q", "-c", "feat/new")
	os.WriteFile(filepath.Join(work, "n.txt"), []byte("n\n"), 0o644)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "-m", "n")
	p := e.createProject(t, work)
	if code, r := e.action(t, gitPath(p, "push"), nil); code != http.StatusOK || !r.OK {
		t.Fatalf("push: %d %+v", code, r)
	}
	if up := gitIn(t, work, "rev-parse", "--abbrev-ref", "@{u}"); up != "origin/feat/new" {
		t.Fatalf("upstream = %q", up)
	}
	gitIn(t, origin, "rev-parse", "--verify", "refs/heads/feat/new")
}

func TestUnknownGitAction(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, gitRepo(t))
	if code, _ := e.action(t, gitPath(p, "rebase"), nil); code != http.StatusNotFound && code != http.StatusBadRequest {
		t.Fatalf("rebase: %d", code)
	}
}

func composeFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  api:\n    image: api\n  mail:\n    image: m\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "compose.dev.yaml"), []byte("services:\n  api:\n    environment: {}\n"), 0o644)
	return dir
}

func argvLog(t *testing.T, fake string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(fake, "argv.log"))
	return string(b)
}

func TestDockerUpArgs(t *testing.T) {
	e := setup(t)
	fake := fakeDocker(t, fakeConfig, fakePS)
	t.Setenv("COMPOSE_FILE", "evil.yml")
	t.Setenv("COMPOSE_PROFILES", "evil")
	p := e.createProject(t, composeFolder(t))
	code, r := e.action(t, dockerPath(p, "up"), map[string]any{"files": []string{"compose.yaml"}, "services": []string{"api"}})
	if code != http.StatusOK || !r.OK || r.Command != "docker compose -f compose.yaml up -d api" {
		t.Fatalf("up: %d %+v", code, r)
	}
	if !strings.Contains(argvLog(t, fake), "compose -f compose.yaml up -d api\n") {
		t.Fatalf("argv: %s", argvLog(t, fake))
	}
	if env, _ := os.ReadFile(filepath.Join(fake, "env.log")); strings.Contains(string(env), "evil") {
		t.Fatalf("COMPOSE_* reached docker: %s", env)
	}
}

func TestDockerStopUnchecked(t *testing.T) {
	e := setup(t)
	fake := fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, composeFolder(t))
	code, r := e.action(t, dockerPath(p, "stop-unchecked"), map[string]any{"files": []string{"compose.yaml"}, "services": []string{"api"}})
	if code != http.StatusOK || !r.OK {
		t.Fatalf("%d %+v", code, r)
	}
	if !strings.Contains(argvLog(t, fake), "compose -f compose.yaml stop mail\n") {
		t.Fatalf("argv: %s", argvLog(t, fake))
	}
}

func TestDockerRefusedWhileAgentWorks(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, composeFolder(t))
	e.working(t, p)
	if code, r := e.action(t, dockerPath(p, "restart"), nil); code != http.StatusConflict || !strings.HasPrefix(r.Error, "An agent is working in") {
		t.Fatalf("%d %+v", code, r)
	}
}

func TestDockerRejectsUnknownFile(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, composeFolder(t))
	for _, body := range []map[string]any{
		{"files": []string{"../x.yml"}},
		{"files": []string{"compose.yaml"}, "services": []string{"-d"}},
		{"files": []string{"compose.yaml"}, "services": []string{"nope"}},
		{"files": []string{"compose.yaml"}, "composeProfiles": []string{"--x"}},
	} {
		if code, r := e.action(t, dockerPath(p, "up"), body); code != http.StatusBadRequest {
			t.Errorf("%v: %d %+v", body, code, r)
		}
	}
}

func TestProfileCRUDAPI(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, composeFolder(t))
	base := "/api/projects/" + itoa(p.ID) + "/compose-profiles"
	body := map[string]any{"folderId": p.Folders[0].ID, "name": "dev", "files": []string{"compose.yaml", "compose.dev.yaml"},
		"services": []string{"api"}, "forAgents": true}
	code, raw := e.do(t, "POST", base, body)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, raw)
	}
	var c store.ComposeProfile
	json.Unmarshal(raw, &c)
	if code, raw := e.do(t, "POST", base, body); code != http.StatusBadRequest {
		t.Fatalf("duplicate: %d %s", code, raw)
	}
	if code, raw := e.do(t, "POST", base, map[string]any{"folderId": p.Folders[0].ID, "name": "x", "files": []string{"nope.yml"}}); code != http.StatusBadRequest {
		t.Fatalf("unknown file: %d %s", code, raw)
	}
	// up with the profile makes it the folder's active one
	if code, r := e.action(t, dockerPath(p, "up"), map[string]any{"profileId": c.ID}); code != http.StatusOK || !r.OK {
		t.Fatalf("up profile: %d %+v", code, r)
	}
	if fs, _ := e.st.ListFolders(p.ID); fs[0].ComposeProfileID == nil || *fs[0].ComposeProfileID != c.ID {
		t.Fatal("the started profile is not active")
	}
	c.Name = "dev2"
	if code, raw := e.do(t, "PUT", "/api/compose-profiles/"+itoa(c.ID), c); code != http.StatusOK {
		t.Fatalf("update: %d %s", code, raw)
	}
	if code, raw := e.do(t, "PUT", "/api/projects/"+itoa(p.ID)+"/docker/"+itoa(p.Folders[0].ID)+"/active", map[string]any{"profileId": nil}); code != http.StatusOK {
		t.Fatalf("active default: %d %s", code, raw)
	}
	if code, raw := e.do(t, "DELETE", "/api/compose-profiles/"+itoa(c.ID), nil); code != http.StatusOK {
		t.Fatalf("delete: %d %s", code, raw)
	}
	code, raw = e.do(t, "GET", base, nil)
	if code != http.StatusOK || strings.Contains(string(raw), "dev2") {
		t.Fatalf("list: %d %s", code, raw)
	}
}

func TestActionPublishesDevstate(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	p := e.createProject(t, dir)
	ch, cancel := e.srv.hub.Subscribe(p.ID)
	defer cancel()
	if code, r := e.action(t, gitPath(p, "fetch"), nil); code != http.StatusOK {
		t.Fatalf("%d %+v", code, r)
	}
	for {
		select {
		case ev := <-ch:
			if strings.Contains(string(ev), `"devstate"`) {
				return
			}
		default:
			t.Fatal("no devstate event")
		}
	}
}

func TestDockerUpOneServiceKeepsProfile(t *testing.T) {
	e := setup(t)
	fake := fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, composeFolder(t))
	c := store.ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: "dev", Files: []string{"compose.yaml", "compose.dev.yaml"}}
	if err := e.st.CreateComposeProfile(&c); err != nil {
		t.Fatal(err)
	}
	e.st.SetActiveComposeProfile(p.Folders[0].ID, &c.ID)
	code, r := e.action(t, dockerPath(p, "up"), map[string]any{"services": []string{"mail"}})
	if code != http.StatusOK || !r.OK {
		t.Fatalf("%d %+v", code, r)
	}
	if !strings.Contains(argvLog(t, fake), "compose -f compose.yaml -f compose.dev.yaml up -d mail\n") {
		t.Fatalf("argv: %s", argvLog(t, fake))
	}
	if fs, _ := e.st.ListFolders(p.ID); fs[0].ComposeProfileID == nil || *fs[0].ComposeProfileID != c.ID {
		t.Fatal("starting one service changed the active profile")
	}
	if code, _ := e.action(t, dockerPath(p, "up"), map[string]any{"services": []string{"nope"}}); code != http.StatusBadRequest {
		t.Fatalf("unknown service: %d", code)
	}
}

// stackFolder: compose.yaml plus a separate stack in infra/ (its own compose project).
func stackFolder(t *testing.T) string {
	t.Helper()
	dir := composeFolder(t)
	os.MkdirAll(filepath.Join(dir, "infra"), 0o755)
	os.WriteFile(filepath.Join(dir, "infra", "compose.yml"), []byte("services:\n  jaeger:\n    image: j\n"), 0o644)
	return dir
}

// A separate stack is read, stopped and restarted as its own compose project, as it is started: never merged with the
// main files.
func TestStackKeptApart(t *testing.T) {
	e := setup(t)
	fake := fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, stackFolder(t))
	c := store.ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: "full", Files: []string{"compose.yaml", "infra/compose.yml"}}
	if err := e.st.CreateComposeProfile(&c); err != nil {
		t.Fatal(err)
	}
	e.st.SetActiveComposeProfile(p.Folders[0].ID, &c.ID)
	for _, action := range []string{"stop", "restart"} {
		if code, r := e.action(t, dockerPath(p, action), map[string]any{}); code != http.StatusOK || !r.OK {
			t.Fatalf("%s: %d %+v", action, code, r)
		}
	}
	if code, r := e.action(t, dockerPath(p, "stop"), map[string]any{"services": []string{"jaeger"}}); code != http.StatusOK || !r.OK {
		t.Fatalf("stop jaeger: %d %+v", code, r)
	}
	e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/docker/"+itoa(p.Folders[0].ID), nil)
	e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/docker/"+itoa(p.Folders[0].ID)+"/logs?service=jaeger", nil)
	log := argvLog(t, fake)
	if strings.Contains(log, "-f compose.yaml -f infra/compose.yml") {
		t.Fatalf("a stack merged with the main files:\n%s", log)
	}
	for _, want := range []string{
		"compose -f compose.yaml stop\n", "compose -f infra/compose.yml stop\n",
		"compose -f compose.yaml restart\n", "compose -f infra/compose.yml restart\n",
		"compose -f infra/compose.yml stop jaeger\n",
		"compose -f infra/compose.yml config --format json\n",
		"compose -f infra/compose.yml logs --no-color --no-log-prefix --tail 200 jaeger\n",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in:\n%s", want, log)
		}
	}
	if strings.Contains(log, "compose -f compose.yaml stop jaeger") {
		t.Fatalf("jaeger stopped on the main project:\n%s", log)
	}
}

// Start with nothing to start (the folder has only a separate stack, which Default does not pick) is refused, not
// reported as done.
// A folder with no compose file has nothing to start; one whose compose setup sits in a subfolder starts that.
func TestDockerUpNothingToStart(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	p := e.createProject(t, t.TempDir())
	if code, _ := e.action(t, dockerPath(p, "up"), map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("up with nothing: %d", code)
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "infra"), 0o755)
	os.WriteFile(filepath.Join(dir, "infra", "compose.yml"), []byte("services:\n  jaeger:\n    image: j\n"), 0o644)
	p2 := e.createProject(t, dir)
	if code, r := e.action(t, dockerPath(p2, "up"), map[string]any{}); code != http.StatusOK || !r.OK {
		t.Fatalf("up with infra/compose.yml: %d %+v", code, r)
	}
}

// A remote-only branch is checked out as a local branch tracking it; an unknown remote branch is refused.
func TestSwitchRemoteBranch(t *testing.T) {
	e := setup(t)
	work, origin := clonedRepo(t)
	other := filepath.Join(filepath.Dir(origin), "other")
	gitIn(t, filepath.Dir(origin), "clone", "-q", origin, other)
	gitIn(t, other, "switch", "-q", "-c", "feat/remote")
	gitIn(t, other, "push", "-q", "origin", "feat/remote")
	gitIn(t, work, "fetch", "-q")
	p := e.createProject(t, work)
	if code, r := e.action(t, gitPath(p, "switch"), map[string]any{"branch": "origin/feat/remote", "remote": true}); code != http.StatusOK || !r.OK {
		t.Fatalf("%d %+v", code, r)
	}
	if b := gitIn(t, work, "symbolic-ref", "--short", "HEAD"); b != "feat/remote" {
		t.Fatalf("on %q", b)
	}
	if up := gitIn(t, work, "rev-parse", "--abbrev-ref", "@{u}"); up != "origin/feat/remote" {
		t.Fatalf("upstream %q", up)
	}
	if code, _ := e.action(t, gitPath(p, "switch"), map[string]any{"branch": "origin/nope", "remote": true}); code != http.StatusBadRequest {
		t.Fatalf("unknown remote: %d", code)
	}
}

func TestDeleteBranch(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	gitIn(t, dir, "branch", "feat/merged")
	gitIn(t, dir, "switch", "-q", "-c", "feat/open")
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0o644)
	gitIn(t, dir, "add", "new.txt")
	gitIn(t, dir, "commit", "-q", "-m", "open work")
	gitIn(t, dir, "switch", "-q", "-")
	cur := gitIn(t, dir, "symbolic-ref", "--short", "HEAD")
	p := e.createProject(t, dir)

	// the current branch, unknown names and flags are refused
	for _, b := range []string{cur, "-D", "nope", ""} {
		if code, r := e.action(t, gitPath(p, "delete-branch"), map[string]string{"branch": b}); code != http.StatusBadRequest {
			t.Errorf("branch %q: %d %+v", b, code, r)
		}
	}
	// a merged branch goes with -d
	if code, r := e.action(t, gitPath(p, "delete-branch"), map[string]string{"branch": "feat/merged"}); code != http.StatusOK || !r.OK {
		t.Fatalf("merged: %d %+v", code, r)
	}
	// an unmerged one says so and stays, until force
	code, raw := e.do(t, "POST", gitPath(p, "delete-branch"), map[string]string{"branch": "feat/open"})
	var nm struct {
		OK        bool `json:"ok"`
		NotMerged bool `json:"notMerged"`
	}
	json.Unmarshal(raw, &nm)
	if code != http.StatusOK || nm.OK || !nm.NotMerged {
		t.Fatalf("unmerged: %d %s", code, raw)
	}
	if code, r := e.action(t, gitPath(p, "delete-branch"), map[string]any{"branch": "feat/open", "force": true}); code != http.StatusOK || !r.OK {
		t.Fatalf("force: %d %+v", code, r)
	}
	if out := gitIn(t, dir, "branch", "--list", "feat/*"); out != "" {
		t.Fatalf("left: %q", out)
	}
}

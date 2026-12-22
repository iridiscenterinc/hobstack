package web

import (
	"encoding/json"
	"hobstack/internal/devstate"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"hobstack/internal/store"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=a@x", "GIT_COMMITTER_NAME=Ana", "GIT_COMMITTER_EMAIL=a@x",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepo: a repo on main with one commit.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi\n"), 0o644)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// fakeDocker puts a docker script first on PATH: it logs its argv to <dir>/argv.log and answers from
// <dir>/config.json and <dir>/ps.json. FAKE_DOCKER_DOWN=1 = the daemon is not running.
func fakeDocker(t *testing.T, config, ps string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake docker is a shell script")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o644)
	os.WriteFile(filepath.Join(dir, "ps.json"), []byte(ps), 0o644)
	script := `#!/bin/sh
D="` + dir + `"
echo "$@" >> "$D/argv.log"
env | grep '^COMPOSE_' >> "$D/env.log"
case "$*" in
  "info --format {{.ServerVersion}}") [ -n "$FAKE_DOCKER_DOWN" ] && { echo "Cannot connect to the Docker daemon" >&2; exit 1; }; echo 29.0;;
  "compose version --short") echo 2.30.0;;
  *" config --format json") cat "$D/config.json";;
  *" config --profiles") echo full;;
  "compose ls -a --format json") echo '[]';;
  *" ps -a --format json") cat "$D/ps.json";;
  inspect*) ;;
  *" logs "*) printf 'starting\nPANIC: db down\n';;
  *) echo "done: $*" >&2;;
esac
`
	os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

const fakeConfig = `{"name":"shop","services":{"api":{"image":"api","ports":[{"target":80,"published":"8080"}]},"mail":{"image":"mailhog"}}}`
const fakePS = `{"Name":"shop-api-1","Service":"api","State":"running","Status":"Up 2 hours","ExitCode":0,"Publishers":[{"PublishedPort":8080}]}
{"Name":"shop-mail-1","Service":"mail","State":"exited","Status":"Exited (1) 20 minutes ago","ExitCode":1}
`

type devSummary struct {
	Folders []struct {
		ID   int64 `json:"id"`
		Name string
		Git  *struct {
			Repo    bool
			Branch  string
			Changed int
		}
		Docker *struct {
			State   string
			Running int
			Stopped int
			Profile struct{ Name string }
		}
		Busy string
	}
}

func (e *env) devSummary(t *testing.T, pid int64) devSummary {
	t.Helper()
	code, raw := e.do(t, "GET", "/api/projects/"+itoa(pid)+"/devstate", nil)
	if code != http.StatusOK {
		t.Fatalf("devstate: %d %s", code, raw)
	}
	var s devSummary
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDevstateSummaryGit(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	os.WriteFile(filepath.Join(dir, "new.go"), []byte("package x\n"), 0o644)
	p := e.createProject(t, dir)
	s := e.devSummary(t, p.ID)
	if len(s.Folders) != 1 || s.Folders[0].Git == nil || s.Folders[0].Git.Branch != "main" || s.Folders[0].Git.Changed != 1 {
		t.Fatalf("summary = %+v", s)
	}
	if s.Folders[0].Docker != nil {
		t.Fatalf("docker without compose files: %+v", s.Folders[0].Docker)
	}
}

func TestDevstateNoRepoNoCompose(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	s := e.devSummary(t, p.ID)
	if len(s.Folders) != 1 || s.Folders[0].Git != nil || s.Folders[0].Docker != nil {
		t.Fatalf("summary = %+v", s)
	}
}

func TestDevstateCache(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	p := e.createProject(t, dir)
	e.devSummary(t, p.ID)
	gitIn(t, dir, "switch", "-q", "-c", "feat/x")
	if b := e.devSummary(t, p.ID).Folders[0].Git.Branch; b != "main" {
		t.Fatalf("within the cache: %q", b)
	}
	e.srv.devChanged(p.ID, p.Folders[0].ID)
	if b := e.devSummary(t, p.ID).Folders[0].Git.Branch; b != "feat/x" {
		t.Fatalf("after devChanged: %q", b)
	}
}

func TestGitDetailBranchesWithRun(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	gitIn(t, dir, "switch", "-q", "-c", "feat/x")
	p := e.createProject(t, dir)
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "Login", AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateRun(&store.Run{ID: "r1", AgentID: w.ID, TaskID: task.ID, GitBranch: "feat/x"}); err != nil {
		t.Fatal(err)
	}
	e.st.FinishRun("r1", store.RunDone, 0, "")
	code, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/git/"+itoa(p.Folders[0].ID), nil)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	var d struct {
		Branches []struct {
			Name, Agent, TaskRef string
			Current              bool
		}
		Changes struct{ Total int }
	}
	json.Unmarshal(raw, &d)
	if len(d.Branches) != 2 || d.Branches[0].Name != "feat/x" || d.Branches[0].Agent != "Rook" || d.Branches[0].TaskRef != task.Ref() {
		t.Fatalf("branches = %+v", d.Branches)
	}
	if d.Branches[1].Name != "main" || d.Branches[1].Agent != "Ana" {
		t.Fatalf("main (no run: the commit's author) = %+v", d.Branches[1])
	}
}

func TestDockerDetailDaemonDown(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	t.Setenv("FAKE_DOCKER_DOWN", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  api:\n    image: api\n"), 0o644)
	p := e.createProject(t, dir)
	code, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/docker/"+itoa(p.Folders[0].ID), nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"state":"down"`) {
		t.Fatalf("%d %s", code, raw)
	}
	if s := e.devSummary(t, p.ID); s.Folders[0].Docker == nil || s.Folders[0].Docker.State != "down" {
		t.Fatalf("summary = %+v", s.Folders[0].Docker)
	}
}

func TestDockerDetail(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  api:\n    image: api\n  mail:\n    image: m\n"), 0o644)
	p := e.createProject(t, dir)
	code, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID)+"/docker/"+itoa(p.Folders[0].ID), nil)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	var d struct {
		Daemon   struct{ State string }
		Command  string
		Services []struct {
			Name, State, Ports, File string
		}
		Profiles []string
		LastLine *struct {
			Service, Line string
			ExitCode      int
		}
	}
	json.Unmarshal(raw, &d)
	if d.Daemon.State != "running" || d.Command != "docker compose -f compose.yaml up -d" || len(d.Services) != 2 {
		t.Fatalf("detail = %s", raw)
	}
	if d.Services[0].Name != "api" || d.Services[0].State != "running" || d.Services[0].Ports != "8080" || d.Services[0].File != "compose.yaml" {
		t.Fatalf("api = %+v", d.Services[0])
	}
	if d.LastLine == nil || d.LastLine.Service != "mail" || d.LastLine.Line != "PANIC: db down" || d.LastLine.ExitCode != 1 {
		t.Fatalf("lastLine = %+v", d.LastLine)
	}
	var fs struct {
		FileServices map[string][]string `json:"fileServices"`
	}
	json.Unmarshal(raw, &fs)
	if got := strings.Join(fs.FileServices["compose.yaml"], ","); got != "api,mail" {
		t.Fatalf("fileServices = %v", fs.FileServices)
	}
	if len(d.Profiles) != 1 || d.Profiles[0] != "full" {
		t.Fatalf("profiles = %v", d.Profiles)
	}
	s := e.devSummary(t, p.ID)
	if dk := s.Folders[0].Docker; dk == nil || dk.Running != 1 || dk.Stopped != 1 || dk.Profile.Name != "Default" {
		t.Fatalf("summary docker = %+v", dk)
	}
}

func TestLogsUnknownService(t *testing.T) {
	e := setup(t)
	fakeDocker(t, fakeConfig, fakePS)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  api:\n    image: api\n"), 0o644)
	p := e.createProject(t, dir)
	base := "/api/projects/" + itoa(p.ID) + "/docker/" + itoa(p.Folders[0].ID) + "/logs"
	if code, raw := e.do(t, "GET", base+"?service=nope", nil); code != http.StatusBadRequest {
		t.Fatalf("unknown service: %d %s", code, raw)
	}
	code, raw := e.do(t, "GET", base+"?service=api&tail=20", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "PANIC: db down") {
		t.Fatalf("logs: %d %s", code, raw)
	}
}

func TestFolderOfOtherProject(t *testing.T) {
	e := setup(t)
	a := e.createProject(t, t.TempDir())
	b := e.createProject(t, t.TempDir())
	if code, _ := e.do(t, "GET", "/api/projects/"+itoa(a.ID)+"/git/"+itoa(b.Folders[0].ID), nil); code != http.StatusNotFound {
		t.Fatalf("git: %d", code)
	}
	if code, _ := e.do(t, "GET", "/api/projects/"+itoa(a.ID)+"/docker/"+itoa(b.Folders[0].ID), nil); code != http.StatusNotFound {
		t.Fatalf("docker: %d", code)
	}
}

func TestBusyText(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	p := e.createProject(t, dir)
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "Login", AssigneeID: w.ID, Status: store.StatusQueued}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := e.tm.Reconcile(p.ID); err != nil {
		t.Fatal(err)
	}
	want := "An agent is working in " + p.Folders[0].Name + ": wait until it finishes (or Stop it)."
	if got := e.srv.busyText(p.Folders[0]); got != want {
		t.Fatalf("busy = %q", got)
	}
	// another project on the same repo is blocked too
	q := e.createProject(t, dir)
	if got := e.srv.busyText(q.Folders[0]); got != want[:len("An agent is working in ")]+q.Folders[0].Name+want[len("An agent is working in ")+len(p.Folders[0].Name):] {
		t.Fatalf("other project: %q", got)
	}
}

// The diff of a changed file; a path that is not one of the changed files is refused (no reading other files).
func TestGitFileDiff(t *testing.T) {
	e := setup(t)
	dir := gitRepo(t)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644)
	p := e.createProject(t, dir)
	base := "/api/projects/" + itoa(p.ID) + "/git/" + itoa(p.Folders[0].ID) + "/diff?path="
	code, raw := e.do(t, "GET", base+"README.md", nil)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	var d devstate.Diff
	json.Unmarshal(raw, &d)
	if len(d.Hunks) != 1 || strings.Join(d.Hunks[0].Lines, "|") != "-hi|+hello" {
		t.Fatalf("diff = %s", raw)
	}
	for _, bad := range []string{"", "nope.txt", "../etc/passwd", ".git/config"} {
		if code, _ := e.do(t, "GET", base+bad, nil); code != http.StatusBadRequest {
			t.Fatalf("path %q: %d", bad, code)
		}
	}
}

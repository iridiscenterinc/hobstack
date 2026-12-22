package store

import (
	"errors"
	"strings"
	"testing"
)

func twoFolderProject(t *testing.T, s *Store) Project {
	t.Helper()
	p := Project{Name: "Probe", Folders: []Folder{{Name: "Client", Path: "/c"}, {Name: "Landing", Path: "/l"}}}
	if _, err := s.CreateProject(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestComposeProfileCRUD(t *testing.T) {
	s := newStore(t)
	p := twoFolderProject(t, s)
	f := p.Folders[0].ID
	a := ComposeProfile{ProjectID: p.ID, FolderID: f, Name: "dev", Files: []string{"compose.yaml", "docker-compose.dev.yml"},
		Profiles: []string{"debug"}, Services: []string{"api", "db"}, ForAgents: true}
	if err := s.CreateComposeProfile(&a); err != nil {
		t.Fatal(err)
	}
	b := ComposeProfile{ProjectID: p.ID, FolderID: f, Name: "minimal", Files: []string{"compose.yaml"}}
	if err := s.CreateComposeProfile(&b); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListComposeProfiles(p.ID)
	if err != nil || len(list) != 2 || list[0].Name != "dev" || list[1].Name != "minimal" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if strings.Join(list[0].Files, ",") != "compose.yaml,docker-compose.dev.yml" || list[0].Profiles[0] != "debug" || !list[0].ForAgents {
		t.Fatalf("dev = %+v", list[0])
	}
	if list[1].Services == nil || len(list[1].Services) != 0 {
		t.Fatalf("empty services = %#v, want []", list[1].Services)
	}
	a.Services = []string{"api"}
	if err := s.UpdateComposeProfile(a); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetComposeProfile(a.ID); len(got.Services) != 1 || got.Services[0] != "api" {
		t.Fatalf("updated = %+v", got)
	}
	if err := s.SetActiveComposeProfile(f, &a.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ := s.ListFolders(p.ID)
	if fs[0].ComposeProfileID == nil || *fs[0].ComposeProfileID != a.ID {
		t.Fatalf("active = %v", fs[0].ComposeProfileID)
	}
	if err := s.DeleteComposeProfile(a.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ = s.ListFolders(p.ID)
	if fs[0].ComposeProfileID != nil {
		t.Fatalf("active after delete = %v", *fs[0].ComposeProfileID)
	}
	if _, err := s.GetComposeProfile(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
}

func TestComposeProfileNameRules(t *testing.T) {
	s := newStore(t)
	p := twoFolderProject(t, s)
	for _, name := range []string{"", "  ", strings.Repeat("x", 41)} {
		c := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: name}
		if err := s.CreateComposeProfile(&c); !errors.Is(err, ErrComposeProfileName) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	c := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: "dev"}
	if err := s.CreateComposeProfile(&c); err != nil {
		t.Fatal(err)
	}
	dup := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: "dev"}
	if err := s.CreateComposeProfile(&dup); !errors.Is(err, ErrComposeProfileName) {
		t.Errorf("duplicate: %v", err)
	}
	other := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[1].ID, Name: "dev"}
	if err := s.CreateComposeProfile(&other); err != nil {
		t.Errorf("same name in another folder: %v", err)
	}
	// a rename onto an existing name is refused too
	c2 := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[0].ID, Name: "full"}
	if err := s.CreateComposeProfile(&c2); err != nil {
		t.Fatal(err)
	}
	c2.Name = "dev"
	if err := s.UpdateComposeProfile(c2); !errors.Is(err, ErrComposeProfileName) {
		t.Errorf("rename to duplicate: %v", err)
	}
}

func TestSetActiveProfileOtherFolder(t *testing.T) {
	s := newStore(t)
	p := twoFolderProject(t, s)
	c := ComposeProfile{ProjectID: p.ID, FolderID: p.Folders[1].ID, Name: "dev"}
	if err := s.CreateComposeProfile(&c); err != nil {
		t.Fatal(err)
	}
	if err := s.SetActiveComposeProfile(p.Folders[0].ID, &c.ID); err == nil {
		t.Fatal("a profile of another folder was set active")
	}
	if err := s.SetActiveComposeProfile(p.Folders[0].ID, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLatestRunsOnBranches(t *testing.T) {
	s := newStore(t)
	p := twoFolderProject(t, s)
	lead, _ := s.ListAgents(p.ID)
	dev := Agent{ProjectID: p.ID, Name: "Dev", Role: "Dev", Model: "sonnet", ParentID: &lead[0].ID}
	if err := s.CreateAgent(&dev); err != nil {
		t.Fatal(err)
	}
	other := Agent{ProjectID: p.ID, Name: "Web", Role: "Dev", Model: "sonnet", ParentID: &lead[0].ID, FolderID: &p.Folders[1].ID}
	if err := s.CreateAgent(&other); err != nil {
		t.Fatal(err)
	}
	task := Task{ProjectID: p.ID, Title: "Login", AssigneeID: dev.ID}
	if err := s.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	mk := func(id string, agent int64, taskID int64, branch string) {
		r := Run{ID: id, AgentID: agent, TaskID: taskID, GitBranch: branch}
		if err := s.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(id, RunDone, 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	mk("r1", lead[0].ID, 0, "feat/x")
	mk("r2", dev.ID, task.ID, "feat/x")
	mk("r3", other.ID, 0, "main") // folder Landing: not counted for /c
	got, err := s.LatestRunsOnBranches(p.Folders[0].Path, []string{"feat/x", "main", "none"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := got["feat/x"]; !ok || r.AgentName != "Dev" || r.TaskRef != task.Ref() || r.TaskID == nil || *r.TaskID != task.ID {
		t.Fatalf("feat/x = %+v (ok %v)", r, ok)
	}
	if _, ok := got["main"]; ok {
		t.Fatalf("a run in another folder counted: %+v", got["main"])
	}
	if _, ok := got["none"]; ok {
		t.Fatal("a branch with no run has an entry")
	}
}

package team

import (
	"strings"
	"testing"

	"hobstack/internal/store"
)

func TestServicesTurn(t *testing.T) {
	f := setup(t)
	home := f.p.Folders[0]
	if got := f.tm.servicesTurn(home); got != "" {
		t.Fatalf("no profile: %q", got)
	}
	c := store.ComposeProfile{ProjectID: f.p.ID, FolderID: home.ID, Name: "dev", Files: []string{"compose.yaml"}, Services: []string{"api"}}
	if err := f.st.CreateComposeProfile(&c); err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetActiveComposeProfile(home.ID, &c.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ := f.st.ListFolders(f.p.ID)
	if got := f.tm.servicesTurn(fs[0]); got != "" {
		t.Fatalf("for_agents off: %q", got)
	}
	c.ForAgents = true
	if err := f.st.UpdateComposeProfile(c); err != nil {
		t.Fatal(err)
	}
	want := "Local services: start them with `docker compose -f compose.yaml up -d api`; stop with `docker compose -f compose.yaml stop api`. Do not use other compose files unless the task asks."
	if got := f.tm.servicesTurn(fs[0]); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// a run in the folder gets it in its turn
	f.task(t, "Write the importer", f.rook, store.StatusQueued)
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if spec := f.fs.last(t, f.rook); !strings.Contains(spec.Prompt, want) {
		t.Fatalf("turn without the line:\n%s", spec.Prompt)
	}
}

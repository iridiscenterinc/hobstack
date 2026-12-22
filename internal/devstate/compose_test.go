package devstate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindComposeFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "compose.yaml", "# Main app stack\nservices:\n  api:\n    image: x\n")
	write(t, dir, "docker-compose.dev.yml", "services:\n  api:\n    environment: {}\n")
	write(t, dir, "compose-prod.yml", "services: {}\n")
	write(t, dir, "tools/mail/compose.yml", "# Mail catcher\nservices:\n  mail:\n    image: m\n")
	write(t, dir, "node_modules/x/compose.yml", "services: {}\n")
	write(t, dir, ".hidden/compose.yml", "services: {}\n")
	write(t, dir, "a/b/c/d/compose.yml", "services: {}\n") // depth 4
	write(t, dir, "notes.yml", "x: 1\n")
	got := FindComposeFiles(dir)
	want := []ComposeFile{
		{Path: "compose.yaml", Kind: "base", Desc: "Main app stack"},
		{Path: "compose-prod.yml", Kind: "override"},
		{Path: "docker-compose.dev.yml", Kind: "override"},
		{Path: "tools/mail/compose.yml", Kind: "stack", Desc: "Mail catcher"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDefaultSelection(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "compose.yaml", "services: {}\n")
	write(t, dir, "compose.override.yaml", "services: {}\n")
	write(t, dir, "compose.prod.yaml", "services: {}\n")
	files := FindComposeFiles(dir)
	if s := DefaultSelection(dir, files, nil); strings.Join(s.Files, ",") != "compose.yaml,compose.override.yaml" {
		t.Fatalf("default = %+v", s)
	}
	// what is running wins
	if s := DefaultSelection(dir, files, []string{"compose.yaml", "compose.prod.yaml"}); strings.Join(s.Files, ",") != "compose.yaml,compose.prod.yaml" {
		t.Fatalf("running = %+v", s)
	}
}

func TestDefaultSelectionNoBase(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "docker-compose-prod.yml", "services: {}\n")
	write(t, dir, "docker-compose-dev.yml", "services: {}\n")
	if s := DefaultSelection(dir, FindComposeFiles(dir), nil); strings.Join(s.Files, ",") != "docker-compose-dev.yml" {
		t.Fatalf("no base = %+v", s)
	}
}

func TestDefaultSelectionEnv(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.yml", "services: {}\n")
	write(t, dir, "b.yml", "services: {}\n")
	write(t, dir, ".env", "# x\nCOMPOSE_FILE=a.yml"+string(os.PathListSeparator)+"b.yml\nCOMPOSE_PROFILES=dev,debug\n")
	s := DefaultSelection(dir, FindComposeFiles(dir), nil)
	if strings.Join(s.Files, ",") != "a.yml,b.yml" || strings.Join(s.Profiles, ",") != "dev,debug" {
		t.Fatalf("env = %+v", s)
	}
}

func TestUpArgs(t *testing.T) {
	sel := Selection{Files: []string{"compose.yaml", "docker-compose.dev.yml"}, Profiles: []string{"dev"}, Services: []string{"api", "db"}}
	got := strings.Join(UpArgs(sel), " ")
	if got != "compose -f compose.yaml -f docker-compose.dev.yml --profile dev up -d api db" {
		t.Fatalf("up = %q", got)
	}
	if got := strings.Join(StopArgs(sel, []string{"db"}), " "); got != "compose -f compose.yaml -f docker-compose.dev.yml --profile dev stop db" {
		t.Fatalf("stop = %q", got)
	}
	if got := strings.Join(RestartArgs(sel, nil), " "); got != "compose -f compose.yaml -f docker-compose.dev.yml --profile dev restart" {
		t.Fatalf("restart = %q", got)
	}
	if got := strings.Join(LogsArgs(sel, "api", 200), " "); got != "compose -f compose.yaml -f docker-compose.dev.yml --profile dev logs --no-color --no-log-prefix --tail 200 api" {
		t.Fatalf("logs = %q", got)
	}
}

func TestCommandLineQuotes(t *testing.T) {
	got := CommandLine([]string{"compose", "-f", "my stack/compose.yml", "up", "-d"})
	if got != `docker compose -f "my stack/compose.yml" up -d` {
		t.Fatalf("got %q", got)
	}
}

const psLines = `{"CreatedAt":"2026-12-21 14:40:32 +0200 EET","ExitCode":0,"ID":"d9439d58e4ae","Image":"reports-container","Name":"reports-app","Project":"apireports","Publishers":[{"URL":"0.0.0.0","TargetPort":80,"PublishedPort":8001,"Protocol":"tcp"},{"URL":"::","TargetPort":80,"PublishedPort":8001,"Protocol":"tcp"}],"Service":"app","State":"running","Status":"Up 19 hours"}
{"ExitCode":1,"Image":"mailhog","Name":"x-mail-1","Project":"apireports","Publishers":[{"URL":"","TargetPort":1025,"PublishedPort":0,"Protocol":"tcp"}],"Service":"mail","State":"exited","Status":"Exited (1) 20 minutes ago"}
`

func checkPS(t *testing.T, got []Service, err error) {
	t.Helper()
	if err != nil || len(got) != 2 {
		t.Fatalf("ps = %+v, %v", got, err)
	}
	if a := got[0]; a.Name != "app" || a.Container != "reports-app" || a.State != "running" || a.Ports != "8001" || a.Image != "reports-container" {
		t.Errorf("app = %+v", a)
	}
	if m := got[1]; m.Name != "mail" || m.State != "exited" || m.ExitCode != 1 || m.Ports != "" {
		t.Errorf("mail = %+v", m)
	}
}

func TestParsePSLines(t *testing.T) {
	got, err := ParsePS([]byte(psLines))
	checkPS(t, got, err)
}

func TestParsePSArray(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(psLines), "\n")
	got, err := ParsePS([]byte("[" + strings.Join(lines, ",") + "]"))
	checkPS(t, got, err)
	if got, err := ParsePS([]byte("\n")); err != nil || len(got) != 0 {
		t.Fatalf("empty = %+v %v", got, err)
	}
}

func TestParseInspectTimes(t *testing.T) {
	svcs := []Service{{Name: "app", Container: "reports-app", State: "running"}, {Name: "mail", Container: "x-mail-1", State: "exited"}}
	out := "/reports-app|2026-12-21T12:40:34.919303585Z|0001-01-01T00:00:00Z\n/x-mail-1|2026-12-21T10:00:00Z|2026-12-21T11:00:00Z\n"
	applyTimes(svcs, out)
	if svcs[0].Since.IsZero() || svcs[0].Since.Hour() != 12 {
		t.Errorf("running since = %v", svcs[0].Since)
	}
	if !svcs[1].Since.Equal(time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("exited since = %v", svcs[1].Since)
	}
}

func TestParseConfig(t *testing.T) {
	out := `{"name":"apireports","services":{"app":{"image":"reports-container","ports":[{"target":80,"published":"8001","protocol":"tcp"}]},
		"db":{"image":"mysql","profiles":["full"]}}}`
	project, svcs, err := ParseConfig([]byte(out))
	if err != nil || project != "apireports" || len(svcs) != 2 {
		t.Fatalf("config = %q %+v %v", project, svcs, err)
	}
	if svcs[0].Name != "app" || svcs[0].Ports != "8001" || svcs[0].Image != "reports-container" {
		t.Errorf("app = %+v", svcs[0])
	}
	if svcs[1].Name != "db" || strings.Join(svcs[1].Profiles, ",") != "full" {
		t.Errorf("db = %+v", svcs[1])
	}
}

func TestServiceFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "compose.yaml", "services:\n  api:\n    image: x\n    ports:\n      - 80\n  db:\n    image: y\nvolumes:\n  data:\n")
	write(t, dir, "compose.dev.yaml", "services:\n\tworker:\n\t\timage: w\n  api:\n    environment: {}\n")
	got := ServiceFiles(dir, []string{"compose.yaml", "compose.dev.yaml"})
	if got["api"] != "compose.yaml" || got["db"] != "compose.yaml" || got["worker"] != "compose.dev.yaml" || got["data"] != "" {
		t.Fatalf("files = %+v", got)
	}
}

func TestLastLine(t *testing.T) {
	if got := LastLine("a\nPANIC: boom\n\n  \n"); got != "PANIC: boom" {
		t.Fatalf("got %q", got)
	}
}

func TestParseComposeErrorLine(t *testing.T) {
	stderr := `time="2026-12-22T09:11:13+02:00" level=warning msg="the attribute version is obsolete"
yaml: line 4: did not find expected key
`
	if got := composeError(stderr); got != "yaml: line 4: did not find expected key" {
		t.Fatalf("got %q", got)
	}
	if got := composeError(`time="x" level=error msg="no such service: web"` + "\n"); got != "no such service: web" {
		t.Fatalf("got %q", got)
	}
	if got := composeError(`time="x" level=warning msg="only a warning"`); got != "" {
		t.Fatalf("warning only = %q", got)
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"api", "feat/login-ü", "my_service.1"} {
		if !ValidName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "-x", "--rm", "a\nb", "a\x00b", strings.Repeat("a", 256)} {
		if ValidName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRunningFiles(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "w", "ApiReports")
	out := `[{"Name":"apireports","Status":"running(1)","ConfigFiles":"` + filepath.ToSlash(filepath.Join(dir, "docker-compose-dev.yml")) +
		`"},{"Name":"other","Status":"running(1)","ConfigFiles":"/elsewhere/compose.yml"}]`
	got := runningFiles(dir, []byte(out))
	if strings.Join(got, ",") != "docker-compose-dev.yml" {
		t.Fatalf("got %v", got)
	}
}

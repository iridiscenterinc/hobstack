package devstate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Timeouts of the docker calls.
const (
	InfoTimeout   = 2 * time.Second
	ReadTimeout   = time.Minute // config, ps, logs, stop, restart
	UpTimeout     = 2 * time.Minute
	stackMaxDepth = 5
)

// ComposeFile is a compose file found in the folder. Kind: base (compose.y(a)ml / docker-compose.y(a)ml at the
// root), override (compose.<x>.yml / compose-<x>.yml / docker-compose.<x>.yml / docker-compose-<x>.yml at the root)
// or stack (a base name in a subfolder: a separate stack, started on its own).
type ComposeFile struct {
	Path string `json:"path"` // relative, with "/"
	Kind string `json:"kind"`
	Desc string `json:"desc"` // the file's first "# " comment line, if it starts with one
}

// Selection is what starts: compose files in order, compose's own profiles, the services (empty = all).
type Selection struct {
	Files    []string `json:"files"`
	Profiles []string `json:"composeProfiles"`
	Services []string `json:"services"`
}

// Service is a compose service, from config (defined) and ps (its container).
type Service struct {
	Name      string    `json:"name"`
	File      string    `json:"file"` // the selection's file that defines it
	Container string    `json:"container"`
	State     string    `json:"state"` // running | exited | restarting | created | paused | dead | "" (no container)
	Status    string    `json:"status"`
	ExitCode  int       `json:"exitCode"`
	Ports     string    `json:"ports"` // published host ports, "8001, 5432"
	Image     string    `json:"image"`
	Web       []WebLink `json:"web,omitempty"` // the published ports that serve a web page (from ps), to open in the browser
	Profiles  []string  `json:"profiles"`
	Since     time.Time `json:"since"` // started (running) or finished (stopped); zero = unknown
}

// WebLink is a published port of a web service: URL = http(s)://<host>:<port>.
type WebLink struct {
	Port  int    `json:"port"`
	HTTPS bool   `json:"https"`
	URL   string `json:"url"`
}

// webImages: images that are web servers (matched anywhere in the image name, so php:8.3-apache counts too): every
// published tcp port of theirs is a page. Other images count only on the container ports in webTargets.
var webImages = []string{"nginx", "caddy", "httpd", "apache", "traefik", "openresty", "lighttpd", "haproxy", "frankenphp"}

var webTargets = map[int]bool{80: true, 443: true, 8080: true, 8443: true}

// webLink: the page behind a published port, or false. The host is localhost unless the port is bound to one
// address; container port 443 / 8443 is https.
func webLink(image, bind, proto string, target, published int) (WebLink, bool) {
	if published <= 0 || (proto != "" && proto != "tcp") {
		return WebLink{}, false
	}
	img := strings.ToLower(image)
	if !webTargets[target] && !slices.ContainsFunc(webImages, func(w string) bool { return strings.Contains(img, w) }) {
		return WebLink{}, false
	}
	host := "localhost"
	if bind != "" && bind != "0.0.0.0" && bind != "::" {
		host = bind
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	https := target == 443 || target == 8443
	scheme := "http"
	if https {
		scheme = "https"
	}
	return WebLink{Port: published, HTTPS: https, URL: scheme + "://" + host + ":" + strconv.Itoa(published)}, true
}

// DockerState is the daemon's state: running | down | missing | compose_v1 (no compose v2).
type DockerState struct {
	State   string `json:"state"`
	Version string `json:"version"`
}

var (
	baseNames  = map[string]bool{"compose.yaml": true, "compose.yml": true, "docker-compose.yaml": true, "docker-compose.yml": true}
	overrideRe = regexp.MustCompile(`^(docker-)?compose[.-][^/\\]+\.ya?ml$`)
	skipDirs   = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
		"__pycache__": true, "bower_components": true, "coverage": true}
)

// FindComposeFiles lists the folder's compose files: base first, then overrides, then separate stacks (each group
// by path). The base and overrides are the folder's own; when it has none, the nearest subfolder that has some
// (fewest levels down, then by path) holds them, as "platform/docker-compose.yml": the compose setup often lives in
// a subfolder of the project. Compose files in the other subfolders are separate stacks.
func FindComposeFiles(dir string) []ComposeFile {
	var out []ComposeFile
	// home: the folder of the main compose project, relative to dir ("" = dir itself)
	home, found := "", false
	// the home: breadth first, so the shallowest folder with a base or an override wins (ReadDir sorts by name)
	queue := []string{""}
	for len(queue) > 0 && !found {
		next := []string{}
		for _, rel := range queue {
			es, _ := os.ReadDir(filepath.Join(dir, filepath.FromSlash(rel)))
			if !found {
				for _, e := range es {
					if isComposeFile(e) && (baseNames[e.Name()] || overrideRe.MatchString(e.Name())) {
						home, found = rel, true
						break
					}
				}
			}
			if rel != "" && strings.Count(rel, "/")+1 >= stackMaxDepth { // a folder stackMaxDepth levels down: no deeper
				continue
			}
			for _, e := range es {
				if n := e.Name(); e.IsDir() && !strings.HasPrefix(n, ".") && !skipDirs[n] {
					next = append(next, joinRel(rel, n))
				}
			}
		}
		queue = next
	}
	if found {
		es, _ := os.ReadDir(filepath.Join(dir, filepath.FromSlash(home)))
		for _, e := range es {
			if !isComposeFile(e) {
				continue
			}
			switch n := e.Name(); {
			case baseNames[n]:
				out = append(out, ComposeFile{Path: joinRel(home, n), Kind: "base"})
			case overrideRe.MatchString(n):
				out = append(out, ComposeFile{Path: joinRel(home, n), Kind: "override"})
			}
		}
	}
	// the separate stacks: a base file in any subfolder other than the home, at most stackMaxDepth levels down
	var stacks func(abs, rel string, depth int)
	stacks = func(abs, rel string, depth int) {
		if depth > stackMaxDepth {
			return
		}
		es, _ := os.ReadDir(abs)
		for _, e := range es {
			n := e.Name()
			r := joinRel(rel, n)
			if e.IsDir() {
				if !strings.HasPrefix(n, ".") && !skipDirs[n] {
					stacks(filepath.Join(abs, n), r, depth+1)
				}
			} else if depth > 0 && baseNames[n] && !(found && rel == home) {
				out = append(out, ComposeFile{Path: r, Kind: "stack"})
			}
		}
	}
	stacks(dir, "", 0)
	rank := map[string]int{"base": 0, "override": 1, "stack": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Kind] != rank[out[j].Kind] {
			return rank[out[i].Kind] < rank[out[j].Kind]
		}
		return out[i].Path < out[j].Path
	})
	for i := range out {
		out[i].Desc = topComment(filepath.Join(dir, filepath.FromSlash(out[i].Path)))
	}
	return out
}

// isComposeFile: a regular file or a link (not a folder).
func isComposeFile(e os.DirEntry) bool {
	return !e.IsDir() && (e.Type().IsRegular() || e.Type()&os.ModeSymlink != 0)
}

// joinRel joins a slash path relative to the folder and a name.
func joinRel(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// topComment: the text of the file's first line when it is a "# " comment, max 80 characters.
func topComment(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return ""
	}
	line := strings.TrimSpace(sc.Text())
	if !strings.HasPrefix(line, "#") {
		return ""
	}
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	if r := []rune(line); len(r) > 80 {
		line = string(r[:80])
	}
	return line
}

// DefaultSelection is the unsaved proposal: the files of the compose project running from this folder; else the
// folder's .env COMPOSE_FILE / COMPOSE_PROFILES; else what `docker compose up` loads by itself (the base file and
// its *.override.y(a)ml); with no base file, one override (a dev / local one first).
func DefaultSelection(dir string, files []ComposeFile, running []string) Selection {
	sel := Selection{Files: []string{}, Profiles: []string{}, Services: []string{}}
	if len(running) > 0 {
		sel.Files = append(sel.Files, running...)
		return sel
	}
	env := readDotEnv(filepath.Join(dir, ".env"))
	if v := env["COMPOSE_FILE"]; v != "" {
		sep := env["COMPOSE_PATH_SEPARATOR"]
		if sep == "" {
			sep = string(os.PathListSeparator)
		}
		for _, f := range strings.Split(v, sep) {
			if f = strings.TrimSpace(f); f != "" {
				sel.Files = append(sel.Files, filepath.ToSlash(strings.TrimPrefix(f, "./")))
			}
		}
	}
	for _, p := range strings.Split(env["COMPOSE_PROFILES"], ",") {
		if p = strings.TrimSpace(p); p != "" {
			sel.Profiles = append(sel.Profiles, p)
		}
	}
	if len(sel.Files) > 0 {
		return sel
	}
	var base string
	for _, f := range files {
		if f.Kind == "base" && base == "" {
			base = f.Path
			sel.Files = append(sel.Files, f.Path)
		}
	}
	if base != "" {
		stem := strings.TrimSuffix(strings.TrimSuffix(base, ".yaml"), ".yml")
		for _, f := range files {
			if f.Kind == "override" && (f.Path == stem+".override.yaml" || f.Path == stem+".override.yml") {
				sel.Files = append(sel.Files, f.Path)
			}
		}
		return sel
	}
	var pick string
	for _, f := range files {
		if f.Kind != "override" {
			continue
		}
		if pick == "" {
			pick = f.Path
		}
		if l := strings.ToLower(f.Path); strings.Contains(l, "dev") || strings.Contains(l, "local") {
			pick = f.Path
			break
		}
	}
	if pick != "" {
		sel.Files = append(sel.Files, pick)
	}
	return sel
}

// readDotEnv reads KEY=value lines (quotes trimmed, comments skipped).
func readDotEnv(path string) map[string]string {
	m := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return m
}

// BaseArgs: `compose -f a -f b --profile p`.
func BaseArgs(sel Selection) []string {
	args := []string{"compose"}
	for _, f := range sel.Files {
		args = append(args, "-f", f)
	}
	for _, p := range sel.Profiles {
		args = append(args, "--profile", p)
	}
	return args
}

// UpArgs: `compose ... up -d [services]`.
func UpArgs(sel Selection) []string {
	return append(append(BaseArgs(sel), "up", "-d"), sel.Services...)
}

// StopArgs: `compose ... stop [services]` (none = all).
func StopArgs(sel Selection, services []string) []string {
	return append(append(BaseArgs(sel), "stop"), services...)
}

// RestartArgs: `compose ... restart [services]` (none = all).
func RestartArgs(sel Selection, services []string) []string {
	return append(append(BaseArgs(sel), "restart"), services...)
}

// LogsArgs: the last tail lines of a service, without colors or the container prefix.
func LogsArgs(sel Selection, service string, tail int) []string {
	return append(BaseArgs(sel), "logs", "--no-color", "--no-log-prefix", "--tail", strconv.Itoa(tail), service)
}

// CommandLine shows the docker command as the user would type it (arguments with spaces quoted).
func CommandLine(args []string) string {
	parts := []string{"docker"}
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\"'") {
			a = strconv.Quote(a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// ValidName: a name used as a command argument (service, branch, profile): not empty, no leading "-" (never a
// flag), no control characters, max 255.
func ValidName(s string) bool {
	if s == "" || len(s) > 255 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Docker runs docker in dir. COMPOSE_FILE / COMPOSE_PROFILES are removed, so the -f / --profile given are all that
// counts. The error is compose's own error line (its warnings skipped).
func Docker(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	cmd.Env = dockerEnv()
	bounded(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err == nil {
		return out.String(), nil
	}
	if ctx.Err() != nil {
		return out.String(), errors.New("docker took too long")
	}
	if msg := composeError(errb.String()); msg != "" {
		return out.String(), errors.New(msg)
	}
	return out.String(), err
}

// DockerOutput runs a docker action and returns stdout and stderr together (compose writes its progress to stderr).
func DockerOutput(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	cmd.Env = dockerEnv()
	bounded(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(out), errors.New("docker took too long")
	}
	return string(out), err
}

var msgRe = regexp.MustCompile(`level=(\w+) msg="((?:[^"\\]|\\.)*)"`)

// composeError: the last line of stderr that is not a warning; compose's `level=error msg="..."` gives its msg.
func composeError(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if m := msgRe.FindStringSubmatch(l); m != nil {
			if m[1] == "warning" || m[1] == "info" || m[1] == "debug" {
				continue
			}
			if s, err := strconv.Unquote(`"` + m[2] + `"`); err == nil {
				return s
			}
			return m[2]
		}
		return l
	}
	return ""
}

// ReadDaemon: is docker there, is its daemon up, is compose v2 there.
func ReadDaemon(ctx context.Context) DockerState {
	if _, err := exec.LookPath("docker"); err != nil {
		return DockerState{State: "missing"}
	}
	ver, err := Docker(ctx, "", InfoTimeout, "info", "--format", "{{.ServerVersion}}")
	if err != nil || strings.TrimSpace(ver) == "" {
		return DockerState{State: "down"}
	}
	if _, err := Docker(ctx, "", InfoTimeout, "compose", "version", "--short"); err != nil {
		return DockerState{State: "compose_v1", Version: strings.TrimSpace(ver)}
	}
	return DockerState{State: "running", Version: strings.TrimSpace(ver)}
}

// ComposeConfig reads the selection's project name, services (with the selection's profiles) and every compose
// profile name its files define.
func ComposeConfig(ctx context.Context, dir string, sel Selection) (project string, services []Service, profiles []string, err error) {
	out, err := Docker(ctx, dir, ReadTimeout, append(BaseArgs(Selection{Files: sel.Files, Profiles: sel.Profiles}), "config", "--format", "json")...)
	if err != nil {
		return "", nil, nil, err
	}
	project, services, err = ParseConfig([]byte(out))
	if err != nil {
		return "", nil, nil, err
	}
	files := ServiceFiles(dir, sel.Files)
	for i := range services {
		services[i].File = files[services[i].Name]
	}
	profiles = []string{}
	if out, err := Docker(ctx, dir, ReadTimeout, append(BaseArgs(Selection{Files: sel.Files}), "config", "--profiles")...); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				profiles = append(profiles, l)
			}
		}
	}
	return project, services, profiles, nil
}

// ParseConfig reads `docker compose config --format json`: the project name and the services by name.
func ParseConfig(out []byte) (string, []Service, error) {
	var cfg struct {
		Name     string `json:"name"`
		Services map[string]struct {
			Image    string   `json:"image"`
			Profiles []string `json:"profiles"`
			Ports    []struct {
				Published json.RawMessage `json:"published"`
			} `json:"ports"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		return "", nil, errors.New("could not read docker compose config: " + err.Error())
	}
	var svcs []Service
	for name, s := range cfg.Services {
		var ports []string
		for _, p := range s.Ports {
			if v := strings.Trim(string(p.Published), `"`); v != "" && v != "null" && v != "0" {
				ports = append(ports, v)
			}
		}
		prof := s.Profiles
		if prof == nil {
			prof = []string{}
		}
		svcs = append(svcs, Service{Name: name, Image: s.Image, Ports: strings.Join(ports, ", "), Profiles: prof})
	}
	sort.Slice(svcs, func(i, j int) bool { return svcs[i].Name < svcs[j].Name })
	return cfg.Name, svcs, nil
}

// ServiceFiles: service -> the first of the files that defines it, from a line scan of the top-level services: key.
func ServiceFiles(dir string, files []string) map[string]string {
	m := map[string]string{}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		in, indent := false, ""
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if line[0] != ' ' && line[0] != '\t' { // a top-level key
				in, indent = strings.HasPrefix(line, "services:"), ""
				continue
			}
			if !in {
				continue
			}
			lead := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			if indent == "" {
				indent = lead
			}
			if lead != indent {
				continue // deeper: a service's own keys
			}
			key, _, ok := strings.Cut(strings.TrimSpace(line), ":")
			if key = strings.Trim(key, `"'`); ok && key != "" {
				if _, seen := m[key]; !seen {
					m[key] = f
				}
			}
		}
	}
	return m
}

// ComposePS reads the containers of the compose project (stopped ones included) and when each started / stopped.
func ComposePS(ctx context.Context, dir, project string) ([]Service, error) {
	out, err := Docker(ctx, dir, ReadTimeout, "compose", "-p", project, "ps", "-a", "--format", "json")
	if err != nil {
		return nil, err
	}
	svcs, err := ParsePS([]byte(out))
	if err != nil || len(svcs) == 0 {
		return svcs, err
	}
	args := []string{"inspect", "--format", "{{.Name}}|{{.State.StartedAt}}|{{.State.FinishedAt}}"}
	for _, s := range svcs {
		args = append(args, s.Container)
	}
	if out, err := Docker(ctx, dir, ReadTimeout, args...); err == nil {
		applyTimes(svcs, out)
	}
	return svcs, nil
}

// ParsePS reads `docker compose ps --format json`: one JSON array (older compose) or one object per line.
func ParsePS(out []byte) ([]Service, error) {
	type pub struct {
		URL           string
		TargetPort    int
		PublishedPort int
		Protocol      string
	}
	type row struct {
		Name, Service, State, Status, Image string
		ExitCode                            int
		Publishers                          []pub
	}
	var rows []row
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return []Service{}, nil
	}
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return nil, errors.New("could not read docker compose ps: " + err.Error())
		}
	} else {
		for _, l := range bytes.Split(trimmed, []byte("\n")) {
			if l = bytes.TrimSpace(l); len(l) == 0 {
				continue
			}
			var r row
			if err := json.Unmarshal(l, &r); err != nil {
				return nil, errors.New("could not read docker compose ps: " + err.Error())
			}
			rows = append(rows, r)
		}
	}
	svcs := []Service{}
	for _, r := range rows {
		var ports []string
		var web []WebLink
		seen, seenWeb := map[int]bool{}, map[int]bool{}
		for _, p := range r.Publishers {
			if p.PublishedPort > 0 && !seen[p.PublishedPort] {
				seen[p.PublishedPort] = true
				ports = append(ports, strconv.Itoa(p.PublishedPort))
			}
			if w, ok := webLink(r.Image, p.URL, p.Protocol, p.TargetPort, p.PublishedPort); ok && !seenWeb[w.Port] {
				seenWeb[w.Port] = true // 0.0.0.0 and :: publish the same port twice
				web = append(web, w)
			}
		}
		svcs = append(svcs, Service{Name: r.Service, Container: r.Name, State: r.State, Status: r.Status, ExitCode: r.ExitCode,
			Image: r.Image, Ports: strings.Join(ports, ", "), Web: web, Profiles: []string{}})
	}
	return svcs, nil
}

// applyTimes reads `docker inspect` lines "/name|startedAt|finishedAt": a running service's Since is its start,
// a stopped one's its finish.
func applyTimes(svcs []Service, out string) {
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(l), "|")
		if len(f) != 3 {
			continue
		}
		name := strings.TrimPrefix(f[0], "/")
		for i := range svcs {
			if svcs[i].Container != name {
				continue
			}
			v := f[2]
			if svcs[i].State == "running" || svcs[i].State == "restarting" {
				v = f[1]
			}
			if t, err := time.Parse(time.RFC3339Nano, v); err == nil && t.Year() > 1 {
				svcs[i].Since = t
			}
		}
	}
}

// RunningFiles: the compose files (relative to dir) of a compose project whose files are all in dir; nil = none.
func RunningFiles(ctx context.Context, dir string) []string {
	out, err := Docker(ctx, dir, ReadTimeout, "compose", "ls", "-a", "--format", "json")
	if err != nil {
		return nil
	}
	return runningFiles(dir, []byte(out))
}

func runningFiles(dir string, out []byte) []string {
	var projects []struct {
		Name, Status, ConfigFiles string
	}
	if json.Unmarshal(out, &projects) != nil {
		return nil
	}
	dir = filepath.Clean(dir)
	for _, p := range projects {
		var rels []string
		for _, f := range strings.Split(p.ConfigFiles, ",") {
			rel, err := filepath.Rel(dir, filepath.Clean(filepath.FromSlash(strings.TrimSpace(f))))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				rels = nil
				break
			}
			rels = append(rels, filepath.ToSlash(rel))
		}
		if len(rels) > 0 {
			return rels
		}
	}
	return nil
}

// LastLine is the last non-empty line of a log.
func LastLine(logs string) string { return lastLine(logs) }

// Parts splits a selection the way it is started: the main compose project (the non-stack files, with the compose
// profiles and services; left out when it has no file) and one project per separate stack file. Reads, stops, logs
// and the agents' commands go part by part, as up does.
func Parts(dir string, sel Selection) []Selection {
	stack := map[string]bool{}
	for _, f := range FindComposeFiles(dir) {
		if f.Kind == "stack" {
			stack[f.Path] = true
		}
	}
	main := Selection{Profiles: sel.Profiles, Services: sel.Services}
	var stacks []Selection
	for _, f := range sel.Files {
		if stack[f] {
			stacks = append(stacks, Selection{Files: []string{f}})
		} else {
			main.Files = append(main.Files, f)
		}
	}
	if len(main.Files) == 0 {
		return stacks
	}
	return append([]Selection{main}, stacks...)
}

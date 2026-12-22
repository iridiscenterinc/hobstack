package devstate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// configMaxAge is a backstop: files a compose file pulls in (include, extends, env_file) are not watched, so an
// answer is read again after this long even when the watched files did not change.
const configMaxAge = 30 * time.Minute

// ConfigCache keeps ComposeConfig's answers (two `docker compose config` calls, the slow part of the Docker
// panel) until a file they depend on changes: the selection's compose files, every compose file of the folder
// and its .env. Errors are never kept. Safe for concurrent use.
type ConfigCache struct {
	mu   sync.Mutex
	m    map[string]configEntry
	read func(ctx context.Context, dir string, sel Selection) (string, []Service, []string, error) // ComposeConfig; tests swap it
}

type configEntry struct {
	stamp    string
	at       time.Time
	project  string
	services []Service
	profiles []string
}

func NewConfigCache() *ConfigCache {
	return &ConfigCache{m: map[string]configEntry{}, read: ComposeConfig}
}

// Get is ComposeConfig, answered from the cache while the files are unchanged. The returned slices are copies.
func (c *ConfigCache) Get(ctx context.Context, dir string, sel Selection) (string, []Service, []string, error) {
	key := dir + "\x00" + strings.Join(sel.Files, "\x01") + "\x00" + strings.Join(sel.Profiles, "\x01")
	stamp := configStamp(dir, sel.Files)
	c.mu.Lock()
	e, ok := c.m[key]
	c.mu.Unlock()
	if ok && e.stamp == stamp && time.Since(e.at) < configMaxAge {
		return e.project, append([]Service(nil), e.services...), append([]string(nil), e.profiles...), nil
	}
	project, services, profiles, err := c.read(ctx, dir, sel)
	if err != nil {
		c.mu.Lock()
		delete(c.m, key)
		c.mu.Unlock()
		return "", nil, nil, err
	}
	c.mu.Lock()
	c.m[key] = configEntry{stamp: stamp, at: time.Now(), project: project,
		services: append([]Service(nil), services...), profiles: append([]string(nil), profiles...)}
	c.mu.Unlock()
	return project, services, profiles, nil
}

// configStamp: size and modification time of every file the config depends on ("-" = missing), so any edit,
// a new override or a new .env gives another stamp.
func configStamp(dir string, files []string) string {
	paths := []string{filepath.Join(dir, ".env")}
	for _, f := range files {
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, f)
		}
		paths = append(paths, f)
	}
	for _, f := range FindComposeFiles(dir) {
		paths = append(paths, filepath.Join(dir, filepath.FromSlash(f.Path)))
	}
	var b strings.Builder
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%s:%d:%d;", p, st.Size(), st.ModTime().UnixNano())
		} else {
			fmt.Fprintf(&b, "%s:-;", p)
		}
	}
	return b.String()
}

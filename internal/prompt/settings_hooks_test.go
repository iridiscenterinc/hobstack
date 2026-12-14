package prompt

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSettingsHooks(t *testing.T) {
	var cfg struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout *int   `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	raw := Settings(nil, nil, nil, nil, nil, []HookCmd{
		{Event: "PostToolUse", Matcher: "Write|Edit", Command: "'/bin/hobstack' hook-run '/d/1.json'"},
		{Event: "Stop", Command: "x"},
	})
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	post := cfg.Hooks["PostToolUse"]
	if len(post) != 1 || post[0].Matcher != "Write|Edit" || len(post[0].Hooks) != 1 ||
		post[0].Hooks[0].Type != "command" || post[0].Hooks[0].Command != "'/bin/hobstack' hook-run '/d/1.json'" ||
		post[0].Hooks[0].Timeout != nil {
		t.Fatalf("PostToolUse = %+v", post)
	}
	if len(cfg.Hooks["Stop"]) != 1 {
		t.Fatalf("Stop = %+v", cfg.Hooks["Stop"])
	}
	if strings.Contains(Settings(nil, nil, nil, nil, nil, nil), `"hooks"`) {
		t.Fatal("hooks key present without hooks")
	}
}

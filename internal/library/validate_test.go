package library

import (
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// "team" is the application's MCP server: a Library server cannot carry its name.
func TestValidateReservedMCPName(t *testing.T) {
	in := mcp.LibraryInput{Kind: store.KindMCP, Name: "team", Description: "d", URL: "http://example.invalid/mcp"}
	if _, err := ValidateInput(in, true); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("err = %v", err)
	}
	in.Name = "team-db"
	if _, err := ValidateInput(in, true); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSecretsRules(t *testing.T) {
	for _, n := range []string{"PATH", "HOME", "SHELL", "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "BASH_ENV", "ENV", "IFS", "PS4"} {
		if ValidSecretName(n) {
			t.Errorf("%s accepted", n)
		}
		in := mcp.LibraryInput{Kind: store.KindSkill, Name: "sk", Description: "d", Files: []string{"SKILL.md"}, Secrets: []string{n}}
		if _, err := ValidateInput(in, false); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("%s: %v", n, err)
		}
	}
	if !ValidSecretName("META_TOKEN") {
		t.Fatal("META_TOKEN refused")
	}
	// mcp remote: every secret is an HTTP header, with the name the server asks for (AUTH_TOKEN = Authorization: Bearer)
	remote := mcp.LibraryInput{Kind: store.KindMCP, Name: "rem", Description: "d", URL: "https://x.example/mcp"}
	for _, secrets := range [][]string{nil, {"AUTH_TOKEN"}, {"Authorization"}, {"AUTHORIZATION"}, {"x-api-key", "X-Org"}, {"CONTEXT7_API_KEY"}} {
		remote.Secrets = secrets
		if _, err := ValidateInput(remote, false); err != nil {
			t.Fatalf("%v: %v", secrets, err)
		}
	}
	for _, secrets := range [][]string{{"Authorization: Bearer"}, {"X Key"}, {""}, {"Host"}, {"content-length"}, {"Mcp-Session-Id"},
		{"X-Key", "x-key"}, {"AUTH_TOKEN", "authorization"}} {
		remote.Secrets = secrets
		if _, err := ValidateInput(remote, false); err == nil || !strings.Contains(err.Error(), "header") {
			t.Fatalf("%v: %v", secrets, err)
		}
	}
	// a local server's secrets stay environment variables
	local := mcp.LibraryInput{Kind: store.KindMCP, Name: "loc", Description: "d", Command: "npx", Secrets: []string{"X-Api-Key"}}
	if _, err := ValidateInput(local, true); err == nil {
		t.Fatal("a header name was accepted for a local server")
	}
	// a tool with secrets cannot have a "run" entry
	tool := mcp.LibraryInput{Kind: store.KindTool, Name: "tl", Description: "d", Files: []string{"run"}, Entry: "run", Secrets: []string{"META_TOKEN"}}
	if _, err := ValidateInput(tool, false); err == nil || !strings.Contains(err.Error(), `"run"`) {
		t.Fatalf("%v", err)
	}
	tool.Secrets = nil
	if _, err := ValidateInput(tool, false); err != nil {
		t.Fatal(err)
	}
}

// The header values go out exactly as written: HobStack adds "Bearer" only for AUTH_TOKEN.
func TestRemoteHeaders(t *testing.T) {
	it := store.LibraryItem{Transport: "remote", URL: "https://x.example/mcp", Secrets: []string{"Authorization", "x-api-key"}}
	got := mcpServer(it, "", map[string]string{"Authorization": "raw-key", "x-api-key": " k1\n", "old": "no"})["headers"].(map[string]string)
	if len(got) != 2 || got["Authorization"] != "raw-key" || got["x-api-key"] != "k1" {
		t.Fatalf("%v", got)
	}
	it.Secrets = []string{"AUTH_TOKEN"}
	got = mcpServer(it, "", map[string]string{"AUTH_TOKEN": "tok"})["headers"].(map[string]string)
	if len(got) != 1 || got["Authorization"] != "Bearer tok" {
		t.Fatalf("%v", got)
	}
}

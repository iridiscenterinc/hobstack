package runner

import (
	"slices"
	"testing"
)

func TestCleanEnv(t *testing.T) {
	in := []string{"PATH=/bin", "ANTHROPIC_API_KEY=k", "CLAUDE_CODE_OAUTH_TOKEN=t", "ANTHROPIC_BASE_URL=http://gw",
		"ANTHROPIC_AUTH_TOKEN=a", "CLAUDE_CODE_USE_BEDROCK=1", "CLAUDE_CODE_USE_VERTEX=1", "HOME=/h", "ANTHROPIC_MODEL=x"}
	got := cleanEnv(in)
	want := []string{"PATH=/bin", "HOME=/h", "ANTHROPIC_MODEL=x"}
	if !slices.Equal(got, want) {
		t.Fatalf("cleanEnv = %v", got)
	}
}

func TestProcEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "inherited")
	if procEnv(nil, nil) != nil {
		t.Fatal("without its own env the process inherits everything (nil)")
	}
	env := procEnv([]string{"CLAUDE_CODE_OAUTH_TOKEN=work"}, nil)
	if slices.Contains(env, "ANTHROPIC_API_KEY=inherited") || !slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=work") {
		t.Fatalf("procEnv = %v", env)
	}
}

func TestProcEnvHookEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "inherited")
	hook := []string{"HOBSTACK_PROJECT=3"}
	// Default account: the whole environment is inherited, plus the hook variables
	env := procEnv(nil, hook)
	if !slices.Contains(env, "HOBSTACK_PROJECT=3") || !slices.Contains(env, "ANTHROPIC_API_KEY=inherited") {
		t.Fatalf("Default: env lacks the hook variable or lost the inherited ones (%d entries)", len(env))
	}
	// own account: the account variables are still stripped, the hook ones stay
	env = procEnv([]string{"CLAUDE_CODE_OAUTH_TOKEN=work"}, hook)
	if slices.Contains(env, "ANTHROPIC_API_KEY=inherited") || !slices.Contains(env, "HOBSTACK_PROJECT=3") ||
		!slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=work") {
		t.Fatalf("account: env = %d entries", len(env))
	}
}

func TestIsAuthError(t *testing.T) {
	yes := []string{
		`API Error: 401 {"type":"error","error":{"type":"authentication_error","message":"OAuth token has expired."}}`,
		"Not logged in · Please run /login",
		"Invalid API key · Fix external API key",
		"OAuth token revoked",
		"Failed to authenticate. API Error: 401 OAuth access token is invalid.", // claude 2.1.295, wrong token
		"Failed to authenticate.",
	}
	no := []string{"", "Reached maximum budget ($1)", "the folder Client does not exist", "fix T-401 first", "claude exited without a result"}
	for _, m := range yes {
		if !IsAuthError(m) {
			t.Errorf("should have been recognized: %q", m)
		}
	}
	for _, m := range no {
		if IsAuthError(m) {
			t.Errorf("not an authentication error: %q", m)
		}
	}
}

// account errors: what claude writes when the account cannot run (texts from real runs)
func TestIsAccountError(t *testing.T) {
	yes := []string{
		"You've hit your 5-hour limit · resets 7pm (Europe/Bucharest)",
		"You've hit your weekly limit · resets Nov 23 at 9am (Europe/Bucharest)",
		"Claude Code can't use your Claude subscription, usually because a payment is past due · Pay or renew at https://claude.ai",
		"API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)",
		"Not logged in · Please run /login", // auth errors count too
	}
	for _, m := range yes {
		if !IsAccountError(m) {
			t.Errorf("should have been recognized: %q", m)
		}
	}
	for _, m := range []string{"", "signal: segmentation fault", "stopped", "claude exited without a result"} {
		if IsAccountError(m) {
			t.Errorf("not an account error: %q", m)
		}
	}
}

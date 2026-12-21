package runner

import (
	"os"
	"slices"
	"strings"
)

// authVars pick the account (or provider) claude runs with. A run with its own account
// (Spec.Env) does not inherit them from the shell that started hobstack: an inherited API key or
// gateway would win over the account's token, and the work would end up on another account.
var authVars = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX"}

// cleanEnv removes authVars from the environment (on Windows the names are case-insensitive).
func cleanEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if slices.ContainsFunc(authVars, func(v string) bool { return strings.EqualFold(v, k) }) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// procEnv: the claude process's environment. Without its own env (Default) it inherits everything (nil);
// with its own env it removes the inherited account variables and adds the given ones.
// hook (the HOBSTACK_* variables for project hooks) is only appended, never strips anything:
// with extra empty the process still inherits the full environment plus hook.
func procEnv(extra, hook []string) []string {
	var env []string
	if len(extra) > 0 {
		env = append(cleanEnv(os.Environ()), extra...)
	} else if len(hook) > 0 {
		env = os.Environ()
	} else {
		return nil
	}
	return append(env, hook...)
}

// authMarkers: fragments of claude's authentication errors (expired or
// revoked token, logged out, invalid key). Compared case-insensitively.
var authMarkers = []string{"authentication_error", "failed to authenticate", "invalid api key", "oauth token",
	"not logged in", "/login", "api error: 401"}

// accountMarkers: what claude writes when the account cannot run at all (usage limits, billing, no network);
// taken from real failed runs.
var accountMarkers = []string{"can't use your claude subscription", "can't reach the api server"}

// IsAccountError says whether a run failed because of the account (limits, billing, network or authentication),
// not because of the work.
func IsAccountError(msg string) bool {
	if IsLimitError(msg) { // 5-hour, session and weekly limits
		return true
	}
	m := strings.ToLower(msg)
	for _, s := range accountMarkers {
		if strings.Contains(m, s) {
			return true
		}
	}
	return IsAuthError(msg)
}

// IsAuthError says whether a run's error comes from authentication.
func IsAuthError(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range authMarkers {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

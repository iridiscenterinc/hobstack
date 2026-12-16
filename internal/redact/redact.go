// Package redact hides what must not leave the machine (a bug report, the assistant's model): the home folder
// (it carries the user's name) becomes ~, and tokens / keys become <hidden>.
package redact

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// the tokens in HobStack's own MCP URLs (/mcp/<token>, /mcp-proxy/<secret>/...)
	mcpTokenRe = regexp.MustCompile(`(/mcp(?:-proxy)?/)[A-Za-z0-9_-]{12,}`)
	// Anthropic keys and OAuth tokens (sk-ant-...)
	anthropicKeyRe = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`)
	// "Bearer <token>" and key=value pairs with a secret-looking key
	bearerRe = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	secretKV = regexp.MustCompile(`(?i)((?:token|secret|password|api[_-]?key)["']?\s*[=:]\s*["']?)[^\s"'&,]{4,}`)
)

// Line redacts one line of text; home is the user's home folder ("" = not replaced).
func Line(line, home string) string {
	if home != "" {
		line = strings.ReplaceAll(line, home, "~")
		if alt := filepath.ToSlash(home); alt != home {
			line = strings.ReplaceAll(line, alt, "~")
		}
	}
	line = mcpTokenRe.ReplaceAllString(line, "${1}<hidden>")
	line = anthropicKeyRe.ReplaceAllString(line, "<hidden>")
	line = bearerRe.ReplaceAllString(line, "${1}<hidden>")
	line = secretKV.ReplaceAllString(line, "${1}<hidden>")
	return line
}

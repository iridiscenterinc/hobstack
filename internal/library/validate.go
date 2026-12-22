package library

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

var (
	secretNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
	headerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	needsAllowed = []string{"network", "write", "browser", "shell"}
)

// reservedEnv: variables that change how a process starts; a secret with such a name could hijack the tool.
var reservedEnv = []string{"PATH", "HOME", "SHELL", "LD_PRELOAD", "LD_LIBRARY_PATH", "BASH_ENV", "ENV", "IFS", "PS4"}

// ValidSecretName: a secret's name looks like META_TOKEN (becomes an environment variable), without reserved names.
func ValidSecretName(s string) bool {
	return secretNameRe.MatchString(s) && !slices.Contains(reservedEnv, s) && !strings.HasPrefix(s, "DYLD_")
}

// AuthTokenSecret is the shortcut secret of a remote MCP server: its value goes out as "Authorization: Bearer <value>".
// Every other secret of a remote server is the header with that name, with the value exactly as the user wrote it.
const AuthTokenSecret = "AUTH_TOKEN"

// reservedHeaders: set by the HTTP / MCP client itself; a static value would break the connection.
var reservedHeaders = []string{"host", "content-length", "content-type", "accept", "connection", "transfer-encoding",
	"upgrade", "te", "trailer", "mcp-session-id", "mcp-protocol-version"}

// ValidHeaderName: the name of an HTTP header a remote MCP server may ask for (any case), without the reserved ones.
func ValidHeaderName(s string) bool {
	return headerNameRe.MatchString(s) && !slices.Contains(reservedHeaders, strings.ToLower(s))
}

// checkHeaders checks a remote server's secrets: header names, each one once (HTTP header names ignore case).
func checkHeaders(names []string) error {
	seen := map[string]bool{}
	for _, n := range names {
		if !headerNameRe.MatchString(n) {
			return fmt.Errorf("secrets: %q is not a header name; write only the name, e.g. Authorization or X-Api-Key (the value is set separately)", n)
		}
		if !ValidHeaderName(n) {
			return fmt.Errorf("secrets: the header %q is set by the connection itself; it cannot be changed", n)
		}
		key := strings.ToLower(n)
		if n == AuthTokenSecret {
			key = "authorization"
		}
		if seen[key] {
			return fmt.Errorf("secrets: the header %q is there twice (%s is sent as Authorization)", n, AuthTokenSecret)
		}
		seen[key] = true
	}
	return nil
}

// ValidateInput checks everything that needs no disk, for the agents' proposals and for the user-made items.
// Returns the cleaned fields. byUser: a local MCP server may lack files (e.g. `npx -y package`).
func ValidateInput(in mcp.LibraryInput, byUser bool) (mcp.LibraryInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Entry = strings.TrimSpace(in.Entry)
	in.Command = strings.TrimSpace(in.Command)
	in.URL = strings.TrimSpace(in.URL)
	if in.Kind != store.KindTool && in.Kind != store.KindSkill && in.Kind != store.KindMCP {
		return in, errors.New("kind: tool, skill or mcp")
	}
	if !safeName.MatchString(in.Name) {
		return in, errors.New("name: lowercase letters, digits and dashes, 2-40 characters, starting with a letter (e.g. pdf-offer)")
	}
	// "team" is the application's MCP server; a Library server with the same name would override it
	if in.Kind == store.KindMCP && in.Name == "team" {
		return in, errors.New(`name: "team" is reserved for the app's own MCP server`)
	}
	if n := len([]rune(in.Description)); n < 1 || n > 300 {
		return in, errors.New("description: 1-300 characters")
	}
	for _, n := range in.Needs {
		if !slices.Contains(needsAllowed, n) {
			return in, fmt.Errorf("needs: %q is not one of %s", n, strings.Join(needsAllowed, ", "))
		}
	}
	remote := in.Kind == store.KindMCP && in.URL != ""
	if remote {
		if err := checkHeaders(in.Secrets); err != nil {
			return in, err
		}
	}
	for _, s := range in.Secrets {
		if remote {
			break // headers, checked above; the rest are environment variables
		}
		if !secretNameRe.MatchString(s) {
			return in, fmt.Errorf("secrets: %q must look like META_TOKEN (capital letters, digits, underscores)", s)
		}
		if !ValidSecretName(s) {
			return in, fmt.Errorf("secrets: %q is reserved (it changes how processes start); pick another name", s)
		}
	}
	switch in.Kind {
	case store.KindSkill:
		if !slices.Contains(in.Files, "SKILL.md") {
			return in, errors.New("a skill needs SKILL.md in files")
		}
	case store.KindTool:
		if in.Entry == "" || !slices.Contains(in.Files, in.Entry) {
			return in, errors.New("a tool needs entry: one of the files, the one to run")
		}
		// the wrapper with secrets is written in bin/<name>/run and would overwrite the file
		if len(in.Secrets) > 0 && filepath.Clean(in.Entry) == "run" {
			return in, errors.New(`entry: "run" is reserved for tools with secrets; rename the file`)
		}
	case store.KindMCP:
		if remote {
			u, err := url.Parse(in.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return in, errors.New("url: a full http(s) address")
			}
			if in.Command != "" {
				return in, errors.New("an mcp is either remote (url) or local (command), not both")
			}
		} else if in.Command == "" {
			return in, errors.New("an mcp needs command (local) or url (remote)")
		}
	}
	// remote mcp: the files are optional (nothing to start locally); otherwise at least one
	if !remote && len(in.Files) == 0 && !(byUser && in.Kind == store.KindMCP) {
		return in, errors.New("files: at least one file")
	}
	return in, nil
}

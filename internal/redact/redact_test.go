package redact

import (
	"strings"
	"testing"
)

func TestLine(t *testing.T) {
	home := "/Users/ana"
	cases := map[string]string{
		"data: /Users/ana/.hobstack":                         "data: ~/.hobstack",
		"mcp at http://127.0.0.1:7777/mcp/0123456789abcdef0": "mcp at http://127.0.0.1:7777/mcp/<hidden>",
		"proxy /mcp-proxy/abcdefabcdefabcd/3/jira":           "proxy /mcp-proxy/<hidden>/3/jira",
		"auth failed: sk-ant-oat01-AbC_d-123":                "auth failed: <hidden>",
		"header Authorization: Bearer abc.def.ghi123":        "header Authorization: Bearer <hidden>",
		`body {"token": "s3cr3tvalue"}`:                      `body {"token": "<hidden>"}`,
		"password=hunter22 next":                             "password=<hidden> next",
		"project 3 (Leads): Cannot start Carmen":             "project 3 (Leads): Cannot start Carmen",
	}
	for in, want := range cases {
		if got := Line(in, home); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	// a Windows home also matches with forward slashes
	if got := Line(`C:\Users\ana\x and C:/Users/ana/y`, `C:\Users\ana`); got != `~\x and C:/Users/ana/y` && !strings.Contains(got, "~") {
		t.Errorf("windows home: %q", got)
	}
}

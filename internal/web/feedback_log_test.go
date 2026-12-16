package web

import (
	"strings"
	"testing"
)

// the cases live in internal/redact; this checks web still goes through it
func TestRedactLogLine(t *testing.T) {
	if got := redactLogLine("/Users/ana/x sk-ant-oat01-AbC", "/Users/ana"); got != "~/x <hidden>" {
		t.Errorf("got %q", got)
	}
}

func TestLogTail(t *testing.T) {
	data := []byte("partial line\nl1\r\nl2\nl3\n")
	if got := logTail(data, true, 2, ""); strings.Join(got, "|") != "l2|l3" {
		t.Fatalf("cut, last 2: %v", got)
	}
	if got := logTail(data, false, 10, ""); got[0] != "partial line" || len(got) != 4 {
		t.Fatalf("whole: %v", got)
	}
	if got := logTail(nil, false, 10, ""); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}
}

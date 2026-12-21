package models

import (
	"strings"
	"testing"
)

func TestValid(t *testing.T) {
	for _, id := range []string{"opus", "sonnet", "haiku", "fable", "claude-opus-4-8", "claude-sonnet-5-5", "claude-haiku-4-5", "claude-fable-5-1"} {
		if !Valid(id) {
			t.Errorf("%q should be valid", id)
		}
	}
	for _, id := range []string{"", "gpt-5", "claude-opus-5-5-20260401", "Opus"} {
		if Valid(id) {
			t.Errorf("%q should not be valid", id)
		}
	}
}

func TestListShape(t *testing.T) {
	seen := map[string]bool{}
	aliases := 0
	for _, m := range All {
		if m.ID == "" || m.Label == "" || (m.Group != GroupLatest && m.Group != GroupPinned) {
			t.Fatalf("incomplete model: %+v", m)
		}
		if seen[m.ID] {
			t.Fatalf("duplicate model: %s", m.ID)
		}
		seen[m.ID] = true
		if m.Group == GroupLatest {
			aliases++
		}
	}
	if aliases != 4 {
		t.Fatalf("want 4 aliases (opus, sonnet, haiku, fable), got %d", aliases)
	}
}

// Each group lists the most capable model first and the lightest last.
func TestAllMostCapableFirst(t *testing.T) {
	rank := map[string]int{"fable": 0, "opus": 1, "sonnet": 2, "haiku": 3}
	family := func(m Model) string {
		for f := range rank {
			if m.ID == f || strings.HasPrefix(m.ID, "claude-"+f+"-") {
				return f
			}
		}
		t.Fatalf("unknown family: %s", m.ID)
		return ""
	}
	last := map[string]int{}
	for _, m := range All {
		r := rank[family(m)]
		if prev, ok := last[m.Group]; ok && r < prev {
			t.Fatalf("%s comes after a lighter model in %s", m.ID, m.Group)
		}
		last[m.Group] = r
	}
}

package mcp

import (
	"strings"
	"testing"
)

func toolNames(c Caller) []string {
	var out []string
	for _, t := range toolsFor(c) {
		out = append(out, t.Name)
	}
	return out
}

func TestBrainstormToolsByKind(t *testing.T) {
	cases := []struct {
		c    Caller
		want string
	}{
		{Caller{BrainstormCardID: 1, BrainstormKind: "answer", IsLead: true}, "brainstorm_answer"},
		{Caller{BrainstormCardID: 1, BrainstormKind: "reaction"}, "brainstorm_react"},
		{Caller{BrainstormCardID: 1, BrainstormKind: "verdict"}, "brainstorm_verdict"},
		{Caller{BrainstormCardID: 1, BrainstormKind: "signoff"}, "brainstorm_signoff"},
		// the old kinds and an unset kind answer
		{Caller{BrainstormCardID: 1, BrainstormKind: "idea"}, "brainstorm_answer"},
		{Caller{BrainstormCardID: 1}, "brainstorm_answer"},
		{Caller{ModerationID: 2}, "brainstorm_moderate"},
		// the moderator wins over a card
		{Caller{ModerationID: 2, BrainstormCardID: 1, BrainstormKind: "answer"}, "brainstorm_moderate"},
	}
	for _, tc := range cases {
		if got := toolNames(tc.c); len(got) != 1 || got[0] != tc.want {
			t.Errorf("%+v: tools = %v, want [%s]", tc.c, got, tc.want)
		}
	}
	// nobody has brainstorm_reply, and the debate tools are not for team agents
	callers := []Caller{{AgentID: 1, IsLead: true, CanAddAgents: true}, {AgentID: 2, TaskID: 3, HasParent: true},
		{BrainstormCardID: 1, BrainstormKind: "answer"}, {ModerationID: 1}, {AssistantRunID: "a"}}
	for _, c := range callers {
		if allowed(c, "brainstorm_reply") {
			t.Errorf("%+v has brainstorm_reply", c)
		}
	}
	if allowed(Caller{AgentID: 1, IsLead: true}, "brainstorm_answer") || allowed(Caller{BrainstormCardID: 1, BrainstormKind: "answer"}, "brainstorm_moderate") {
		t.Error("a debate tool leaked")
	}
}

func TestBrainstormArgsParsed(t *testing.T) {
	calls := []struct{ who, body, want string }{
		{"brainstorm", `{"name":"brainstorm_answer","arguments":{"stance":"for it","title":"T","summary":"S","basis":"b","fragments":[{"label":"L1","text":"X1"},{"label":"L2","text":"X2"}]}}`,
			`brainstorm_answer|5|{Stance:for it Title:T Summary:S Basis:b Fragments:[{Label:L1 Text:X1} {Label:L2 Text:X2}]}`},
		{"bs-react", `{"name":"brainstorm_react","arguments":{"stance":"s","items":[{"to":"Vera","tone":"dispute","text":"no"}]}}`,
			`brainstorm_react|6|{Stance:s Items:[{To:Vera Tone:dispute Text:no}]}`},
		{"bs-signoff", `{"name":"brainstorm_signoff","arguments":{"status":"reserve","note":"n","task":{"title":"Do it","description":"d"}}}`,
			`brainstorm_signoff|8|reserve|n|Do it`},
		{"bs-verdict", `{"name":"brainstorm_verdict","arguments":{"headline":"H","decisions":[{"text":"D","sources":["Rook","you"]}],"excluded":[{"agent":"Vera","text":"x","why":"y"}],"tasks":[{"owner":"Rook","title":"T","description":"d"}]}}`,
			`brainstorm_verdict|7|{Headline:H Decisions:[{Text:D Sources:[Rook you]}] Excluded:[{Agent:Vera Text:x Why:y}] Tasks:[{Owner:Rook Title:T Description:d}]}`},
		{"moderator", `{"name":"brainstorm_moderate","arguments":{"headline":"H","points":[{"text":"p","kind":"disputed","agents":["Rook"]}],"dispute":{"question":"Q?","options":[{"agent":"Rook","title":"A","text":"a"},{"agent":"Vera","title":"B","text":"b"}]},"prompts":["more?"]}}`,
			`brainstorm_moderate|9|{Headline:H Points:[{Text:p Kind:disputed Agents:[Rook]}] Dispute:<nil> Prompts:[more?]}|{Question:Q? Options:[{Agent:Rook Title:A Text:a} {Agent:Vera Title:B Text:b}]}`},
	}
	for _, tc := range calls {
		fb, ts := setup(t)
		_, resp := rpc(t, ts, tc.who, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+tc.body+`}`)
		if text, isErr := toolText(t, resp); isErr {
			t.Fatalf("%s: %s", tc.who, text)
		}
		if len(fb.calls) != 1 || !strings.HasPrefix(fb.calls[0], tc.want) {
			t.Errorf("%s: calls = %v, want prefix %s", tc.who, fb.calls, tc.want)
		}
	}
}

func TestBrainstormModerateDispute(t *testing.T) {
	in, err := argModerate(map[string]any{"headline": "H", "points": []any{},
		"dispute": map[string]any{"question": "Q?", "options": []any{
			map[string]any{"agent": "A", "title": "x"}, map[string]any{"agent": "B", "title": "y"}}}})
	if err != nil || in.Dispute == nil || len(in.Dispute.Options) != 2 || in.Dispute.Options[1].Agent != "B" {
		t.Fatalf("%+v %v", in, err)
	}
}

func TestBrainstormArgsRejected(t *testing.T) {
	cases := []struct {
		name string
		call func() error
		want []string // every one of these is in the one error
	}{
		{"fragments a string", func() error {
			_, err := argBrainstormAnswer(map[string]any{"stance": "s", "title": "t", "summary": "s", "fragments": "one, two"})
			return err
		}, []string{"fragments must be an array of objects"}},
		{"fragment without label and a bad stance", func() error {
			_, err := argBrainstormAnswer(map[string]any{"stance": 4.0, "title": "t", "summary": "s",
				"fragments": []any{map[string]any{"text": "x"}, "plain"}})
			return err
		}, []string{"stance must be a string", "fragments[1].label is required", "fragments[2] must be an object"}},
		{"too many fragments", func() error {
			f := make([]any, 9)
			for i := range f {
				f[i] = map[string]any{"label": "l", "text": "t"}
			}
			_, err := argBrainstormAnswer(map[string]any{"stance": "s", "title": "t", "summary": "s", "fragments": f})
			return err
		}, []string{"fragments needs 1-8 items, got 9"}},
		{"react tone and count", func() error {
			_, err := argBrainstormReact(map[string]any{"stance": "s", "items": []any{
				map[string]any{"to": "A", "tone": "angry", "text": "x"}, map[string]any{"to": "B", "tone": "agree"}, "x", map[string]any{}}})
			return err
		}, []string{"items needs 1-3 items, got 4", "items[1].tone must be one of agree, partial, dispute", "items[2].text is required", "items[3] must be an object"}},
		{"signoff status and task shape", func() error {
			_, err := argBrainstormSignoff(map[string]any{"status": "maybe", "task": "do it"})
			return err
		}, []string{"status must be one of agree, reserve", "task must be an object"}},
		{"verdict lists", func() error {
			_, err := argBrainstormVerdict(map[string]any{"headline": "H", "decisions": "all", "excluded": []any{"x"}, "tasks": "t"})
			return err
		}, []string{"decisions must be an array of objects", "excluded[1] must be an object", "tasks must be an array of objects"}},
		{"verdict sources shape", func() error {
			_, err := argBrainstormVerdict(map[string]any{"headline": "H", "decisions": []any{map[string]any{"text": "d", "sources": "Rook"}}})
			return err
		}, []string{"decisions[1].sources must be an array of strings"}},
		{"moderate points kind, dispute options, prompts", func() error {
			_, err := argModerate(map[string]any{"headline": "H",
				"points":  []any{map[string]any{"text": "p", "kind": "weird"}},
				"dispute": map[string]any{"question": "Q", "options": []any{map[string]any{"agent": "A", "title": "x"}}},
				"prompts": []any{"a", "b", "c", "d"}})
			return err
		}, []string{"points[1].kind must be one of common, single, disputed", "dispute.options needs 2-4 items, got 1", "prompts has 4 items, at most 3"}},
		{"moderate missing points", func() error {
			_, err := argModerate(map[string]any{"headline": "H"})
			return err
		}, []string{"points is required"}},
		{"moderate point without agents", func() error {
			_, err := argModerate(map[string]any{"headline": "H", "points": []any{map[string]any{"text": "p", "kind": "common"}}})
			return err
		}, []string{"points[1].agents is required"}},
		{"verdict without sources and why", func() error {
			_, err := argBrainstormVerdict(map[string]any{"headline": "H",
				"decisions": []any{map[string]any{"text": "d"}},
				"excluded":  []any{map[string]any{"agent": "A", "text": "x"}}})
			return err
		}, []string{"decisions[1].sources is required", "excluded[1].why is required"}},
		{"reserve without a note", func() error {
			_, err := argBrainstormSignoff(map[string]any{"status": "reserve", "note": "  ", "task": map[string]any{}})
			return err
		}, []string{"note is required with reserve", "task.title is required"}},
	}
	for _, tc := range cases {
		err := tc.call()
		if err == nil {
			t.Errorf("%s: no error", tc.name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q missing from %q", tc.name, w, err)
			}
		}
	}
}

// through the server: a refused call is a tool error and never reaches the backend
func TestBrainstormRefusedBeforeBackend(t *testing.T) {
	fb, ts := setup(t)
	_, resp := rpc(t, ts, "brainstorm", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"brainstorm_answer","arguments":{"stance":"s","title":"t","summary":"s","fragments":"nope"}}}`)
	text, isErr := toolText(t, resp)
	if !isErr || !strings.Contains(text, "fragments must be an array of objects") || len(fb.calls) != 0 {
		t.Fatalf("%v %q %v", isErr, text, fb.calls)
	}
}

func TestBrainstormEmptyListsAllowed(t *testing.T) {
	if _, err := argModerate(map[string]any{"headline": "H", "points": []any{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := argModerate(map[string]any{"headline": "H", "points": []any{map[string]any{"text": "p", "kind": "single", "agents": []any{}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := argBrainstormVerdict(map[string]any{"headline": "H", "decisions": []any{map[string]any{"text": "d", "sources": []any{}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := argBrainstormSignoff(map[string]any{"status": "agree"}); err != nil {
		t.Fatal(err)
	}
}

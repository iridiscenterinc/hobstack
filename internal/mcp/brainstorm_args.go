package mcp

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The inputs of the brainstorm debate tools (spec: Brainstorm as a debate, "MCP tools"). The parsers below check the
// shapes (a list is a list, an item is an object, strings are strings, counts, enums); the team checks lengths and
// resolves names. Every problem comes back in one error, so the agent fixes the call once.

// FragmentInput is one selectable piece of an answer.
type FragmentInput struct{ Label, Text string }

// BrainstormAnswerInput are the arguments of brainstorm_answer.
type BrainstormAnswerInput struct {
	Stance, Title, Summary, Basis string
	Fragments                     []FragmentInput
}

// ReactItem is one reaction to another participant.
type ReactItem struct{ To, Tone, Text string }

// BrainstormReactInput are the arguments of brainstorm_react.
type BrainstormReactInput struct {
	Stance string
	Items  []ReactItem
}

// TaskProposal is the task a sign-off may propose.
type TaskProposal struct{ Title, Description string }

// BrainstormSignoffInput are the arguments of brainstorm_signoff.
type BrainstormSignoffInput struct {
	Status, Note string
	Task         *TaskProposal
}

// VerdictDecisionIn is one decision of the verdict, with the participants it comes from.
type VerdictDecisionIn struct {
	Text    string
	Sources []string
}

// ExcludedIn is something left out of the verdict, and why.
type ExcludedIn struct{ Agent, Text, Why string }

// VerdictTaskIn is a task the verdict proposes.
type VerdictTaskIn struct{ Owner, Title, Description string }

// BrainstormVerdictInput are the arguments of brainstorm_verdict.
type BrainstormVerdictInput struct {
	Headline  string
	Decisions []VerdictDecisionIn
	Excluded  []ExcludedIn
	Tasks     []VerdictTaskIn
}

// PointIn is one point of the moderator's reading.
type PointIn struct {
	Text, Kind string
	Agents     []string
}

// OptionIn is one side of a dispute.
type OptionIn struct{ Agent, Title, Text string }

// DisputeIn is the question the user decides.
type DisputeIn struct {
	Question string
	Options  []OptionIn
}

// ModerateInput are the arguments of brainstorm_moderate (the moderator run only).
type ModerateInput struct {
	Headline string
	Points   []PointIn
	Dispute  *DisputeIn
	Prompts  []string
}

// problems collects what is wrong with a call.
type problems []string

func (p *problems) add(format string, a ...any) { *p = append(*p, fmt.Sprintf(format, a...)) }

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return errors.New(strings.Join(p, "; "))
}

// text reads a string field: missing / null = ""; any other type is a problem.
func (p *problems) text(obj map[string]any, path, key string) string {
	switch v := obj[key].(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		p.add("%s%s must be a string", path, key)
		return ""
	}
}

// required reads a string field that must not be empty.
func (p *problems) required(obj map[string]any, path, key string) string {
	v, present := obj[key]
	s := p.text(obj, path, key)
	if _, isStr := v.(string); (!present || v == nil || isStr) && strings.TrimSpace(s) == "" {
		p.add("%s%s is required", path, key)
	}
	return s
}

// present reports a required key that is missing or null (an empty list is fine).
func (p *problems) present(obj map[string]any, path, key string) {
	if v, ok := obj[key]; !ok || v == nil {
		p.add("%s%s is required (an empty list is allowed)", path, key)
	}
}

// strings reads a list of strings: missing / null = empty.
func (p *problems) strings(obj map[string]any, path, key string, max int) []string {
	v, ok := obj[key]
	if !ok || v == nil {
		return nil
	}
	raw, ok := v.([]any)
	if !ok {
		p.add(`%s%s must be an array of strings, like ["a"]`, path, key)
		return nil
	}
	if len(raw) > max {
		p.add("%s%s has %d items, at most %d", path, key, len(raw), max)
	}
	var out []string
	for i, it := range raw {
		s, ok := it.(string)
		if !ok {
			p.add("%s%s[%d] must be a string", path, key, i+1)
			continue
		}
		out = append(out, s)
	}
	return out
}

// objects reads a list of objects with min..max items. The caller reads each item's fields.
func (p *problems) objects(obj map[string]any, path, key string, min, max int, fields string) []map[string]any {
	v, ok := obj[key]
	if !ok || v == nil {
		if min > 0 {
			p.add("%s%s is required: %d-%d items %s", path, key, min, max, fields)
		}
		return nil
	}
	raw, ok := v.([]any)
	if !ok {
		p.add("%s%s must be an array of objects %s", path, key, fields)
		return nil
	}
	if len(raw) < min || len(raw) > max {
		p.add("%s%s needs %d-%d items, got %d", path, key, min, max, len(raw))
	}
	var out []map[string]any
	for i, it := range raw {
		o, ok := it.(map[string]any)
		if !ok {
			p.add("%s%s[%d] must be an object %s", path, key, i+1, fields)
			continue
		}
		out = append(out, o)
	}
	return out
}

// object reads an optional object: missing / null = nil.
func (p *problems) object(obj map[string]any, path, key, fields string) map[string]any {
	v, ok := obj[key]
	if !ok || v == nil {
		return nil
	}
	o, ok := v.(map[string]any)
	if !ok {
		p.add("%s%s must be an object %s", path, key, fields)
	}
	return o
}

// enum checks a value against the allowed ones (an empty value is reported by required).
func (p *problems) enum(path, key, value string, allowed ...string) {
	if value == "" {
		return
	}
	for _, a := range allowed {
		if value == a {
			return
		}
	}
	p.add("%s%s must be one of %s", path, key, strings.Join(allowed, ", "))
}

// unknown reports the fields a tool does not have.
func (p *problems) unknown(obj map[string]any, path string, known ...string) {
	var extra []string
	for k := range obj {
		ok := false
		for _, n := range known {
			ok = ok || k == n
		}
		if !ok {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		p.add("%s%s is not a known field (only %s)", path, k, strings.Join(known, ", "))
	}
}

func argBrainstormAnswer(args map[string]any) (BrainstormAnswerInput, error) {
	var p problems
	var in BrainstormAnswerInput
	p.unknown(args, "", "stance", "title", "summary", "fragments", "basis")
	in.Stance = p.required(args, "", "stance")
	in.Title = p.required(args, "", "title")
	in.Summary = p.required(args, "", "summary")
	in.Basis = p.text(args, "", "basis")
	for i, f := range p.objects(args, "", "fragments", 1, 8, "{label, text}") {
		path := fmt.Sprintf("fragments[%d].", i+1)
		in.Fragments = append(in.Fragments, FragmentInput{Label: p.required(f, path, "label"), Text: p.required(f, path, "text")})
	}
	return in, p.err()
}

func argBrainstormReact(args map[string]any) (BrainstormReactInput, error) {
	var p problems
	var in BrainstormReactInput
	p.unknown(args, "", "stance", "items")
	in.Stance = p.required(args, "", "stance")
	for i, it := range p.objects(args, "", "items", 1, 3, "{to, tone, text}") {
		path := fmt.Sprintf("items[%d].", i+1)
		r := ReactItem{To: p.required(it, path, "to"), Tone: p.required(it, path, "tone"), Text: p.required(it, path, "text")}
		p.enum(path, "tone", r.Tone, "agree", "partial", "dispute")
		in.Items = append(in.Items, r)
	}
	return in, p.err()
}

func argBrainstormSignoff(args map[string]any) (BrainstormSignoffInput, error) {
	var p problems
	var in BrainstormSignoffInput
	p.unknown(args, "", "status", "note", "task")
	in.Status = p.required(args, "", "status")
	p.enum("", "status", in.Status, "agree", "reserve")
	in.Note = p.text(args, "", "note")
	if in.Status == "reserve" && strings.TrimSpace(in.Note) == "" {
		p.add("note is required with reserve")
	}
	if t := p.object(args, "", "task", "{title, description}"); t != nil {
		p.unknown(t, "task.", "title", "description")
		in.Task = &TaskProposal{Title: p.required(t, "task.", "title"), Description: p.text(t, "task.", "description")}
	}
	return in, p.err()
}

func argBrainstormVerdict(args map[string]any) (BrainstormVerdictInput, error) {
	var p problems
	var in BrainstormVerdictInput
	p.unknown(args, "", "headline", "decisions", "excluded", "tasks")
	in.Headline = p.required(args, "", "headline")
	for i, d := range p.objects(args, "", "decisions", 1, 10, "{text, sources}") {
		path := fmt.Sprintf("decisions[%d].", i+1)
		p.present(d, path, "sources")
		in.Decisions = append(in.Decisions, VerdictDecisionIn{Text: p.required(d, path, "text"), Sources: p.strings(d, path, "sources", 20)})
	}
	for i, e := range p.objects(args, "", "excluded", 0, 10, "{agent, text, why}") {
		path := fmt.Sprintf("excluded[%d].", i+1)
		in.Excluded = append(in.Excluded, ExcludedIn{Agent: p.required(e, path, "agent"), Text: p.required(e, path, "text"), Why: p.required(e, path, "why")})
	}
	for i, t := range p.objects(args, "", "tasks", 0, 8, "{owner, title, description}") {
		path := fmt.Sprintf("tasks[%d].", i+1)
		in.Tasks = append(in.Tasks, VerdictTaskIn{Owner: p.required(t, path, "owner"), Title: p.required(t, path, "title"), Description: p.text(t, path, "description")})
	}
	return in, p.err()
}

func argModerate(args map[string]any) (ModerateInput, error) {
	var p problems
	var in ModerateInput
	p.unknown(args, "", "headline", "points", "dispute", "prompts")
	in.Headline = p.required(args, "", "headline")
	p.present(args, "", "points")
	for i, pt := range p.objects(args, "", "points", 0, 15, "{text, kind, agents}") {
		path := fmt.Sprintf("points[%d].", i+1)
		p.present(pt, path, "agents")
		x := PointIn{Text: p.required(pt, path, "text"), Kind: p.required(pt, path, "kind"), Agents: p.strings(pt, path, "agents", 20)}
		p.enum(path, "kind", x.Kind, "common", "single", "disputed")
		in.Points = append(in.Points, x)
	}
	if d := p.object(args, "", "dispute", "{question, options}"); d != nil {
		p.unknown(d, "dispute.", "question", "options")
		dis := &DisputeIn{Question: p.required(d, "dispute.", "question")}
		for i, o := range p.objects(d, "dispute.", "options", 2, 4, "{agent, title, text}") {
			path := fmt.Sprintf("dispute.options[%d].", i+1)
			dis.Options = append(dis.Options, OptionIn{Agent: p.required(o, path, "agent"), Title: p.required(o, path, "title"), Text: p.text(o, path, "text")})
		}
		in.Dispute = dis
	}
	in.Prompts = p.strings(args, "", "prompts", 3)
	return in, p.err()
}

package logs

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func agyFixture(id string) string {
	return filepath.Join("..", "..", "testdata", "logs", "agy", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
}

// The Antigravity CLI reader on the synthetic fixtures: priced responses (a compaction included), calls paired with
// their results by order, exit codes from the result text, the sub-agent's conversation id, an unknown step kind
// counted and skipped; LinkAgy joins the sub-agent to its parent.
func TestParseAgy(t *testing.T) {
	p := parse(t, ParseAgy, agyFixture("7a9e0000-0000-4000-8000-00000000a001"))
	if p.Thread.Tool != "agy" || p.Thread.ThreadID != "7a9e0000-0000-4000-8000-00000000a001" || len(p.Steps) != 10 {
		t.Fatalf("thread: %+v steps %d", p.Thread, len(p.Steps))
	}
	var compacted []int
	for _, s := range p.Steps {
		if s.AfterCompaction {
			compacted = append(compacted, s.Seq)
		}
	}
	if !slices.Equal(compacted, []int{9}) {
		t.Errorf("responses after a compaction: %v", compacted)
	}
	if s := p.Steps[1]; s.Uncached != 500 || s.Cached != 12301 || s.Output != 400 || s.Model.S != "gemini-4-neon-high" {
		t.Errorf("step: %+v", s)
	}
	var names, failed []string
	for _, c := range p.Calls {
		names = append(names, c.Kind+":"+c.Name.S)
		failed = append(failed, map[Tri]string{TriNone: "?", TriFalse: "ok", TriTrue: "fail"}[c.Failed])
	}
	if strings.Join(names, ",") != "read:read_file,exec:run_command,exec:run_command,exec:run_command,read:read_file,agent:invoke_subagent,edit:edit_file" ||
		strings.Join(failed, ",") != "ok,fail,fail,ok,ok,ok,ok" {
		t.Errorf("calls: %v %v", names, failed)
	}
	if len(p.Turns) != 2 || p.Turns[0].Text != "Fix the failing parser test in /workspace/trail-planner and keep the API as it is." || p.Thread.TypedPrompts != 2 { // privacy-ok: made-up path
		t.Errorf("turns: %+v", p.Turns)
	}
	if strings.Join(p.Children, ",") != "7a9e0000-0000-4000-8000-00000000a002" || p.Stats.Unknown["agy:NEW_STEP_KIND"] != 1 {
		t.Errorf("children %v, unknown %v", p.Children, p.Stats.Unknown)
	}
	c := parse(t, ParseAgy, agyFixture("7a9e0000-0000-4000-8000-00000000a002"))
	LinkAgy([]*File{p, c})
	if c.Thread.Source.S != "subagent" || c.Thread.SessionID.S != p.Thread.ThreadID || c.Thread.ParentID.S != p.Thread.ThreadID || c.Turns[0].Kind == "human" {
		t.Errorf("sub-agent not linked: %+v %+v", c.Thread, c.Turns)
	}
	if p.Thread.Source.S != "user" {
		t.Errorf("parent: %+v", p.Thread)
	}
}

// Broken or odd lines never stop the reader: a line that is not JSON, not an object, or without a type.
func TestParseAgyOddLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "transcript_full.jsonl")
	writeFile(t, p, []byte(`not json
[1,2]
{"source":"MODEL"}
{"type":"GENERIC","content":"orphan result"}
{"type":"PLANNER_RESPONSE","tool_calls":"x","input_tokens":"7"}
`))
	if st := parse(t, ParseAgy, p).Stats; st.Broken != 1 || st.NotObject != 1 || st.Unknown["agy:(no type)"] != 1 {
		t.Errorf("stats: %+v", st)
	}
}

// The transcript records no workspace: the folder most commands ran in stands for it (the first on a tie), else the one
// holding the edited files, else the read ones. agy's own files name no project, in the standard folder as in one of
// Orca's agy homes.
func TestAgyCwd(t *testing.T) {
	ran := func(d string) Call { return Call{Cwd: Some(d), HasCwd: d != ""} }
	read := func(p string) Call { return Call{Kind: "read", Path: Some(p)} }
	edit := func(p string) Call { return Call{Kind: "edit", Path: Some(p)} }
	own := edit("/srv/u/Library/Application Support/orca/agy-sessions/0123456789abcdef0123456789abcdef/brain/c1/plan.md")
	for name, c := range map[string]struct {
		calls []Call
		want  string
	}{
		"most commands":            {[]Call{ran("/w/a"), ran("/w/b"), ran("/w/b"), ran("")}, "/w/b"},
		"a tie":                    {[]Call{ran("/w/a"), ran("/w/b")}, "/w/a"},
		"edited files":             {[]Call{read("/w/x/README.md"), edit("/w/p/a/b.go"), edit("/w/p/c/d.go"), edit("/u/.gemini/x/plan.md")}, "/w/p"},
		"read files":               {[]Call{read("/w/p/a/b.go"), read("/w/p/c.go")}, "/w/p"},
		"only the root in common":  {[]Call{edit("/w/a.go"), edit("/v/b.go")}, ""},
		"none":                     {nil, ""},
		"only agy's own file":      {[]Call{own}, ""},
		"with a project file":      {[]Call{own, edit("/srv/u/w/proj/a.go")}, "/srv/u/w/proj"},
		"a folder no agy home has": {[]Call{edit("/srv/u/w/orca/agy-sessions/src/a.go")}, "/srv/u/w/orca/agy-sessions/src"},
	} {
		if got := agyCwd(c.calls); got.S != c.want || got.OK != (c.want != "") {
			t.Errorf("%s: %+v, want %q", name, got, c.want)
		}
	}
}

// A user message as the turn keeps it: marker lines for a setting change and an invoked skill (both wordings seen),
// then the request; a slash command is kind "slash"; the local time and item boilerplate are left out.
func TestAgyTurn(t *testing.T) {
	for _, c := range []struct{ content, text, kind string }{
		{"<USER_REQUEST>\nplan the login flow\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-10-14T11:05:40+09:00.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nThe user changed setting `Agent Mode` from Fast to Planning. No need to comment on this change if the user doesn't ask about it.\n</USER_SETTINGS_CHANGE>",
			"[setting change] The user changed setting `Agent Mode` from Fast to Planning.\nplan the login flow", "human"},
		{"<USER_REQUEST>\n/commit-helper commit it\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/commit-helper is a [Slash Command]:\n<SKILL>The user requested you read and use the \"commit-helper\" skill. The path to the skill file is:\n/w/SKILL.md</SKILL>\n</ADDITIONAL_METADATA>",
			"[skill] commit-helper\n/commit-helper commit it", "slash"},
		{"<USER_REQUEST>x</USER_REQUEST><SKILL>The user has explicitly invoked the (essay-kit) skill. You must follow it.</SKILL>", "[skill] essay-kit\nx", "human"},
		{"<USER_SETTINGS_CHANGE>\nThe user changed setting `Model Selection` from A to B.\n</USER_SETTINGS_CHANGE>", "", "human"}, // no request, no turn
	} {
		if text, kind := AgyTurn(c.content); text != c.text || kind != c.kind {
			t.Errorf("%q %s, want %q %s", text, kind, c.text, c.kind)
		}
	}
}

// A value among the calls that is no call takes no result: each result still goes to its own call.
func TestAgyCallsThatAreNoObjects(t *testing.T) {
	f := agyOf(t, `{"type":"PLANNER_RESPONSE","tool_calls":[null,{"name":"run_command","args":{}},"x",{"name":"read_file","args":{}}]}`,
		`{"type":"GENERIC","content":"Command exited with code 1."}`, `{"type":"GENERIC","content":"text"}`)
	if len(f.Calls) != 2 || f.Calls[0].Failed != TriTrue || f.Calls[1].Failed != TriFalse {
		t.Errorf("%+v", f.Calls)
	}
}

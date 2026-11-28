package logs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func agyFixture(id string) string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", "testdata", "logs", "agy", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
}

// The Antigravity CLI reader on the synthetic fixtures: priced responses (a compaction included), calls paired with
// their results by order, exit codes from the result text, the sub-agent's conversation id, an unknown step kind
// counted and skipped; LinkAgy joins the sub-agent to its parent.
func TestParseAgy(t *testing.T) {
	p, err := ParseAgy(agyFixture("7a9e0000-0000-4000-8000-00000000a001"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Thread.Tool != "agy" || p.Thread.ThreadID != "7a9e0000-0000-4000-8000-00000000a001" || len(p.Steps) != 10 || p.Thread.NCompactions != 1 {
		t.Fatalf("thread: %+v steps %d", p.Thread, len(p.Steps))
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
	c, err := ParseAgy(agyFixture("7a9e0000-0000-4000-8000-00000000a002"))
	if err != nil {
		t.Fatal(err)
	}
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
	p := filepath.Join(t.TempDir(), "x", ".system_generated", "logs", "transcript_full.jsonl")
	writeFile(t, p, []byte("not json\n[1,2]\n{\"source\":\"MODEL\"}\n{\"type\":\"GENERIC\",\"content\":\"orphan result\"}\n{\"type\":\"PLANNER_RESPONSE\",\"tool_calls\":\"x\",\"input_tokens\":\"7\"}\n"))
	f, err := ParseAgy(p)
	if err != nil || f == nil {
		t.Fatalf("%v %v", f, err)
	}
	if f.Stats.Broken != 1 || f.Stats.NotObject != 1 || f.Stats.Unknown["agy:(no type)"] != 1 {
		t.Errorf("stats: %+v", f.Stats)
	}
}

// The transcript records no workspace: the folder most commands ran in stands for it (first on a tie, none
// without commands).
func TestAgyCwd(t *testing.T) {
	c := func(d string) Call { return Call{Cwd: Some(d), HasCwd: d != ""} }
	if got := agyCwd([]Call{c("/w/a"), c("/w/b"), c("/w/b"), c("")}); got.S != "/w/b" {
		t.Errorf("mode: %+v", got)
	}
	if got := agyCwd([]Call{c("/w/a"), c("/w/b")}); got.S != "/w/a" {
		t.Errorf("tie: %+v", got)
	}
	f := func(kind, p string) Call { return Call{Kind: kind, Path: Some(p)} }
	if got := agyCwd([]Call{f("read", "/w/x/README.md"), f("edit", "/w/p/a/b.go"), f("edit", "/w/p/c/d.go"), f("edit", "/u/.gemini/x/plan.md")}); got.S != "/w/p" {
		t.Errorf("edited files: %+v", got)
	}
	if got := agyCwd([]Call{f("read", "/w/p/a/b.go"), f("read", "/w/p/c.go")}); got.S != "/w/p" {
		t.Errorf("read files: %+v", got)
	}
	if got := agyCwd([]Call{f("edit", "/w/a.go"), f("edit", "/v/b.go")}); got.OK {
		t.Errorf("root: %+v", got)
	}
	if got := agyCwd(nil); got.OK {
		t.Errorf("none: %+v", got)
	}
}

// A user message as the turn keeps it: marker lines for a setting change and an invoked skill (both wordings seen),
// then the request; a slash command is kind "slash"; the local time and item boilerplate are left out.
func TestAgyTurn(t *testing.T) {
	text, kind := AgyTurn("<USER_REQUEST>\nplan the login flow\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-10-14T11:05:40+09:00.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nThe user changed setting `Agent Mode` from Fast to Planning. No need to comment on this change if the user doesn't ask about it.\n</USER_SETTINGS_CHANGE>")
	if text != "[setting change] The user changed setting `Agent Mode` from Fast to Planning.\nplan the login flow" || kind != "human" {
		t.Errorf("setting: %q %s", text, kind)
	}
	text, kind = AgyTurn("<USER_REQUEST>\n/commit-helper commit it\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/commit-helper is a [Slash Command]:\n<SKILL>The user requested you read and use the \"commit-helper\" skill. The path to the skill file is:\n/w/SKILL.md</SKILL>\n</ADDITIONAL_METADATA>")
	if text != "[skill] commit-helper\n/commit-helper commit it" || kind != "slash" {
		t.Errorf("skill: %q %s", text, kind)
	}
	if text, _ = AgyTurn("<USER_REQUEST>x</USER_REQUEST><SKILL>The user has explicitly invoked the (essay-kit) skill. You must follow it.</SKILL>"); text != "[skill] essay-kit\nx" {
		t.Errorf("skill, other wording: %q", text)
	}
	if text, _ = AgyTurn("<USER_SETTINGS_CHANGE>\nThe user changed setting `Model Selection` from A to B.\n</USER_SETTINGS_CHANGE>"); text != "" {
		t.Errorf("no request: %q", text)
	}
}

// The judge folder sign reads the conversation database's write-ahead log too: just after a run the workspace may
// be only there. ParseAgyWith takes the folder as an argument (no shared state).
func TestAgyJudgeFolderInWAL(t *testing.T) {
	base := t.TempDir()
	conv := "7a9e0000-0000-4000-8000-00000000c001"
	d := filepath.Join(base, "brain", conv, ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	_ = os.MkdirAll(filepath.Join(base, "conversations"), 0o755)
	p := filepath.Join(d, "transcript_full.jsonl")
	_ = os.WriteFile(p, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T00:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`+"\n"), 0o644)
	judge := filepath.Join(base, "judge-agy")
	_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db"), []byte("SQLite format 3\x00 nothing yet"), 0o644)
	f, err := ParseAgyWith(p, judge)
	if err != nil || f.JudgeFolder {
		t.Fatalf("no workspace yet: %v %v", err, f.JudgeFolder)
	}
	_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db-wal"), []byte("… file://"+filepath.ToSlash(judge)+" …"), 0o644)
	if f, _ := ParseAgyWith(p, judge); !f.JudgeFolder {
		t.Error("workspace only in the -wal: not caught")
	}
	if f, _ := ParseAgyWith(p, ""); f.JudgeFolder {
		t.Error("no judge folder given: caught anyway")
	}
}

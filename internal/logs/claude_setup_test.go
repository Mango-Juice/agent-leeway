package logs

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The setup records are undocumented. The records here copy the shapes seen in real logs (Claude Code 2.1.3xx,
// Codex 0.171): numbers, names and paths are made up.

func claudeListing(names []string, content string) string {
	return attachment(`{"type":"skill_listing","isInitial":true,"names":` + js(names) + `,"content":` + js(content) + `}`)
}

// Each listed skill keeps the characters its entry takes (a description may run over several lines).
func TestClaudeSkillListing(t *testing.T) {
	names := []string{"svg-icons", "pdf-forms", "plug:deploy"}
	content := "Skills:\n- svg-icons: Make icons\n  and small logos\n- pdf-forms\n- plug:deploy: Ship it: carefully"
	later := attachment(`{"type":"skill_listing","isInitial":false,"names":["late-one"],"content":"- late-one"}`) // names only what was added
	s := claudeOf(t, claudeListing(names, content), later).Setup
	if s == nil || s.Skills != 3 || strings.Join(s.Bare, ",") != "pdf-forms" || s.ListLen != len(content) {
		t.Fatalf("%+v", s)
	}
	if want := []SkillLine{
		{Name: "svg-icons", Chars: len("- svg-icons: Make icons\n  and small logos\n")},
		{Name: "pdf-forms", Chars: len("- pdf-forms\n")},
		{Name: "plug:deploy", Chars: len("- plug:deploy: Ship it: carefully"), Source: "plug"},
	}; !slices.Equal(s.Listed, want) {
		t.Errorf("%+v, want %+v", s.Listed, want)
	}
	// a listing shaped differently (a name with no line of its own, one that is no string) is not used: unknown
	for _, odd := range []string{claudeListing([]string{"a", "b"}, "Skills:\n a, b"),
		attachment(`{"type":"skill_listing","isInitial":true,"names":["svg-icons",7,"pdf-forms"],"content":"- svg-icons: Make icons\n- pdf-forms"}`)} {
		if s := claudeOf(t, odd).Setup; s != nil {
			t.Errorf("%s: %+v", odd, s)
		}
	}
	// a sub-agent's listing is its parent's
	if f := parse(t, ParseClaude, logOf(t, "s1/subagents/agent-1.jsonl", "timestamp", claudeListing(names, content))); f.Setup != nil {
		t.Errorf("sub-agent: %+v", f.Setup)
	}
}

// Instruction files: CLAUDE.md only; a later attachment replaces a file.
func TestClaudeInstructionFiles(t *testing.T) {
	file := func(path, content string) string {
		return `{"path":"` + path + `","content":` + js(content) + `}`
	}
	s := claudeOf(t,
		attachment(`{"type":"instructions","files":[`+file("/srv/u/.claude/CLAUDE.md", strings.Repeat("x\n", 40))+`,`+
			file("/w/CLAUDE.md", strings.Repeat("y\n", 236))+`,`+file("/srv/u/.claude/projects/x/memory/MEMORY.md", strings.Repeat("z\n", 900))+`]}`),
		attachment(`{"type":"instructions","changed":true,"files":[`+file("/w/CLAUDE.md", strings.Repeat("y\n", 180)+"last")+`]}`)).Setup
	if s == nil || len(s.Instr) != 2 || s.Instr[0].Lines != 40 || s.Instr[1].Lines != 181 {
		t.Errorf("%+v", s)
	}
}

// A skill counts as used when the agent calls it (also in a sub-agent's file, and with {"command": ...} for the name)
// or the user types it, with or without its plugin prefix as logged: in any text block, in a meta record (Claude
// desktop) and in a scheduled prompt. Built-in commands are counted under their own names and match no skill.
func TestClaudeSkillUses(t *testing.T) {
	blocks := `{"type":"user","message":{"content":[{"type":"text","text":"<ide_opened_file>The user opened notes.md</ide_opened_file>"},` +
		`{"type":"text","text":"<command-message>alpha</command-message>\n<command-name>/alpha</command-name>"}]}}`
	for name, c := range map[string]struct{ record, want string }{
		"typed":              {user("<command-message>pdf-forms</command-message>\n<command-name>/pdf-forms</command-name>\n<command-args>fill it</command-args>"), "pdf-forms"},
		"name only":          {user("<command-name>/plug:deploy</command-name>"), "plug:deploy"},
		"no slash":           {user("<command-name>workflow-x</command-name>"), "workflow-x"},
		"built in":           {user("<command-name>/model</command-name>"), "model"},
		"words come first":   {user("please run <command-name>/svg-icons</command-name>"), ""},
		"Claude desktop":     {user("<command-message>flow-writer</command-message>\n<command-name>flow-writer</command-name>\n<skill-format>true</skill-format>", `,"isMeta":true`), "flow-writer"},
		"scheduled":          {user("<command-message>pdf-forms</command-message>\n<command-name>/pdf-forms</command-name>", from("scheduled")), "pdf-forms"},
		"a later text block": {blocks, "alpha"},
		"called":             {uses("t", "Skill", `{"skill":"gif-maker"}`), "gif-maker"},
		"called by command":  {uses("t", "Skill", `{"command":"beta"}`), "beta"},
		"called with words":  {uses("t", "Skill", `{"skill":"notes  the March ones"}`), "notes"},
	} {
		for _, file := range []string{"s.jsonl", filepath.Join("s", "subagents", "agent-1.jsonl")} {
			s := parse(t, ParseClaude, logOf(t, file, "timestamp", c.record)).Setup
			if c.want == "" && s != nil || c.want != "" && (s == nil || len(s.SkillUses) != 1 || s.SkillUses[c.want] != 1) {
				t.Errorf("%s in %s: %+v, want %q", name, file, s, c.want)
			}
		}
	}
}

func TestRelPath(t *testing.T) {
	for _, c := range [][3]string{
		{"/srv/u/trail/CLAUDE.md", "/srv/u/trail", "CLAUDE.md"},
		{"/srv/u/trail/web/CLAUDE.md", "/srv/u/trail", "web/CLAUDE.md"},
		{"/srv/u/.claude/CLAUDE.md", "/srv/u/trail", "~/.claude/CLAUDE.md"},
		{"/etc/claude/CLAUDE.md", "/srv/u/x", "claude/CLAUDE.md"},
	} {
		if got := RelPath(c[0], c[1], "/srv/u"); got != c[2] {
			t.Errorf("%s: %s", c[0], got)
		}
	}
}

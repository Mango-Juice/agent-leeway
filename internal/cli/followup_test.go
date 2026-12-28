package cli

import (
	"strings"
	"testing"
)

// The command printed to run again quotes every argument a shell would read as more than text: a project name with
// $(...) is not run when the command is pasted, in a POSIX shell or in PowerShell (where a comma also splits).
func TestFollowUpQuotesArguments(t *testing.T) {
	for _, c := range []struct{ in, posix, ps string }{
		{"30d", "30d", "30d"},
		{"claude=opus,codex=gpt-6.2-astra", "claude=opus,codex=gpt-6.2-astra", "'claude=opus,codex=gpt-6.2-astra'"},
		{"$(touch pwned)", "'$(touch pwned)'", "'$(touch pwned)'"},
		{"`id`", "'`id`'", "'`id`'"},
		{"a;b|c&d", "'a;b|c&d'", "'a;b|c&d'"},
		{"*", "'*'", "'*'"},
		{"my project", "'my project'", "'my project'"},
		{"it's", `'it'\''s'`, "'it''s'"},
		{"~/x", "'~/x'", "'~/x'"},
		{"C:/Users/Bob\u2019s/x", "'C:/Users/Bob\u2019s/x'", "'C:/Users/Bob\u2019\u2019s/x'"},
		{"\u2018a\u201Ab\u201B", "'\u2018a\u201Ab\u201B'", "'\u2018\u2018a\u201A\u201Ab\u201B\u201B'"},
	} {
		if got := argQuote(c.in, "darwin"); got != c.posix {
			t.Errorf("POSIX %q: %s, want %s", c.in, got, c.posix)
		}
		if got := argQuote(c.in, "windows"); got != c.ps {
			t.Errorf("PowerShell %q: %s, want %s", c.in, got, c.ps)
		}
	}
	o := &driftOpts{setFlags: [][2]string{{"project", "$(touch pwned)"}, {"since", "30d"}, {"yes", ""}, {"recheck", ""}}}
	got := followUp(o, "codex=gpt-6.2-sol")
	if !strings.Contains(got, "--project '$(touch pwned)' --since 30d --recheck --model codex=gpt-6.2-sol") || strings.Contains(got, "--yes") {
		t.Errorf("follow-up: %s", got)
	}
	o.setFlags = append(o.setFlags, [2]string{"group-only", ""}, [2]string{"model", "claude=opus"}, [2]string{"rubric", "/x/my rules.md"})
	o.model = "claude=opus"
	if got := recheckCmd(o); got != "agent-leeway drift --dry-run --project '$(touch pwned)' --since 30d --rubric '/x/my rules.md' --model claude=opus --recheck" {
		t.Errorf("the command that judges again: %s", got)
	}
	if got := followUp(o, ""); strings.Contains(got, "--model") {
		t.Errorf("no model to name: %s", got)
	}
}

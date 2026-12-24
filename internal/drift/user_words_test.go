package drift

import (
	"strings"
	"testing"
)

// The lines the transcript adds under a request (a setting change, the attachments) are shown to the judge but are not
// the user's words: a quote of them is not verified as such.
func TestAddedLinesAreNotTheUsersWords(t *testing.T) {
	const setting = "The user changed setting `Agent Mode` from Fast to Planning."
	agy := agyCall("run_command", `{}`)
	agy[0] = strings.Replace(agy[0], `</USER_REQUEST>`, `</USER_REQUEST>\n<USER_SETTINGS_CHANGE>\n`+setting+`\n</USER_SETTINGS_CHANGE>`, 1)
	codex := codexCall("exec", "ls")
	codex[2] = strings.Replace(codex[2], "Fix the typo in notes.md.", `# Files mentioned by the user:\n\n## plan.pdf: /w/plan.pdf\n\n## My request for Codex:\nFix the typo in notes.md.`, 1)
	for _, c := range []struct {
		tool, added string
		lines       []string
	}{{"agy", "[setting change] " + setting, agy}, {"codex", "(attachments: ", codex}} {
		S := renderLog(t, c.tool, c.lines...)
		if !strings.Contains(S.Text, "\n"+c.added) {
			t.Fatalf("%s: the transcript does not have the added line:\n%s", c.tool, S.Text)
		}
		if got := S.Locs["U1"]; got != "Fix the typo in notes.md." {
			t.Errorf("%s: U1 is %q", c.tool, got)
		}
	}
}

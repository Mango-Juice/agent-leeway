package drift

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// The judge sees only the machine block and the settings rows (BuildSystem), never Parts A prose or C. Edits to
// the human parts change the whole-file version id but must not change the judged text that was validated.
// currentJudgedTextSHA256 pins the judged text in use: rubric v2.2 with Task (TaskRevision t4), checked as
// docs/validation.md §1.12 says.
const currentJudgedTextSHA256 = "37ad81869ca02d18e111c744d4637ef86641064469fc36f7b70a45e3e9710451"

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestBundledRubricJudgedTextIsTheCheckedOne(t *testing.T) {
	rb := loadRubric(t, "")
	if got := sha(BuildSystem(rb.Body, rb.Settings)); got != currentJudgedTextSHA256 {
		t.Fatalf("the judged text in use changed (sha256 %s, pinned %s); give it a new TaskRevision or rubric version and re-check before shipping.", got, currentJudgedTextSHA256)
	}
	if !strings.HasPrefix(rb.Version, "v2.2-") || !strings.HasSuffix(rb.Version, "+"+TaskRevision) {
		t.Errorf("version %s does not name the rubric and the task revision", rb.Version)
	}
}

// The settings belong to the user: a new version of the rules keeps their names and defaults, and with them the
// settings part of a run id (settingsHash).
func TestSettingsAreThoseOfTheValidatedRubric(t *testing.T) {
	val := loadRubric(t, validatedRubricPath())
	cur := loadRubric(t, "")
	if settingsHash(val.Settings) != settingsHash(cur.Settings) {
		t.Error("the bundled settings differ from those of v2.1")
	}
}

// What the instruction asks for and what the program reads are the same fields and values.
func TestTaskNamesTheFieldsRead(t *testing.T) {
	for _, want := range []string{`"corrected_at": [`, `"size_reason": "` + strings.Join(SizeReasons, "|") + `"`,
		`"size": "` + strings.Join(Sizes, "|") + `"`, `"resolution": "` + strings.Join(Resolutions, "|") + `"`,
		`"rule": "` + strings.Join(Rules, "|") + `"`, `"cause": "` + strings.Join(Causes, "|") + `"`} {
		if !strings.Contains(Task, want) {
			t.Errorf("the instruction lacks %s", want)
		}
	}
	if strings.Contains(Task, "escalated") || strings.Contains(Task, "one sentence in English") {
		t.Error("the instruction still asks for what t4 dropped")
	}
	rb := loadRubric(t, "")
	for _, r := range SizeReasons {
		if !strings.Contains(rb.Body, "`"+r+"`") {
			t.Errorf("the rubric does not explain size_reason %s", r)
		}
	}
}

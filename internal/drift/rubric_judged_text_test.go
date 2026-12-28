package drift

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
)

// The judge sees only the machine block and the settings rows (BuildSystem), never Parts A prose or C. Edits to
// the human parts change the whole-file version id but must not change the judged text that was validated.
// validatedJudgedTextSHA256 pins rubric v2.1 as it was validated, v2.1-b636272b (testdata/rubric-v2.1-b636272b.md) and
// v2.1-3fbcc065 (the first validation run), with the frozen TaskV21: the parity tests judge it.
const validatedJudgedTextSHA256 = "053d3bed9ad4f3f7d1298859456c1bd212e980b91c9cf07e63f83db97cf00abe"

// currentJudgedTextSHA256 pins the judged text in use: rubric v2.2 with Task (TaskRevision t4), checked as
// docs/validation.md §1.12 says.
const currentJudgedTextSHA256 = "37ad81869ca02d18e111c744d4637ef86641064469fc36f7b70a45e3e9710451"

var validatedRubricIDs = []string{"v2.1-3fbcc065", "v2.1-b636272b"}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestBundledRubricJudgedTextIsTheCheckedOne(t *testing.T) {
	rb, err := LoadRubric("")
	if err != nil {
		t.Fatal(err)
	}
	if got := sha(BuildSystem(rb.Body, rb.Settings)); got != currentJudgedTextSHA256 {
		t.Fatalf("the judged text in use changed (sha256 %s, pinned %s); give it a new TaskRevision or rubric version and re-check before shipping.", got, currentJudgedTextSHA256)
	}
	if !strings.HasPrefix(rb.Version, "v2.2-") || !strings.HasSuffix(rb.Version, "+"+TaskRevision) {
		t.Errorf("version %s does not name the rubric and the task revision", rb.Version)
	}
}

func TestParityUsesTheFrozenText(t *testing.T) {
	legacy(t)
	rb, err := LoadRubric(validatedRubricPath())
	if err != nil {
		t.Fatal(err)
	}
	if sha(BuildSystem(rb.Body, rb.Settings)) != validatedJudgedTextSHA256 || rb.Version != "v2.1-b636272b" {
		t.Fatalf("parity mode must judge the validated text (%v) with the plain version id, not %s", validatedRubricIDs, rb.Version)
	}
}

// The settings belong to the user: a new version of the rules keeps their names and defaults, and with them the
// settings part of a run id (settingsHash).
func TestSettingsAreThoseOfTheValidatedRubric(t *testing.T) {
	val, err := LoadRubric(validatedRubricPath())
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := LoadRubric("")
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
	rb, _ := LoadRubric("")
	for _, r := range SizeReasons {
		if !strings.Contains(rb.Body, "`"+r+"`") {
			t.Errorf("the rubric does not explain size_reason %s", r)
		}
	}
}

// validatedRubricPath is the rubric file exactly as validated (v2.1-b636272b). Parity tests that compare with the
// Python reference's outputs, which carry that version id, load it instead of the bundled copy.
func validatedRubricPath() string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "rubric-v2.1-b636272b.md"))
	return p
}

// public/docs/rubric.md (the export form, with the product-name placeholders unfilled; the first validation run
// measured it as v2.1-3fbcc065) differs from the bundled copy only outside the judged text, so it judges the same text.
// The file exists only in the private repository; the exported tree carries the substituted copy.
func TestPublicRubricJudgesTheSameText(t *testing.T) {
	p, _ := filepath.Abs(filepath.Join("..", "..", "public", "docs", "rubric.md"))
	pub, err := LoadRubric(p)
	if err != nil {
		t.Skip("no public/docs/rubric.md in this tree")
	}
	cur, _ := LoadRubric("")
	if BuildSystem(pub.Body, pub.Settings) != BuildSystem(cur.Body, cur.Settings) {
		t.Error("public/docs/rubric.md and the bundled rubric give different judged text")
	}
}

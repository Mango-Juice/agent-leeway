package report

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
)

// An Antigravity CLI card is shown only where the catalogue has agy text (backed by its own docs): agy leaves a
// card's tools otherwise, and a card left with no tool is dropped.
func TestAdvisedForAgy(t *testing.T) {
	cat := advice.Builtin()
	fs := []*Finding{
		{AdviceID: "leak.let_repeat", Tools: []string{"agy"}},
		{AdviceID: "leak.automation", Tools: []string{"agy"}},
		{AdviceID: "leak.long_break", Tools: []string{"claude", "agy"}},
	}
	out := advisedForAgy(fs, cat)
	var got []string
	for _, f := range out {
		got = append(got, f.AdviceID+"="+strings.Join(f.Tools, "+"))
	}
	if strings.Join(got, ",") != "leak.let_repeat=agy,leak.long_break=claude" {
		t.Errorf("got %v", got)
	}
	for _, id := range []string{"leak.let_repeat", "leak.no_map", "leak.big_output"} {
		a, ok := cat.Get(id).Tools["agy"]
		if !ok || len(a.Sources) == 0 {
			t.Fatalf("%s: no agy text", id)
		}
		for _, s := range a.Sources {
			if s.Read == "" || !(strings.HasPrefix(s.URL, "https://antigravity.google/docs/") || s.URL == "docs/validation.md") {
				t.Errorf("%s: source %+v", id, s)
			}
		}
	}
}

// The judge line names the model; for Antigravity CLI sessions it adds a note only for a judge not validated on
// them (agy with Gemini 4 Neon Medium and checked Claude Opus are; Codex models are not).
func TestAgyJudgeNote(t *testing.T) {
	x := NewText("en")
	for tier, note := range map[string]bool{"agy:gemini-4-neon-medium": false, "claude:opus": false, "agy:gemini-4-neon-high": true, "codex:gpt-6.2-astra": true} {
		got := x.Judge(JudgeVerdicts{Tool: "agy", Tier: tier})
		if strings.Contains(got, "not validated") != note || !strings.HasPrefix(got, "Antigravity CLI · judged by ") {
			t.Errorf("%s: %q", tier, got)
		}
	}
}

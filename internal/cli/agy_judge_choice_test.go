package cli

import "testing"

// One function says whether Antigravity CLI sessions have a judge, for drift and report --json alike.
func TestAgyJudgeChoice(t *testing.T) {
	fixtureEnv(t)
	for _, c := range []struct {
		model, tier string
		st          agyJudgeState
		choice      string
	}{
		{"", "", agyJudgeOff, "off"},
		{"claude=opus", "", agyJudgeOff, "off"},
		{"agy=", "", agyJudgeNoModel, "off"},
		{"agy=agy:default", "", agyJudgeNoModel, "off"},
		{"agy=claude", "claude", agyJudgeChosen, "claude"},
		{"agy=codex", "codex", agyJudgeChosen, "codex"},
		{"agy=agy", "agy", agyJudgeChosen, "agy"},
		{"agy=gemini-4-neon-high", "agy:gemini-4-neon-high", agyJudgeChosen, "agy"},
	} {
		tier, st := agyJudge(parseModels(c.model))
		if tier != c.tier || st != c.st {
			t.Errorf("--model %q: %q %v, want %q %v", c.model, tier, st, c.tier, c.st)
		}
		if got := agyJudgeChoice(&driftOpts{model: c.model}); got != c.choice {
			t.Errorf("--model %q: report says %q, want %q", c.model, got, c.choice)
		}
	}
}

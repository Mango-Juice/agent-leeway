package drift

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

func TestPlanLinesSessionsFirst(t *testing.T) {
	items := []Item{{Key: "newest", EstUSD: 10}, {Key: "b", EstUSD: 10}, {Key: "c", EstUSD: 10}, {Key: "oldest", EstUSD: 0.5}}
	if n := BudgetFit(items, 30); n != 3 {
		t.Errorf("fit %d, want 3 (in order; the cheap oldest one does not jump the queue)", n)
	}
	if n := BudgetFit(items, 0); n != 4 {
		t.Errorf("no budget: fit %d, want 4", n)
	}
	// the default of 50 cuts a larger window: sessions first, one line on how to judge more
	l := PlanLines(120, 120, DefaultMaxSessions, items, 0)
	joined := strings.Join(l, "\n")
	for _, want := range []string{"120 sessions in the window; the 4 most recent not checked yet will be checked (one judge call per session)",
		"On a subscription this counts against your plan's usage; with an API key it costs about $30.50",
		"Only the 50 most recent of the 120 sessions not checked yet are taken", "--max-sessions 0 for all 120"} {
		if !strings.Contains(joined, want) {
			t.Errorf("plan lines lack %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "budget") {
		t.Errorf("no budget line without --budget:\n%s", joined)
	}
	// --budget, when given, still cuts the run and says so
	b := strings.Join(PlanLines(4, 4, 50, items, 30), "\n")
	if !strings.Contains(b, "the 3 most recent not checked yet will be checked") || !strings.Contains(b, "--budget $30.00") || !strings.Contains(b, "after about 3 of the 4") {
		t.Errorf("budget line:\n%s", b)
	}
	// nothing cut: one line only
	if l := PlanLines(4, 4, 50, items, 0); len(l) != 1 {
		t.Errorf("no cut expected: %q", l)
	}
}

// A run that mixes agy-judged sessions with Claude Code or Codex ones gives agy's part on its own: the other part
// keeps the subscription / API key wording with its own amount, agy's part the agy plan wording; the total line
// splits the same way.
func TestPlanLinesMixedAgy(t *testing.T) {
	items := []Item{{Key: "a", Tier: "claude:opus", EstUSD: 1}, {Key: "b", Tier: "codex:gpt-6.2-astra", EstUSD: 2}, {Key: "c", Tier: "agy:gemini-4-neon-medium", EstUSD: 0.5}}
	got := strings.Join(PlanLines(3, 3, 50, items, 0), "\n")
	if !strings.Contains(got, "The 2 checked with Claude Code and Codex: on a subscription this counts against your plan's usage; with an API key it costs about $3.00 at list prices.") ||
		!strings.Contains(got, "The 1 checked by agy use your agy plan's usage; at API list prices that is about $0.50.") {
		t.Errorf("plan line: %s", got)
	}
	lines, _, _ := EstimateLines(items, map[string]bool{}, "v", Settings{}, 0)
	if j := strings.Join(lines, "\n"); !strings.Contains(j, "Estimated total $3.50: the Claude Code and Codex part, $3.00 at API list prices") ||
		!strings.Contains(j, "the agy part, $0.50 converted at API list prices") {
		t.Errorf("total: %s", j)
	}
	if got := PlanLines(2, 2, 50, items[:2], 0)[0]; strings.Contains(got, "agy") || !strings.Contains(got, "about $3.00") {
		t.Errorf("no agy: %s", got)
	}
	if got := PlanLines(2, 2, 50, items[1:], 0)[0]; !strings.Contains(got, "The 1 checked with Codex:") {
		t.Errorf("Codex and agy: %s", got)
	}
}

// The pre-run estimate is an upper estimate for the input: a cold Claude call is priced at the 1-hour cache
// write rate (what the CLI pays on a first call), so a cold run is not under-estimated and a warm re-run costs less.
func TestEstimateIsUpperForInput(t *testing.T) {
	tok := 50000.0
	est, _ := config.JudgeUSD("claude:opus", EstimateUsage("claude:opus", tok), fxNow)
	cold, _ := config.JudgeUSD("claude:opus", config.Usage{CacheWrite: tok, CacheWrite1h: tok, Output: OutTokensEst}, fxNow)
	warm, _ := config.JudgeUSD("claude:opus", config.Usage{CacheRead: tok, Output: OutTokensEst}, fxNow)
	plain, _ := config.JudgeUSD("claude:opus", config.Usage{Input: tok, Output: OutTokensEst}, fxNow)
	if est < cold || est < plain || warm >= est {
		t.Errorf("claude estimate %.4f; cold %.4f, plain %.4f, warm re-run %.4f", est, cold, plain, warm)
	}
	cest, _ := config.JudgeUSD("codex:gpt-6.2-astra", EstimateUsage("codex:gpt-6.2-astra", tok), fxNow)
	cwarm, _ := config.JudgeUSD("codex:gpt-6.2-astra", config.Usage{CacheRead: tok, Output: OutTokensEst}, fxNow)
	if cwarm >= cest {
		t.Errorf("codex estimate %.4f not above a cached re-run %.4f", cest, cwarm)
	}
}

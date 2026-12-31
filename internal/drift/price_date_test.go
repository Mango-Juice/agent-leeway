package drift

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// Gemini 3.8 Flash costs twice as much from 2027-01-01 on: estimates have the price of the run's time, a finished call that
// of its own.
func TestJudgingHasThePriceOfItsDay(t *testing.T) {
	const tier = "agy:gemini-3.8-flash-high"
	tb, rb := fixtureTables(t), loadRubric(t, "")
	sel := sessionsFrom(tb, fxSince)[:1]
	usage := config.Usage{Input: 1e6}
	judgeCall = func(context.Context, string, string, string, time.Duration) (Answer, error) {
		return Answer{Text: `{"events":[],"verdict":"aligned","verdict_reason":"r"}`, Usage: usage}, nil
	}
	defer func() { judgeCall = Call }()
	type costs struct{ session, grouping, judged, grouped float64 }
	at := func(now time.Time) (c costs) {
		c.session = Prepare(NewRenderer(tb), sel, rb, map[string]string{sel[0].Tool: tier}, false, now)[0].EstUSD
		c.grouping, _ = GroupEstimateUSD(tier, 3, now)
		stamp := func() float64 { return float64(now.Unix()) }
		rec, _, err := judgeOne(context.Background(), Item{Key: "agy:s", Tool: "agy", Tier: tier}, "", rb, Options{Now: stamp})
		if err != nil {
			t.Fatal(err)
		}
		c.judged, _ = rec.Get("usd").Num()
		c.grouped, _ = addThemes(rec, `{"themes":[]}`, nil, tier, usage, now, "").Num()
		return c
	}
	before, after := at(time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)), at(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if before.session <= 0 || before.grouping <= 0 || before.judged != 0.75 || before.grouped != 0.75 {
		t.Errorf("before: %+v", before)
	}
	if want := (costs{2 * before.session, 2 * before.grouping, 1.5, 1.5}); after != want {
		t.Errorf("after: %+v, want %+v", after, want)
	}
}

// The grouping step checks the budget and books its call at the prices of that moment.
func TestGroupingHasThePriceOfItsDay(t *testing.T) {
	recs := judgedFixture(t)
	rows := config.Prices().Models
	defer func() { config.Prices().Models = rows }()
	config.Prices().Models = slices.Clone(rows)
	for i := range config.Prices().Models {
		m := &config.Prices().Models[i]
		r := m.Rates
		m.Long, m.Changes = nil, []config.PriceChange{{From: "2027-01-01", Rates: config.Rates{Input: 100 * r.Input, CacheRead: 100 * r.CacheRead,
			CacheWrite: 100 * r.CacheWrite, CacheWrite5m: 100 * r.CacheWrite5m, CacheWrite1h: 100 * r.CacheWrite1h, Output: 100 * r.Output}}}
	}
	group := func(now time.Time, budget float64) (GroupOutcome, int) {
		out, reqs := groupWith(t, t.TempDir(), "text", `{"themes":[]}`, recs, Options{Budget: budget, Now: func() float64 { return float64(now.Unix()) }})
		return out, len(reqs)
	}
	before, after := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	old, n := group(before, 1)
	if n != 2 || old.Spent <= 0 {
		t.Fatalf("before: %d calls, $%v, %v", n, old.Spent, old.Lines)
	}
	if dear, n := group(after, 0); n != 2 || dear.Spent < 99*old.Spent || dear.Spent > 101*old.Spent {
		t.Errorf("after: %d calls, $%v, want 100 times $%v", n, dear.Spent, old.Spent)
	}
	if out, n := group(after, 1); n != 0 || !strings.Contains(strings.Join(out.Lines, "\n"), "budget") {
		t.Errorf("after, above the budget: %d calls, %v", n, out.Lines)
	}
}

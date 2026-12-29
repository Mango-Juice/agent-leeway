package leak

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The same model name in two tools is priced by two rows: each is said for itself.
func TestAssumedPricesPerTool(t *testing.T) {
	resp := func(tool string, tokens int64) Resp {
		return Resp{WasteRow: &pipeline.WasteRow{Tool: tool, Assumed: "local", Tokens: tokens}}
	}
	got := assumedPrices([]Resp{resp("codex", 100), resp("claude", 300), resp("claude", 100)})
	if len(got) != 2 || got[0].Tool != "claude" || got[0].Responses != 2 || math.Abs(got[0].TokenShare-0.8) > 1e-9 ||
		got[1].Tool != "codex" || got[1].Responses != 1 || got[0].PricedLike() == got[1].PricedLike() {
		t.Errorf("%+v", got)
	}
}

// A session whose causes add up to more than it spent is scaled down to its spend, each cause by the same factor; the
// --json document says so (info.capped, the session's capped_from). A session within its spend is untouched.
func TestCapToSpend(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	ts := t0.Add(time.Hour).UnixNano()
	E := &Events{Sessions: map[string]pipeline.Session{}, Uncertain: map[string]bool{}}
	resp := func(key string, cost float64) Resp {
		return Resp{WasteRow: &pipeline.WasteRow{Key: key, Tool: "claude", ThreadID: key, TS: ts, WCost: cost}, Origin: "human", Reason: "unclassified"}
	}
	E.SW = []Resp{resp("claude:over", 4), resp("claude:ok", 10)}
	ev := func(key, cause string, usd float64) Event {
		return Event{TS: ts, Key: key, Tool: "claude", Cause: cause, USD: usd, N: 1, Origin: "human", Reason: "unclassified"}
	}
	E.Ev = []Event{ev("claude:over", "expiry", 3), ev("claude:over", "repeat", 3), ev("claude:ok", "expiry", 2), ev("claude:ok", "reread", 1)}
	R := Compute(E, t0, t0.Add(24*time.Hour), "", "", time.UTC)
	if R.Capped != 1 || math.Abs(R.CappedUSD-2) > 1e-9 || R.LeakUSD != 7 {
		t.Fatalf("capped %d, %.4f off, leak %.2f", R.Capped, R.CappedUSD, R.LeakUSD)
	}
	by := map[string]SessionLeak{}
	for _, s := range R.Sessions {
		by[s.Key] = s
	}
	o := by["claude:over"]
	if math.Abs(o.Leak-4) > 1e-9 || math.Abs(o.ByCause["expiry"]-2) > 1e-9 || math.Abs(o.ByCause["repeat"]-2) > 1e-9 || o.CappedFrom != 6 {
		t.Errorf("over: %+v", o)
	}
	if k := by["claude:ok"]; k.Leak != 3 || k.CappedFrom != 0 {
		t.Errorf("ok: %+v", k)
	}
	cause := map[string]float64{}
	for _, c := range R.Causes {
		cause[c.Cause] = c.USD
	}
	if cause["expiry"] != 4 || cause["repeat"] != 2 || cause["reread"] != 1 {
		t.Errorf("causes %v", cause)
	}
	for _, h := range R.Habits {
		if h.Habit == "long_break" && h.USD != 4 {
			t.Errorf("long_break %.2f", h.USD)
		}
	}
	if len(E.Ev) != 4 || E.Ev[0].USD != 3 {
		t.Error("the loaded events were changed")
	}
	js := py.Dumps(R.ToValue(true))
	if !strings.Contains(js, `"capped": {"sessions": 1, "usd": 2.0}`) || !strings.Contains(js, `"capped_from": 6.0`) || strings.Count(js, "capped_from") != 1 {
		t.Errorf("capped, and capped_from on the one session over its spend:\n%s", js)
	}
	// nothing past its spend: no capped key at all
	E.Ev = E.Ev[2:]
	if js := py.Dumps(Compute(E, t0, t0.Add(24*time.Hour), "", "", time.UTC).ToValue(true)); strings.Contains(js, "capped") {
		t.Errorf("capped without a cap:\n%s", js)
	}
}

// The amount the cap takes off is the same float on every run: it is summed in session order, not in Go's random
// map order (float addition gives different last bits in different orders).
func TestCapToSpendSameSum(t *testing.T) {
	var ev []Event
	want := 0.0
	for i := range 300 {
		usd := math.Pow(10, float64(i%11)-6) * (1 + float64(i)/7) // from a millionth of a dollar to thousands
		ev = append(ev, Event{Key: fmt.Sprintf("claude:s%03d", i), USD: usd})
		want += usd
	}
	for range 30 {
		// no spend recorded for any session: every session is capped to 0 and its whole sum is taken off
		if _, off := capToSpend(slices.Clone(ev), nil); off != want { // it scales the events it is given
			t.Fatalf("%.20g, want %.20g", off, want)
		}
	}
}

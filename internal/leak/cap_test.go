package leak

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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
		return Event{TS: ts, Key: key, Tool: "claude", ThreadID: key, Cause: cause, USD: usd, N: 1, Origin: "human", Reason: "unclassified"}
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
	for _, want := range []string{`"capped": {"sessions": 1, "usd": 2.0}`, `"capped_from": 6.0`} {
		if !strings.Contains(js, want) {
			t.Errorf("json lacks %s:\n%s", want, js)
		}
	}
	if strings.Count(js, "capped_from") != 1 {
		t.Error("capped_from on a session within its spend")
	}
	// nothing past its spend: no capped key at all
	E.Ev = E.Ev[2:]
	if js := py.Dumps(Compute(E, t0, t0.Add(24*time.Hour), "", "", time.UTC).ToValue(true)); strings.Contains(js, "capped") {
		t.Errorf("capped without a cap:\n%s", js)
	}
}

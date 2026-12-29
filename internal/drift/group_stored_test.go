package drift

import (
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A theme names its members by their place in a record. A stored grouping keeps a member only while it is certain which
// result it meant, and that this is the result shown now.
func TestMembersOfAStoredGrouping(t *testing.T) {
	const both, dropped = `["codex:s#0", "codex:other#1"]`, `["codex:other#1"]`
	found := func(ver, model string, ts int) py.Value { return judged(ver, model, "R2a", "A1", "x", nil, ts) }
	givenUp := func(ts int) py.Value { return judged("v+t2", "astra", "R6c", "A1", untrueQuote, nil, ts) }
	nothing := found("v+t3", "sol", 5)
	nothing.Get("out").O.Set("events", py.ValueOf([]py.Value{}))
	otherSpelling := func(rule string) py.Value {
		r := judged("v+t2", "astra", rule, "A1", "x", nil, 5)
		r.O.Set("run_id", py.String("codex:s|codex:astra-20260101|v+t2|h"))
		return r
	}
	changed := withField(found("v+t3", "astra", 5), changedField, py.Value{K: py.Bool, B: true})
	for _, c := range []struct {
		name          string
		recs          []py.Value // of the session, which the grouping made at 10 took in
		before, since string     // the members left in a grouping from before the correction, and in one made since
	}{
		{"judged before it", []py.Value{found("v+t3", "astra", 5)}, both, both},
		{"judged again after it", []py.Value{found("v+t3", "astra", 20)}, dropped, dropped},
		{"replaced a given-up one of its model later", []py.Value{givenUp(8), found("v+t2", "astra", 5)}, dropped, both},
		{"replaced a given-up one of its model before", []py.Value{givenUp(8), found("v+t2", "astra", 9)}, both, both},
		{"a given-up one of another model, later", []py.Value{givenUp(8), found("v+t2", "sol", 5)}, dropped, both},
		{"a given-up one of another model, earlier", []py.Value{givenUp(8), found("v+t2", "sol", 9)}, dropped, both},
		{"a given-up one, and judged again after it", []py.Value{givenUp(8), found("v+t2", "sol", 20)}, dropped, dropped},
		{"given up, but made after the grouping", []py.Value{found("v+t2", "sol", 5), givenUp(12)}, both, both},
		{"two models", []py.Value{found("v+t3", "sol", 5), found("v+t3", "astra", 6)}, dropped, both},
		{"two models, one found nothing", []py.Value{nothing, found("v+t3", "astra", 6)}, both, both},
		{"one spelling of a judge", []py.Value{found("v+t2", "astra", 5), found("v+t2", "astra", 6)}, both, both},
		{"two spellings", []py.Value{otherSpelling("R2a"), found("v+t2", "astra", 6)}, dropped, both},
		{"two spellings, one given up", []py.Value{otherSpelling("R6c"), found("v+t2", "astra", 6)}, dropped, both},
		{"its session reads differently now", []py.Value{changed}, dropped, both},
	} {
		stored := jsonValue(t, `{"tool":"codex","ts":10,"themes":[{"label":"x","events":["codex:s#0","codex:other#1"]}]}`)
		members := func(group py.Value) string {
			return py.Dumps(CurrentGroups([]py.Value{group}, c.recs)[0].Get("themes").A[0].Get("events"))
		}
		if got := members(stored); got != c.before {
			t.Errorf("%s: %s, want %s", c.name, got, c.before)
		}
		if got := members(withField(stored, correctedField, py.Value{K: py.Int, I: inputRules})); got != c.since {
			t.Errorf("%s, grouped since the correction: %s, want %s", c.name, got, c.since)
		}
		if got := py.Dumps(stored.Get("themes").A[0].Get("events")); got != both {
			t.Errorf("%s: the stored grouping was changed: %s", c.name, got)
		}
	}
}

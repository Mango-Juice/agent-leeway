package drift

import (
	"fmt"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// judged is a stored record of session "codex:s" with one event.
func judged(ver, model, rule, loc, quote string, st Settings, ts int) py.Value {
	tier := "codex:" + model
	v, err := py.Loads(fmt.Sprintf(`{"run_id":%q,"key":"codex:s","tool":"codex","tier":%q,"rubric_version":%q,"error":null,"ts":%d,
		"out":{"verdict":"agent_drift","events":[{"loc":"U1","rule":%q,"cause":"agent_error","evidence":[{"loc":"U1","quote":"please fix it"},{"loc":%q,"quote":%q}]}]}}`,
		RunID("codex:s", tier, ver, st), tier, ver, ts, rule, loc, quote))
	if err != nil {
		panic(err)
	}
	return v
}

const untrueQuote = "3 commands/lookups · no files edited"

// What gives a t2 judgment up: any R6c event, or the sentence quoted in any event, whatever the tool.
func TestMisledByNoEdits(t *testing.T) {
	const ver = "v2.1-aaaa+t2"
	claude := judged(ver, "opus", "R6c", "A1", "Done.", nil, 1)
	claude.O.Set("tool", py.String("claude"))
	for name, c := range map[string]struct {
		rec  py.Value
		want bool
	}{
		"R6c quoting it":               {judged(ver, "astra", "R6c", "A1", untrueQuote, nil, 1), true},
		"R6c quoting other words":      {judged(ver, "astra", "R6c", "A1", "Done.", nil, 1), true},
		"R6c of Claude Code":           {claude, true},
		"another rule quoting it":      {judged(ver, "astra", "R2a", "A1", untrueQuote, nil, 1), true},
		"quoted over a line break":     {judged(ver, "astra", "R2a", "A1", "no files\n edited", nil, 1), true},
		"another rule and other words": {judged(ver, "astra", "R2a", "A1", "Done.", nil, 1), false},
		"R6c judged with t3":           {judged("v2.1-aaaa+t3", "astra", "R6c", "A1", "Done.", nil, 1), false},
	} {
		if got := MisledByNoEdits(c.rec); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A given-up judgment hides neither the new one nor another model's or an earlier one of the same session, and a
// failed new attempt does not bring it back.
func TestMisledRecordAmongOthers(t *testing.T) {
	st := Settings{}
	old := judged("v2.1-aaaa+t2", "astra", "R6c", "A1", untrueQuote, st, 5)
	clean := func(ver, model string, ts int) py.Value { return judged(ver, model, "R2a", "A1", "x", st, ts) }
	failed := clean("v2.1-aaaa+t3", "astra", 9)
	failed.O.Set("error", py.String("timeout"))
	for name, c := range map[string]struct {
		other py.Value
		shown int
		done  bool
	}{
		"judged again":           {clean("v2.1-aaaa+t3", "astra", 9), 1, true},
		"judged again by sol":    {clean("v2.1-aaaa+t3", "sol", 9), 1, true},
		"another model with t2":  {clean("v2.1-aaaa+t2", "sol", 1), 1, true},
		"an earlier one with t2": {clean("v2.1-aaaa+t2", "astra", 1), 1, true},
		"a failed new attempt":   {failed, 0, false},
	} {
		recs := []py.Value{old, c.other}
		got := Latest(recs)
		if len(got) != c.shown || len(got) == 1 && got[0].Get("run_id").S != c.other.Get("run_id").S {
			t.Errorf("%s: %d shown, want %d (the other one)", name, len(got), c.shown)
		}
		if d := IsDoneAnyModel(DoneIDs(recs), "codex:s", "v2.1-aaaa+t3", st); d != c.done {
			t.Errorf("%s: done %v, want %v", name, d, c.done)
		}
	}
}

// A theme names its members by their place in a record: one judged again after the grouping is no longer that problem.
func TestCurrentGroupsDropsMembersJudgedAgain(t *testing.T) {
	groups, _ := py.Loads(`[{"tool":"codex","ts":10,"themes":[{"label":"x","events":["codex:s#0","codex:other#1"]}]}]`)
	for ts, want := range map[int]string{5: `["codex:s#0", "codex:other#1"]`, 20: `["codex:other#1"]`} {
		got := CurrentGroups(groups.A, []py.Value{judged("v+t3", "astra", "R2a", "A1", "x", nil, ts)})
		if s := py.Dumps(got[0].Get("themes").A[0].Get("events")); s != want {
			t.Errorf("judged at %d: %s, want %s", ts, s, want)
		}
	}
	// a given-up record of the session: an old grouping took it in unless a later one of its tier replaced it; a
	// grouping made since the correction never did
	const both, dropped = `["codex:s#0", "codex:other#1"]`, `["codex:other#1"]`
	old := judged("v+t2", "astra", "R6c", "A1", untrueQuote, nil, 8)
	for _, c := range []struct {
		tier      string
		ts        int
		corrected bool
		want      string
	}{{"astra", 5, false, dropped}, {"astra", 9, false, both}, {"sol", 5, false, dropped}, {"sol", 9, false, dropped},
		{"astra", 5, true, both}, {"sol", 5, true, both}, {"sol", 20, true, dropped}} {
		g := groups.A[0]
		if c.corrected {
			g = withField(g, correctedField, py.Value{K: py.Int, I: inputRules})
		}
		got := CurrentGroups([]py.Value{g}, []py.Value{old, judged("v+t2", c.tier, "R2a", "A1", "x", nil, c.ts)})
		if s := py.Dumps(got[0].Get("themes").A[0].Get("events")); s != c.want {
			t.Errorf("%+v: %s", c, s)
		}
	}
	late := judged("v+t2", "astra", "R6c", "A1", untrueQuote, nil, 12)
	got := CurrentGroups(groups.A, []py.Value{judged("v+t2", "sol", "R2a", "A1", "x", nil, 5), late})
	if s := py.Dumps(got[0].Get("themes").A[0].Get("events")); s != both {
		t.Errorf("given up, but made after the grouping: %s", s)
	}
	// two models, neither given up: an earlier version grouped both under the session's name
	got = CurrentGroups(groups.A, []py.Value{judged("v+t3", "sol", "R2a", "A1", "x", nil, 5), judged("v+t3", "astra", "R2a", "A1", "x", nil, 6)})
	if s := py.Dumps(got[0].Get("themes").A[0].Get("events")); s != dropped {
		t.Errorf("two models: %s", s)
	}
	clean := judged("v+t3", "sol", "R2a", "A1", "x", nil, 5) // found nothing: the member can only be the other's
	clean.Get("out").O.Set("events", arrOf(nil))
	got = CurrentGroups(groups.A, []py.Value{clean, judged("v+t3", "astra", "R2a", "A1", "x", nil, 6)})
	if s := py.Dumps(got[0].Get("themes").A[0].Get("events")); s != both {
		t.Errorf("two models, one found nothing: %s", s)
	}
	// two spellings of one judge, which an earlier version grouped as two: which result the member meant is not certain
	for _, rule := range []string{"R6c", "R2a"} {
		first, second := judged("v+t2", "astra", rule, "A1", "x", nil, 5), judged("v+t2", "astra", "R2a", "A1", "x", nil, 6)
		if s := py.Dumps(CurrentGroups(groups.A, []py.Value{judged("v+t2", "astra", "R2a", "A1", "x", nil, 5), second})[0].Get("themes").A[0].Get("events")); s != both {
			t.Errorf("one spelling: %s", s)
		}
		first.O.Set("run_id", py.String("codex:s|codex:astra-20260101|v+t2|h"))
		for corrected, want := range map[bool]string{false: dropped, true: both} {
			g := groups.A[0]
			if corrected {
				g = withField(g, correctedField, py.Value{K: py.Int, I: inputRules})
			}
			if s := py.Dumps(CurrentGroups([]py.Value{g}, []py.Value{first, second})[0].Get("themes").A[0].Get("events")); s != want {
				t.Errorf("two spellings, first %s, made since the correction %v: %s", rule, corrected, s)
			}
		}
	}
	if py.Dumps(groups.A[0].Get("themes").A[0].Get("events")) != `["codex:s#0", "codex:other#1"]` {
		t.Error("the stored grouping was changed")
	}
}

// A stored grouping may name members of a result whose session reads differently now, unless it was made since.
func TestCurrentGroupsDropsMembersOfAChangedInput(t *testing.T) {
	r := withField(judged("v+t3", "astra", "R2a", "A1", "x", nil, 5), changedField, py.Value{K: py.Bool, B: true})
	for made, want := range map[string]string{`null`: `["codex:other#1"]`, `2`: `["codex:s#0", "codex:other#1"]`} {
		groups, _ := py.Loads(`[{"tool":"codex","ts":10,"without_given_up":` + made + `,"themes":[{"label":"x","events":["codex:s#0","codex:other#1"]}]}]`)
		if s := py.Dumps(CurrentGroups(groups.A, []py.Value{r})[0].Get("themes").A[0].Get("events")); s != want {
			t.Errorf("made with %s: %s, want %s", made, s, want)
		}
	}
}

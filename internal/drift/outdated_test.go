package drift

import (
	"fmt"
	"testing"
	"time"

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
	const now = "v2.1-aaaa+" + TaskRevision
	st := Settings{}
	old := judged("v2.1-aaaa+t2", "astra", "R6c", "A1", untrueQuote, st, 5)
	clean := func(ver, model string, ts int) py.Value { return judged(ver, model, "R2a", "A1", "x", st, ts) }
	failed := clean(now, "astra", 9)
	failed.O.Set("error", py.String("timeout"))
	for name, c := range map[string]struct {
		other py.Value
		shown int
		done  bool
	}{
		"judged again":           {clean(now, "astra", 9), 1, true},
		"judged again by sol":    {clean(now, "sol", 9), 1, true},
		"another model with t2":  {clean("v2.1-aaaa+t2", "sol", 1), 1, true},
		"an earlier one with t2": {clean("v2.1-aaaa+t2", "astra", 1), 1, true},
		"a failed new attempt":   {failed, 0, false},
	} {
		recs := []py.Value{old, c.other}
		got := Latest(recs)
		if len(got) != c.shown || len(got) == 1 && got[0].Get("run_id").S != c.other.Get("run_id").S {
			t.Errorf("%s: %d shown, want %d (the other one)", name, len(got), c.shown)
		}
		if d := IsDoneAnyModel(DoneIDs(recs), "codex:s", now, st); d != c.done {
			t.Errorf("%s: done %v, want %v", name, d, c.done)
		}
	}
}

// A judgment stands unless its session reads differently since, in what the judge could have read then.
func TestOnlyChangedInputsAreJudgedAgain(t *testing.T) {
	late := float64(time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC).Unix())
	early := float64(time.Date(2026, 1, 15, 9, 1, 30, 0, time.UTC).Unix())
	plain := []string{asks("a", ""), answers1("1", "b"), asks("c", ""), answers1("2", "d")}
	for _, c := range []struct {
		name  string
		recs  []string
		ts    float64
		rules string
		up    bool
	}{
		{"nothing special", plain, late, "", false},
		{"a program's turn", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, late, "", true},
		{"a program's turn after the check", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, early, "", false},
		{"judged with it", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, late, `,"input_rules":2`, false},
		{"a program's turn before the user came", []string{asks("p", byPeer), answers1("1", "b"), asks("a", ""), answers1("2", "d")}, late, "", false},
		{"typed while working", []string{asks("a", ""), calls1("1"), queued1("human", "yes"), answers1("2", "d")}, late, "", true},
		{"plan mode", []string{asks("a", inPlan), answers1("1", "b")}, late, "", true},
		{"a later request in plan mode, stamped before the result was made", []string{asks("a", ""), answers1("1", "b"), asks("c", inPlan)}, late, `,"n_user":1`, false},
		{"a request in plan mode that was read, stamped by a clock that is ahead", []string{asks("a", ""), answers1("1", "b"), asks("c", inPlan)}, early, `,"n_user":2`, true},
		{"a program's turn in what was read, by a clock that is ahead", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d"), asks("c", "")}, early, `,"n_user":2`, true},
		{"a program's turn after the last request, before the result was made", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d"), asks("c", "")}, late, `,"n_user":1`, true},
		{"a mail had a number", []string{asks("a", ""), answers1("1", "b"), asks(mail1, ""), answers1("2", "d")}, early, `,"n_user":2`, true},
		{"work and a request of one time", []string{asks("a", ""), answers1("1", "b"), answers1("2", "d"), asks("c", "") + atMinute(2)}, late, `,"n_user":2`, true},
		{"a part of the log is gone", plain, late, `,"input_rules":2,"n_user":3`, true},
	} {
		cache := t.TempDir()
		rec := fmt.Sprintf(`{"run_id":"claude:s|claude:x|v+t3|h","key":"claude:s","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":%f,"derived":"as_intended","out":{"events":[]}%s}`, c.ts, c.rules)
		storeResults(t, cache, jsonValue(t, rec))
		tb := claudeTables(t, c.recs...)
		recs := NewCopies(tb).LoadResults(cache)
		sel := []Selected{{Key: "claude:s"}}
		if up := len(Latest(recs)) == 0; up != c.up || (len(DoneIDs(recs)) == 0) != c.up || (len(DoneIDsExact(recs)) == 0) != c.up || (Outdated(recs, sel) == 1) != c.up {
			t.Errorf("%s: given up %v, want %v (done %v, outdated %d)", c.name, up, c.up, DoneIDs(recs), Outdated(recs, sel))
		}
	}
}

// A mail the agent never acted on is no message now, but had a number before: a judgment made then is given up.
func TestIdleMailHadANumber(t *testing.T) {
	f := convo("a", 0, "U:a 1 U:mail U:b 2")
	f.Turns[1].Noted = true
	if c := NewCopies(tablesOf(f)).changed; c["claude:a"].at.ts != f.Turns[1].TS {
		t.Errorf("changed: %v", c)
	}
}

// A new record says how it was read.
func TestRecordSaysHowItWasRead(t *testing.T) {
	items, rb := fixtureItems(t)
	_, recs := runWith(t, "ok", items, rb, Options{Concurrency: 1})
	if len(recs) == 0 {
		t.Fatal("no record")
	}
	for _, r := range recs {
		if r.Get(inputRulesField).I != inputRules {
			t.Errorf("%s: rules %d", r.Get("key").S, r.Get(inputRulesField).I)
		}
	}
}

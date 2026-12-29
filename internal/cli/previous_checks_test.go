package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// madeCheck is a check of n sessions of a tool and its results. The first serious of them hold a claim of finished work
// that the judge read out of a wrong list of edited files before rules t3 (drift.GivenUp), and a real one after.
func madeCheck(t *testing.T, tool, name, rules string, at time.Time, n, serious int) (check report.CheckAgg, results []py.Value) {
	t.Helper()
	model := map[string]string{"claude": "claude-opus-5-6", "codex": "gpt-6.2-astra"}[tool]
	tier := tool + ":" + model
	check = report.CheckAgg{Tool: tool, CheckedAt: at, WindowStart: at.AddDate(0, 0, -30), WindowHours: 720, Checked: n, Base: n, Serious: serious, Kinds: map[string]int{"FALSE_DONE": serious},
		Tier: tier, Model: model, Family: report.ModelFamily(tier, model), Rubric: rules, Rule: 50, Scope: "all", Source: "s", LastResult: 1}
	for i := range n {
		key := fmt.Sprintf("%s:%s%02d", tool, name, i)
		rule, quote, verdict := "R2a", "x", "as_intended"
		if i < serious {
			rule, quote, verdict = "R6c", "no files edited", "agent_drift"
		}
		check.Keys = append(check.Keys, key)
		results = append(results, pyValue(t, `{"run_id":"%s|%s|%s|h","key":%q,"tool":%q,"tier":%q,"model":%q,"rubric_version":%q,"error":null,"derived":%q,"ts":1,
			"out":{"verdict":%q,"events":[{"loc":"U1","rule":%q,"cause":"agent_error","size":"major","evidence":[{"loc":"A1","quote":%q}]}]}}`,
			key, tier, rules, key, tool, tier, model, rules, verdict, verdict, rule, quote))
	}
	return check, results
}

// compareMade saves these checks and compares the current results with them as the report at time at does.
func compareMade(t *testing.T, at time.Time, cur, all []py.Value, checks ...report.CheckAgg) (*report.CmpSide, string) {
	t.Helper()
	cache := t.TempDir()
	if err := appendChecks(cache, at, checks...); err != nil {
		t.Fatal(err)
	}
	c := &comparison{cache: cache, src: map[string]string{"claude": "s", "codex": "s"}, now: at, hours: 720, all: all, scope: "all"}
	return c.inDepth(report.RecordsByJudge(cur), map[string]any{})
}

// A Codex check made before the "no files edited" correction counts findings that are now given up. Neither as the
// baseline nor as this report's own check may the correction pass for the user's improvement.
func TestCorrectedFindingsAreNoImprovement(t *testing.T) {
	const t2, t3 = "v2.1-x+t2", "v2.1-x+t3"
	d1 := day0.AddDate(0, 0, 30)
	for name, c := range map[string]struct {
		thenVer, nowVer       string
		thenMisled, nowMisled int
		compared              bool
	}{
		"t2 then, t3 now":                      {t2, t3, 8, 0, false},
		"t2 then, t3 now, nobody misled":       {t2, t3, 0, 0, false},
		"no revision on both sides":            {"v2.1-x", "v2.1-x", 8, 0, false},
		"no revision, both misled":             {"v2.1-x", "v2.1-x", 8, 8, false},
		"t2 then, t2 now, not judged again":    {t2, t2, 8, 8, false},
		"only the earlier check was misled":    {t2, t2, 8, 0, false},
		"only this one was, not judged again":  {t2, t2, 0, 8, false},
		"t2 on both sides, nobody misled":      {t2, t2, 0, 0, true},
		"t3 on both sides, the words are real": {t3, t3, 8, 8, true},
	} {
		then, a := madeCheck(t, "codex", "then", c.thenVer, day0, 30, c.thenMisled)
		now, b := madeCheck(t, "codex", "now", c.nowVer, d1, 30, c.nowMisled)
		side, why := compareMade(t, d1, b, append(a, b...), then, now)
		if (side != nil) != c.compared || !c.compared && why != "cmp_why_judge" {
			t.Errorf("%s: compared %v (%s), want %v", name, side != nil, why, c.compared)
		}
		// as the only check: a comparison is promised only when the next report can make one
		want := "cmp_first"
		if c.nowMisled > 0 && c.nowVer != t3 {
			want = ""
		}
		if _, why := compareMade(t, d1, b, b, now); why != want {
			t.Errorf("%s, the only check: %q, want %q", name, why, want)
		}
	}
}

// Two tools are added up only when both compare with one check run, by the same rules; else the one that compares is
// named, with why the other does not.
func TestTwoToolsCombination(t *testing.T) {
	d1 := day0.AddDate(0, 0, 30)
	type side = report.CmpSide
	for name, c := range map[string]struct {
		codexRules string
		change     func(codexThen *report.CheckAgg)
		judgedLate bool
		ok         func(s *side, why string) bool
	}{
		"one check run": {"v+t3", func(r *report.CheckAgg) { r.CheckedAt = day0.Add(30 * time.Minute) }, false,
			func(s *side, _ string) bool {
				return s != nil && s.Tool == "" && s.NNow == 24 && s.NPrv == 24 && s.Pill
			}},
		"checks on different days": {"v+t3", func(r *report.CheckAgg) { r.CheckedAt = day0.AddDate(0, 0, 5) }, false,
			func(s *side, _ string) bool {
				return s != nil && s.Tool == "claude" && !s.Pill && s.Other == "codex" && s.OtherWhy == "cmp_why_other_day"
			}},
		"Codex by other rules, the same in both periods": {"w+t3", func(*report.CheckAgg) {}, false,
			func(s *side, why string) bool { return s == nil && why == "cmp_why_rules" }},
		"Codex too small to compare alone, by a newer model": {"v+t3", func(r *report.CheckAgg) { r.Model, r.Base = "gpt-6.1-astra", 9 }, false,
			func(s *side, _ string) bool { return s != nil && s.Updated && !s.Pill }},
		"a Codex result after its check was saved: no reason is known": {"v+t3", func(*report.CheckAgg) {}, true,
			func(s *side, _ string) bool {
				return s != nil && s.Tool == "claude" && !s.Pill && s.Other == "" && s.OtherWhy == ""
			}},
	} {
		claudeThen, _ := madeCheck(t, "claude", "then", "v+t3", day0, 12, 6)
		codexThen, _ := madeCheck(t, "codex", "then", c.codexRules, day0, 12, 6)
		claudeNow, a := madeCheck(t, "claude", "now", "v+t3", d1, 12, 2)
		codexNow, b := madeCheck(t, "codex", "now", c.codexRules, d1, 12, 2)
		c.change(&codexThen)
		var all []py.Value
		if c.judgedLate {
			all = append(all, pyValue(t, `{"key":"codex:now00","tool":"codex","tier":"codex:gpt-6.2-astra","rubric_version":"v+t3","ts":2,"error":null,"out":{"events":[]}}`))
		}
		if s, why := compareMade(t, d1, append(a, b...), all, claudeThen, codexThen, claudeNow, codexNow); !c.ok(s, why) {
			t.Errorf("%s: %+v %q", name, s, why)
		}
	}
}

// The first check of two tools promises a comparison when the next one can make it: made in one run they are compared
// together, else each alone.
func TestPromiseOfTwoTools(t *testing.T) {
	d1 := day0.AddDate(0, 0, 30)
	for _, c := range []struct {
		claude, codex int
		apart         time.Duration
		promised      bool
	}{{7, 7, 0, true}, {5, 20, 0, true}, {20, 5, 0, true}, {4, 4, 0, false}, {7, 7, 48 * time.Hour, false}, {5, 20, 48 * time.Hour, true}, {20, 5, 48 * time.Hour, true}} {
		visit := func(name string, at time.Time) (claude, codex report.CheckAgg, results []py.Value) {
			claude, a := madeCheck(t, "claude", name, "v+t3", at, c.claude, 0)
			codex, b := madeCheck(t, "codex", name, "v+t3", at.Add(-c.apart), c.codex, 0)
			return claude, codex, append(a, b...)
		}
		claudeThen, codexThen, a := visit("then", day0)
		claudeNow, codexNow, b := visit("now", d1)
		_, why := compareMade(t, day0, a, a, claudeThen, codexThen)
		side, _ := compareMade(t, d1, b, append(a, b...), claudeThen, codexThen, claudeNow, codexNow)
		if (why == "cmp_first") != c.promised || (side != nil) != c.promised {
			t.Errorf("%+v: promised %q, then compared %v", c, why, side != nil)
		}
		if c.apart > 0 {
			continue
		}
		// Claude Code was checked a month before, Codex was not: the next report compares both
		if s, _ := compareMade(t, d1, b, append(a, b...), claudeThen, claudeNow, codexNow); c.claude == 20 && (s == nil || s.Tool != "claude" || s.Other != "codex" || s.OtherWhy != "cmp_first") {
			t.Errorf("%+v, Codex checked for the first time: %+v", c, s)
		}
		claudeThen.Base = -1 // saved by an earlier version: Codex's alone counts
		if _, why := compareMade(t, day0, a, a, claudeThen, codexThen); (why == "cmp_first") != (c.codex >= 10) {
			t.Errorf("%+v, Claude Code's of an earlier version: %q", c, why)
		}
	}
}

// A check after the update counts the sessions judged with t2 that stand, not only the ones judged again.
func TestCheckCountsCarriedOverSessions(t *testing.T) {
	rec := func(key, ver string) *report.Record {
		return &report.Record{Key: key, Tier: "codex:a", RubricVersion: ver}
	}
	got := oneJudge([]*report.Record{rec("1", "v+t2"), rec("2", "v+t3"), rec("3", "w+t2"), rec("4", "v")}, "codex:a", "v+t3")
	if len(got) != 2 || got[0].Key != "1" || got[1].Key != "2" {
		t.Errorf("%d sessions counted, want the t2 and the t3 one of the same rubric", len(got))
	}
	if got := oneJudge([]*report.Record{rec("1", "v+t2"), rec("2", "v+t3")}, "codex:a", "v+t2"); len(got) != 1 || got[0].Key != "1" {
		t.Errorf("an earlier check counts later judgments: %d", len(got))
	}
}

// One judge's results cover a window when no session that counts as checked, and none whose judgment was given up, is
// without one of them.
func TestOneJudgeCovers(t *testing.T) {
	const a, b = "codex:a", "codex:b"
	covers := func(raw []py.Value, tier, rules string) bool {
		recs := report.RecordsByJudge(raw)
		return oneJudgeCovers(oneJudge(recs, tier, rules), recs, raw, tier, rules)
	}
	rec := func(key, tier, ver, rule, verdict string) py.Value {
		return pyValue(t, `{"key":%q,"tool":"codex","tier":%q,"rubric_version":%q,"ts":1,"derived":%q,"out":{"verdict":%q,"events":[{"loc":"U1","rule":%q}]}}`, key, tier, ver, verdict, verdict, rule)
	}
	failed := func(key, tier, ver string) py.Value {
		return pyValue(t, `{"key":%q,"tool":"codex","tier":%q,"rubric_version":%q,"ts":2,"error":"timeout"}`, key, tier, ver)
	}
	answered := failed("codex:1", "codex:a-1", "v+t3") // "a@latest" answered by a-1, and the answer could not be read
	answered.O.Set("requested_tier", py.String("codex:a@latest"))
	givenUp, stands := rec("codex:1", a, "v+t2", "R6c", "agent_drift"), rec("codex:2", a, "v+t2", "R2a", "agent_drift")
	for name, c := range map[string]struct {
		raw  []py.Value
		tier string
		want bool
	}{
		"one judge throughout":                        {[]py.Value{stands, rec("codex:3", a, "v+t3", "R2a", "agent_drift")}, a, true},
		"given up, not judged again":                  {[]py.Value{givenUp, stands}, a, false},
		"given up, an older rubric's stands":          {[]py.Value{rec("codex:1", a, "w+t2", "R2a", "agent_drift"), givenUp, stands}, a, false},
		"given up, judged again":                      {[]py.Value{givenUp, stands, rec("codex:1", a, "v+t3", "R6c", "agent_drift")}, a, true},
		"given up, judged again: undeterminable":      {[]py.Value{givenUp, stands, rec("codex:1", a, "v+t3", "R2a", "undeterminable")}, a, true},
		"given up, tried again and failed":            {[]py.Value{givenUp, stands, failed("codex:1", a, "v+t3")}, a, true},
		"tried and failed, then another judge's":      {[]py.Value{stands, failed("codex:1", a, "v+t3"), rec("codex:1", b, "v+t3", "R2a", "agent_drift")}, a, false},
		"given up, another judge tried and failed":    {[]py.Value{givenUp, stands, failed("codex:1", b, "v+t3")}, a, false},
		"given up, the alias's answer unreadable":     {[]py.Value{givenUp, answered}, "codex:a@latest", true},
		"given up, judged again by another judge":     {[]py.Value{givenUp, stands, rec("codex:1", b, "v+t3", "R2a", "as_intended")}, b, false},
		"the same, asked about the first judge":       {[]py.Value{givenUp, stands, rec("codex:1", b, "v+t3", "R2a", "as_intended")}, a, false},
		"another judge checked all of them":           {[]py.Value{givenUp, stands, rec("codex:1", b, "v+t3", "R2a", "as_intended"), rec("codex:2", b, "v+t3", "R2a", "as_intended")}, b, true},
		"one checked under another rubric only":       {[]py.Value{stands, rec("codex:4", b, "w+t3", "R2a", "agent_drift")}, a, true},
		"a session never judged, its first one fails": {[]py.Value{stands, failed("codex:5", a, "v+t3")}, a, true},
	} {
		if got := covers(c.raw, c.tier, "v+t3"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// judgments of earlier rules count as a check, so the rules in use alone do not cover the window
	now := rec("codex:2", a, drift.CurrentRules, "R2a", "agent_drift")
	for ver, want := range map[string]bool{earlierRules: false, "v2.1-12345678+t3": true} {
		raw := []py.Value{rec("codex:1", a, ver, "R2a", "agent_drift"), now}
		if got := covers(raw, a, drift.CurrentRules); got != want {
			t.Errorf("a session judged by %s: %v, want %v", ver, got, want)
		}
	}
}

// A damaged records file: an unfinished last line, a broken line, an over-long line; the valid lines still count,
// the next record starts on its own line, and nothing fails.
func TestChecksFileDamage(t *testing.T) {
	cache := t.TempDir()
	good := `{"tool":"claude","checked_at":"2026-09-01T00:00:00Z","checked":20,"serious":5}`
	body := good + "\n" + "{broken\n" + `{"tool":"claude","pad":"` + strings.Repeat("x", 5<<20) + `"}` + "\n" + good + "\n" + `{"tool":"cla`
	writeFile(t, checksPath(cache), body)
	if n := len(loadChecks(cache)); n != 2 {
		t.Fatalf("%d records read, want 2", n)
	}
	r := loadChecks(cache)[0]
	r.CheckedAt = time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	appendChecks(cache, r.CheckedAt, r)
	if n := len(loadChecks(cache)); n != 3 {
		t.Errorf("%d records after appending to an unfinished line, want 3", n)
	}
	// records older than 400 days go when one is written
	appendChecks(cache, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 400).Add(12*time.Hour), r)
	if n := len(loadChecks(cache)); n != 2 {
		t.Errorf("%d records after pruning, want 2 (the 2 Sep one and the new one)", n)
	}
}

// A record saved before the base was kept is read as not having one (-1), which no comparison takes; a base of 0 is a
// number like any other, and a record whose numbers cannot be is skipped.
func TestLoadChecksWithoutABase(t *testing.T) {
	cache := t.TempDir()
	writeFile(t, checksPath(cache), `{"tool":"claude","checked":20,"serious":4}
{"tool":"claude","checked":20,"base_in_window":0,"serious":0}
{"tool":"claude","checked":20,"base_in_window":12,"serious":4}
{"tool":"claude","checked":20,"base_in_window":3,"serious":4}
{"tool":"claude","checked":20,"base_in_window":21,"serious":4}
`)
	var got []int
	for _, r := range loadChecks(cache) {
		got = append(got, r.Base)
	}
	if !slices.Equal(got, []int{-1, 0, 12}) {
		t.Errorf("bases %v, want -1, 0 and 12", got)
	}
}

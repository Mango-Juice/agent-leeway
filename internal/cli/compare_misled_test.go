package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// A Codex check made before the "no files edited" correction counts findings that are now given up. Neither as the
// baseline nor as this report's own check may the correction pass for the user's improvement.
func TestCorrectedFindingsAreNoImprovement(t *testing.T) {
	const t2, t3, tier = "v2.1-x+t2", "v2.1-x+t3", "codex:gpt-6.2-astra"
	d1 := day0.AddDate(0, 0, 30)
	// n sessions of one check; the first misled of them hold the untrue finding, judged with ver
	recs := func(name, ver string, n, misled int) (keys []string, raw []py.Value) {
		for i := 0; i < n; i++ {
			k := fmt.Sprintf("codex:%s%02d", name, i)
			rule, quote, verdict := "R2a", "x", "as_intended"
			if i < misled {
				rule, quote, verdict = "R6c", "no files edited", "agent_drift"
			}
			v, err := py.Loads(fmt.Sprintf(`{"run_id":"%s|%s|%s|h","key":%q,"tool":"codex","tier":%q,"model":"gpt-6.2-astra","rubric_version":%q,"error":null,"derived":%q,"ts":1,
				"out":{"verdict":%q,"events":[{"loc":"U1","rule":%q,"cause":"agent_error","size":"major","evidence":[{"loc":"A1","quote":%q}]}]}}`,
				k, tier, ver, k, tier, ver, verdict, verdict, rule, quote))
			if err != nil {
				t.Fatal(err)
			}
			keys, raw = append(keys, k), append(raw, v)
		}
		return keys, raw
	}
	check := func(at time.Time, ver string, keys []string, serious int) report.CheckAgg {
		return report.CheckAgg{Tool: "codex", CheckedAt: at, WindowStart: at.AddDate(0, 0, -30), WindowHours: 720, Checked: len(keys), Base: len(keys), Serious: serious,
			Kinds: map[string]int{"FALSE_DONE": serious}, Tier: tier, Model: "gpt-6.2-astra", Family: report.ModelFamily(tier, "gpt-6.2-astra"), Rubric: ver,
			Rule: 50, Scope: "all", Keys: keys, Source: "s"}
	}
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
		t.Run(name, func(t *testing.T) {
			cache := t.TempDir()
			thenKeys, a := recs("then", c.thenVer, 30, c.thenMisled)
			nowKeys, b := recs("now", c.nowVer, 30, c.nowMisled)
			if err := appendChecks(cache, d1, check(day0, c.thenVer, thenKeys, c.thenMisled), check(d1, c.nowVer, nowKeys, c.nowMisled)); err != nil {
				t.Fatal(err)
			}
			cur := report.RecordsByJudge(b)
			side, why := driftCompare(cache, nil, map[string]string{"codex": "s"}, &pipeline.Tables{}, drift.NewCopies(&pipeline.Tables{}), cur, append(a, b...), d1, 720, map[string]int{}, "all", map[string]any{})
			if (side != nil) != c.compared || !c.compared && why != "cmp_why_judge" {
				t.Errorf("compared %v (%s), want %v", side != nil, why, c.compared)
			}
			// as the only check: a comparison is promised only when the next report can make one
			cache = t.TempDir()
			if err := appendChecks(cache, d1, check(d1, c.nowVer, nowKeys, c.nowMisled)); err != nil {
				t.Fatal(err)
			}
			want := "cmp_first"
			if c.nowMisled > 0 && c.nowVer != t3 {
				want = ""
			}
			if _, why := driftCompare(cache, nil, map[string]string{"codex": "s"}, &pipeline.Tables{}, drift.NewCopies(&pipeline.Tables{}), cur, b, d1, 720, map[string]int{}, "all", map[string]any{}); why != want {
				t.Errorf("the only check: %q, want %q", why, want)
			}
		})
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
	rec := func(key, tier, ver, rule, verdict string) py.Value {
		v, _ := py.Loads(fmt.Sprintf(`{"key":%q,"tool":"codex","tier":%q,"rubric_version":%q,"ts":1,"derived":%q,"out":{"verdict":%q,"events":[{"loc":"U1","rule":%q}]}}`, key, tier, ver, verdict, verdict, rule))
		return v
	}
	failed := func(key, tier, ver string) py.Value {
		v, _ := py.Loads(fmt.Sprintf(`{"key":%q,"tool":"codex","tier":%q,"rubric_version":%q,"ts":2,"error":"timeout"}`, key, tier, ver))
		return v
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
		recs := report.RecordsByJudge(c.raw)
		if got := oneJudgeCovers(oneJudge(recs, c.tier, "v+t3"), recs, c.raw, c.tier, "v+t3"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// judgments of earlier rules count as a check, so the rules in use alone do not cover the window
	now := rec("codex:2", a, drift.CurrentRules, "R2a", "agent_drift")
	for ver, want := range map[string]bool{earlierRules: false, "v2.1-12345678+t3": true} {
		raw := []py.Value{rec("codex:1", a, ver, "R2a", "agent_drift"), now}
		recs := report.RecordsByJudge(raw)
		if got := oneJudgeCovers(oneJudge(recs, a, drift.CurrentRules), recs, raw, a, drift.CurrentRules); got != want {
			t.Errorf("a session judged by %s: %v, want %v", ver, got, want)
		}
	}
}

// 48 sessions checked by Opus 5.5 before the correction, 16 of them given up since. When another judge then checks
// only those 16, their share of serious findings is no check to compare with: a month later the rate would seem to
// have fallen. With one judge throughout, or all 48 checked again, the next check is compared.
func TestChangedJudgeAfterTheCorrection(t *testing.T) {
	const opus56, mixed = "claude:claude-opus-5-6", "checked with more than one judging model"
	of := func(tier string) visitOpts {
		if tier == opus56 {
			return visitOpts{tier: tier, model: "claude-opus-5-6"}
		}
		return visitOpts{}
	}
	for name, c := range map[string]struct {
		tier    string
		stored  bool // the first check left a record, as a release with t2 did
		all     bool // --recheck
		logGone bool // the log of a given-up session was deleted before the second check
		saved   int  // sessions of the second check's record, 0 for no record
	}{
		"the judge changed":                         {opus56, false, false, false, 0},
		"the judge changed, a t2 record":            {opus56, true, false, false, 0},
		"the judge changed, --recheck":              {opus56, false, true, false, 48},
		"the judge changed, --recheck, a t2 record": {opus56, true, true, false, 48},
		"one judge throughout":                      {"claude:opus", false, false, false, 48},
		"one judge throughout, a t2 record":         {"claude:opus", true, false, false, 48},
		"one judge, a given-up session's log gone":  {"claude:opus", false, false, true, 47},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			claudeSettings(t, w.tmp, `{"cleanupPeriodDays": 120}`, day0.AddDate(0, 0, -200))
			w.sessions(day0, 30, 48, "app")
			const t2 = "v2.1-cf92779d+t2"
			corrected, old := *w.rb, *w.rb
			corrected.Version, old.Version = earlierRules, t2
			w.rb = &old // the release that made the first check; it did not know that R6c findings would be given up
			keys := w.check(day0, every(3), visitOpts{noRecord: !c.stored})
			w.rb = &corrected
			w.asReleased()
			b, _ := os.ReadFile(drift.ResultsPath(w.cache))
			_ = os.WriteFile(drift.ResultsPath(w.cache), []byte(strings.ReplaceAll(string(b), `"R2a"`, `"R6c"`)), 0o600)
			if n := len(loadChecks(w.cache)); (n == 1) != c.stored {
				t.Fatalf("%d records of the first check", n)
			}
			again := map[string]bool{}
			for i, k := range keys {
				again[k] = i%3 == 0
			}
			if c.logGone {
				if err := os.Remove(filepath.Join(w.claudeDir, "-tmp-app", strings.TrimPrefix(keys[0], "claude:")+".jsonl")); err != nil {
					t.Fatal(err)
				}
			}
			d1 := day0.Add(time.Hour)
			v := of(c.tier)
			v.again, v.recheck = again, c.all
			w.check(d1, func(i int) bool { return i < 12 }, v)
			recs := slices.DeleteFunc(loadChecks(w.cache), func(r report.CheckAgg) bool { return r.Rubric == t2 })
			if n := len(recs); n != min(c.saved, 1) || n == 1 && recs[0].Checked != c.saved {
				t.Fatalf("saved %+v, want a check of %d", recs, c.saved)
			}
			h, _, _ := w.report(d1)
			if hasCheckCard(h) || strings.Contains(h, mixed) != (c.saved == 0) {
				t.Errorf("the report of the second check: card %v, the reason named %v", hasCheckCard(h), strings.Contains(h, mixed))
			}
			d2 := day0.AddDate(0, 0, 32)
			w.sessions(d2, 30, 48, "app")
			w.check(d2, every(4), of(c.tier))
			if h, _, _ := w.report(d2); hasCheckCard(h) != (c.saved > 0) || strings.Contains(strings.Join(pills(h), " "), "Better") {
				t.Errorf("a month later: %v", pills(h))
			}
		})
	}
}

// Two saved checks and no session given up; then another version, or the same one through its alias, judges only new
// sessions, all serious. The older judge's part of the window alone is not compared: it would leave out the newest
// sessions without a word.
func TestNewJudgeAfterSavedChecks(t *testing.T) {
	const mixed, judge = "checked with more than one judging model", "different judging model or rubric version"
	opus56 := visitOpts{tier: "claude:claude-opus-5-6", model: "claude-opus-5-6"}
	for name, c := range map[string]struct {
		before string // the revision the two checks were made with
		now    visitOpts
		why    string
	}{
		"another version, t2 before": {"+t2", opus56, mixed},
		"another version, t3 before": {"+t3", opus56, mixed},
		"the alias, t2 before":       {"+t2", visitOpts{asked: "claude:opus@latest"}, judge},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			claudeSettings(t, w.tmp, `{"cleanupPeriodDays": 120}`, day0.AddDate(0, 0, -200))
			corrected, old := *w.rb, *w.rb
			corrected.Version, old.Version = earlierRules, strings.TrimSuffix(earlierRules, "+t3")+c.before
			w.rb = &old // the release that made the two checks
			w.sessions(day0, 30, 48, "app")
			w.check(day0, every(2), visitOpts{})
			d1 := day0.AddDate(0, 0, 31)
			w.sessions(d1, 30, 48, "app")
			w.check(d1, every(6), visitOpts{})
			if n := len(loadChecks(w.cache)); n != 2 {
				t.Fatalf("%d checks saved, want 2", n)
			}
			if c.before == "+t2" {
				w.asReleased()
			}
			w.rb = &corrected
			d2 := d1.AddDate(0, 0, 5)
			w.sessions(d2, 4, 15, "app")
			w.check(d2, every(1), c.now)
			if h, _, _ := w.report(d2); hasCheckCard(h) || !strings.Contains(h, c.why) {
				t.Errorf("card %v, the reason named %v: %v", hasCheckCard(h), strings.Contains(h, c.why), pills(h))
			}
		})
	}
}

// All sessions of a window checked again by another version, one of them in vain (a timeout): the check stands for the
// others, in the record and in the report, also when the version was asked for through its alias.
func TestRecheckWithOneFailure(t *testing.T) {
	const tier, model = "claude:claude-opus-5-6", "claude-opus-5-6"
	for _, asked := range []string{"", "claude:opus@latest"} {
		w := newWorld(t)
		claudeSettings(t, w.tmp, `{"cleanupPeriodDays": 120}`, day0.AddDate(0, 0, -200))
		w.sessions(day0, 30, 48, "app")
		w.check(day0, every(2), visitOpts{tier: tier, asked: asked, model: model})
		d1 := day0.AddDate(0, 0, 32)
		w.sessions(d1, 30, 48, "app")
		keys := w.check(d1, every(6), visitOpts{})
		w.fails(keys[1], cmp.Or(asked, tier), d1.Add(time.Minute))
		again := map[string]bool{}
		for i, k := range keys {
			again[k] = i != 1
		}
		d2 := d1.Add(time.Hour)
		w.check(d2, every(6), visitOpts{tier: tier, asked: asked, model: model, again: again})
		recs := loadChecks(w.cache)
		if last := recs[len(recs)-1]; last.Tier != tier || last.Checked != 47 {
			t.Fatalf("%q: saved %+v, want 47 sessions by 5.6", asked, last)
		}
		if h, _, _ := w.report(d2); !hasCheckCard(h) {
			t.Errorf("%q: not compared: %v", asked, pills(h))
		}
	}
}

// A saved check does not stand for sessions that another version has judged since, whether they were the check's own
// (part of a --recheck) or ones its judge had failed on.
func TestCheckedSince(t *testing.T) {
	for _, name := range []string{"part of a recheck", "part of a recheck, the record rebuilt", "sessions that had failed"} {
		w := newWorld(t)
		claudeSettings(t, w.tmp, `{"cleanupPeriodDays": 120}`, day0.AddDate(0, 0, -200))
		w.sessions(day0, 30, 48, "app")
		most := 50
		if name == "sessions that had failed" {
			most = 28 // both checks are chosen alike; the second stops at 28 because the others fail
		}
		w.check(day0, every(2), visitOpts{most: most})
		d1 := day0.AddDate(0, 0, 32)
		w.sessions(d1, 30, 48, "app")
		v := visitOpts{tier: "claude:claude-opus-5-6", model: "claude-opus-5-6", again: map[string]bool{}}
		if name != "sessions that had failed" {
			for _, k := range w.check(d1, every(6), visitOpts{noRecord: name != "part of a recheck"})[:20] {
				v.again[k] = true
			}
		} else {
			keys := w.check(d1, every(6), visitOpts{most: 28})
			for _, s := range w.unchecked() {
				w.fails(s, "claude:opus", d1.Add(time.Minute))
			}
			if len(keys) != 28 {
				t.Fatal(len(keys))
			}
		}
		if h, _, _ := w.report(d1.Add(2 * time.Minute)); !hasCheckCard(h) {
			t.Errorf("%s: the first judge's check is not compared: %v", name, pills(h))
		}
		d2 := d1.Add(time.Hour)
		if n := len(w.check(d2, every(1), v)); n != 20 {
			t.Fatalf("%s: %d judged by the other version, want 20", name, n)
		}
		if h, _, _ := w.report(d2); hasCheckCard(h) || !strings.Contains(h, "checked with more than one judging model") {
			t.Errorf("%s: %v", name, pills(h))
		}
	}
}

// A check of an earlier version (no check record, so rebuilt from its results) that the same judge continued the next
// day: what the later results covered is not known, so nothing is compared, and no other judge or rubric is blamed.
func TestRebuiltCheckContinued(t *testing.T) {
	w := newWorld(t)
	claudeSettings(t, w.tmp, `{"cleanupPeriodDays": 120}`, day0.AddDate(0, 0, -200))
	old := *w.rb
	old.Version = strings.TrimSuffix(w.rb.Version, "+t3")
	w.rb = &old
	w.sessions(day0, 30, 48, "app")
	w.check(day0, every(2), visitOpts{})
	d1 := day0.AddDate(0, 0, 32)
	w.sessions(d1, 30, 60, "app")
	w.check(d1, every(6), visitOpts{most: 50, noRecord: true})
	if h, _, _ := w.report(d1); !hasCheckCard(h) {
		t.Errorf("the rebuilt check is not compared: %v", pills(h))
	}
	d2 := d1.Add(24 * time.Hour)
	if n := len(w.check(d2, every(6), visitOpts{noRecord: true})); n == 0 {
		t.Fatal("nothing was left to continue with")
	}
	h, _, _ := w.report(d2)
	if hasCheckCard(h) || strings.Contains(h, "different judging model or rubric version") || strings.Contains(h, "more than one judging model") {
		t.Errorf("a card or an untrue reason: %v", pills(h))
	}
}

// asReleased takes from the saved checks what a release before t3 did not write.
func (w *world) asReleased() {
	b, _ := os.ReadFile(checksPath(w.cache))
	_ = os.WriteFile(checksPath(w.cache), regexp.MustCompile(`,"last_result":[^,}]+`).ReplaceAll(b, nil), 0o600)
}

// fails stores a judge call that timed out.
func (w *world) fails(key, tier string, at time.Time) {
	f, _ := os.OpenFile(drift.ResultsPath(w.cache), os.O_APPEND|os.O_WRONLY, 0o600)
	defer f.Close()
	fmt.Fprintf(f, `{"run_id":"%s|%s|%s|x","key":%q,"tool":"claude","tier":%q,"rubric_version":%q,"error":"timeout","ts":%d}`+"\n",
		key, tier, w.rb.Version, key, tier, w.rb.Version, at.Unix())
}

// unchecked are the sessions with a log and no result.
func (w *world) unchecked() (keys []string) {
	have := map[string]bool{}
	for _, r := range drift.LoadResults(w.cache) {
		have[r.Get("key").S] = true
	}
	logs, _ := filepath.Glob(filepath.Join(w.claudeDir, "-tmp-app", "*.jsonl"))
	for _, p := range logs {
		if k := "claude:" + strings.TrimSuffix(filepath.Base(p), ".jsonl"); !have[k] {
			keys = append(keys, k)
		}
	}
	return keys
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
		src := map[string]string{"claude": "s", "codex": "s"}
		visit := func(name string, at time.Time) (checks []report.CheckAgg, raw []py.Value) {
			for tool, n := range map[string]int{"claude": c.claude, "codex": c.codex} {
				tier, model, at := "claude:claude-opus-5-6", "claude-opus-5-6", at
				if tool == "codex" {
					tier, model, at = "codex:gpt-6.2-astra", "gpt-6.2-astra", at.Add(-c.apart)
				}
				var keys []string
				for i := range n {
					k := fmt.Sprintf("%s:%s%02d", tool, name, i)
					v, err := py.Loads(fmt.Sprintf(`{"run_id":"%s|%s|v+t3|h","key":%q,"tool":%q,"tier":%q,"model":%q,"rubric_version":"v+t3","error":null,"derived":"as_intended","ts":1,"out":{"verdict":"as_intended","events":[]}}`, k, tier, k, tool, tier, model))
					if err != nil {
						t.Fatal(err)
					}
					keys, raw = append(keys, k), append(raw, v)
				}
				checks = append(checks, report.CheckAgg{Tool: tool, CheckedAt: at, WindowStart: at.AddDate(0, 0, -30), WindowHours: 720, Checked: n, Base: n, Kinds: map[string]int{},
					Tier: tier, Model: model, Family: report.ModelFamily(tier, model), Rubric: "v+t3", Rule: 50, Scope: "all", Keys: keys, Source: "s"})
			}
			return checks, raw
		}
		cache := t.TempDir()
		compare := func(at time.Time, checks []report.CheckAgg, raw, all []py.Value) (*report.CmpSide, string) {
			if err := appendChecks(cache, at, checks...); err != nil {
				t.Fatal(err)
			}
			return driftCompare(cache, nil, src, &pipeline.Tables{}, drift.NewCopies(&pipeline.Tables{}), report.RecordsByJudge(raw), all, at, 720, map[string]int{}, "all", map[string]any{})
		}
		thenChecks, a := visit("then", day0)
		_, why := compare(day0, thenChecks, a, a)
		nowChecks, b := visit("now", d1)
		side, _ := compare(d1, nowChecks, b, append(a, b...))
		if old := slices.Clone(thenChecks); c.apart == 0 { // Claude Code's saved by an earlier version: Codex's alone counts
			for i := range old {
				if old[i].Tool == "claude" {
					old[i].Base = -1
				}
			}
			cache = t.TempDir()
			if _, why := compare(day0, old, a, a); (why == "cmp_first") != (c.codex >= 10) {
				t.Errorf("%+v, Claude Code's of an earlier version: %q", c, why)
			}
			// Claude Code was checked a month before, Codex was not: the next report compares both
			cache = t.TempDir()
			thenChecks = slices.DeleteFunc(thenChecks, func(r report.CheckAgg) bool { return r.Tool == "codex" })
			if err := appendChecks(cache, d1, thenChecks...); err != nil {
				t.Fatal(err)
			}
			if s, _ := compare(d1, nowChecks, b, append(a, b...)); c.claude == 20 && (s == nil || s.Tool != "claude" || s.Other != "codex" || s.OtherWhy != "cmp_first") {
				t.Errorf("%+v, Codex checked for the first time: %+v", c, s)
			}
		}
		if (why == "cmp_first") != c.promised || (side != nil) != c.promised {
			t.Errorf("%+v: promised %q, then compared %v", c, why, side != nil)
		}
	}
}

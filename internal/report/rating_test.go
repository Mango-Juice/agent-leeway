package report

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Cut-offs are inclusive (exactly 10% is good, exactly 5% of spend is good); fewer than 10 sessions that could be judged
// give no drift rating; the overall rating is the worse one. The distance to the next rating counts that a dollar not
// lost is not spent either, and is still an amount past a cut-off by less than a cent.
func TestStatusLevels(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		total, lost           float64
		judged, serious       int
		drift, cost, overall  string
		driftNeeds, costNeeds string
	}{
		{100, 5, 10, 1, "good", "good", "good", "Already Good", "Already Good"},
		{100, 16, 10, 2, "watch", "attention", "attention", "1 fewer for Good", "$1.18 less for Fair, $12 for Good"},
		{100, 0, 9, 9, "na", "good", "good", "Rated from 10 such sessions.", "Already Good"},
		{1000, 145, 0, 0, "na", "watch", "watch", "", "$100 less for Good"},
		{100, 15.001, 0, 0, "na", "attention", "attention", "", "$0.01 less for Fair, $11 for Good"},
		{100, 5.004, 0, 0, "na", "watch", "watch", "", "$0.01 less for Good"},
		{100, 5.02, 0, 0, "na", "watch", "watch", "", "$0.03 less for Good"},
	} {
		st := storyOf(leakReport(c.total, habit("long_break", c.lost, 1)), nil, judged(c.judged, c.serious)...).St
		if st.Drift != c.drift || st.Cost != c.cost || st.Overall != c.overall || c.judged > 0 && !strings.HasPrefix(st.DDrift, c.driftNeeds) || st.DCost != c.costNeeds {
			t.Errorf("$%v of $%v, %d of %d: %+v", c.lost, c.total, c.serious, c.judged, st)
		}
	}
	s := storyOf(nil, nil, judged(9, 9)...)
	if s.St.Cost != "na" || s.St.Overall != "na" {
		t.Errorf("no cost: %+v", s.St)
	}
	lacks(t, "a drift-only report", s.Markdown(), s.T("c_cost"))
}

// A rating is near the line when about 1 in 10 of its serious misses, at least 1, would change it, up or down.
func TestNearCut(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		serious, base int
		near          bool
	}{
		{27, 102, true},  // Poor; 3 fewer is Fair
		{28, 102, true},  // the third one counts
		{29, 102, false}, // Poor by more than that
		{25, 102, true},  // Fair; 3 more is Poor
		{18, 102, false}, // Fair, far from both
		{11, 102, true},  // Fair; 1 fewer is Good
		{10, 102, true},  // Good; 1 more is Fair
		{9, 102, false},
		{0, 10, false}, // 1 more is exactly 10%, still Good
		{0, 9, true},   // never below no misses
		{12, 12, false},
	} {
		if got := nearCut(c.serious, c.base); got != c.near {
			t.Errorf("%d of %d: near %v", c.serious, c.base, got)
		}
	}
}

// The rating says what it is out of, how far the next better one and Good are, and that it is close to the line: that
// only when it is, and not on the page, where the marker shows it.
func TestRatingSaysWhatItRestsOn(t *testing.T) {
	t.Parallel()
	near := storyOf(nil, nil, append(judged(40, 11), withVerdict(noReaction(rec("quiet")), "undeterminable"))...)
	far := storyOf(nil, nil, judged(40, 20)...)
	for name, out := range surfaces(near) {
		out = oneLine(out)
		has(t, name, out, "AI rated 40 of 41 checked", "1 fewer for Fair, 7 for Good")
		if name == "html" {
			has(t, name, out, "11 of 40 (28%)", "Serious misses, rated by AI")
			lacks(t, name, out, near.T("d_near"))
		} else {
			has(t, name, out, "Serious misses in 11 of 40 sessions (28%)", near.T("d_near"))
		}
		lacks(t, name+", 20 of 40", oneLine(surfaces(far)[name]), far.T("d_near"))
	}
}

// With sessions not checked, the line under the rating counts them in, near the line or not, and nothing says it twice.
func TestRatingCountsTheUnchecked(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string]string{"en": "Of 53 sessions, 13 checked, 12 rated by AI", "ko": "세션 53개 중 점검 13개, 판단 가능 12개 기준 (AI 판정)"} {
		for _, serious := range []int{4, 9} {
			recs := append(judged(12, serious), withVerdict(noReaction(rec("quiet")), "undeterminable"))
			s := newStory(Input{Records: recs, Lang: lang, Unjudged: map[string]int{"codex": 40}})
			if s.St.Near != (serious == 4) {
				t.Fatalf("%d serious: near %v", serious, s.St.Near)
			}
			s.M.InWindow = 13
			if got := s.driftLines()[0]; got != s.T("f_drift_basis", "n", 13, "j", 12) {
				t.Errorf("all checked: %q", got)
			}
			s.M.InWindow = 53
			for name, out := range surfaces(s) {
				if strings.Count(oneLine(out), want) != 1 {
					t.Errorf("%s, %d serious, %s: not said once", lang, serious, name)
				}
			}
		}
	}
}

// A share that rounds to a cut-off it is not at has a decimal: "25%" next to "Poor", which starts past 25%, reads wrong.
func TestShareNextToCutOff(t *testing.T) {
	t.Parallel()
	for x, want := range map[float64]string{26.0 / 103: "25.2%", 25.0 / 102: "24.5%", 0.25: "25%", 27.0 / 102: "26%", 0.0966: "9.7%", 0.10004: "10.00%", 0: "0%"} {
		if got := ratePct(x, DriftCuts); got != want {
			t.Errorf("%v: %s, want %s", x, got, want)
		}
	}
}

// The rating rests on the sessions that could be judged: those the person reacted to, with a verdict. A miss in a
// session without a reaction is out of both the count and the base, and is still shown, marked as not rated.
func TestRatingCountsOnlyJudgeableSessions(t *testing.T) {
	t.Parallel()
	recs := judged(10, 0)
	for i := range 2 {
		recs = append(recs, rec("seen"+itoa(i), mistake("again")))
	}
	for i := range 6 {
		recs = append(recs, withVerdict(noReaction(rec("quiet"+itoa(i))), "undeterminable"))
	}
	recs = append(recs, withVerdict(rec("unclear"), "undeterminable"), // a reaction, and still no verdict
		noReaction(rec("miss0", mistake("again"))), noReaction(rec("miss1", askedOnly("only asking"))), noReaction(rec("miss2", askedOnly("only asking"))))

	s := storyOf(nil, nil, recs...)
	if m := s.M; m.J != 22 || m.Base != 12 || s.St.Serious != 2 || s.St.Drift != "watch" {
		t.Fatalf("checked %d, base %d, serious %d, %s; want 22, 12, 2, watch", m.J, m.Base, s.St.Serious, s.St.Drift)
	}
	both, only := s.finding("MISTAKE"), s.finding("ASKED_ONLY")
	if both.Sessions != 3 || both.InBase != 2 || both.Share != 2.0/12 || only.Sessions != 2 || only.InBase != 0 || only.Share != 0 {
		t.Fatalf("in and out of the base: %+v\nonly out of it: %+v", both, only)
	}
	for f, want := range map[*Finding][3]string{
		both: {"In 2 of 12 sessions it made a mistake of its own.", "2 of 12 sessions", "2 / 12"},
		only: {"This came up only in 2 sessions the rating leaves out.", "2 sessions, not rated", "2"},
	} {
		if got := [3]string{s.SizeLine(f), s.unit(f), s.BigNum(f)}; got != want {
			t.Errorf("%s:\n got %q\nwant %q", f.Kind, got, want)
		}
	}
	for name, out := range surfaces(s) {
		has(t, name, out, "2 of 12", "(17%)", "AI rated 12 of 22 checked")
		if name != "terminal" && (!strings.Contains(out, "f-drift-asked-only") || strings.Count(out, "not rated") < 4) {
			t.Errorf("%s: a finding outside the base must stay listed and marked (%d marks)", name, strings.Count(out, "not rated"))
		}
	}
	if len(s.Good) == 0 || s.Good[0].Value != "10 / 12" || s.Good[0].Caption != "10 as asked, 0 slightly off." {
		t.Errorf("going well: %+v", s.Good)
	}
	if got := s.sizeLine(both); !strings.HasPrefix(got, "2 of 12 sessions (+1 not rated)") { // the details name the others
		t.Errorf("details: %q", got)
	}
	var c CheckAgg
	if c.Count(s.M.Records); c.Checked != 22 || c.Base != 12 || c.Serious != 2 || c.Kinds["MISTAKE"] != 2 || c.Kinds["ASKED_ONLY"] != 0 {
		t.Errorf("the saved check counts otherwise than the rating: %+v", c)
	}
}

// Every checked session may be out of the base: no rating and no division by it.
func TestNothingJudgeable(t *testing.T) {
	t.Parallel()
	var recs []py.Value
	for i := range 12 {
		recs = append(recs, noReaction(rec("k"+itoa(i), mistake("q"))))
	}
	s := storyOf(nil, nil, recs...)
	if s.St.Drift != "na" || s.St.Serious != 0 || len(s.Good) > 0 && s.Good[0].Key == "ok" {
		t.Fatalf("%+v %+v", s.St, s.Good)
	}
	for name, out := range surfaces(s) {
		has(t, name, oneLine(out), "No session could be rated")
		lacks(t, name, out, "NaN")
	}
}

// With no drift rating, or none yet, the overall rating is the cost's and every surface says so: with too few sessions
// that could be judged, or with none checked, when it also says how to check them. Nothing reads "0 of 0".
func TestCostOnlyRatingSaysSo(t *testing.T) {
	t.Parallel()
	few := storyOf(leakReport(100, habit("long_break", 2, 1)), nil, judged(9, 9)...)
	if few.St.Overall != "good" {
		t.Fatalf("%+v", few.St)
	}
	for name, out := range surfaces(few) {
		has(t, name, out, few.T("rating_cost_few"))
		lacks(t, name, out, few.T("rating_cost_only"))
	}
	for _, lang := range []string{"en", "ko"} {
		none := newStory(Input{Leak: leakReport(100, habit("long_break", 20, 3)), Lang: lang})
		for name, out := range surfaces(none) {
			has(t, lang+" "+name, out, none.T("drift_none_fact"), none.DriftCmd(), none.T("rating_cost_only"))
			lacks(t, lang+" "+name, out, "0 of 0", "0개 중 0개", none.T("rating.na"))
		}
		if len(none.Good) != 0 {
			t.Errorf("%s: going well claims something without judged sessions", lang)
		}
	}
}

// Under $5 of spend or under 10 sessions (the cost comparison's floors) cost has no rating: the amount is shown with "too
// little to judge yet" and the rule, and neither a comparison nor the promise of one, only the reason. Exactly $5 and 10
// sessions are rated. The model keeps the comparison the caller made.
func TestCostTooLittle(t *testing.T) {
	t.Parallel()
	short := leakReport(100, habit("long_break", 30, 1))
	short.Sessions = short.Sessions[:CmpMinSessions-1]
	for _, c := range []struct {
		name string
		R    *leak.Report
		few  bool
	}{{"small spend", leakReport(1.8, habit("long_break", 0.3, 1)), true}, {"few sessions", short, true}, {"at the floors", leakReport(CmpMinSpend, habit("long_break", 1, 1)), false}} {
		for _, lang := range []string{"en", "ko"} {
			name := lang + " " + c.name
			with := func(cmp *Compare) *Story { return newStory(Input{Leak: c.R, Lang: lang, Compare: cmp}) }
			s := with(nil)
			if want := map[bool]string{true: "na", false: "attention"}[c.few]; s.St.CostFew != c.few || s.St.Cost != want || s.St.Overall != want {
				t.Errorf("%s: %+v", name, s.St)
			}
			compared := with(&Compare{Hours: 720, Cost: &CmpSide{State: "better", Now: 0.05, Prev: 0.12, NNow: 10, NPrv: 12, Pill: true, Base: BasePrior,
				Rows: []CmpRow{{Key: "long_break", Now: 3, Prev: 9}}}})
			first := with(&Compare{Hours: 720, CostWhy: "cmp_first"})
			why, promise := s.T("cmp_why_cost_unrated"), first.cmpWhy("cmp_first", nil)
			if !c.few {
				has(t, name, files(compared)["html"], `<li class="better"`)
				has(t, name, files(first)["html"], promise)
				lacks(t, name, files(compared)["html"]+files(first)["html"], why)
				continue
			}
			for out, text := range surfaces(s) {
				has(t, name+" "+out, strings.ToLower(text), strings.ToLower(s.T("f_cost", "leak", Money(s.M.LeakUSD), "total", Money(s.M.TotalUSD))), strings.ToLower(s.T("rating.na")), "$5", "10")
				if out != "html" { // the card has the rule alone
					has(t, name+" "+out, strings.ToLower(text), strings.ToLower(s.T("cost_few_word")))
				}
				lacks(t, name+" "+out, text, s.T("rating_cost_only"), `class="track"`)
			}
			for out, text := range surfaces(compared) {
				lacks(t, name+" compared, "+out, text, `<li class="better"`, `class="chg`, s.T("cmp_word_better")+", ")
			}
			has(t, name, files(compared)["html"], why)
			has(t, name, files(first)["html"], why)
			lacks(t, name, files(first)["html"], promise)
			if compared.M.Compare.Cost == nil {
				t.Errorf("%s: the model's comparison is gone", name)
			}
		}
	}
}

// The scale on the cards and the rating table name the cut-offs of DriftCuts and CostCuts, inclusive like level().
// A card without a rating has no scale.
func TestCutOffsAreShown(t *testing.T) {
	s := storyOf(leakReport(100, habit("long_break", 8, 1)), nil, judged(10, 1)...)
	ticks := func() string {
		out := ""
		for _, m := range regexp.MustCompile(`<text class="zt" x="([\d.]+)" y="36" text-anchor="middle">([^<]*)</text>`).FindAllStringSubmatch(firstScreen(s), -1) {
			out += m[1] + "=" + m[2] + " "
		}
		return out
	}
	if got, want := ticks(), "74.0=10% 186.5=25% 59.0=5% 179.0=15% "; got != want {
		t.Errorf("cut-offs %q, want %q", got, want)
	}
	has(t, "table", s.HTML(), `<tr><td>Good</td><td>Missed in 10% of sessions or fewer</td><td>5% of spend or less</td></tr><tr><td>Fair</td><td>Up to 25%</td><td>Up to 15%</td></tr><tr><td>Poor</td><td>More than 25%</td><td>More than 15%</td></tr>`)
	lacks(t, "unrated", firstScreen(storyOf(nil, nil, judged(4, 4)...)), `class="zt"`, `class="track"`)

	oldDrift, oldCost := DriftCuts, CostCuts
	defer func() { DriftCuts, CostCuts = oldDrift, oldCost }()
	DriftCuts, CostCuts = [2]float64{0.125, 0.3}, [2]float64{0.07, 0.2}
	if got := ticks(); !strings.HasPrefix(got, "92.8=12.5% 224.0=30% ") {
		t.Errorf("the scale does not follow DriftCuts: %q", got)
	}
	has(t, "table", s.HTML(), "<td>7% of spend or less</td>", "<td>More than 20%</td></tr>")
}

// The first number is the sum of the two serious parts of the bar, and the bar says that both are serious misses.
func TestSeriousAddsUp(t *testing.T) {
	t.Parallel()
	recs := judged(12, 0)
	for i := range 5 {
		r := rec("d"+itoa(i), mistake("x"))
		if i > 2 {
			r = withVerdict(rec("g"+itoa(i), leftOut("x", "")), "prompt_gap")
		}
		recs = append(recs, r)
	}
	s := storyOf(nil, nil, recs...)
	if s.St.Serious != 5 || s.M.Base != 17 {
		t.Fatalf("%d of %d", s.St.Serious, s.M.Base)
	}
	for name, out := range files(s) {
		has(t, name, out, "5 of 17", "(29%)", "Serious miss (request gap only)")
	}
}

// A session with a problem that is not rated is not also one that could not be judged: the groups shown add up to the
// checked sessions, in the sentence over the sessions and in the judge's bar.
func TestGroupsAddUpToChecked(t *testing.T) {
	t.Parallel()
	recs := append(judged(3, 0), noReaction(rec("found", mistake("q"))), rec("rated", mistake("q")), withVerdict(noReaction(rec("quiet")), "undeterminable"))
	for lang, want := range map[string][2]string{
		"en": {"Of 6 checked sessions, 2 had at least one problem (1 not rated), 3 had none, and 1 could not be judged.", "Problem found (not rated)"},
		"ko": {"점검한 세션 6개 중 2개에는 문제가 하나 이상 있었고(그중 1개는 등급 제외), 3개에는 없었고, 1개는 판단할 수 없었습니다.", "문제 있음(등급 제외)"},
	} {
		s := newStory(Input{Records: recs, Lang: lang})
		for name, out := range files(s) {
			has(t, lang+" "+name, out, want[:]...)
		}
		if n := strings.Count(s.Markdown(), s.T("leg.v_undeterminable")); n != 1 {
			t.Errorf("%s: %d lines say it could not be judged, want the bar's alone", lang, n)
		}
		n, v := 0, s.M.Verdicts[0]
		for _, k := range verdictParts {
			n += v.Counts[k]
		}
		if n != v.Total || v.Counts["undeterminable"] != 1 || s.M.Split != [3]int{2, 3, 1} || s.M.FoundUnrated != 1 || s.M.Base != 4 {
			t.Errorf("the bar: %+v, split %v, base %d", v, s.M.Split, s.M.Base)
		}
	}
	for name, out := range surfaces(storyOf(nil, nil, noReaction(rec("found", mistake("q"))))) {
		lacks(t, name+", a session with a problem", out, "1 could not be judged", "No session could be judged")
	}
}

// The cost is said to be at list prices wherever it is rated.
func TestCostIsNotABill(t *testing.T) {
	t.Parallel()
	s := storyOf(leakReport(100, habit("long_break", 9, 3)), nil)
	for name, out := range surfaces(s) {
		has(t, name, out, s.T(map[bool]string{true: "usd_note_term", false: "usd_note"}[name == "terminal"]))
	}
}

// "What is going well" is only what the numbers show; when nothing holds the section is left out.
func TestGoingWell(t *testing.T) {
	t.Parallel()
	good := storyOf(leakReport(100, habit("long_break", 3, 1)), nil, judged(10, 2)...).Good
	if len(good) != 1 || good[0].Key != "ok" {
		t.Fatalf("going well: %+v", good)
	}
	s := storyOf(leakReport(100, habit("long_break", 30, 1)), nil, judged(10, 5)...)
	if len(s.Good) != 0 {
		t.Errorf("%+v", s.Good)
	}
	lacks(t, "nothing holds", s.HTML(), `id="s-good"`)
}

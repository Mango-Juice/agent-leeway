package report

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Undeterminable causes never become findings.
func TestUndeterminableIsNotAFinding(t *testing.T) {
	t.Parallel()
	s := storyOf(nil, nil, rec("a", ev{Loc: "U1", Rule: "R2a", Cause: "undeterminable", Size: "major", Quote: "q"}))
	if len(s.Findings)+len(s.Leftovers) != 0 {
		t.Fatalf("findings: %v", sides(s.Findings))
	}
}

// Three events in two sessions are firm; from Codex sessions alone, one level less, with a note.
func TestConfidence(t *testing.T) {
	t.Parallel()
	for tool, want := range map[string]string{"claude": "firm", "codex": "likely note_codex_only"} {
		f := storyOf(nil, nil, recOf("a", tool, "p", minor(falseDone("q1")), minor(falseDone("q2"))), recOf("b", tool, "p", minor(falseDone("q3")))).finding("FALSE_DONE")
		if got := strings.Join(append([]string{f.Level}, f.Notes...), " "); got != want {
			t.Errorf("%s: %s, want %s", tool, got, want)
		}
	}
}

// The leak-only cards (the end of `leak`): ranked habits by share of spend, at most 3; under 0.5% none.
func TestTopLeaks(t *testing.T) {
	t.Parallel()
	m := storyOf(leakReport(100, habit("long_break", 2, 2), habit("mid_switch", 3, 2), habit("let_repeat", 4, 2), habit("no_map", 5, 2), habit("big_output", 6, 2)), nil).M
	if got := strings.Join(sides(topLeaks(m.Leak)), ","); got != "leak:big_output:measured,leak:no_map:measured,leak:let_repeat:measured" {
		t.Errorf("top: %s", got)
	}
	if top := topLeaks(storyOf(leakReport(100, habit("screenshots", 0.1, 1)), nil).M.Leak); len(top) != 0 {
		t.Errorf("under 0.5%%: %v", sides(top))
	}
}

// A finding shows the advice of the tools it came from (claude, then codex), and counter-evidence only for them. For a
// habit these are the tools with at least 10% of its dollars, automated runs aside, unless all of it is theirs.
func TestPerToolAdvice(t *testing.T) {
	t.Parallel()
	tools := func(f *Finding) string {
		var out []string
		for _, a := range f.Advice {
			out = append(out, a.Tool)
		}
		return strings.Join(out, ",")
	}
	codex, claude := recOf("a", "codex", "p", askedOnly("q")), rec("b", askedOnly("q"))
	if got := tools(storyOf(nil, nil, codex, claude).finding("ASKED_ONLY")); got != "claude,codex" {
		t.Errorf("both tools: %s", got)
	}
	if got := tools(storyOf(nil, nil, codex).finding("ASKED_ONLY")); got != "codex" {
		t.Errorf("codex only: %s", got)
	}
	R := leakReport(100, habit("let_repeat", 4, 3), habit("long_break", 4, 3))
	leaks := func() map[string]*Finding {
		out := map[string]*Finding{}
		for _, f := range storyOf(R, nil).M.Leak {
			out[f.Habit] = f
		}
		return out
	}
	if fs := leaks(); tools(fs["let_repeat"]) != "claude,codex" || tools(fs["long_break"]) != "claude" || len(fs["long_break"].Against) != 1 {
		t.Errorf("habits: %s and %s", tools(fs["let_repeat"]), tools(fs["long_break"]))
	}
	R.Sessions[0].AutoShare = 1
	if got := tools(leaks()["let_repeat"]); got != "codex" {
		t.Errorf("automated runs count: %s", got)
	}
	R = &leak.Report{Habits: []leak.Habit{{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 12, AutoUSD: 9, AutoCount: 12}}, Sessions: []leak.SessionLeak{
		{Tool: "claude", ByCause: map[string]float64{"expiry": 0.5, "repeat": 0.5}, Leak: 1, AutoShare: 0.5},
		{Tool: "codex", ByCause: map[string]float64{"expiry": 9}, Leak: 9, AutoShare: 1}}}
	if got := leakFindings(R)[0].Tools; !slices.Equal(got, []string{"codex"}) {
		t.Errorf("all automated: %v", got)
	}
}

// The fixes leave out agent mistakes, and the worse-rated axis goes first.
func TestFirstThree(t *testing.T) {
	t.Parallel()
	recs := append(judged(10, 1), withVerdict(rec("x", mistake("wrong again, fix it")), "minor_drift"),
		withVerdict(rec("y", mistake("that is wrong too")), "minor_drift"), withVerdict(rec("z", falseDone("it was not done")), "minor_drift"))
	s := storyOf(leakReport(100, habit("long_break", 20, 3)), nil, recs...)
	if len(s.Top) != 2 || s.Top[0].Side != "leak" || s.Top[1].Kind != "FALSE_DONE" {
		t.Fatalf("fixes: %v", sides(s.Top))
	}
}

// Problems of any size are not taken for the serious misses of the rating: the line says how many had a serious one.
func TestSmallOnesAreNamed(t *testing.T) {
	t.Parallel()
	for want, evs := range map[string][2]ev{
		" (all small)": {minor(leftOut("not that one", "")), minor(leftOut("not that one", ""))},
		" (small ones count, 1 had a serious one)": {leftOut("not that one", ""), minor(leftOut("not that one", ""))},
		"": {leftOut("not that one", ""), leftOut("not that one", "")},
	} {
		s := storyOf(nil, nil, rec("a", evs[0]), rec("b", evs[1]))
		if got := s.SizeLine(s.finding("PROMPT")); got != "In 2 of 2 sessions the request left out something you wanted"+want+"." {
			t.Errorf("%q: %q", want, got)
		}
	}
}

// The most expensive session is named by what a person can look up; the total comes before its share.
func TestExpensiveSessionIsNamed(t *testing.T) {
	t.Parallel()
	R := leakReport(100, habit("long_break", 10, 4))
	R.Sessions[0].Project, R.Sessions[0].First = "shop", time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local).UnixNano()
	for usd, want := range map[float64]string{10: "$10.00 in all. All of it in one session (3 Nov, shop).", 6: "$10.00 in all. More than half, $6.00, came from one session (3 Nov, shop).",
		4: "$10.00 in all. $4.00 of it came from one session (3 Nov, shop).", 2: "$10.00 in all."} {
		R.Sessions[0].ByCause = map[string]float64{"expiry": usd}
		s := storyOf(R, nil)
		if h := s.Plain(s.Leak[0]).Hook; !strings.HasSuffix(h, want) {
			t.Errorf("$%v: %q", usd, h)
		}
	}
}

// The part of a habit's cost from automated runs is told apart where the step is to start a new session; when all of it
// is theirs, the step is about them, on the card and in its panel.
func TestAutomatedPartOfBreaks(t *testing.T) {
	t.Parallel()
	of := func(key string, auto int) (*Story, *Finding, Plain) {
		h := habit(key, 9, 12)
		h.AutoUSD, h.AutoCount = 9*float64(auto)/12, auto
		s := storyOf(leakReport(100, h), nil)
		return s, s.Top[0], s.Plain(s.Top[0])
	}
	if s, _, p := of("long_break", 4); !strings.Contains(p.Hook, s.T("auto_part", "usd", "$3.00")) || p.Action != s.T("pl.long_break.action") {
		t.Errorf("a part: %+v", p)
	}
	s, f, p := of("long_break", 12)
	if !strings.Contains(p.Hook, s.T("auto_all")) || p.Action != s.T("pl.automation.action") {
		t.Errorf("all: %+v", p)
	}
	steps, _, _ := strings.Cut(s.evidenceBody(f, nil), "<details")
	has(t, "panel", steps, E(s.T("pl.automation.action")))
	lacks(t, "panel", steps, E(s.X.Action(f.Advice[0])))
	if _, _, p = of("let_repeat", 4); strings.Contains(p.Hook, "automated") {
		t.Errorf("a habit whose step is another: %q", p.Hook)
	}
}

// Two tools with the same step: said once, without their names, with an example; the evidence about drafted lines only
// next to one; the same problem has one name in the bars and in the session list.
func TestOneStepForBothTools(t *testing.T) {
	t.Parallel()
	e := ev{Loc: "U2", Rule: "R2a", Cause: missing, Size: "major", Quote: "not that one"}
	s := storyOf(nil, nil, rec("a", e), recOf("b", "codex", "p", e))
	f := s.finding("PROMPT")
	body := s.evidenceBody(f, nil)
	if len(f.Advice) != 2 || strings.Count(body, s.X.Action(f.Advice[0])) != 1 || len(f.Against) == 0 {
		t.Errorf("%s", body)
	}
	has(t, "panel", body, E(s.T("pl.PROMPT.eg")))
	lacks(t, "panel", body, `<p class="tooldo"><span class="tool">`, `class="against"`)
	row := s.sessionRow(s.M.Records[0])
	has(t, "session list", row, E(s.T("prob.PROMPT")))
	lacks(t, "session list", row, E(s.X.Rule("R2a")))
}

// Markdown gives each tool's step, as the HTML panel does.
func TestStepsInBothFiles(t *testing.T) {
	t.Parallel()
	s := storyOf(leakReport(100, habit("let_repeat", 9, 3)), nil)
	for name, out := range files(s) {
		for _, a := range s.Top[0].Advice {
			has(t, name, out, s.X.Action(a))
		}
	}
}

// The times on the long-break card are the ones the catalogue's advice gives for each tool.
func TestCacheLimitsMatchAdvice(t *testing.T) {
	t.Parallel()
	digits := func(s string) string {
		return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' }), " ")
	}
	for _, lang := range []string{"en", "ko"} {
		s := fullStory(lang)
		for _, tool := range []string{"claude", "codex"} {
			f := &Finding{Side: "leak", Habit: "long_break", AdviceID: "leak.long_break", Tools: []string{tool}}
			Advise(f, s.M.Advice)
			act := advice.Pick(f.Advice[0].A.Action, lang)
			if got := digits(s.cacheLimits(f.Tools)); got == "" || got != digits(act) {
				t.Errorf("%s %s: %v on the card, %q", lang, tool, got, act)
			}
		}
	}
}

// Evidence: one case per session, readable quotes only.
func TestPickEvents(t *testing.T) {
	t.Parallel()
	at := func(loc string, e ev) ev { e.Loc = loc; return e }
	s := storyOf(nil, nil,
		rec("a", at("U1", mistake("https://example.com/x")), at("U2", mistake("please fix the failing test")), at("U3", minor(mistake("and the other failing test")))),
		rec("b", mistake("docs/plan.md")))
	if evs := PickEvents(s.Findings[0], 3); len(evs) != 1 || evs[0].Loc != "U2" {
		t.Fatalf("picked %d", len(evs))
	}
}

// One judge: one strip and no do-not-compare line; two: both.
func TestJudges(t *testing.T) {
	t.Parallel()
	one := storyOf(nil, nil, judged(5, 1)...)
	lacks(t, "one judge", one.HTML(), one.T("judge_note"))
	h := files(storyOf(nil, nil, append(judged(5, 1), withVerdict(recOf("c1", "codex", "p"), "as_intended"))...))["html"]
	has(t, "two judges", h, one.T("judge_note"), `<span>· As asked 1</span>`)
	if strings.Count(one.HTML(), `class="jrow"`) != 1 || strings.Count(h, `class="jrow"`) != 1 {
		t.Error("a strip for one kind of result")
	}
}

// A tool judged by two models is named once and so is each model: on the terminal's one line, or over the models' own lines.
func TestToolWithTwoJudgesNamedOnce(t *testing.T) {
	t.Parallel()
	recs := []py.Value{withVerdict(recOf("c", "codex", "p"), "as_intended")}
	for i, tier := range []string{"claude:claude-opus-5-5", "claude:claude-opus-5-6"} {
		recs = append(recs, set(rec("a"+itoa(i)), "derived", "as_intended", "tier", tier))
	}
	s := storyOf(nil, nil, recs...)
	if parts := byTool(s.M.Verdicts); len(parts) != 2 || len(parts[0]) != 2 {
		t.Fatalf("%+v", s.M.Verdicts)
	}
	for name, out := range surfaces(s) {
		out = tagRe.ReplaceAllString(out, "") // what is read, without the bars' labels
		if strings.Count(out, "Claude Opus 5.5") != 1 || strings.Count(out, "Claude Code · judged by") > 1 {
			t.Errorf("%s: a judge is named more than once:\n%s", name, out)
		}
	}
}

// A judge measured with one version of the rules is not said to be measured with another. What it judged with its own
// version, or by a rubric of the user's own, says nothing of it.
func TestJudgeNotMeasuredWithTheRules(t *testing.T) {
	t.Parallel()
	const v21, v22 = "v2.1-cf92779d+t3", drift.CurrentRules
	for _, c := range []struct {
		tier, source string
		vers         []string
		want         bool
	}{
		{"claude:opus", "bundled", []string{v21}, false},
		{"claude:opus", "bundled", []string{v22}, true},
		{"claude:opus", "bundled", []string{v21, v22}, true},
		{"claude:opus", "custom", []string{"v2.2-12345678+t4"}, false},
		{"claude:claude-opus-5-6", "bundled", []string{v21, v22}, false},
		{"codex:gpt-6.2-astra", "bundled", []string{v21, v22}, false},
		{"agy:gemini-4-neon-medium", "bundled", []string{v22}, true},
	} {
		var recs []py.Value
		tool, _, _ := strings.Cut(c.tier, ":")
		for i, v := range c.vers {
			recs = append(recs, set(recOf("k"+itoa(i), tool, "p"), "tier", c.tier, "rubric_version", v, "rubric_source", c.source))
		}
		for lang, note := range map[string]string{"en": "(accuracy with rules v2.2 not measured yet)", "ko": "(규칙집 v2.2로는 정확도를 아직 재지 않음)"} {
			for form, out := range files(newStory(Input{Records: recs, Lang: lang})) {
				if strings.Contains(out, note) != c.want {
					t.Errorf("%s, %s, %v: %q shown %v, want %v", form, c.tier, c.vers, note, !c.want, c.want)
				}
				lacks(t, form+" "+c.tier, out, "(accuracy not measured yet)", "(정확도는 아직 재지 않음)")
			}
		}
	}
}

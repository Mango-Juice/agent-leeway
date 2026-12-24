package report

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func surfaces(s *Story) map[string]string {
	return map[string]string{"html": html.UnescapeString(s.HTML()), "md": s.Markdown(), "terminal": strings.Join(strings.Fields(s.Terminal("", "")), " ")}
}

// A session with a problem that is not rated is not also one that could not be judged: the groups shown add up to the
// checked sessions, in the sentence over the sessions and in the judge's bar.
func TestGroupsAddUpToChecked(t *testing.T) {
	t.Parallel()
	e := ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "q"}
	recs := append(judged(t, 3, 0), noReaction(rec(t, "found", "claude", "p", e)), rec(t, "rated", "claude", "p", e), withVerdict(noReaction(rec(t, "quiet", "claude", "p")), "undeterminable"))
	for lang, want := range map[string][2]string{
		"en": {"Of 6 checked sessions, 2 had at least one problem (1 not rated), 3 had none, and 1 could not be judged.", "Problem found (not rated)"},
		"ko": {"점검한 세션 6개 중 2개에는 문제가 하나 이상 있었고(그중 1개는 등급 제외), 3개에는 없었고, 1개는 판단할 수 없었습니다.", "문제 있음(등급 제외)"},
	} {
		s := NewStory(NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang}))
		for name, out := range surfaces(s) {
			if name != "terminal" && (!strings.Contains(out, want[0]) || !strings.Contains(out, want[1])) {
				t.Errorf("%s %s: the groups are not told apart", lang, name)
			}
			if n := strings.Count(out, s.T("leg.v_undeterminable")); name == "md" && n != 1 {
				t.Errorf("%s: %d lines say it could not be judged, want the bar's alone", lang, n)
			}
		}
		n := 0
		for _, k := range verdictParts {
			n += s.M.Verdicts[0].Counts[k]
		}
		if v := s.M.Verdicts[0]; n != v.Total || v.Counts["undeterminable"] != s.M.Split[SplitUnclear] {
			t.Errorf("the bar: %+v, split %v", v, s.M.Split)
		}
	}
	one := storyOf(t, nil, nil, noReaction(rec(t, "found", "claude", "p", e)))
	for name, out := range surfaces(one) {
		if strings.Contains(out, "1 could not be judged") || strings.Contains(out, "No session could be judged") {
			t.Errorf("%s: a session with a problem is said not to be judged", name)
		}
	}
}

// A tool judged by two models is named once and so is each model: on the terminal's one line, or over the models' own lines.
func TestToolWithTwoJudgesNamedOnce(t *testing.T) {
	t.Parallel()
	var recs []py.Value
	for i, tier := range []string{"claude:claude-opus-5-5", "claude:claude-opus-5-6"} {
		r := withVerdict(rec(t, "a"+itoa(i), "claude", "p"), "as_intended")
		r.O.Set("tier", py.String(tier))
		recs = append(recs, r)
	}
	recs = append(recs, withVerdict(rec(t, "c", "codex", "p"), "as_intended"))
	s := storyOf(t, nil, nil, recs...)
	parts := byTool(s.M.Verdicts)
	if len(parts) != 2 || len(parts[0]) != 2 {
		t.Fatalf("%+v", s.M.Verdicts)
	}
	for name, out := range surfaces(s) {
		names := regexp.MustCompile(`(?s)<[^>]*>`).ReplaceAllString(out, "") // what is read, without the bars' labels
		if strings.Count(names, "Claude Opus 5.5") != 1 || strings.Count(names, "Claude Code · judged by") > 1 {
			t.Errorf("%s: a judge is named more than once:\n%s", name, out)
		}
	}
}

// A theme whose member outside the period cites a rule of a file offers no draft of that rule.
func TestThemeOfAFileRuleOutsideThePeriod(t *testing.T) {
	t.Parallel()
	e := func(iloc string) ev {
		return ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: iloc, IQuote: "keep the table layout", Quote: "again"}
	}
	shown := []py.Value{rec(t, "a", "claude", "p", e("U1")), rec(t, "b", "claude", "p", e("U1"))}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "Keep the table layout", "events": ["claude:a#0", "claude:b#0", "claude:c#0"], "draft_rule": "Keep the table layout."}]}`)
	for iloc, offered := range map[string]bool{"U1": true, "I1": false} {
		gs := drift.MarkFileRules([]py.Value{g}, append([]py.Value{rec(t, "c", "claude", "p", e(iloc))}, shown...))
		if got := boxes(storyOf(t, nil, gs, shown...)); strings.Contains(got, "Keep the table layout.") != offered {
			t.Errorf("%s: offered %q", iloc, got)
		}
	}
}

// Whether a message was the correction does not depend on which of a problem's places the period shows.
func TestThenDoesNotDependOnThePeriod(t *testing.T) {
	t.Parallel()
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U6", Rule: "R2a", Cause: "agent_error", Size: "major", ILoc: "U2", IQuote: "only the title"}), "U6: the title again")
	e := r.Get("out").Get("events").A[0]
	if ev := storyOf(t, nil, nil, r).M.Records[0].Events[0]; !ev.After {
		t.Error("a correction of an earlier request is after")
	}
	e.O.Set(drift.JudgedLocField, py.String("U2"))
	e.O.Set("locs", py.Value{K: py.Arr, A: []py.Value{py.String("U6")}})
	if ev := storyOf(t, nil, nil, r).M.Records[0].Events[0]; ev.After {
		t.Error("the place the judge gave is the request's own")
	}
}

// Sessions that wait for a new check are not said to be never checked.
func TestOutdatedAreSaid(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 12} {
		m := NewModel(Input{Records: judged(t, n, 0), Advice: advice.Builtin(), Lang: "en", Unjudged: map[string]int{"codex": 3}})
		m.Outdated = map[string]int{"codex": 2}
		for name, out := range surfaces(NewStory(m)) {
			if !strings.Contains(out, "3 Codex sessions in this period. Of all of these, 2 were checked before, but Leeway now reads their logs more accurately, so they need a new check.") {
				t.Errorf("%d judged, %s: not said", n, name)
			}
		}
	}
	// the message says what is true of them: they were checked, and have no result that stands; else it is as ever
	for lang, want := range map[string][2]string{
		"en": {"3 are not checked yet.", "3 have no in-depth result yet."},
		"ko": {"세션 3개는 아직 확인하지 않았습니다.", "세션 3개는 아직 정밀 점검 결과가 없습니다."},
	} {
		for again, n := range []int{0, 2} {
			m := NewModel(Input{Records: judged(t, 2, 0), Advice: advice.Builtin(), Lang: lang, Unjudged: map[string]int{"codex": 3}})
			m.Outdated = map[string]int{"codex": n}
			s := NewStory(m)
			if !strings.HasSuffix(s.PartsLine(), want[again]) {
				t.Errorf("%s, %d checked before: %q", lang, n, s.PartsLine())
			}
		}
	}
}

// One session is spoken of in the singular.
func TestOneNotChecked(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string]string{"en": " 1 is not checked yet.", "ko": " 세션 1개는 아직 확인하지 않았습니다."} {
		m := NewModel(Input{Records: judged(t, 2, 0), Advice: advice.Builtin(), Lang: lang, Unjudged: map[string]int{"codex": 1}})
		if l := NewStory(m).PartsLine(); !strings.HasSuffix(l, want) {
			t.Errorf("%s: %q", lang, l)
		}
	}
}

// Sessions that went on after their check are counted in one line, and only when there are any.
func TestSessionsThatWentOnAreSaid(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string][3]string{
		"en": {"after its check", "1 checked session went on after its check.", "2 checked sessions went on after their check."},
		"ko": {"이어진 세션이", "이어진 세션이 1개 있습니다.", "이어진 세션이 2개 있습니다."},
	} {
		for n, line := range want {
			m := NewModel(Input{Records: judged(t, 2, 0), Advice: advice.Builtin(), Lang: lang})
			m.WentOn = n
			for name, out := range surfaces(NewStory(m)) {
				if strings.Contains(out, line) != (n > 0) {
					t.Errorf("%s, %s, %d sessions: %q", lang, name, n, line)
				}
			}
		}
	}
}

// Every cent of the total has a row, however small its part is.
func TestCostRowsAddUp(t *testing.T) {
	t.Parallel()
	R := leakReport(5000, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 900, Count: 12})
	s := storyOf(t, R, nil)
	s.M.LeakUSD = 900.04
	_, rows := s.PictureRows()
	if sum := rows[0].Value + rows[len(rows)-1].Value; len(rows) != 2 || !rows[1].Other || fmt.Sprintf("%.2f", sum) != "900.04" {
		t.Errorf("%+v", rows)
	}
}

// A habit all of whose cost is from automated runs names the tool that had it, and gives their step alone.
func TestAllAutomatedNamesItsTool(t *testing.T) {
	t.Parallel()
	R := &leak.Report{Sessions: []leak.SessionLeak{
		{Tool: "claude", ByCause: map[string]float64{"expiry": 0.5, "repeat": 0.5}, Leak: 1, AutoShare: 0.5},
		{Tool: "codex", ByCause: map[string]float64{"expiry": 9}, Leak: 9, AutoShare: 1}}}
	if got := habitTools(R, []string{"expiry"}, false, true); len(got) != 1 || got[0] != "codex" {
		t.Errorf("tools %v", got)
	}
	s := storyOf(t, leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 12, AutoUSD: 9, AutoCount: 12}), nil)
	f := s.Top[0]
	if b := html.UnescapeString(s.evidenceBody(f, nil, false)); !strings.Contains(b, s.T("pl.automation.action")) || strings.Contains(regexp.MustCompile(`(?s)<details.*`).ReplaceAllString(b, ""), s.X.Action(f.Advice[0])) {
		t.Error("the panel gives another step than the card")
	}
}

// A skill picked in Codex is shown by its name, without the path of its file.
func TestSkillLinkShowsItsName(t *testing.T) {
	t.Parallel()
	s := storyOf(t, nil, nil, rec(t, "a", "codex", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "[$tidy:tidy](/home/x/skills/tidy/SKILL.md) use it", Quote: "again"}))
	if q := s.M.Records[0].Events[0].InstrQuote; q != "$tidy:tidy use it" {
		t.Errorf("%q", q)
	}
}

// Markdown gives each tool's step, as the HTML panel does.
func TestMarkdownHasTheSteps(t *testing.T) {
	t.Parallel()
	s := storyOf(t, leakReport(100, leak.Habit{Habit: "let_repeat", Causes: []string{"repeat", "fail"}, USD: 9, Count: 3}), nil)
	for _, a := range s.Top[0].Advice {
		act := s.X.Action(a)
		if !strings.Contains(s.Markdown(), act) || !strings.Contains(html.UnescapeString(s.HTML()), act) {
			t.Errorf("%s: %q is not in both", a.Tool, act)
		}
	}
}

// A session judged again after the grouping says nothing about the theme it was in.
func TestRejudgedMemberDoesNotMarkTheTheme(t *testing.T) {
	t.Parallel()
	r := rec(t, "c", "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "I1", IQuote: "run the tests", Quote: "again"})
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 5, "themes": [{"tool": "claude", "label": "L", "events": ["claude:c#0"]}]}`)
	for ts, want := range map[string]bool{"4": true, "6": false} {
		v, _ := py.Loads(ts)
		r.O.Set("ts", v)
		if got := drift.MarkFileRules([]py.Value{g}, []py.Value{r})[0].Get("themes").A[0].Get(drift.InFileField).Truthy(); got != want {
			t.Errorf("judged at %s: %v", ts, got)
		}
	}
}

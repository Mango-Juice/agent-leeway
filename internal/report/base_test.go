package report

import (
	"html"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func noReaction(r py.Value) py.Value {
	r.Get("out").O.Set("no_user_reaction", py.Value{K: py.Bool, B: true})
	return r
}

// The rating rests on the sessions that could be judged: those the person reacted to, with a verdict. A miss in a
// session without a reaction is out of both the count and the base, and is still shown, marked as not rated.
func TestRatingCountsOnlyJudgeableSessions(t *testing.T) {
	t.Parallel()
	broke := ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "again"}
	asked := ev{Loc: "U1", Rule: "R3a", Cause: "agent_error", Size: "major", Quote: "only asking"}
	recs := judged(t, 10, 0)
	for i := range 2 {
		recs = append(recs, rec(t, "seen"+itoa(i), "claude", "p", broke))
	}
	for i := range 6 {
		recs = append(recs, withVerdict(noReaction(rec(t, "quiet"+itoa(i), "claude", "p")), "undeterminable"))
	}
	recs = append(recs, withVerdict(rec(t, "unclear", "claude", "p"), "undeterminable"), // a reaction, and still no verdict
		noReaction(rec(t, "miss0", "claude", "p", broke)), noReaction(rec(t, "miss1", "claude", "p", asked)), noReaction(rec(t, "miss2", "claude", "p", asked)))

	s := storyOf(t, nil, nil, recs...)
	if m := s.M; m.J != 22 || m.Base != 12 || s.St.Serious != 2 || s.St.Drift != "watch" {
		t.Fatalf("checked %d, base %d, serious %d, %s; want 22, 12, 2, watch", m.J, m.Base, s.St.Serious, s.St.Drift)
	}
	both, only := find(s.Findings, "MISTAKE"), find(s.Findings, "ASKED_ONLY")
	if both == nil || both.Sessions != 3 || both.InBase != 2 || both.Share != 2.0/12 {
		t.Fatalf("in and out of the base: %+v", both)
	}
	if only == nil || only.Sessions != 2 || only.InBase != 0 || only.Share != 0 {
		t.Fatalf("only out of the base: %+v", only)
	}
	for f, want := range map[*Finding][3]string{
		both: {"In 2 of 12 sessions it made a mistake of its own.", "2 of 12 sessions", "2 / 12"},
		only: {"This came up only in 2 sessions the rating leaves out.", "2 sessions, not rated", "2"},
	} {
		if got := [3]string{s.SizeLine(f), s.unit(f), s.BigNum(f)}; got != want {
			t.Errorf("%s:\n got %q\nwant %q", f.Kind, got, want)
		}
	}
	h, md, term := html.UnescapeString(s.HTML()), s.Markdown(), strings.Join(strings.Fields(s.Terminal("", "")), " ")
	for name, x := range map[string]string{"html": h, "md": md, "terminal": term} {
		fact := map[bool]string{true: "2 of 12 (17%)", false: "Serious misses in 2 of 12 sessions (17%)"}[name == "html"]
		if !strings.Contains(x, fact) || !strings.Contains(x, "AI rated 12 of 22 checked") {
			t.Errorf("%s: the grade does not say what it is out of", name)
		}
	}
	for name, x := range map[string]string{"html": h, "md": md} {
		if !strings.Contains(x, "f-drift-asked-only") || strings.Count(x, "not rated") < 4 {
			t.Errorf("%s: a finding outside the base must stay listed and marked (%d marks)", name, strings.Count(x, "not rated"))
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
		recs = append(recs, noReaction(rec(t, "k"+itoa(i), "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "q"})))
	}
	s := storyOf(t, nil, nil, recs...)
	if s.St.Drift != "na" || s.St.Serious != 0 || len(s.Good) > 0 && s.Good[0].Key == "ok" {
		t.Fatalf("%+v %+v", s.St, s.Good)
	}
	for _, x := range []string{s.HTML(), s.Markdown(), s.Terminal("", "")} {
		if strings.Contains(x, "NaN") || !strings.Contains(strings.Join(strings.Fields(x), " "), "No session could be rated") {
			t.Error("a report with an empty base")
		}
	}
}

// A finding keeps its place in the stored record when others before it were taken out: a stored grouping names it so.
func TestEventKeepsItsStoredPlace(t *testing.T) {
	t.Parallel()
	r := rec(t, "a", "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "minor", Quote: "q"})
	r.Get("out").Get("events").A[0].O.Set("stored_idx", py.Value{K: py.Int, I: 3})
	if recs, _ := Records([]py.Value{r}, 0); recs[0].Events[0].Idx != 3 {
		t.Errorf("place %d, want 3", recs[0].Events[0].Idx)
	}
}

// With too few sessions that could be judged the overall rating is the cost's, and every surface says so.
func TestCostOnlyRatingSaysSo(t *testing.T) {
	t.Parallel()
	s := storyOf(t, leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 2, Count: 1}), nil, judged(t, 9, 9)...)
	if s.St.Overall != "good" {
		t.Fatalf("%+v", s.St)
	}
	for name, x := range map[string]string{"html": s.HTML(), "md": s.Markdown(), "terminal": s.Terminal("", "")} {
		if !strings.Contains(x, s.T("rating_cost_few")) || strings.Contains(x, s.T("rating_cost_only")) {
			t.Errorf("%s: the rating does not say what it rests on", name)
		}
	}
}

// With nothing rated the picture says so in its first sentence, and draws no empty bar.
func TestNothingRatedInThePicture(t *testing.T) {
	t.Parallel()
	e := ev{Loc: "U1", Rule: "R3a", Cause: "agent_error", Size: "major", Quote: "only asking"}
	for n, want := range map[int]string{1: "Acted instead of answering, in 1 session that is not rated.", 2: "Acted instead of answering, in 2 sessions that are not rated."} {
		var recs []py.Value
		for i := range n {
			recs = append(recs, noReaction(rec(t, "u"+itoa(i), "claude", "p", e)))
		}
		s := storyOf(t, nil, nil, recs...)
		h, md := s.HTML(), s.Markdown()
		if !strings.Contains(h, want) || !strings.Contains(md, want) {
			t.Errorf("%d: no %q", n, want)
		}
		if strings.Contains(h, `<span class="bt"`) || strings.Contains(h+md, "Each bar counts") {
			t.Errorf("%d: a bar or its caption for a problem with nothing rated", n)
		}
		// next to a rated problem only that one has a bar
		h = storyOf(t, nil, nil, append(recs, withVerdict(rec(t, "r", "claude", "p", ev{Loc: "U1", Rule: "R6c", Cause: "agent_error", Size: "major", Quote: "x"}), "agent_drift"))...).HTML()
		if strings.Count(h, `<span class="bt"`) != 1 || !strings.Contains(h, "Each bar counts") {
			t.Errorf("%d: %d bars, want 1", n, strings.Count(h, `<span class="bt"`))
		}
	}
}

// Problems found only outside the base: the picture starts with the one in most sessions, and the hook marks them.
func TestUnratedFindingsInOrder(t *testing.T) {
	t.Parallel()
	recs := []py.Value{noReaction(rec(t, "a", "claude", "p", ev{Loc: "U1", Rule: "R3a", Cause: "agent_error", Size: "major", Quote: "only asking"}))}
	for i := range 5 {
		recs = append(recs, noReaction(rec(t, "m"+itoa(i), "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "q"})))
	}
	s := storyOf(t, nil, nil, recs...)
	if rows, _ := s.PictureRows(); len(rows) != 2 || rows[0].F.Kind != "MISTAKE" {
		t.Errorf("rows %+v", rows)
	}
	if h := s.Plain(find(s.Findings, "ASKED_ONLY")).Hook; h != "This came up only in 1 session the rating leaves out." {
		t.Errorf("hook %q", h)
	}
}

// The sentence over a theme counts its own sessions, rated or not; the one over the finding only the rated ones.
func TestUnratedSessionsInFixText(t *testing.T) {
	t.Parallel()
	recs := judged(t, 10, 10)
	for i := range 5 {
		r := rec(t, "m"+itoa(i), "claude", "p", ev{Loc: "U1", Rule: "R1a", Cause: "missing_or_ambiguous_instruction", Size: "minor", Quote: "q" + itoa(i), Fix: "Say: q" + itoa(i)})
		if i > 1 {
			r = noReaction(r)
		}
		recs = append(recs, r)
	}
	s := storyOf(t, nil, nil, recs...)
	f := find(s.Findings, "PROMPT")
	if _, got := s.ThingText(f, s.Thing(f)); got != "In 2 of 12 sessions the request left out something you wanted (all small)." {
		t.Errorf("example: %q", got)
	}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [
		{"tool": "claude", "label": "Tests must pass", "events": ["claude:m0#0", "claude:m1#0", "claude:m2#0"], "draft_rule": "Run the tests."}]}`)
	s = storyOf(t, nil, []py.Value{g}, recs...)
	f = find(s.Findings, "PROMPT")
	th := s.Thing(f)
	if th == nil || th.Mode != "theme" {
		t.Fatalf("%+v", th)
	}
	if got := s.WithinLine(f, th); got != "The same request, in at least 3 sessions (some not rated):" {
		t.Errorf("theme: %q", got)
	}
	for i := 10; i < len(recs); i++ {
		recs[i] = noReaction(recs[i])
	}
	s = storyOf(t, nil, []py.Value{g}, recs...)
	f = find(s.Findings, "PROMPT")
	if got := s.WithinLine(f, s.Thing(f)); f.InBase != 0 || got != "The same request, in at least 3 sessions:" {
		t.Errorf("theme, none rated: %q", got)
	}
}

// The checked sessions fall into three parts that add up, also when something was found in a session the rating leaves
// out: the verdict counts put it with those nothing could be said about.
func TestSplitAddsUp(t *testing.T) {
	t.Parallel()
	broke := ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "again"}
	m := model(t, nil, rec(t, "found", "claude", "p", broke), noReaction(rec(t, "quietly", "claude", "p", broke)), withVerdict(rec(t, "fine", "codex", "p"), "as_intended"),
		withVerdict(noReaction(rec(t, "quiet", "claude", "p")), "undeterminable"))
	if m.Split != [3]int{2, 1, 1} || m.FoundUnrated != 1 || m.J != 4 || m.Base != 2 {
		t.Errorf("split %v of %d, %d found outside the base of %d", m.Split, m.J, m.FoundUnrated, m.Base)
	}
}

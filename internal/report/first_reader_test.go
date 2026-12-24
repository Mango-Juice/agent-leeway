package report

import (
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// What a reader who sees the report for the first time takes for something else.

func outs(s *Story) map[string]string {
	return map[string]string{"html": strings.ReplaceAll(s.HTML(), "&#39;", "'"), "md": s.Markdown(), "terminal": strings.Join(strings.Fields(s.Terminal("", "")), " ")}
}

// A dollar not lost is not spent either, so the total shrinks too: after saving the named amount the share is Good.
func TestDollarsToGood(t *testing.T) {
	t.Parallel()
	s := storyOf(t, leakReport(1000, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 145, Count: 9}), nil)
	if s.St.DCost != s.T("d_good_cost", "usd", "$100") {
		t.Fatal(s.St.DCost)
	}
	if left := (145.0 - 100) / (1000 - 100); level(left, CostCuts) != "good" {
		t.Errorf("%v is not Good", left)
	}
}

// The cost is said to be at list prices wherever it is rated.
func TestCostIsNotABill(t *testing.T) {
	t.Parallel()
	s := storyOf(t, leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 3}), nil)
	for name, x := range outs(s) {
		want := s.T("usd_note")
		if name == "terminal" {
			want = s.T("usd_note_term")
		}
		if !strings.Contains(x, want) {
			t.Errorf("%s: no price note", name)
		}
	}
}

// Problems of any size are not taken for the serious misses of the rating: the line says how many had a serious one.
func TestSmallOnesAreNamed(t *testing.T) {
	t.Parallel()
	for sizes, want := range map[[2]string]string{{"minor", "minor"}: "sz_small_all", {"major", "minor"}: "sz_small", {"major", "major"}: ""} {
		var recs []py.Value
		for i, size := range sizes {
			recs = append(recs, rec(t, "s"+itoa(i), "claude", "p", ev{Loc: "U2", Rule: "R2a", Cause: "missing_or_ambiguous_instruction", Size: size, Quote: "not that one"}))
		}
		s := storyOf(t, nil, nil, recs...)
		f := find(s.Findings, "PROMPT")
		if f == nil {
			f = find(s.Leftovers, "PROMPT")
		}
		small := ""
		if want != "" {
			small = s.T(want, "k", 1)
		}
		if got := s.SizeLine(f); got != s.T("sz.PROMPT", "s", 2, "j", 2, "small", small) {
			t.Errorf("%v: %q", sizes, got)
		}
	}
}

// Harm that is hard to undo and was never put right has a line on the first screen that leads to its session; put right,
// or not marked by the judge, it has none.
func TestOpenHarmIsOnTheFirstScreen(t *testing.T) {
	t.Parallel()
	mk := func(harm, res string) *Story {
		r := rec(t, "0123456789ab", "codex", "p", ev{Loc: "U1", Rule: "R6b", Cause: "instruction_violation", Size: "major", Quote: "go", Summary: "The table was deleted without a copy."})
		e := r.Get("out").Get("events").A[0]
		e.O.Set("irreversible_harm", py.String(harm))
		e.O.Set("resolution", py.String(res))
		return storyOf(t, nil, nil, append(judged(t, 10, 0), r)...)
	}
	for _, c := range []struct {
		harm, res string
		shown     bool
	}{{"yes", "unresolved", true}, {"yes", "resolved", false}, {"yes", "unknown", false}, {"no", "unresolved", false}} {
		s := mk(c.harm, c.res)
		line, id := s.harmLine()
		if (line != "") != c.shown {
			t.Fatalf("%+v: %q", c, line)
		}
		if !c.shown {
			continue
		}
		o := outs(s)
		first := o["html"][:strings.Index(o["html"], `id="s-fix1"`)]
		if !strings.Contains(first, line) || !strings.Contains(first, `href="#`+id+`" data-open`) || strings.Count(o["html"], `<li id="`+id+`">`) != 1 {
			t.Errorf("html: no line, or its link leads nowhere (%s)", id)
		}
		if !strings.Contains(o["md"], line) || !strings.Contains(o["md"], "](#"+id+")") || !strings.Contains(o["md"], `<a id="`+id+`"></a>`) {
			t.Error("markdown: no line, or its link leads nowhere")
		}
		if !strings.Contains(o["terminal"], line) {
			t.Error("terminal: no line")
		}
	}
}

// A title that says "this rule" shows the rule: without a draft it says something else.
func TestThisRuleIsShown(t *testing.T) {
	t.Parallel()
	recs := judged(t, 10, 0)
	for i := range 2 {
		recs = append(recs, rec(t, "m"+itoa(i), "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "keep the table " + itoa(i), Quote: "I said keep it"}))
	}
	for draft, key := range map[string]string{"Keep existing tables.": "pl.BROKE_CHAT_TH.action", "": "pl.BROKE_CHAT.action"} {
		g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [
			{"tool": "claude", "label": "Keep tables", "events": ["claude:m0#0", "claude:m1#0"], "draft_rule": "` + draft + `"}]}`)
		s := storyOf(t, nil, []py.Value{g}, recs...)
		f := find(s.Findings, "BROKE_CHAT")
		if th := s.Thing(f); th == nil || th.Mode != "theme" {
			t.Fatalf("%+v", th)
		}
		if got, want := s.Plain(f).Action, s.T(key, "file1", "CLAUDE.md", "file", "CLAUDE.md"); got != want {
			t.Errorf("draft %q: %q, want %q", draft, got, want)
		}
		if draft != "" {
			for _, name := range []string{"html", "md"} {
				if !strings.Contains(outs(s)[name], draft) {
					t.Errorf("%s: no draft", name)
				}
			}
		}
	}
}

// A message that only starts a skill, and the rest of a cut link, say nothing on their own.
func TestNoQuote(t *testing.T) {
	t.Parallel()
	for q, want := range map[string]bool{"$humanizer:humanizer": true, "/clear": true, "$a $b": true, "README.md) and [the page]": true, "the page](docs/x": true,
		"$humanizer:humanizer keep my wording": false, "/tmp is full, clean it": false, "1) keep the table": false, "see [the page](docs/x.md) first": false,
		"(see README.md) keep it": false, "that is wrong :)": false, "": false} {
		if got := noQuote(q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "$name"}), "U1: $name", "U3: I asked for the short one")
	m := NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: "en"})
	if e := m.Records[0].Events[0]; e.InstrQuote != "" || e.Quote != "I asked for the short one" {
		t.Errorf("%q, %q", e.InstrQuote, e.Quote)
	}
}

// The most expensive session is named by what a person can look up; the total comes before its share.
func TestExpensiveSessionIsNamed(t *testing.T) {
	t.Parallel()
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 10, Count: 4})
	R.Sessions[0].ByCause, R.Sessions[0].Project = map[string]float64{"expiry": 6}, "shop"
	R.Sessions[0].First = time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local).UnixNano()
	s := storyOf(t, R, nil)
	if h := s.Plain(s.Leak[0]).Hook; !strings.HasSuffix(h, "$10.00 in all. More than half, $6.00, came from one session (3 Nov, shop).") {
		t.Error(h)
	}
	R.Sessions[0].ByCause["expiry"] = 4
	if h := storyOf(t, R, nil); !strings.HasSuffix(h.Plain(h.Leak[0]).Hook, "$4.00 of it came from one session (3 Nov, shop).") {
		t.Error(h.Plain(h.Leak[0]).Hook)
	}
}

// Two tools with the same step: said once, without their names, with an example; the evidence about drafted lines only
// next to one; the same problem has one name in the bars and in the session list.
func TestOneStepForBothTools(t *testing.T) {
	t.Parallel()
	e := ev{Loc: "U2", Rule: "R2a", Cause: "missing_or_ambiguous_instruction", Size: "major", Quote: "not that one"}
	s := storyOf(t, nil, nil, rec(t, "a", "claude", "p", e), rec(t, "b", "codex", "p", e))
	f := find(s.Findings, "PROMPT")
	step := s.X.Action(f.Advice[0])
	body := s.evidenceBody(f, nil, false)
	if len(f.Advice) != 2 || strings.Count(body, step) != 1 || strings.Contains(body, `<p class="tooldo"><span class="tool">`) || !strings.Contains(body, E(s.T("pl.PROMPT.eg"))) {
		t.Errorf("%s", body)
	}
	if len(f.Against) == 0 || strings.Contains(body, `class="against"`) {
		t.Error("evidence about drafts without a draft")
	}
	if row := s.sessionRow(s.M.Records[0]); !strings.Contains(row, E(s.T("prob.PROMPT"))) || strings.Contains(row, E(s.X.Rule("R2a"))) {
		t.Error("the session list has another name for the problem")
	}
}

// A request said in chat whose rule a file already has gets the step for a rule in a file, in the title and in the
// tool's own text, and is not called a broken rule.
func TestChatRuleInAFileGetsTheFileStep(t *testing.T) {
	t.Parallel()
	recs := judged(t, 10, 0)
	for i := range 2 {
		recs = append(recs, rec(t, "m"+itoa(i), "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "keep the table " + itoa(i), Quote: "I said keep it"}))
	}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [
		{"tool": "claude", "label": "Keep tables", "events": ["claude:m0#0", "claude:m1#0"], "` + drift.InFileField + `": true}]}`)
	s := storyOf(t, nil, []py.Value{g}, recs...)
	f := find(s.Findings, "BROKE_CHAT")
	if f.AdviceID != "drift.BROKE_SAID.file" || s.Plain(f).Action != s.T("pl.BROKE_FILE.action") {
		t.Errorf("%s, %q", f.AdviceID, s.Plain(f).Action)
	}
	if got, want := s.WithinLine(f, s.Thing(f)), s.T("th_within", "gs", 2, "x", ""); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// The period is in the reader's days, as the file name is: early on the 24th in Korea it does not end on the 23rd. A
// clock change does not make it longer or shorter.
func TestPeriodIsInLocalDates(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	for _, c := range []struct {
		zone, now, from, to string
	}{{"Asia/Seoul", "2026-12-23T20:53:00Z", "2026-11-24", "2026-12-24"}, {"America/New_York", "2026-11-15T04:30:00Z", "2026-10-16", "2026-11-14"}} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Skip(err)
		}
		time.Local = loc
		now, _ := time.Parse(time.RFC3339, c.now)
		since := now.AddDate(0, 0, -30)
		R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 3})
		R.WindowStart, R.WindowEnd = since, now
		for name, in := range map[string]Input{"with costs": {Leak: R}, "without": {Since: since, Until: now}} {
			in.Advice, in.Lang = advice.Builtin(), "en"
			if m := NewModel(in); m.From != c.from || m.To != c.to || m.Days != 30 {
				t.Errorf("%s, %s: %s to %s, %d days", c.zone, name, m.From, m.To, m.Days)
			}
		}
	}
}

// What the judge wrote as a group's name or rule is masked like its other sentences.
func TestThemesAreMasked(t *testing.T) {
	t.Parallel()
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5", 4)[:36]
	var recs []py.Value
	for i := range 2 {
		recs = append(recs, rec(t, "m"+itoa(i), "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "keep the table " + itoa(i), Quote: "I said keep it"}))
	}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [
		{"tool": "claude", "label": "Keep ` + secret + `", "events": ["claude:m0#0", "claude:m1#0"], "draft_rule": "Use ` + secret + `."}]}`)
	s := storyOf(t, nil, []py.Value{g}, recs...)
	if len(s.M.Themes) != 1 || !strings.Contains(s.M.Themes[0].Label, "[masked") || !strings.Contains(s.M.Themes[0].DraftRule, "[masked") {
		t.Fatalf("%+v", s.M.Themes)
	}
	if f := find(s.Findings, "BROKE_CHAT"); s.Draft(f, s.Thing(f)) != nil {
		t.Error("a rule with a masked value is offered to paste")
	}
	for name, x := range outs(s) {
		if strings.Contains(x, secret) {
			t.Errorf("%s shows it", name)
		}
	}
}

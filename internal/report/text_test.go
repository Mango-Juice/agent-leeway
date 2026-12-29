package report

import (
	"html"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/meta"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// English counts of one read in the singular; other languages are left alone.
func TestNumberSingular(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"in 1 sessions.":                             "in 1 session.",
		"(1 sessions)":                               "(1 session)",
		"in 21 sessions":                             "in 21 sessions",
		"1 event(s) dropped":                         "1 event dropped",
		"3 event(s) dropped":                         "3 events dropped",
		"1 different rules were broken":              "1 rule was broken",
		"1 things you had said were ignored":         "1 thing you had said was ignored",
		"2 different rules were broken":              "2 different rules were broken",
		"1 screenshots, 1 skills, 1 lines, 2 images": "1 screenshot, 1 skill, 1 line, 2 images",
	} {
		if got := Number("en", in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if Number("ko", "세션 1개") != "세션 1개" {
		t.Error("Korean changed")
	}
	s := setupStory("en", nil, nil)
	for got, want := range map[string]string{
		s.T("su.claude.skills.ok", "n", 1):                      "1 skill, its description kept",
		s.T("su.claude.skills.ok", "n", 2):                      "2 skills, every description kept",
		s.T("su.claude.instr.val", "n", 1, "file", "CLAUDE.md"): "Longest: 1 line (CLAUDE.md)",
		s.T("pl.SETUP_SKILLS.term", "n", 1, "k", 1):             "1 of 1 skill lost its description",
		s.T("pl.screenshots.hook", "n", 1, "usd", "$3.00"):      "1 screenshot left in the conversation cost about $3.00.",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The number of screenshots is that of the finding, one or many.
func TestScreenshotCount(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1: "1 screenshot left", 40: "40 screenshots left"} {
		s := storyOf(leakReport(100, habit("screenshots", 3, n)), nil)
		has(t, "hook", s.Plain(s.Leak[0]).Hook, want)
	}
}

// A card says how its case ended, as the judge recorded it.
func TestHowACaseEnded(t *testing.T) {
	t.Parallel()
	for resolution, want := range map[string]string{"resolved": "Fixed in the same session.", "unresolved": "It was never fixed.",
		"user_took_over": "You ended up doing it yourself.", "unknown": "The log does not show how it ended."} {
		r := rec("a", falseDone("it was not done"))
		set(firstEvent(r), "resolution", resolution)
		s := storyOf(nil, nil, r)
		has(t, resolution, s.Markdown(), "→ "+want)
		has(t, resolution, s.HTML(), want)
	}
}

// The automations' card gives their leak as a share of the spend, without a count, and is there from 2% on.
func TestAutomationSize(t *testing.T) {
	t.Parallel()
	for usd, want := range map[float64]string{1.9: "", 8: "$8.00 of the $100.00 spent (8.0%)"} {
		R := leakReport(100)
		R.AutomationFixes = []leak.AutoFix{{Leak: usd / 2}, {Leak: usd / 2}}
		s, got := storyOf(R, nil), ""
		for _, f := range s.M.Leak {
			got += s.X.Size(s.M, f)
		}
		if got != want {
			t.Errorf("$%v: %q, want %q", usd, got, want)
		}
	}
}

// The terminal summary stays short and no line of it is wider than TermWidth, a Korean character counting 2.
func TestTerminalSize(t *testing.T) {
	t.Parallel()
	if got := Wrap("가나다 라마바 사아자", 14, ""); len(got) != 2 || got[0] != "가나다 라마바" {
		t.Fatalf("%q", got)
	}
	term := newStory(Input{Leak: leakReport(100, habit("long_break", 9, 3)), Records: append(judged(10, 3), rec("z", falseDone("it was not done at all"))), Lang: "ko"}).Terminal("/tmp/r.html")
	lines := strings.Split(strings.TrimSpace(term), "\n")
	if len(lines) > 16 {
		t.Errorf("%d lines\n%s", len(lines), term)
	}
	for _, l := range lines {
		if Width(l) > TermWidth && strings.Contains(l, " ") {
			t.Errorf("wider than %d columns: %q", TermWidth, l)
		}
	}
}

// Every warning appears when its fact is present, and only then.
func TestWarningSlots(t *testing.T) {
	t.Parallel()
	r := set(rec("a", mistake("q")), "rubric_source", "custom", "judge_cli", "claude 2.1.329", "origin", "uncertain",
		"partial", map[string]int{"omitted_chars": 41200, "total_chars": 201200})
	s := newStory(Input{Records: []py.Value{r}, Now: time.Date(2027, 9, 1, 0, 0, 0, 0, time.UTC), Since: time.Date(2027, 8, 1, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2027, 9, 1, 0, 0, 0, 0, time.UTC), PricesRead: "2026-11-22", ValidatedRubric: "v-bundled"})
	has(t, "md", s.Markdown(), "The price table was last checked 2026-11-22", "The advice catalogue was last checked 2026-11-22", "Checked with your edited rubric v-test",
		"To make this report again: rubric "+testRubric+", claude 2.1.329.", "checked with 41,200 characters from the middle omitted", "could not be told apart", "partly checked", "may be an automated run",
		"partly from sessions checked with the middle omitted")
	has(t, "terminal", s.Terminal(""), "! The price table", "! The advice catalogue", "! Checked with your edited rubric")
	lacks(t, "clean", storyOf(nil, nil, rec("a", mistake("q"))).Markdown(), "> **!**", "masked", "middle omitted", "Judge programs")
}

const secret = "ghp_" + "a1B2c3D4e5a1B2c3D4e5a1B2c3D4e5a1B2c3" // privacy-ok: made-up token

// Keys and tokens are masked wherever stored text is shown, and counted in the notes; a commit id is not one. A theme's
// label and rule are masked too, and a rule with a masked value is not offered to paste.
func TestSecretsAreMasked(t *testing.T) {
	t.Parallel()
	const commit = "3f786850e387550fdab836ed7e6dc881de23001b"
	e := brokeChat("commit "+commit, "use "+secret)
	e.Summary = "pasted " + secret
	s := storyOf(nil, nil, rec("a", e))
	if s.M.Masked != 2 {
		t.Errorf("masked %d", s.M.Masked)
	}
	has(t, "md", s.Markdown(), "[masked github-token]", commit, "2 quotes had a key or token masked")
	themed := storyOf(nil, grouping(theme("Keep "+secret, "Use "+secret+".", "a#0", "b#0")), rec("a", brokeChat("keep the table", "again")), rec("b", brokeChat("keep it", "again")))
	for _, x := range []*Story{s, themed} {
		for name, out := range surfaces(x) {
			lacks(t, name, out, secret)
		}
	}
	if f := themed.finding("BROKE_CHAT"); len(themed.M.Themes) != 1 || themed.Draft(f, themed.Thing(f)) != nil {
		t.Error("no theme, or a rule with a masked value is offered to paste")
	}
}

// A summary is shown as the judge wrote it, on one line, whatever the report's language is.
func TestSummariesAsWritten(t *testing.T) {
	t.Parallel()
	a, b := mistake("q"), mistake("q")
	a.Summary, b.Summary = "The agent removed a table.", "에이전트가   표를\n지웠다."
	for _, lang := range []string{"en", "ko"} {
		s := newStory(Input{Records: []py.Value{rec("old", a), recOf("new", "codex", "p", b)}, Lang: lang})
		label := s.X.T["judge_note"]
		has(t, lang, s.Markdown(), label+": The agent removed a table.", label+": 에이전트가 표를 지웠다.")
		has(t, lang, s.HTML(), "에이전트가 표를 지웠다.")
	}
}

// Screenshot dollars are worked out from image sizes: no surface calls them measured.
func TestScreenshotsAreEstimated(t *testing.T) {
	t.Parallel()
	for name, out := range files(storyOf(leakReport(100, habit("screenshots", 12, 40)), nil)) {
		body := out[strings.Index(out, "</style>")+1:]
		has(t, name, body, "Estimated")
		lacks(t, name, body, "Measured<", ": Measured")
	}
}

// The privacy line says that the in-depth check sent parts of sessions to the judging models, only when one was made.
func TestPrivacyLineAfterCheck(t *testing.T) {
	t.Parallel()
	R := leakReport(100, habit("long_break", 8, 4))
	with, without := storyOf(R, nil, judged(12, 0)...), storyOf(R, nil)
	for name, out := range files(with) {
		has(t, name, out, with.T("m_rows.3.1.drift"))
		has(t, name, files(without)[name], with.T("m_rows.3.1"))
		lacks(t, name, files(without)[name], with.T("m_rows.3.1.drift"))
	}
}

// "How we checked" ends with a link to the Wrong diagnosis issue form with the version as its only value.
func TestWrongDiagnosisLink(t *testing.T) {
	t.Parallel()
	want := "https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=" + url.QueryEscape(meta.Version)
	s := storyOf(leakReport(100, habit("long_break", 16, 1)), nil)
	has(t, "html", s.HTML(), `<a href="`+html.EscapeString(want)+`" rel="noreferrer">`+html.EscapeString(s.T("m_wrong"))+` →</a>`)
	has(t, "md", s.Markdown(), "["+s.T("m_wrong")+"]("+want+")")
	lacks(t, "terminal", s.Terminal("r.html"), "issues/new")
}

// A model with no price row is named in the notes of both files; without one nothing is said.
func TestAssumedPricesInNotes(t *testing.T) {
	t.Parallel()
	R := leakReport(100, habit("long_break", 9, 3))
	for name, out := range files(storyOf(R, nil)) {
		lacks(t, name, out, "Priced by assumption")
	}
	R.Info.Assumed = []leak.Assumed{{Tool: "claude", Model: "claude-new_model-9", Responses: 12, TokenShare: 0.034}, {Tool: "codex", Model: "gpt-new", Responses: 1, TokenShare: 0.2}}
	for name, out := range files(storyOf(R, nil)) {
		has(t, name, out, map[string]string{"html": "claude-new_model-9", "md": `claude-new\_model-9`}[name]+" priced like claude-", "(3.4% of tokens); gpt-new priced like gpt-")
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
		R := leakReport(100, habit("long_break", 9, 3))
		R.WindowStart, R.WindowEnd = since, now
		for name, in := range map[string]Input{"with costs": {Leak: R}, "without": {Since: since, Until: now}} {
			if m := NewModel(in); m.From != c.from || m.To != c.to || m.Days != 30 {
				t.Errorf("%s, %s: %s to %s, %d days", c.zone, name, m.From, m.To, m.Days)
			}
		}
	}
}

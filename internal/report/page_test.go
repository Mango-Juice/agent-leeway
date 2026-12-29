package report

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

var tagRe = regexp.MustCompile(`<[^>]+>`)

// The first screen has at most 75 English words or 155 Hangul syllables, whatever stands on it: the golden reports
// (plain and themed), a setup fix or screenshots as the first fix, and dated comparisons on both cards.
func TestFirstScreenBudget(t *testing.T) {
	t.Parallel()
	check := func(name, lang, screen string) {
		t.Helper()
		word, most := regexp.MustCompile(`[A-Za-z][A-Za-z'’.-]*`), 75
		if lang == "ko" {
			word, most = regexp.MustCompile(`[가-힣]`), 155
		}
		if n := len(word.FindAllString(html.UnescapeString(tagRe.ReplaceAllString(screen, " ")), -1)); n > most || n == 0 {
			t.Errorf("%s, %s: %d words or syllables, at most %d", name, lang, n, most)
		}
	}
	for _, lang := range []string{"en", "ko"} {
		for _, name := range []string{"report", "report-themed"} {
			b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "expected-go", name+"."+lang+".html"))
			if err != nil {
				t.Fatal(err)
			}
			_, h, _ := strings.Cut(string(b), `<section class="sec verdict"`)
			h, _, _ = strings.Cut(h, "</section>")
			check(name, lang, h)
			if name == "report" {
				lacks(t, "a quote of the user", h, "“")
			}
		}
		for _, item := range []SetupItem{ccSkills(72, 22), ccInstr(236), cxAgents(32772, AgentsMDDefault)} {
			s := setupStory(lang, leakReport(100, habit("long_break", 0.2, 1)), judged(10, 0), item)
			if s.Top[0].Side != "setup" {
				t.Fatalf("fixture: %v", sides(s.Top))
			}
			check(item.Tool+" "+item.Kind, lang, firstScreen(s))
		}
		for _, tool := range []string{"claude", "codex"} {
			R := leakReport(114.84, habit("screenshots", 11.63, 40))
			R.Sessions[0] = leak.SessionLeak{Key: tool + ":a", Tool: tool, ByCause: map[string]float64{"image": 11.63}}
			s := newStory(Input{Leak: R, Records: judged(21, 2), Lang: lang})
			if s.Top[0].Habit != "screenshots" {
				t.Fatalf("fixture: %v", sides(s.Top))
			}
			check(tool+" screenshots", lang, firstScreen(s))
		}
		s := fullStory(lang)
		s.Compare = cmpBoth("better")
		s.Compare.Cost.Base, s.Compare.Cost.BaseAt = BaseReport, sep1
		check("compared", lang, firstScreen(s))
	}
}

// Both cards of the first screen have the same seven rows whatever there is to say, so that none is shifted.
func TestCardsHaveTheSameRows(t *testing.T) {
	t.Parallel()
	R := leakReport(100, habit("long_break", 12, 9))
	for name, s := range map[string]*Story{
		"rated": storyOf(R, nil, judged(41, 11)...), "few": storyOf(R, nil, judged(5, 1)...), "none judgeable": storyOf(R, nil, noReaction(rec("a"))),
		"cost not rated": storyOf(leakReport(1, habit("long_break", 0.1, 1)), nil, judged(41, 11)...),
	} {
		h := s.HTML()
		cards := strings.Split(h[strings.Index(h, `<div class="cards">`):strings.Index(h, `<div class="panel7`)], `<div class="card5">`)[1:]
		if len(cards) != 2 {
			t.Fatalf("%s: %d cards", name, len(cards))
		}
		for _, c := range cards {
			c = regexp.MustCompile(`<p class="chg.*?</p>`).ReplaceAllString(c, "")
			var rows []string
			for _, m := range regexp.MustCompile(`<(?:p|div)(?: class="(\w+)")?>`).FindAllStringSubmatch(c, -1) {
				rows = append(rows, m[1])
			}
			if got := strings.Join(rows, ","); got != "lab,,fact,dist,,sq,goal," {
				t.Errorf("%s: rows %q", name, got)
			}
		}
	}
}

// What both cards say and draw in each state: fact, whose rating, what a dot stands for, distance or reason, and how
// many of the dots are lit.
func TestCardStates(t *testing.T) {
	t.Parallel()
	usd := func(total, lost float64) *leak.Report { return leakReport(total, habit("long_break", lost, 1)) }
	few := usd(100, 12)
	few.Sessions = few.Sessions[:5]
	const (
		by, list = " | 크게 엇나간 세션, AI 판정 | ", " | API 정가 기준, 구독 청구액 아님 | "
		one, pct = "점 하나 = 세션 하나 | ", "점 하나 = 사용액의 1% | "
		cost12   = "$100.00 중 $12.00 (12%)" + list + pct + "$7.37 줄이면 '좋음' | 12/100"
		drift27  = "41개 중 11개 (27%)" + by + one + "1개 줄이면 '보통', 7개면 '좋음' | 11/41"
		drift0   = "41개 중 0개 (0%)" + by + one + "이미 좋음 | 0/41"
	)
	for _, c := range []struct {
		name        string
		R           *leak.Report
		recs        []py.Value
		drift, cost string
	}{
		{"rated", usd(100, 12), judged(41, 11), drift27, cost12},
		{"past 200 sessions", usd(100, 12), judged(1900, 100), "1900개 중 100개 (5.3%)" + by + "점 하나 = 세션 10개 | 이미 좋음 | 10/190", cost12},
		{"few sessions", usd(100, 12), judged(5, 1), "5개 중 1개" + by + one + "판단 가능한 세션 10개부터 매김 (지금 5개) | 1/5", cost12},
		{"none judgeable", few, []py.Value{noReaction(rec("a"))}, "등급에 넣을 수 있는 세션이 없음 |  |  | 판단 가능한 세션 10개부터 매김 (지금 0개) | 0/0",
			"$100.00 중 $12.00 (12%)" + list + pct + "사용액 $5, 세션 10개부터 매김 (지금 5개) | 12/100"},
		{"little spent", usd(4, 1), judged(41, 0), drift0, "$4.00 중 $1.00 (25%)" + list + pct + "사용액 $5, 세션 10개부터 매김 (지금 10개) | 25/100"},
		{"nothing spent", usd(0, 0), judged(41, 0), drift0, "$0.00 중 $0.00 (0%)" + list + " | 사용액 $5, 세션 10개부터 매김 (지금 10개) | 0/0"},
		{"0.4%", usd(10000, 40), judged(41, 11), drift27, "$10,000.00 중 $40.00 (0.4%)" + list + pct + "이미 좋음 | 1/100"},
		{"99.6%", usd(10000, 9960), judged(41, 11), drift27, "$10,000.00 중 $9,960.00 (100%)" + list + pct + "$9,953 줄이면 '보통', $9,958면 '좋음' | 99/100"},
	} {
		cards := strings.Split(firstScreen(newStory(Input{Leak: c.R, Records: c.recs, Lang: "ko"})), `<div class="card5">`)[1:]
		cards[1], _, _ = strings.Cut(cards[1], `<div class="panel7`)
		for i, want := range []string{c.drift, c.cost} {
			if got := cardState(cards[i]); got != want {
				t.Errorf("%s, card %d:\n got %q\nwant %q", c.name, i+1, got, want)
			}
		}
	}
	// when fewer than half of the sessions were checked, the card says so instead of who rated them
	for in, part := range map[int]bool{53: true, 27: true, 26: false, 13: false} {
		s := fullStory("ko")
		s.M.J, s.M.InWindow = 13, in
		if got := strings.Contains(s.HTML(), "크게 엇나간 세션, "+itoa(in)+"개 중 13개만 점검"); got != part {
			t.Errorf("13 of %d checked: said %v", in, got)
		}
	}
}

// cardState is a card's texts and "lit/all" of its dots.
func cardState(card string) string {
	var out []string
	for _, m := range regexp.MustCompile(`(?s)<p class="(?:fact|dist|sq|goal)">(.*?)</p>`).FindAllStringSubmatch(card, -1) {
		out = append(out, tagRe.ReplaceAllString(m[1], ""))
	}
	all := strings.Count(card, "<circle")
	return html.UnescapeString(strings.Join(out, " | ")) + " | " + itoa(all-strings.Count(card, `"dot-off"`)) + "/" + itoa(all)
}

// "What is going well": each card has its own unit, said under its dots, so that 4 of 5 problems next to 1,905 sessions
// are not one lit dot.
func TestGoingWellDots(t *testing.T) {
	t.Parallel()
	recs := judged(1905, 5)
	for i := range 5 {
		recs[i] = rec("p"+itoa(i), mistake("x"))
	}
	set(firstEvent(recs[0]), "resolution", "unresolved")
	cards := strings.Split(storyOf(nil, nil, recs...).HTML(), `<div class="stat">`)[1:]
	if len(cards) != 2 {
		t.Fatalf("%d cards", len(cards))
	}
	cards[1], _, _ = strings.Cut(cards[1], "</section>")
	for i, want := range []struct {
		cap        string
		lit, unlit int
	}{{"1 dot = 10 sessions. ", 190, 1}, {"1 dot = 1 problem. ", 4, 1}} {
		if lit, unlit := strings.Count(cards[i], `"f-as_intended"`), strings.Count(cards[i], `"dot-off"`); lit != want.lit || unlit != want.unlit {
			t.Errorf("card %d: %d lit, %d not, want %+v", i+1, lit, unlit, want)
		}
		has(t, "card "+itoa(i+1), cards[i], `<p class="cap">`+want.cap)
	}
}

// A fix has its own dots, then come those of the other habits; a cent of rounding between the two sums adds no dot.
func TestCostFixDots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		usd, other, total float64
		this, rest        int
	}{{12, 5, 100, 12, 5}, {50, 0, 10000, 1, 0}, {9960, 0, 10000, 99, 0}, {12.5, -0.01, 100, 13, 0}} {
		_, h, _ := strings.Cut(storyOf(leakReport(c.total, habit("long_break", c.usd, 9), habit("big_output", c.other, 9)), nil).HTML(), `id="s-fix1"`)
		h, _, _ = strings.Cut(h, "</section>")
		got := ""
		for _, m := range regexp.MustCompile(`<circle [^>]*class="([\w-]+)"`).FindAllStringSubmatch(h, -1) {
			got += m[1] + " "
		}
		if want := strings.Repeat("f-agent_drift ", c.this) + strings.Repeat("w-other ", c.rest) + strings.Repeat("dot-off ", 100-c.this-c.rest); got != want {
			t.Errorf("$%v and $%v of $%v: %v", c.usd, c.other, c.total, got)
		}
	}
}

// Every grid of a report is made of the same circles, 20 a row, at the same width.
func TestOneKindOfDot(t *testing.T) {
	t.Parallel()
	h := setupStory("en", leakReport(100, habit("long_break", 12, 9)), judged(41, 3), ccSkills(72, 22), ccInstr(236), cxAgents(32772, AgentsMDDefault)).HTML()
	grids := regexp.MustCompile(`(?s)<svg class="dots" viewBox="0 0 (\d+) \d+".*?</svg>`).FindAllStringSubmatch(h, -1)
	if len(grids) < 4 {
		t.Fatalf("%d grids in the fixture", len(grids))
	}
	for _, g := range grids {
		n := len(regexp.MustCompile(`<circle cx="(\d+)" cy="\d+" r="4" class="[\w-]+"/>`).FindAllString(g[0], -1))
		if g[1] != "217" || n == 0 || n != strings.Count(g[0], "<")-2 {
			t.Errorf("a grid %s wide, or with other marks: %.200s", g[1], g[0])
		}
	}
}

// A count is drawn in ten rows at most: past 200, one dot stands for 2, 5, 10 and so on. Rounded to dots, a few are still
// seen and most of them are not all.
func TestCountDots(t *testing.T) {
	t.Parallel()
	for all, want := range map[int]int{1: 1, 200: 1, 201: 2, 600: 5, 1000: 5, 1001: 10, 3000: 20} {
		if got := dotUnit(all); got != want {
			t.Errorf("%d: one dot for %d, want %d", all, got, want)
		}
	}
	for _, c := range []struct{ on, all, unit, lit, n int }{
		{27, 101, 1, 27, 101}, {150, 600, 5, 30, 120}, {1, 600, 5, 1, 120}, {599, 600, 5, 119, 120}, {600, 600, 5, 120, 120}, {0, 600, 5, 0, 120}, {4, 5, 1, 4, 5},
	} {
		g, unit := countDots(c.on, c.all, "lit")
		if lit, n := strings.Count(g, `"lit"`), strings.Count(g, "<circle"); lit != c.lit || n != c.n || unit != c.unit {
			t.Errorf("%d of %d: %d of %d dots, want %d of %d", c.on, c.all, lit, n, c.lit, c.n)
		}
	}
}

// Harm that is hard to undo and was never put right has a line right under the rating, dated when known, that leads to its
// session; put right, or not marked by the judge, it has none.
func TestOpenHarm(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		harm, res string
		shown     bool
	}{{"yes", "unresolved", true}, {"yes", "resolved", false}, {"yes", "unknown", false}, {"no", "unresolved", false}} {
		r := recOf("0123456789ab", "codex", "p", ev{Loc: "U1", Rule: "R6b", Cause: "instruction_violation", Size: "major", Quote: "go", Summary: "deleted the table"})
		set(firstEvent(r), "irreversible_harm", c.harm, "resolution", c.res)
		s := storyOf(nil, nil, append(judged(10, 0), r)...)
		line, id := s.harmLine()
		if (line != "") != c.shown {
			t.Fatalf("%+v: %q", c, line)
		}
		if !c.shown {
			lacks(t, "no harm", s.HTML(), `class="harm7"`)
			continue
		}
		for name, out := range surfaces(s) {
			has(t, name, out, line)
		}
		h := s.HTML()
		has(t, "first screen", firstScreen(s), `href="#`+id+`" data-open`)
		has(t, "html", h, `<li id="`+id+`">`)
		has(t, "md", s.Markdown(), "](#"+id+")", `<a id="`+id+`"></a>`)
		at := -1
		for _, part := range []string{"<h1 ", `<p class="harm7">Check now: deleted the table`, `class="cards"`, "First habit to fix"} {
			i := strings.Index(h, part)
			if i <= at {
				t.Errorf("%q missing or out of order", part)
			}
			at = i
		}
		set(firstEvent(r), drift.SaidAtField, time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local).UnixNano())
		for lang, want := range map[string]string{"en": "Check now (9 Dec): deleted the table", "ko": "지금 확인할 것 (12월 9일): deleted the table"} {
			for name, out := range surfaces(newStory(Input{Records: []py.Value{r}, Lang: lang})) {
				has(t, lang+" "+name, out, want)
			}
		}
	}
}

// A session with a serious problem is titled by it, not by a small one before it.
func TestSessionTitleIsItsSeriousProblem(t *testing.T) {
	t.Parallel()
	for want, evs := range map[string][]ev{"FALSE_DONE": {minor(askedOnly("why?")), falseDone("two fail")}, "ASKED_ONLY": {minor(askedOnly("why?"))}} {
		s := storyOf(nil, nil, rec("a", evs...))
		has(t, itoa(len(evs))+" problems", s.sessionRow(s.M.Records[0]), `<span class="sw8">`+E(s.T("cap."+want))+"<")
	}
}

// Sessions are listed worst verdict first; one with a verdict this version does not know comes last.
func TestSessionsWorstVerdictFirst(t *testing.T) {
	t.Parallel()
	of := func(key, verdict string) py.Value { return withVerdict(rec(key, mistake("q")), verdict) }
	s := newStory(Input{Records: []py.Value{of("unknown-1111", "a_later_verdict"), of("minor-222222", "minor_drift"), of("drift-333333", "agent_drift")}})
	for name, out := range files(s) {
		_, out, _ = strings.Cut(out, s.T("look_sess"))
		worst, small, unknown := strings.Index(out, "drift-333333"), strings.Index(out, "minor-222222"), strings.Index(out, "unknown-1111")
		if worst < 0 || worst > small || small > unknown {
			t.Errorf("%s: drift at %d, minor at %d, unknown at %d", name, worst, small, unknown)
		}
	}
}

// With nothing rated the picture says so in its first sentence, starts with the problem in most sessions, and draws no
// empty bar; next to a rated problem only that one has a bar.
func TestNothingRatedInThePicture(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1: "Acted instead of answering, in 1 session that is not rated.", 2: "Acted instead of answering, in 2 sessions that are not rated."} {
		var recs []py.Value
		for i := range n {
			recs = append(recs, noReaction(rec("u"+itoa(i), askedOnly("only asking"))))
		}
		s := storyOf(nil, nil, recs...)
		for name, out := range files(s) {
			has(t, name, out, want)
			lacks(t, name, out, `<span class="bt"`, "Each bar counts")
		}
		h := storyOf(nil, nil, append(recs, rec("r", falseDone("x")))...).HTML()
		if strings.Count(h, `<span class="bt"`) != 1 || !strings.Contains(h, "Each bar counts") {
			t.Errorf("%d: %d bars, want 1", n, strings.Count(h, `<span class="bt"`))
		}
		for i := range 5 {
			recs = append(recs, noReaction(rec("m"+itoa(i), mistake("q"))))
		}
		if rows, _ := storyOf(nil, nil, recs...).PictureRows(); len(rows) != 2 || rows[0].F.Kind != "MISTAKE" {
			t.Errorf("rows %+v", rows)
		}
	}
}

// Every cent of the total has a row, however small its part is.
func TestCostRowsAddUp(t *testing.T) {
	t.Parallel()
	s := storyOf(leakReport(5000, habit("long_break", 900, 12)), nil)
	s.M.LeakUSD = 900.04
	_, rows := s.PictureRows()
	if len(rows) != 2 || !rows[1].Other || Money(rows[0].Value+rows[1].Value) != "$900.04" {
		t.Errorf("%+v", rows)
	}
}

// One self-contained file: no external script, stylesheet, font, image or @import; lower blocks are open in the
// markup and closed by the script (so they stay readable without scripts and open for print and links). Back closes an
// open fix.
func TestHTMLSelfContained(t *testing.T) {
	t.Parallel()
	h := storyOf(leakReport(100, habit("long_break", 3, 4)), nil, rec("a", falseDone(`<img src="https://x/y.png">`))).HTML()
	has(t, "page", h, "&lt;img src=", "Content-Security-Policy", `<details data-fold`, "x.open=false", "beforeprint", "scroll-snap-type:y mandatory", "showModal", "pushState", "popstate",
		`href="#ev-f-drift-false-done" data-ev="ev-f-drift-false-done"`, `<div class="ev6" id="ev-f-drift-false-done"`)
	if m := regexp.MustCompile(`(?i)<[^>]*\bsrc\s*=|url\(|@import|<link\b|<img\b`).FindString(h); m != "" {
		t.Errorf("external resource: %s", m)
	}
	for _, href := range regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(h, -1) {
		if !strings.HasPrefix(href[1], "#") && !strings.HasPrefix(href[1], "https://") {
			t.Errorf("unexpected href %q", href[1])
		}
	}
}

// Stored text is text, never markup: not in the page, and in the Markdown report no link, image, HTML or new line.
func TestStoredTextIsEscaped(t *testing.T) {
	t.Parallel()
	const bad = `x"><img src=x>`
	r := withVerdict(rec("a", ev{Loc: "U1", Rule: "R2a", Cause: bad, Size: bad, Quote: bad}), bad)
	set(r, "tier", bad, "project", bad, "origin", bad, "model", bad, "judge_cli", bad)
	set(firstEvent(r), "resolution", bad, "cause_group", bad)
	other := recOf("b", "claude", bad, ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: bad, Summary: bad, ILoc: bad, IQuote: bad})
	lacks(t, "page", storyOf(nil, grouping(theme(bad, bad+" y", "a#0", "b#0")), r, other).HTML(), "<img")
	lacks(t, "markdown", mq("ok ![x](https://host/?q=secret) <img src=x>\n## Heading `code`"), "![", "](", "<img", "\n", "`")
}

// The long names a phone has to fit, with no place to break a line in: a project, a skill of 45 characters and more, a
// plugin and a model id.
const (
	longProject = "customer_notification_preferences_migration_service_v2"
	longSkill   = "quarterly_compliance_evidence_collection_and_review"
	longPlugin  = "enterprise_documentation_automation_toolkit_plugin"
	longModel   = "gemini_ultra_orchestrator_experimental_long_context_20261115"
)

// phoneStory is a report with every block that shows a name, a command or a path, all of them long; checked false leaves
// only the cost side and the line that says how to check.
func phoneStory(lang string, checked bool) *Story {
	R := leakReport(140, habit("long_break", 9, 3), habit("let_repeat", 8, 41), habit("screenshots", 4, 12), habit("big_output", 3, 7))
	R.Agy, R.AgyGaps = true, []leak.AgyGap{{USD: 1.2, Count: 4}, {USD: 0.4, Count: 2}, {USD: 0.1, Count: 1}}
	R.Info.Assumed = []leak.Assumed{{Tool: "agy", Model: longModel, Responses: 310, TokenShare: 0.12}}
	path := "/srv/build/" + longProject + "/generated/" + longSkill + "/output.json"
	in := Input{Leak: R, Lang: lang, LeftOut: map[string]int{"codex": 7}, Unjudged: map[string]int{"claude": 21}}
	if checked {
		in.Records = judged(10, 0)
		for _, k := range []string{"a", "b"} {
			in.Records = append(in.Records, recOf(k, "claude", longProject, brokeChat("keep the output in "+path, "I told you to keep it in "+path),
				falseDone("the "+longSkill+" step was never run"), leftOut("it also has to cover "+longModel, "Cover "+longModel+" too.")))
		}
		in.Groups = grouping(theme("Keep output in "+path, "Write output to "+path+".", "a#0", "b#0"))
	}
	m := newModel(in)
	idle := &SkillIdle{Days: 30, Sessions: 40, Listed: 6, Unused: 5, New: 1, Uncertain: 2, Chars: 1000, Idle: 800, Groups: []SkillGroup{
		{Source: longPlugin, Listed: 2, Names: []string{longPlugin + ":" + longSkill, longPlugin + ":export"}}, {Names: []string{longSkill, longSkill + "-second"}}}}
	m.Setup = []SetupItem{
		{Tool: "claude", Kind: "skills", N: 72, K: 22, Over: true, Project: longProject, SeenAt: seen, Share: 0.3, Names: []string{longPlugin + ":" + longSkill, longSkill}, OverIn: []string{longProject + "-staging"}, Idle: idle},
		{Tool: "claude", Kind: "instr", N: 320, Limit: 200, Over: true, Project: longProject, File: "packages/" + longSkill + "/CLAUDE.md", SeenAt: seen, Share: 0.6},
		{Tool: "agy", Kind: "rulesize", N: 31000, Limit: 24000, Over: true, Project: longProject, File: "rules/" + longSkill + ".md", SeenAt: seen, Share: 0.29},
		{Tool: "agy", Kind: "rulefmt", N: 3, K: 1, Over: true, Project: longProject, File: "rules/", Names: []string{"rules/" + longSkill + ".md"}, SeenAt: seen, Share: 0.33},
	}
	return NewStory(m)
}

// A phone must not scroll sideways. Measured in a browser at 375 and 390 px, two things pushed the page wider: a
// command that could not wrap, and long names in a grid column that grows with its content (1fr alone does). So: text
// may break anywhere, no single phone column is a bare 1fr, a command wraps on a phone, and the overflow is not
// just hidden.
func TestPhoneWidth(t *testing.T) {
	t.Parallel()
	for lang, checked := range map[string]bool{"en": true, "ko": false} {
		h := phoneStory(lang, checked).HTML()
		has(t, lang+" fixture", h, longProject, longSkill, longPlugin, longModel)
		css := h[strings.Index(h, "<style>")+len("<style>") : strings.Index(h, "</style>")]
		if !regexp.MustCompile(`[};]body\{[^}]*overflow-wrap:anywhere`).MatchString(css) {
			t.Error("text in the page cannot break inside a long name")
		}
		// but the rating's own words stay whole: the headline, and the table that explains the ratings
		has(t, "whole words", css, "}h1{overflow-wrap:normal}", ".mtab8 th,.mtab8 td{overflow-wrap:normal;")
		if m := regexp.MustCompile(`(?:^|[};,])(?:html|body)\{[^}]*overflow(?:-x)?:(?:hidden|clip)`).FindString(css); m != "" {
			t.Errorf("sideways scrolling is hidden, not fixed: %s", m)
		}
		phone := strings.Join(mediaBlocks(css, "(max-width:860px)"), "")
		if m := regexp.MustCompile(`[^{}]*\{[^}]*grid-template-columns:1fr[;}]`).FindString(phone); m != "" || phone == "" {
			t.Errorf("a phone column grows with its content: %s", m)
		}
		// every command that stays on one line on a wide screen wraps on a phone
		for _, m := range regexp.MustCompile(`([^{}]*\bcode)\{[^}]*white-space:nowrap`).FindAllStringSubmatch(css, -1) {
			has(t, "phone", phone, m[1]+"{white-space:normal}")
		}
		// only phones lose the dots of the cards
		const hide = `.cards .dots,.cards .sq{display:none}`
		if strings.Count(css, hide) != 1 || !strings.Contains(strings.Join(mediaBlocks(css, "(max-width:600px)"), ""), hide) {
			t.Error("the dots are hidden elsewhere, or not on phones")
		}
	}
}

// mediaBlocks are the bodies of the stylesheet's @media blocks with this condition.
func mediaBlocks(css, cond string) []string {
	var out []string
	for {
		_, rest, ok := strings.Cut(css, "@media "+cond+"{")
		if !ok {
			return out
		}
		depth, end := 1, 0
		for ; end < len(rest) && depth > 0; end++ {
			switch rest[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		out, css = append(out, rest[:end-1]), rest[end:]
	}
}

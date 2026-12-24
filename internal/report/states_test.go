package report

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// What both cards of the first screen say and draw in each state: fact, whose rating, what a dot stands for, distance or reason, and
// how many of the dots are lit.
func TestCardStates(t *testing.T) {
	t.Parallel()
	usd := func(total, waste float64) *leak.Report {
		return leakReport(total, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: waste, Count: 1})
	}
	few := usd(100, 12)
	few.Sessions = few.Sessions[:5]
	for _, c := range []struct {
		name        string
		R           *leak.Report
		recs        []py.Value
		drift, cost string
	}{
		{"rated", usd(100, 12), judged(t, 41, 11),
			"41개 중 11개 (27%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 1개 줄이면 '보통', 7개면 '좋음' | 11/41",
			"$100.00 중 $12.00 (12%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | $7.37 줄이면 '좋음' | 12/100"},
		{"past 200 sessions", usd(100, 12), judged(t, 1900, 100),
			"1900개 중 100개 (5.3%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 10개 | 이미 좋음 | 10/190",
			"$100.00 중 $12.00 (12%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | $7.37 줄이면 '좋음' | 12/100"},
		{"few sessions", usd(100, 12), judged(t, 5, 1),
			"5개 중 1개 | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 판단 가능한 세션 10개부터 매김 (지금 5개) | 1/5",
			"$100.00 중 $12.00 (12%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | $7.37 줄이면 '좋음' | 12/100"},
		{"none judgeable", few, []py.Value{noReaction(rec(t, "a", "claude", "p"))},
			"등급에 넣을 수 있는 세션이 없음 |  |  | 판단 가능한 세션 10개부터 매김 (지금 0개) | 0/0",
			"$100.00 중 $12.00 (12%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | 사용액 $5, 세션 10개부터 매김 (지금 5개) | 12/100"},
		{"little spent", usd(4, 1), judged(t, 41, 0),
			"41개 중 0개 (0%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 이미 좋음 | 0/41",
			"$4.00 중 $1.00 (25%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | 사용액 $5, 세션 10개부터 매김 (지금 10개) | 25/100"},
		{"nothing spent", usd(0, 0), judged(t, 41, 0),
			"41개 중 0개 (0%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 이미 좋음 | 0/41",
			"$0.00 중 $0.00 (0%) | API 정가 기준, 구독 청구액 아님 |  | 사용액 $5, 세션 10개부터 매김 (지금 10개) | 0/0"},
		{"0.4%", usd(10000, 40), judged(t, 41, 11),
			"41개 중 11개 (27%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 1개 줄이면 '보통', 7개면 '좋음' | 11/41",
			"$10,000.00 중 $40.00 (0.4%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | 이미 좋음 | 1/100"},
		{"99.6%", usd(10000, 9960), judged(t, 41, 11),
			"41개 중 11개 (27%) | 크게 엇나간 세션, AI 판정 | 점 하나 = 세션 하나 | 1개 줄이면 '보통', 7개면 '좋음' | 11/41",
			"$10,000.00 중 $9,960.00 (100%) | API 정가 기준, 구독 청구액 아님 | 점 하나 = 사용액의 1% | $9,953 줄이면 '보통', $9,958면 '좋음' | 99/100"},
	} {
		s := storyOf(t, c.R, nil, c.recs...)
		s.M.Lang = "ko"
		h := NewStory(s.M).HTML()
		h, _, _ = strings.Cut(h[strings.Index(h, `<div class="cards">`):], "</section>")
		cards := strings.Split(h, `<div class="card5">`)[1:]
		for i, want := range []string{c.drift, c.cost} {
			if got := cardState(cards[i]); got != want {
				t.Errorf("%s, card %d:\n got %q\nwant %q", c.name, i+1, got, want)
			}
		}
	}
}

var rowRE = regexp.MustCompile(`(?s)<p class="(?:fact|dist|sq|goal)">(.*?)</p>`)

// cardState is a card's texts and "lit/all" of its dots.
func cardState(card string) string {
	var out []string
	for _, m := range rowRE.FindAllStringSubmatch(card, -1) {
		out = append(out, regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[1], ""))
	}
	all := strings.Count(card, "<circle")
	return html.UnescapeString(strings.Join(out, " | ")) + " | " + itoa(all-strings.Count(card, `"dot-off"`)) + "/" + itoa(all)
}

// "What is going well": each card has its own unit, said under its dots, so that 4 of 5 problems next to 1,905 sessions
// are not one lit dot.
func TestGoingWellDots(t *testing.T) {
	t.Parallel()
	recs := judged(t, 1905, 5)
	for i := range 5 {
		recs[i] = withVerdict(rec(t, "p"+itoa(i), "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "x"}), "agent_drift")
	}
	recs[0].Get("out").Get("events").A[0].O.Set("resolution", py.String("unresolved"))
	h := storyOf(t, nil, nil, recs...).HTML()
	cards := strings.Split(h, `<div class="stat">`)[1:]
	if len(cards) != 2 {
		t.Fatalf("%d cards", len(cards))
	}
	cards[1], _, _ = strings.Cut(cards[1], "</section>")
	for i, want := range []struct {
		cap        string
		lit, unlit int
	}{{"1 dot = 10 sessions. ", 190, 1}, {"1 dot = 1 problem. ", 4, 1}} {
		lit, unlit := strings.Count(cards[i], `"f-as_intended"`), strings.Count(cards[i], `"dot-off"`)
		if !strings.Contains(cards[i], `<p class="cap">`+want.cap) || lit != want.lit || unlit != want.unlit {
			t.Errorf("card %d: %d lit, %d not, want %+v\n%s", i+1, lit, unlit, want, cards[i][strings.Index(cards[i], `<p class="cap">`):])
		}
	}
}

// A fix has its own dots, then come those of the other habits; a cent of rounding between the two sums adds no dot.
func TestCostFixDots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		usd, other, total float64
		this, rest        int
	}{{12, 5, 100, 12, 5}, {50, 0, 10000, 1, 0}, {9960, 0, 10000, 99, 0}, {12.5, -0.01, 100, 13, 0}} {
		R := leakReport(c.total, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: c.usd, Count: 9},
			leak.Habit{Habit: "big_output", Causes: []string{"oversize"}, USD: c.other, Count: 9})
		h := storyOf(t, R, nil).HTML()
		h, _, _ = strings.Cut(h[strings.Index(h, `id="s-fix1"`):], "</section>")
		var got []string
		for _, m := range regexp.MustCompile(`<circle [^>]*class="([\w-]+)"`).FindAllStringSubmatch(h, -1) {
			got = append(got, m[1])
		}
		want := strings.Repeat("f-agent_drift ", c.this) + strings.Repeat("w-other ", c.rest) + strings.Repeat("dot-off ", 100-c.this-c.rest)
		if strings.Join(got, " ")+" " != want {
			t.Errorf("$%v and $%v of $%v: %v", c.usd, c.other, c.total, got)
		}
	}
}

// The setup grids: the limit first, then what is over it; ten rows at most, and the caption says what a dot stands for.
func TestSetupDots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		it        SetupItem
		off, over int // -: over first
		cap       string
	}{
		{ccInstr(236), 20, 4, "Each dot is 10 lines."}, {ccInstr(6000), 4, 116, "Each dot is 50 lines."},
		{ccSkills(72, 22), 50, -22, "Each dot is one skill "}, {ccSkills(600, 599), 1, -119, "Each dot is 5 skills "},
		{cxAgents(400<<10, 400<<10), 0, 200, "Each dot is 2 KiB."},
		{SetupItem{Tool: "agy", Kind: "rulesize", N: 31000, Limit: 24000, Over: true, Project: "a", File: "GEMINI.md", SeenAt: seen}, 24, 7, "Each dot is 1,000 bytes."},
		{SetupItem{Tool: "agy", Kind: "rulesize", N: 600000, Limit: 24000, Over: true, Project: "a", File: "GEMINI.md", SeenAt: seen}, 5, 116, "Each dot is 5,000 bytes."},
	} {
		s := NewStory(setupModel(t, "en", nil, nil, c.it))
		v := s.setupViz(s.Setup[0])
		off, over := strings.Count(v, `"dot-off"`), strings.Count(v, "<circle")-strings.Count(v, `"dot-off"`)
		if off > 0 && strings.Index(v, `"dot-off"`) > strings.Index(v, `"f-agent_drift"`) {
			over = -over
		}
		if off != c.off || over != c.over || !strings.Contains(v, `<p class="cap">`+c.cap) {
			t.Errorf("%s %d: %d and %d dots, %s", c.it.Kind, c.it.N, off, over, v[strings.Index(v, `<p class="cap">`):])
		}
	}
}

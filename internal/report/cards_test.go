package report

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
)

// Both cards of the first screen have the same seven rows whatever there is to say, so that none is shifted.
func TestCardsHaveTheSameRows(t *testing.T) {
	t.Parallel()
	tag := regexp.MustCompile(`<(?:p|div)(?: class="(\w+)")?>`)
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 12, Count: 9})
	for name, s := range map[string]*Story{
		"rated": storyOf(t, R, nil, judged(t, 41, 11)...), "few": storyOf(t, R, nil, judged(t, 5, 1)...),
		"none judgeable": storyOf(t, R, nil, noReaction(rec(t, "a", "claude", "p"))),
		"cost not rated": storyOf(t, leakReport(1, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 0.1, Count: 1}), nil, judged(t, 41, 11)...),
	} {
		h := s.HTML()
		cards := strings.Split(h[strings.Index(h, `<div class="cards">`):strings.Index(h, `<div class="panel7`)], `<div class="card5">`)[1:]
		if len(cards) != 2 {
			t.Fatalf("%s: %d cards", name, len(cards))
		}
		for _, c := range cards {
			c = regexp.MustCompile(`<p class="chg.*?</p>`).ReplaceAllString(c, "")
			var rows []string
			for _, m := range tag.FindAllStringSubmatch(c, -1) {
				rows = append(rows, m[1])
			}
			if got := strings.Join(rows, ","); got != "lab,,fact,dist,,sq,goal," {
				t.Errorf("%s: rows %q", name, got)
			}
		}
	}
}

// When fewer than half of the sessions were checked, the card says so instead of who rated them.
func TestCardSaysAPartWasChecked(t *testing.T) {
	t.Parallel()
	for in, part := range map[int]bool{53: true, 27: true, 26: false, 13: false} {
		s := storyLang(t, "ko")
		s.M.J, s.M.InWindow = 13, in
		if got := strings.Contains(s.HTML(), "크게 엇나간 세션, "+itoa(in)+"개 중 13개만 점검"); got != part {
			t.Errorf("13 of %d checked: said %v", in, got)
		}
	}
}

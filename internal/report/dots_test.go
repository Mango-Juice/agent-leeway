package report

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
)

// Every grid of a report is made of the same circles, 20 a row, at the same width.
func TestOneKindOfDot(t *testing.T) {
	t.Parallel()
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 12, Count: 9})
	h := NewStory(setupModel(t, "en", R, judged(t, 41, 3), ccSkills(72, 22), ccInstr(236), cxAgents(32772, AgentsMDDefault))).HTML()
	grids := regexp.MustCompile(`(?s)<svg class="dots" viewBox="0 0 (\d+) \d+".*?</svg>`).FindAllStringSubmatch(h, -1)
	if len(grids) < 4 {
		t.Fatalf("%d grids in the fixture", len(grids))
	}
	mark := regexp.MustCompile(`<circle cx="(\d+)" cy="\d+" r="4" class="[\w-]+"/>`)
	for _, g := range grids {
		if g[1] != "217" {
			t.Errorf("a grid %s wide", g[1])
		}
		if n := len(mark.FindAllString(g[0], -1)); n == 0 || n != strings.Count(g[0], "<")-2 {
			t.Errorf("a grid with other marks: %.200s", g[0])
		}
	}
}

// A count is drawn in ten rows at most: past 200, one dot stands for 2, 5, 10 and so on.
func TestDotUnit(t *testing.T) {
	t.Parallel()
	for all, want := range map[int]int{1: 1, 200: 1, 201: 2, 600: 5, 1000: 5, 1001: 10, 3000: 20} {
		if got := dotUnit(all); got != want {
			t.Errorf("%d: one dot for %d, want %d", all, got, want)
		}
	}
}

// Rounded to dots, a few are still seen and most of them are not all.
func TestCountDotsRounding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ on, all, unit, lit, n int }{
		{27, 101, 1, 27, 101}, {150, 600, 5, 30, 120}, {1, 600, 5, 1, 120}, {599, 600, 5, 119, 120}, {600, 600, 5, 120, 120}, {0, 600, 5, 0, 120}, {4, 5, 1, 4, 5},
	} {
		g, unit := countDots(c.on, c.all, "lit")
		if lit, n := strings.Count(g, `"lit"`), strings.Count(g, "<circle"); lit != c.lit || n != c.n || unit != c.unit {
			t.Errorf("%d of %d: %d of %d dots, want %d of %d", c.on, c.all, lit, n, c.lit, c.n)
		}
	}
}

// What one dot stands for is written next to the grids, in both languages.
func TestDotLegend(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string][]string{"en": {"1 dot = 1 session", "1 dot = 1% of spend"}, "ko": {"점 하나 = 세션 하나", "점 하나 = 사용액의 1%"}} {
		s := NewStory(setupModel(t, lang, leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 12, Count: 9}), judged(t, 41, 3)))
		for _, w := range want {
			if !strings.Contains(s.HTML(), `<p class="sq">`+w+`</p>`) {
				t.Errorf("%s: no %q", lang, w)
			}
		}
	}
}

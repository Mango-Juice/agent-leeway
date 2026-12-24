package report

import (
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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
	recs := append(judged(t, 40, 11), withVerdict(noReaction(rec(t, "quiet", "claude", "p")), "undeterminable"))
	near := storyOf(t, nil, nil, recs...)
	far := storyOf(t, nil, nil, judged(t, 40, 20)...)
	want := []string{"AI rated 40 of 41 checked", "1 fewer for Fair, 7 for Good"}
	for name, out := range surfaces(near) {
		out = strings.Join(strings.Fields(html.UnescapeString(out)), " ")
		more := []string{"Serious misses in 11 of 40 sessions (28%)", near.T("d_near")}
		if name == "html" {
			more = []string{"11 of 40 (28%)", "Serious misses, rated by AI"}
			if strings.Contains(out, near.T("d_near")) {
				t.Error("the page says in words what the marker shows")
			}
		}
		for _, w := range append(more, want...) {
			if !strings.Contains(out, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
	for name, out := range surfaces(far) {
		if strings.Contains(strings.Join(strings.Fields(out), " "), far.T("d_near")) {
			t.Errorf("%s: 20 of 40 is said to be near the line", name)
		}
	}
}

// With sessions not checked, the line under the rating counts them in, near the line or not, and nothing says it twice.
func TestRatingCountsTheUnchecked(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string]string{"en": "Of 53 sessions, 13 checked, 12 rated by AI", "ko": "세션 53개 중 점검 13개, 판단 가능 12개 기준 (AI 판정)"} {
		for _, serious := range []int{4, 9} {
			recs := append(judged(t, 12, serious), withVerdict(noReaction(rec(t, "quiet", "claude", "p")), "undeterminable"))
			s := NewStory(NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang, Unjudged: map[string]int{"codex": 40}}))
			s.M.InWindow = 53
			if s.St.Near != (serious == 4) {
				t.Fatalf("%d serious: near %v", serious, s.St.Near)
			}
			all := NewStory(s.M) // every session checked: the line without the count of all
			if all.M.InWindow = 13; strings.Contains(all.driftLines()[0], "53") || all.driftLines()[0] != all.T("f_drift_basis", "n", 13, "j", 12) {
				t.Errorf("all checked: %q", all.driftLines()[0])
			}
			s.M.InWindow = 53
			for name, out := range surfaces(s) {
				if strings.Count(strings.Join(strings.Fields(out), " "), want) != 1 {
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

// Past a cut-off by less than a cent, the distance is still an amount that reaches it.
func TestDistanceIsEnough(t *testing.T) {
	t.Parallel()
	for usd, want := range map[float64]string{15.001: "$0.01 less for Fair, $11 for Good", 5.004: "$0.01 less for Good", 5.02: "$0.03 less for Good"} {
		if got := storyOf(t, leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: usd, Count: 1}), nil).St.DCost; got != want {
			t.Errorf("$%v: %q, want %q", usd, got, want)
		}
	}
}

// The open harm stands right under the rating, before the cards and the first habit to fix.
func TestOpenHarmUnderTheRating(t *testing.T) {
	t.Parallel()
	r := rec(t, "a", "claude", "p", ev{Loc: "U2", Rule: "R6b", Cause: "agent_error", Size: "major", Quote: "undo that", Summary: "deleted the backup"})
	e := r.Get("out").Get("events").A[0].O
	e.Set("irreversible_harm", py.String("yes"))
	e.Set("resolution", py.String("unresolved"))
	h := storyOf(t, nil, nil, append(judged(t, 12, 0), r)...).HTML()
	at := -1
	for _, part := range []string{"<h1 ", `<p class="harm7">Check now: deleted the backup`, `class="cards"`, "First habit to fix"} {
		i := strings.Index(h, part)
		if i <= at {
			t.Fatalf("%q missing or out of order", part)
		}
		at = i
	}
	if none := storyOf(t, nil, nil, judged(t, 12, 2)...).HTML(); strings.Contains(none, `class="harm7"`) {
		t.Error("a harm line without a harm")
	}
	for lang, want := range map[string]string{"en": "Check now (9 Dec): deleted the backup", "ko": "지금 확인할 것 (12월 9일): deleted the backup"} {
		e.Set(drift.SaidAtField, py.Value{K: py.Int, I: time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local).UnixNano()})
		for name, out := range surfaces(NewStory(NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: lang}))) {
			if !strings.Contains(out, want) {
				t.Errorf("%s, %s: no date", lang, name)
			}
		}
	}
}

// Only phones lose the dots of the first screen's cards.
func TestDotsHiddenOnPhonesOnly(t *testing.T) {
	t.Parallel()
	hide := regexp.MustCompile(`\.cards \.dots,\.cards \.sq\{display:none\}`)
	if n := len(hide.FindAllString(pageCSS, -1)); n != 1 || !hide.MatchString(strings.Join(mediaBlocks(pageCSS, "(max-width:600px)"), "")) {
		t.Errorf("%d rules hide the dots, want 1, for phones", n)
	}
}

// Screenshot dollars are worked out from image sizes: no surface calls them measured.
func TestScreenshotsAreEstimated(t *testing.T) {
	t.Parallel()
	s := storyOf(t, leakReport(100, leak.Habit{Habit: "screenshots", Causes: []string{"image"}, USD: 12, Count: 40}), nil)
	for name, out := range map[string]string{"html": s.HTML(), "md": s.Markdown()} {
		if body := out[strings.Index(out, "</style>")+1:]; !strings.Contains(body, "Estimated") || strings.Contains(body, "Measured<") || strings.Contains(body, ": Measured") {
			t.Errorf("%s: an estimate is called measured", name)
		}
	}
}

// A session with a serious problem is titled by it, not by a small one before it.
func TestSessionTitleIsItsSeriousProblem(t *testing.T) {
	t.Parallel()
	small := ev{Loc: "U2", Rule: "R3a", Cause: "agent_error", Size: "minor", Quote: "why?"}
	big := ev{Loc: "U5", Rule: "R6c", Cause: "agent_error", Size: "major", Quote: "two fail"}
	for want, evs := range map[string][]ev{"FALSE_DONE": {small, big}, "ASKED_ONLY": {small}} {
		s := storyOf(t, nil, nil, rec(t, "a", "claude", "p", evs...))
		if row := s.sessionRow(s.M.Records[0]); !strings.Contains(row, `<span class="sw8">`+html.EscapeString(s.T("cap."+want))+"<") {
			t.Errorf("%d problems: not titled %s", len(evs), want)
		}
	}
}

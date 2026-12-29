package report

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
)

// "Compared with" (docs/how-it-works.md). Lower is better on both sides.
//   - Cost: against the window of the same length just before it, from the logs; when Claude Code has deleted those logs,
//     against the numbers an earlier report saved.
//   - In-depth: against the most recent earlier check that PickCheck allows.
// A side with no sound comparison is nil, with the reason in Why.

const (
	CmpCostSame     = 0.02 // waste share: a change under 2 points is not called better or worse
	CmpPer100Floor  = 0.50 // habit rows under $0.50 per $100 in both periods are left out
	CmpMinSpend     = 5.0  // previous spend under $5: no cost comparison
	CmpMinSessions  = 10   // fewer than 10 sessions in either period: no cost comparison
	CmpMinDetail    = 10   // fewer than 10 sessions that could be judged on either side: no in-depth comparison
	CmpMinPill      = 15   // the in-depth card line needs 15 of them on each side
	CmpMinHours     = 24   // windows shorter than a day are not compared
	CmpMaxAgeDays   = 60   // a stored check or report older than this is not a baseline
	CmpSessionSlack = time.Hour
)

const (
	BasePrior  = "prior"  // the previous window of the same length, from the logs
	BaseReport = "report" // the numbers an earlier report saved
	BaseCheck  = "check"  // an earlier in-depth check
)

type Compare struct {
	Hours       int // the length of this period; whole days are said in days
	Cost, Drift *CmpSide
	CostWhy     string         // message key when Cost is nil, or a note about what it covers ("" when none)
	DriftWhy    string         // message key when Drift is nil, or a note about what it covers
	CostArgs    map[string]any // values for the cost reason (a date)
	DriftArgs   map[string]any // values for the in-depth reason (a date, counts, the project)
}

type CmpSide struct {
	State      string // better | worse | neutral: the word is shown only for better or worse
	Now, Prev  float64
	NNow, NPrv int // sessions on each side (for the in-depth side, those that could be judged: CheckAgg.Base)
	Rows       []CmpRow
	Tool       string // "" when it covers what the report covers; else the only tool compared
	Pill       bool   // shown on the first screen
	Base       string // prior | report | check
	BaseAt     time.Time
	BaseFrom   time.Time // the baseline's window
	BaseTo     time.Time
	Updated    bool           // in-depth: the judging model is a newer version of the same family
	OtherModel bool           // in-depth: another (older or unknown) version of the same family; no card line
	Other      string         // in-depth, two tools: the tool not compared ("" when none)
	OtherWhy   string         // its reason (a message key)
	OtherArgs  map[string]any // values for it
	Checked    int            // in-depth: this window's checked sessions
	InWindow   int            // in-depth: sessions in this window, when more than were checked (the "most recent N of M" line)
	Counts     bool           // rows are counts (in-depth) rather than rates
}

// CmpRow is one problem kind (counts of sessions, out of NNow and NPrv) or habit (cost per $100 spent).
type CmpRow struct {
	Key        string
	Now, Prev  float64
	NNow, NPrv int
}

// cmpState compares the shares as shown, so "12% → 12%" is never "better". A change counts only when it reaches
// CmpCostSame and is larger than what the largest single leak of the smaller period could move on its own.
func cmpState(now, prev, noise float64) string {
	d := shownPct(now) - shownPct(prev)
	const eps = 1e-9
	switch {
	case math.Abs(d) < CmpCostSame-eps || math.Abs(d) <= noise+eps:
		return "neutral"
	case d < 0:
		return "better"
	}
	return "worse"
}

// Significant says whether two rates differ by more than normal swings: by at least twice the standard error under the
// pooled rate, and with p < 0.05 in Fisher's exact test, which guards the small samples the card line allows.
func Significant(k1, n1, k2, n2 int) bool {
	if n1 <= 0 || n2 <= 0 || k1 < 0 || k2 < 0 || k1 > n1 || k2 > n2 {
		return false
	}
	p1, p2 := float64(k1)/float64(n1), float64(k2)/float64(n2)
	p := float64(k1+k2) / float64(n1+n2)
	se := math.Sqrt(p * (1 - p) * (1/float64(n1) + 1/float64(n2)))
	return p1 != p2 && math.Abs(p1-p2) >= 2*se && FisherP(k1, n1, k2, n2) < 0.05
}

// FisherP is the two-sided Fisher exact test of k1 of n1 against k2 of n2: the probability, with the margins fixed, of
// a table at most as likely as the one seen.
func FisherP(k1, n1, k2, n2 int) float64 {
	k := k1 + k2
	lnC := func(n, r int) float64 {
		a, _ := math.Lgamma(float64(n + 1))
		b, _ := math.Lgamma(float64(r + 1))
		c, _ := math.Lgamma(float64(n - r + 1))
		return a - b - c
	}
	total := lnC(n1+n2, k)
	prob := func(x int) float64 { return math.Exp(lnC(n1, x) + lnC(n2, k-x) - total) }
	seen := prob(k1)
	sum := 0.0
	for x := max(0, k-n2); x <= min(k, n1); x++ {
		if q := prob(x); q <= seen*(1+1e-7) {
			sum += q
		}
	}
	return math.Min(sum, 1)
}

var digits = regexp.MustCompile(`\d+`)

// newerModel compares the version numbers of two models of a family part by part ("gpt-6.3-astra" after
// "gpt-6.2-astra"); false when either has none.
func newerModel(a, b string) bool {
	x, y := digits.FindAllString(a, -1), digits.FindAllString(b, -1)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	for i := range min(len(x), len(y)) {
		xi, _ := strconv.Atoi(x[i])
		yi, _ := strconv.Atoi(y[i])
		if xi != yi {
			return xi > yi
		}
	}
	return len(x) > len(y)
}

func shownPct(x float64) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(Pct(x), "%"), 64)
	return v / 100
}

// Agg is a period's cost in numbers only (also what a report saves).
type Agg struct {
	Total, Leak float64
	Sessions    int
	Habits      map[string]float64 // habit -> USD
	MaxLeak     float64            // the largest single session's leak, for the noise rule
}

func AggOf(r *leak.Report) Agg {
	a := Agg{Habits: map[string]float64{}}
	if r == nil {
		return a
	}
	a.Total, a.Leak, a.Sessions = r.TotalUSD, r.LeakUSD, len(r.Sessions)
	for _, x := range r.Sessions {
		a.MaxLeak = math.Max(a.MaxLeak, x.Leak)
	}
	for _, h := range r.Habits {
		a.Habits[h.Habit] += h.USD
	}
	return a
}

func addTo[N int | float64](a, b map[string]N) {
	for k, v := range b {
		a[k] += v
	}
}

func (a Agg) Add(b Agg) Agg {
	out := Agg{Total: a.Total + b.Total, Leak: a.Leak + b.Leak, Sessions: a.Sessions + b.Sessions, Habits: map[string]float64{}, MaxLeak: math.Max(a.MaxLeak, b.MaxLeak)}
	addTo(out.Habits, a.Habits)
	addTo(out.Habits, b.Habits)
	return out
}

// CostSide compares the waste share and, as rows, the habits whose cost per $100 changed most (nil when either period is
// too small to compare).
func CostSide(now, prev Agg) *CmpSide {
	if now.Total <= 0 || prev.Total < CmpMinSpend || prev.Sessions < CmpMinSessions || now.Sessions < CmpMinSessions {
		return nil
	}
	c := &CmpSide{Now: now.Leak / now.Total, Prev: prev.Leak / prev.Total, NNow: now.Sessions, NPrv: prev.Sessions, Pill: true}
	small := prev
	if now.Total < prev.Total {
		small = now
	}
	noise := small.MaxLeak / small.Total // the waste share one session's leak moves in the smaller period
	c.State = cmpState(c.Now, c.Prev, noise)
	for k := range now.Add(prev).Habits {
		a, b := now.Habits[k]/now.Total*100, prev.Habits[k]/prev.Total*100
		if a >= CmpPer100Floor || b >= CmpPer100Floor {
			c.Rows = append(c.Rows, CmpRow{Key: k, Now: a, Prev: b})
		}
	}
	c.Rows = sortRows(c.Rows)
	return c
}

// sortRows keeps the 3 rows that changed most: by rate when the rows are counts (out of NNow and NPrv), else by value.
func sortRows(rows []CmpRow) []CmpRow {
	change := func(r CmpRow) float64 {
		if r.NNow > 0 && r.NPrv > 0 {
			return math.Abs(r.Now/float64(r.NNow) - r.Prev/float64(r.NPrv))
		}
		return math.Abs(r.Now - r.Prev)
	}
	slices.SortFunc(rows, func(a, b CmpRow) int { return cmp.Or(cmp.Compare(change(b), change(a)), strings.Compare(a.Key, b.Key)) })
	return rows[:min(3, len(rows))]
}

// cmpSpan is the length of the period as said in the text: "30 days", "day", "36 hours" (never "1 days").
func (s *Story) cmpSpan() string {
	h := s.Compare.Hours
	switch {
	case h == 24:
		return s.T("cmp_span_day")
	case h%24 == 0:
		return s.T("cmp_span_days", "n", h/24)
	}
	return s.T("cmp_span_hours", "n", h)
}

// cmpDate is a day as the report says it: "1 Sep" / "9월 1일" (local time).
func (s *Story) cmpDate(t time.Time) string {
	t = t.In(time.Local)
	if s.Lang == "ko" {
		return fmt.Sprintf("%d월 %d일", int(t.Month()), t.Day())
	}
	return fmt.Sprintf("%d %s", t.Day(), t.Month().String()[:3])
}

// cmpOn says whether a side is shown: the in-depth side only when this period has checked sessions.
func (s *Story) cmpOn(drift bool) *CmpSide {
	c := s.Compare
	if c == nil {
		return nil
	}
	if drift {
		if !s.DriftRun() {
			return nil
		}
		return c.Drift
	}
	return c.Cost
}

// cmpLab names a side's baseline: in a sentence ("cmp_base_") or as a short label ("cmp_lab_", "cmp_short_").
func (s *Story) cmpLab(key string, c *CmpSide) string {
	if c.Base == BasePrior || c.Base == "" {
		return s.T(key+"prior", "span", s.cmpSpan())
	}
	return s.T(key+c.Base, "date", s.cmpDate(c.BaseAt))
}

// CmpTerm is the short form after a terminal or Markdown row's fact, only when the card shows a change line.
func (s *Story) CmpTerm(drift bool) string {
	c := s.cmpOn(drift)
	if c == nil || !c.Pill || c.Tool != "" {
		return ""
	}
	cuts := CostCuts
	if drift {
		cuts = DriftCuts
	}
	kv := []any{"prev", ratePct(c.Prev, cuts), "now", ratePct(c.Now, cuts), "lab", s.cmpLab("cmp_lab_", c)}
	if c.State == "better" || c.State == "worse" {
		return s.T("cmp_term", append(kv, "word", s.T("cmp_word_"+c.State))...)
	}
	return s.T("cmp_term_n", kv...)
}

func (s *Story) CmpAny() bool { return s.CmpTerm(true) != "" || s.CmpTerm(false) != "" }

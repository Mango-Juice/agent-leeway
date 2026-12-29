package report

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Status cut-offs: serious-miss sessions at most 10% good, at most 25% fair; money lost to
// habits at most 5% good, at most 15% fair (all inclusive: exactly 5% is good). Fewer than MinJudged sessions that
// could be judged (Model.Base) give no drift rating.
var (
	DriftCuts = [2]float64{0.10, 0.25}
	CostCuts  = [2]float64{0.05, 0.15}
)

// MinJudged is the fewest sessions that could be judged (Model.Base) that get a drift rating.
const MinJudged = 10

// levels are the ratings, best first.
var levels = []string{"good", "watch", "attention"}

// Status is the rating of each axis.
type Status struct {
	Drift, Cost, Overall string  // good | watch | attention | na
	Serious              int     // sessions of the base with a serious miss (agent drift or prompt gap)
	Share                float64 // money lost to habits / spend
	DDrift, DCost        string  // distance to the next better level and to Good; with too little to rate, the rule
	Near                 bool    // about 1 in 10 of the serious misses judged otherwise would change the drift rating
	CostFew              bool    // too little spend or too few sessions to rate cost (Cost stays "na", the amount is shown)
}

// CostFew is when cost gets no rating: under CmpMinSpend of spend or under CmpMinSessions sessions, the floors the
// cost comparison uses, so a few cents lost in a first day of logs is not called Poor.
func costFew(m *Model) bool {
	return m.TotalUSD < CmpMinSpend || (m.NSessions >= 0 && m.NSessions < CmpMinSessions)
}

func level(x float64, cuts [2]float64) string {
	switch {
	case x <= cuts[0]:
		return "good"
	case x <= cuts[1]:
		return "watch"
	}
	return "attention"
}

// nearCut says that the drift rating is another one when about 1 in 10 of the serious misses (at least 1) are judged
// otherwise, in either direction.
func nearCut(serious, base int) bool {
	k := max(int(math.Round(float64(serious)/10)), 1)
	at := func(n int) string { return level(float64(n)/float64(base), DriftCuts) }
	return at(max(serious-k, 0)) != at(serious) || at(min(serious+k, base)) != at(serious)
}

func (s *Story) status() Status {
	m := s.M
	st := Status{Drift: "na", Cost: "na", Overall: "na", Serious: m.Serious}
	if m.TotalUSD > 0 {
		st.Share = m.LeakUSD / m.TotalUSD
	}
	if m.Base < MinJudged {
		st.DDrift = s.T("drift_few_rule", "k", MinJudged)
	} else {
		st.Drift = level(float64(st.Serious)/float64(m.Base), DriftCuts)
		st.Near = nearCut(st.Serious, m.Base)
		fewer := func(cut float64) int { return st.Serious - int(math.Floor(cut*float64(m.Base))) }
		st.DDrift = s.T(distKey(st.Drift, "drift"), "f", fewer(DriftCuts[1]), "k", fewer(DriftCuts[0]))
	}
	switch {
	case m.LeakR == nil || m.TotalUSD <= 0:
	case costFew(m):
		st.CostFew = true
		st.DCost = s.T("cost_few_rule", "usd", fmt.Sprintf("$%g", CmpMinSpend), "k", CmpMinSessions, "n", max(m.NSessions, 0))
	default:
		st.Cost = level(st.Share, CostCuts)
		less := func(cut float64) string { // dollars not lost are not spent either: (leak - x) / (total - x) = cut
			gap := (m.LeakUSD - cut*m.TotalUSD) / (1 - cut)
			if gap < 10 { // "$3 less" read wrong when only $2.58 was lost; up to the cent, so that it is enough
				return Money(math.Max(math.Ceil(gap*100-1e-6), 1) / 100)
			}
			return "$" + Thousands(int(math.Ceil(gap)))
		}
		st.DCost = s.T(distKey(st.Cost, "cost"), "fair", less(CostCuts[1]), "usd", less(CostCuts[0]))
	}
	for _, l := range []string{st.Drift, st.Cost} {
		if l != "na" && (st.Overall == "na" || slices.Index(levels, l) > slices.Index(levels, st.Overall)) {
			st.Overall = l
		}
	}
	return st
}

// distKey is the message for the distance to a better rating of an axis ("drift" or "cost").
func distKey(lv, axis string) string {
	switch lv {
	case "good":
		return "d_best"
	case "watch":
		return "d_good_" + axis
	}
	return "d_fair_" + axis
}

// ratePct is a rated share as a percent, with more decimals where it would read as a cut-off it is not at.
func ratePct(x float64, cuts [2]float64) string {
	if x == 0 {
		return "0%"
	}
	for _, c := range cuts {
		if x == c || Pct(x) != Pct(c) {
			continue
		}
		if fmt1(x*100) != fmt1(c*100) {
			return fmt1(x*100) + "%"
		}
		return fmt.Sprintf("%.2f%%", x*100)
	}
	return Pct(x)
}

// driftFact is the "did what you asked" fact: the serious misses out of the sessions that could be judged.
func (s *Story) driftFact() string {
	m := s.M
	if m.Base == 0 {
		return s.T("f_drift_none")
	}
	pct := ""
	if s.St.Drift != "na" {
		pct = map[bool]string{true: "(", false: " ("}[s.Lang == "ko"] + ratePct(float64(s.St.Serious)/float64(m.Base), DriftCuts) + ")"
	}
	return s.T("f_drift", "n", s.St.Serious, "j", m.Base, "pct", pct)
}

// driftBasis says which sessions the drift rating rests on.
func (s *Story) driftBasis() string {
	switch m := s.M; {
	case m.InWindow > m.J:
		return s.T("f_drift_basis_of", "all", m.InWindow, "n", m.J, "j", m.Base)
	case m.Base > 0:
		return s.T("f_drift_basis", "n", m.J, "j", m.Base)
	}
	return ""
}

// driftLines are what the drift rating rests on: which sessions, how far a better rating is, and whether it is close to
// the line.
func (s *Story) driftLines() []string {
	near := ""
	if s.St.Near {
		near = s.T("d_near")
	}
	return said(s.driftBasis(), s.St.DDrift, near)
}

// noRating are the words shown in place of a rating: nothing checked yet, nothing to rate, too little to rate.
var noRating = map[string]string{"none": "drift_none_word", "na": "rating.na", "few": "cost_few_word"}

// scale is the rating on its scale, for the terminal: "good [FAIR] poor".
func (s *Story) scale(lv string) string {
	if key := noRating[lv]; key != "" {
		return s.T(key)
	}
	var w []string
	for i, l := range levels {
		word := strings.ToLower(s.T("scale." + itoa(i)))
		if l == lv {
			word = "[" + strings.ToUpper(word) + "]"
		}
		w = append(w, word)
	}
	return strings.Join(w, " ")
}

// axisRow is one axis of the rating: its level, the fact it rests on, the change since the last period, and how far a
// better rating is (or, with nothing checked, the command to check).
type axisRow struct{ label, lv, fact, change, dist string }

// axisRows are the rows of the terminal and Markdown; command wraps the command, and costNote follows the cost.
func (s *Story) axisRows(command func(string) string, costNote string) []axisRow {
	m, st := s.M, s.St
	rows := []axisRow{{s.T("c_drift"), st.Drift, s.driftFact(), s.CmpTerm(true), strings.Join(s.driftLines(), " · ")}}
	if !s.DriftRun() {
		rows[0] = axisRow{s.T("c_drift"), "none", s.NoneFact(), "", s.noneCmd(plain, command)}
	}
	if m.LeakR != nil {
		rows = append(rows, axisRow{s.T("c_cost"), costLv(st), s.T("f_cost", "leak", Money(m.LeakUSD), "total", Money(m.TotalUSD)) + costNote, s.CmpTerm(false), st.DCost})
	}
	return rows
}

// costLv is the cost row's level: "few" (a word in place of the scale) when there is too little to rate.
func costLv(st Status) string {
	if st.CostFew {
		return "few"
	}
	return st.Cost
}

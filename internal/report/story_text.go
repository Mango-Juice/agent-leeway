package report

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// What more than one of the HTML, Markdown and terminal reports say, whatever their format.

// FirstAction is the first screen's action and, in theme mode, the theme it is about ("" otherwise).
func (s *Story) FirstAction() (action, label string) {
	f := s.Top[0]
	if th := s.Thing(f); th != nil && th.Mode == "theme" {
		label = th.Theme.Label
	}
	return s.Plain(f).Action, label
}

// noCompare says the judges are not to be compared; only with two judges.
func (s *Story) noCompare() string {
	switch {
	case len(s.M.Verdicts) > 2:
		return s.T("judge_note.many")
	case len(s.M.Verdicts) > 1:
		return s.T("judge_note")
	}
	return ""
}

// themeBy says who grouped a theme, and that its draft line is from there when one is shown.
func (s *Story) themeBy(f *Finding, th *Thing) string {
	draft := ""
	if s.Draft(f, th) != nil {
		draft = s.T("th_by_draft")
	}
	return s.T("th_by", "tool", s.X.Tool(th.Theme.Tool), "draft", draft)
}

type barRow struct {
	Label  string
	Value  float64
	Approx bool     // an estimate (screenshots): shown as "about $X"
	F      *Finding // the finding of an in-depth row
	Other  bool     // the rest of the cost, with no recorded cause
}

// PictureRows are the sessions of the base affected per problem, and the money lost per habit with an "Other" row so
// that the bars add up to the first screen's total.
func (s *Story) PictureRows() (drift, cost []barRow) {
	for _, f := range bySessions(s.Findings) {
		drift = append(drift, barRow{Label: s.prob(f), Value: float64(f.InBase), F: f})
	}
	sum := 0.0
	for _, f := range byUSD(s.Leak) {
		cost = append(cost, barRow{Label: s.prob(f), Value: f.USD, Approx: estimated(f)})
		sum += f.USD
	}
	if rest := s.M.LeakUSD - sum; rest >= 0.005 { // less is rounding
		cost = append(cost, barRow{Label: s.T("prob_other"), Value: rest, Other: true})
	}
	return drift, cost
}

// costCap is the caption of the cost bars; it explains "Other" only when that bar is there.
func (s *Story) costCap(rows []barRow) string {
	out := s.T("pic8_cost_cap", "total", Money(s.M.LeakUSD))
	if len(rows) > 0 && rows[len(rows)-1].Other {
		out += " " + s.T("pic8_cost_cap_other")
	}
	return out
}

func (s *Story) prob(f *Finding) string {
	if v, ok := s.S["prob."+Key(f)]; ok {
		return v
	}
	return s.Plain(f).Action
}

// picDriftLead is the sentence over the problems, on the first of them: nothing of it is rated only when nothing is.
func (s *Story) picDriftLead(top barRow) string {
	if top.F.InBase == 0 {
		return s.T("pic8_drift_unrated", "a", top.Label, "n", top.F.Unrated())
	}
	return s.T("pic8_drift_lead", "a", top.Label, "x", s.share(top.F, "unit_s"))
}

func (s *Story) judgesTitle() string {
	if len(s.M.Verdicts) > 1 {
		return s.T("pic_judge")
	}
	return s.T("pic_judge1")
}

func (s *Story) verdictWords(v JudgeVerdicts) string {
	var parts []string
	for _, k := range verdictParts {
		if c := v.Counts[k]; c > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", s.T("leg.v_"+k), c))
		}
	}
	return strings.Join(parts, " · ")
}

// sessLead says how the checked sessions split (Model.Split); the three numbers add up to them.
func (s *Story) sessLead() string {
	m, x := s.M, ""
	if m.FoundUnrated > 0 {
		x = s.T("look8_sess_unrated", "n", m.FoundUnrated)
	}
	return s.T("look8_sess_lead", "n", m.Split[SplitFound], "j", m.J, "x", x, "f", m.Split[SplitFine], "u", m.Split[SplitUnclear])
}

// eventName is a problem's name, the one its bar has; the rule's for one that is counted in no bar.
func (s *Story) eventName(e *Event) string {
	return cmp.Or(s.S["prob."+e.Kind], s.X.Rule(e.Rule))
}

func (s *Story) caseTitle(kind, tool string) string {
	key := "cap." + kind
	if _, ok := s.S[key]; !ok {
		key = "cap.MISTAKE"
	}
	return s.T(key, "file", fileOf[tool])
}

// tags are what a listed session is marked with. "Not rated" is left out where the verdict says it.
func (s *Story) tags(r *Record) []string {
	var out []string
	if r.Partial {
		out = append(out, s.X.T["partial"])
	}
	if r.Origin == "uncertain" {
		out = append(out, s.X.T["origin_uncertain"])
	}
	if !r.InBase() && r.verdictKey() != foundUnrated {
		out = append(out, s.X.T["not_rated"])
	}
	return out
}

// sessionsWorstFirst orders sessions with events by verdict, then by number of events.
func sessionsWorstFirst(m *Model) []*Record {
	rs := filter(m.Records, func(r *Record) bool { return r.Split() == SplitFound })
	slices.SortStableFunc(rs, func(a, b *Record) int {
		return cmp.Or(VerdictRank(a.Verdict)-VerdictRank(b.Verdict), len(b.Events)-len(a.Events))
	})
	return rs
}

// plainName is a file or project name with each run of control characters or direction marks (a right-to-left override
// would show it reversed) as one U+FFFD, so it cannot read as another file's.
func plainName(s string) string {
	var b strings.Builder
	marked := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			if !marked {
				b.WriteRune('\uFFFD')
			}
			marked = true
			continue
		}
		marked = false
		b.WriteRune(r)
	}
	return b.String()
}

func joinDot(a, b string) string {
	if b == "" {
		return a
	}
	return a + " · " + b
}

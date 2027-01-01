package report

import (
	"cmp"
	"fmt"
	"strings"
)

// MethodRows are label and text; the levels table follows the second row.
func (s *Story) MethodRows() [][2]string {
	m := s.M
	n := m.NSessions
	if n < 0 {
		n = m.J
	}
	var rows [][2]string
	for i := range 4 {
		k := fmt.Sprintf("m_rows.%d.1", i)
		if i == 1 && !s.DriftRun() {
			k += map[bool]string{true: ".costs", false: ".none"}[len(s.setupShown()) == 0]
		} else if i == 1 && agyJudged(m) { // Antigravity CLI sessions may be judged by another tool's model
			k += ".agy"
		}
		if i == 0 && m.LeakR != nil && m.LeakR.Agy { // the Antigravity CLI logs were read too (or only them)
			k += map[bool]string{true: ".agy_only", false: ".agy"}[m.Tool == "agy"]
		}
		if i == 3 && s.DriftRun() { // the page was built here, but the check before it sent parts of the sessions
			k += map[bool]string{true: ".agy", false: ".drift"}[agyJudged(m)]
		}
		rows = append(rows, [2]string{s.T(fmt.Sprintf("m_rows.%d.0", i)), s.T(k, "a", m.From, "b", m.To, "n", n, "d", cmp.Or(m.PricesRead, "?"))})
		if i == 0 && m.NotForCheck > 0 {
			rows[0][1] += " " + s.T("m_rows_rest", "d", n-m.NotForCheck, "n", m.NotForCheck)
		}
	}
	return rows
}

// agyJudged says whether any Antigravity CLI session in the report was judged.
func agyJudged(m *Model) bool {
	for _, v := range m.Verdicts {
		if v.Tool == "agy" {
			return true
		}
	}
	return false
}

// Notes are the facts about how this report was made, when they apply. Sessions left out are named once, under the
// judges' results.
func (s *Story) Notes() []string {
	m := s.M
	out := append(s.X.Warnings(m), said(s.assumedLine())...)
	add := func(n int, key string, kv ...any) {
		if n > 0 {
			out = append(out, s.X.Tr(key, append(kv, "n", n)...))
		}
	}
	add(m.PartialSessions, "m_partial", "c", Thousands(m.OmittedChars))
	add(m.OriginUncertain, "m_origin")
	add(m.InstrCurrent, "m_instr")
	out = append(out, said(s.ruleLeftLine())...)
	add(m.Masked, "m_masked")
	add(m.Unplaced, "m_unplaced")
	if m.Bad > 0 || m.Dropped > 0 {
		add(m.J, "m_cite", "q", m.Quotes, "b", m.Bad, "d", m.Dropped)
	} else if m.J > 0 {
		add(m.Quotes, "m_cite_all", "q", m.Quotes)
	}
	if len(m.Themes) > 0 {
		out = append(out, s.T("m_themes", "n", len(m.Themes)))
	}
	return out
}

// assumedLine names the models with no row in the price table, what each was priced like and its share of the tokens.
func (s *Story) assumedLine() string {
	if s.M.LeakR == nil {
		return ""
	}
	var xs []string
	for _, a := range s.M.LeakR.Info.Assumed {
		xs = append(xs, s.T("m_assumed_one", "model", s.shownName(a.Model), "like", a.PricedLike(), "pct", Pct(a.TokenShare)))
	}
	if len(xs) == 0 {
		return ""
	}
	return s.T("m_assumed", "list", s.join(xs, "; ", "; "))
}

func notesHTML(notes []string) string {
	out := ""
	for _, n := range notes {
		first, rest, _ := strings.Cut(E(n), " ")
		out += ` <span class="xs t3">` + noBreak("· "+first) + " " + rest + `</span>`
	}
	return out
}

func (s *Story) methodBlock() string {
	var b strings.Builder
	fmt.Fprintf(&b, `<div><h3>%s</h3><div class="meth8">`, E(s.T("look_method")))
	for _, r := range s.MethodRows() {
		fmt.Fprintf(&b, `<div class="m"><b>%s</b><p>%s</p></div>`, E(r[0]), E(r[1]))
	}
	var lv strings.Builder
	lv.WriteString(`<table class="mtab8"><thead><tr>`)
	for c := range 3 {
		fmt.Fprintf(&lv, `<th>%s</th>`, E(s.S[fmt.Sprintf("m_axis.%d", c)]))
	}
	lv.WriteString(`</tr></thead><tbody>`)
	for r := range 3 {
		lv.WriteString(`<tr>`)
		for c := range 3 {
			// the cut-off each row names: Good and Fair end at the lower and upper cut, Poor starts past the upper
			cuts := [3][2]float64{{}, DriftCuts, CostCuts}[c]
			fmt.Fprintf(&lv, `<td>%s</td>`, E(s.T(fmt.Sprintf("m_level_rows.%d.%d", r, c), "cut", cutPct(cuts[min(r, 1)]))))
		}
		lv.WriteString(`</tr>`)
	}
	lv.WriteString(`</tbody></table>`)
	var rules strings.Builder
	for _, l := range s.idleRules() {
		fmt.Fprintf(&rules, `<p class="xs t3" style="margin-top:6px">%s</p>`, E(l))
	}
	fmt.Fprintf(&b, `<div class="m wide"><b>%s</b>%s<p class="xs t3" style="margin-top:6px">%s</p>%s</div>`, E(s.T("m_levels")), lv.String(), E(s.T("m_note", "k", MinJudged)), rules.String())
	if notes := s.Notes(); len(notes) > 0 {
		var nb strings.Builder
		for _, n := range notes {
			nb.WriteString(`<li>` + E(n) + `</li>`)
		}
		fmt.Fprintf(&b, `<div class="m wide"><b>%s</b><ul>%s</ul></div>`, E(s.T("m_notes")), nb.String())
	}
	fmt.Fprintf(&b, `</div><p class="cap8">%s</p><p class="cap8">%s</p></div>`, aLink(docsURL(), s.T("m_more")+" →"), aLink(wrongURL(), s.T("m_wrong")+" →"))
	return b.String()
}

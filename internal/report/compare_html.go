package report

import (
	"fmt"
	"time"
)

var cmpIcon = map[string]string{"better": "✓", "worse": "!"}

// cmpPill is the end of a card's first row: the earlier rate and its baseline, with an icon only for a change bigger
// than normal swings.
func (s *Story) cmpPill(c *CmpSide, cuts [2]float64) string {
	if c == nil || !c.Pill || c.Tool != "" {
		return ""
	}
	key, icon := "cmp_card", ""
	if ratePct(c.Prev, cuts) == ratePct(c.Now, cuts) {
		key = "cmp_card_same"
	}
	if c.State == "better" || c.State == "worse" {
		icon = fmt.Sprintf(`<span class="ci" role="img" aria-label="%s">%s</span>`, E(s.T("cmp_full_"+c.State, "base", s.cmpLab("cmp_base_", c))), cmpIcon[c.State])
	}
	return fmt.Sprintf(`<p class="chg %s">%s%s</p>`, c.State, icon, E(s.T(key, "base", s.cmpLab("cmp_short_", c), "x", ratePct(c.Prev, cuts))))
}

// cmpSpanAdj is the length as an adjective: "30-day", "7-day", "36-hour" / "30일".
func (s *Story) cmpSpanAdj() string {
	h := s.Compare.Hours
	if h%24 == 0 {
		return s.T("cmp_spanadj_days", "n", h/24)
	}
	return s.T("cmp_spanadj_hours", "n", h)
}

func (s *Story) cmpWhy(key string, args map[string]any) string {
	kv := []any{"span", s.cmpSpan(), "spanadj", s.cmpSpanAdj(), "m", CmpMinDetail, "project", s.T("cmp_one_project")}
	for k, v := range args {
		if t, ok := v.(time.Time); ok {
			v = s.cmpDate(t)
		}
		kv = append(kv, k, v)
	}
	return s.T(key, kv...)
}

// cmpDetail is the list under a whole-picture block: what it is compared with, the headline and up to 3 rows that
// changed most, or one line saying why there is nothing to compare.
func (s *Story) cmpDetail(drift bool) string {
	cm := s.Compare
	if cm == nil || (drift && !s.DriftRun()) {
		return ""
	}
	c, why, args := cm.Cost, cm.CostWhy, cm.CostArgs
	if drift {
		c, why, args = cm.Drift, cm.DriftWhy, cm.DriftArgs
	}
	if c == nil {
		if why == "" {
			return ""
		}
		return fmt.Sprintf(`<div class="cmp8"><p class="nb">%s</p></div>`, E(s.cmpWhy(why, args)))
	}
	rows := ""
	if drift {
		for _, r := range c.Rows {
			rows += s.cmpCount(r)
		}
	} else {
		rows = s.cmpRow(c.State, s.T("cmp_waste"), ratePct(c.Now, CostCuts), ratePct(c.Prev, CostCuts))
		for _, r := range c.Rows {
			rows += s.cmpRow("neutral", s.S["prob."+r.Key], s.T("cmp_per100", "v", Money(r.Now)), Money(r.Prev))
		}
	}
	notes := ""
	for _, n := range s.cmpNotes(c, why, args) {
		notes += `<p class="nb">` + E(n) + `</p>`
	}
	return `<div class="cmp8"><h4>` + E(s.cmpHead(c)) + `</h4><ul>` + rows + `</ul>` + notes + `</div>`
}

func (s *Story) cmpHead(c *CmpSide) string {
	head := s.T("cmp_head_prior", "span", s.cmpSpan())
	if c.Base == BaseReport || c.Base == BaseCheck {
		head = s.T("cmp_head_"+c.Base, "date", s.cmpDate(c.BaseAt), "from", s.cmpDate(c.BaseFrom), "to", s.cmpDate(c.BaseTo))
	}
	if c.Counts {
		head += s.T("cmp_head_n", "then", c.NPrv, "now", c.NNow)
	}
	if c.Tool != "" {
		head += s.T("cmp_head_tool", "tool", s.X.Tool(c.Tool))
	}
	return head
}

// cmpRow is a rate now and before. Only the headline has the word (better, worse).
func (s *Story) cmpRow(state, label, now, prev string) string {
	word, icon := "", ""
	if state != "neutral" {
		word, icon = " · "+s.T("cmp_word_"+state), `<span class="ci" aria-hidden="true">`+cmpIcon[state]+`</span>`
	}
	return fmt.Sprintf(`<li class="%s">%s<span>%s%s</span><span class="cv"><b>%s</b> · %s</span></li>`,
		state, icon, E(label), E(word), E(now), E(s.T("cmp_was", "x", prev)))
}

func (s *Story) cmpCount(r CmpRow) string {
	label := s.S["prob."+r.Key]
	if r.Key == "SERIOUS" {
		label = s.T("cmp_serious")
	}
	return fmt.Sprintf(`<li class="cnt"><span>%s</span><span class="cv"><b>%s</b></span></li>`, E(label),
		E(s.T("cmp_of", "k", int(r.Prev), "n", r.NPrv)+" → "+s.T("cmp_of", "k", int(r.Now), "n", r.NNow)))
}

func (s *Story) cmpNotes(c *CmpSide, why string, args map[string]any) []string {
	var notes []string
	if c.InWindow > c.Checked {
		notes = append(notes, s.T("cmp_slice", "n", c.Checked, "m", c.InWindow))
	}
	if c.Updated {
		notes = append(notes, s.T("cmp_updated"))
	}
	if c.OtherModel {
		notes = append(notes, s.T("cmp_other_version"))
	}
	if c.Other != "" { // two tools, one compared: why the other is not
		notes = append(notes, s.T("cmp_other_tool", "tool", s.X.Tool(c.Other), "why", s.cmpWhy(c.OtherWhy, c.OtherArgs)))
	}
	if why != "" {
		notes = append(notes, s.cmpWhy(why, args))
	}
	return append(notes, s.T("cmp_caveat"))
}

const cmpCSS = `.chg{display:flex;align-items:center;gap:5px;font-size:12.5px;color:var(--t3);white-space:nowrap}
.chg .ci{display:inline-grid;place-items:center;width:15px;height:15px;border-radius:50%;font-size:10px;font-weight:700;flex:none;border:1.5px solid currentColor}
.chg.better .ci{color:var(--good,#4b8a5c)}.chg.worse .ci{color:var(--poor,#b14a30)}
.cmp8{margin-top:16px;border-top:1px solid var(--line);padding-top:12px}.cmp8 h4{font-size:13px;font-weight:650;color:var(--t2);margin:0 0 8px}
.cmp8 ul{list-style:none;margin:0;padding:0;display:grid;gap:7px}.cmp8 li{display:grid;grid-template-columns:20px minmax(0,1fr);gap:2px 8px;font-size:14px;line-height:1.4}
.cmp8 li.cnt{grid-template-columns:minmax(0,1fr) auto;gap:8px}
.cmp8 li .ci{grid-row:span 2;display:inline-grid;place-items:center;width:18px;height:18px;border-radius:50%;font-size:11px;font-weight:700;border:1.5px solid currentColor;margin-top:1px}
.cmp8 li.better .ci{color:var(--good,#4b8a5c)}.cmp8 li.worse .ci{color:var(--poor,#b14a30)}.cmp8 li.neutral>span{grid-column:2}.cmp8 ul:not(:has(.ci)) li.neutral>span{grid-column:1/-1}
.cmp8 .cv{font-size:12.5px;color:var(--t3)}.cmp8 .cv b{font-weight:600;color:var(--t2)}.cmp8 .nb{font-size:12.5px;color:var(--t3);margin:4px 0 0}
`

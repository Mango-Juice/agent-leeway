package report

import (
	"fmt"
	"strings"
)

// agyGapRows are the Antigravity CLI cache re-processing amounts by gap (nil without Antigravity CLI responses).
func (s *Story) agyGapRows() [][2]string {
	R := s.M.LeakR
	if R == nil || !R.Agy {
		return nil
	}
	var rows [][2]string
	for _, g := range R.AgyGaps {
		rows = append(rows, [2]string{s.T("agy_gap." + g.Gap), s.T("agy_gap.val", "usd", Money(g.USD), "n", g.Count)})
	}
	return rows
}

// agyGapBlock is the Look things up block for Antigravity CLI cache re-processing ("" without it).
func (s *Story) agyGapBlock() string {
	rows := s.agyGapRows()
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="setup9" id="agy-gap"><h3>%s</h3><p class="lsub">%s</p><ul class="su9">`, E(s.T("agy_gap.h")), E(s.T("agy_gap.sub")))
	for _, r := range rows {
		fmt.Fprintf(&b, `<li class="ok"><span class="ci" aria-hidden="true">·</span><span class="nm">%s</span><span class="vv">%s</span><span class="ln"></span></li>`, E(r[0]), E(r[1]))
	}
	b.WriteString(`</ul></div>`)
	return b.String()
}

// agyGapMD is the same block in Markdown.
func (s *Story) agyGapMD() []string {
	rows := s.agyGapRows()
	if len(rows) == 0 {
		return nil
	}
	md := []string{"### " + s.T("agy_gap.h"), "", s.T("agy_gap.sub"), "", "| | |", "|:--|:--|"}
	for _, r := range rows {
		md = append(md, "| "+r[0]+" | "+mq(r[1])+" |")
	}
	return append(md, "")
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

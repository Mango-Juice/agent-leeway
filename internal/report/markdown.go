package report

import (
	"slices"
	"strings"
)

// mq neutralizes text for Markdown: one line, no raw HTML, no links or images (a remote image would make a viewer
// contact a third party), no code spans, no table breaks.
func mq(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;", "![", "!\\[", "](", "]\\(", "`", "'", "|", "\\|").Replace(collapse(s))
}

// mdName is a file or project name as Markdown text, its signs escaped so that the name reads as it is.
func mdName(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "`", "\\`", "\\", "\\\\", "|", "\\|", "*", "\\*", "_", "\\_",
		"~", "\\~", "[", "\\[", "]", "\\]").Replace(s)
}

func code(s string) string { return "`" + strings.ReplaceAll(s, "`", "'") + "`" }

func link(title, url string) string {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		return "[" + mq(title) + "](" + url + ")"
	}
	return mq(title) + " (" + mq(url) + ")"
}

// certainMD is how sure a finding is, with its notes, and its draft line to copy.
func (s *Story) certainMD(f *Finding, more ...string) []string {
	r := []string{"_" + s.T("how_sure") + ": " + strings.Join(append([]string{s.X.Level(sure(f))}, s.X.Notes(f)...), " · ") + "_", ""}
	r = append(r, more...)
	if d := s.Draft(f, s.Thing(f)); d != nil {
		r = append(r, d.Label, "", "```text", d.Line, "```", "")
	}
	return append(r, s.setupFixMD(f)...)
}

func (s *Story) fixMD(i int, f *Finding) []string {
	x, th := s.Plain(f), s.Thing(f)
	r := []string{`<a id="` + f.ID + `"></a>`, "## " + s.T("fix_n", "i", i+1, "n", len(s.Top)) + ": " + x.Action, ""}
	if th == nil {
		r = append(r, "**"+x.Hook+"**", "")
	} else {
		lab, ctx := s.ThingText(f, th)
		r = append(r, "**"+ctx+"**", "")
		if th.Mode != "theme" {
			r = append(r, "> "+mq(lab)+": "+marked(mq(th.Quote), th.By), "")
		} else {
			r = append(r, "> "+s.WithinLine(f, th)+"  ", "> **"+mq(lab)+"**  ")
			if len(th.Quotes) > 0 {
				r = append(r, "> "+s.T("th_words")+":  ")
			}
			for _, q := range th.Quotes {
				r = append(r, "> “"+mq(q)+"”  ")
			}
			r = append(r, "> _"+s.themeBy(f, th)+"_", "")
		}
	}
	r = append(r, x.Why+" "+x.SrcMD(s.T("source")), "")
	if estimated(f) {
		return append(r, s.certainMD(f, "_"+s.T("shots_est")+"_", "")...)
	}
	return append(r, s.certainMD(f)...)
}

func (s *Story) evMD(f *Finding) []string {
	var r []string
	th := s.Thing(f)
	cases := s.CasesFor(f, th)
	for _, e := range cases[:min(2, len(cases))] {
		r = append(r, "**"+s.caseTitle(Key(f), e.Rec.Tool)+"**", "")
		for _, l := range s.talk(e, 150) {
			r = append(r, "> "+l.label+": "+marked(mq(l.text), l.by)+"  ")
		}
		r = append(r, "", "→ "+s.fixedLine(e), "")
	}
	for _, a := range s.steps(f, th) {
		lead := s.T("how_fix")
		if a.Tool != "" {
			lead = s.X.Tool(a.Tool)
		}
		r = append(r, "**"+lead+":** "+s.X.Do(a, code), "")
	}
	if eg := s.Plain(f).Eg; eg != "" {
		r = append(r, eg, "")
	}
	return r
}

func (s *Story) Markdown() string {
	s.mdNames = true
	defer func() { s.mdNames = false }()
	md := s.openingMD()
	for i, f := range s.Top {
		md = append(md, s.fixMD(i, f)...)
		md = append(md, s.evMD(f)...)
	}
	if len(s.Good) > 0 {
		md = append(md, "## "+s.T("good_h"), "")
		for _, g := range s.Good {
			md = append(md, "- **"+g.Value+"** "+g.Text+" "+g.Caption)
		}
		md = append(md, "")
	}
	md = append(md, s.pictureMD()...)
	md = append(md, s.judgesMD()...)
	md = append(md, "", "## "+s.T("look_h"), "", s.T("look8_sub"), "")
	md = append(md, s.othersMD()...)
	md = append(md, s.setupMD()...)
	md = append(md, s.agyGapMD()...)
	md = append(md, s.sessionsMD()...)
	md = append(md, s.methodMD()...)
	return strings.Join(md, "\n")
}

// ratingTableMD has a column for the comparison when a card shows one.
func (s *Story) ratingTableMD() []string {
	head, rule := "| | "+s.T("md_rating")+" | "+s.T("md_detail")+" |", "|:--|:--|:--|"
	if s.CmpAny() {
		head, rule = head+" "+s.T("cmp_md_col")+" |", rule+":--|"
	}
	md := []string{head, rule}
	for _, r := range s.axisRows(code, " ("+ratePct(s.St.Share, CostCuts)+") · "+s.T("usd_note")) {
		word, facts := "**"+s.T("scale."+itoa(slices.Index(levels, r.lv)))+"**", joinDot(r.fact, r.dist)
		if key := noRating[r.lv]; key != "" {
			word = s.T(key)
		}
		if r.lv == "none" { // the fact is a sentence, and the command follows it
			facts = r.fact + " " + r.dist
		}
		line := "| " + r.label + " | " + word + " | " + facts + " |"
		if s.CmpAny() {
			line += " " + r.change + " |"
		}
		md = append(md, line)
	}
	return append(md, "")
}

func (s *Story) openingMD() []string {
	md := []string{"# " + s.T("kicker") + ": " + s.T("rating."+s.St.Overall), "", s.T("period", "a", s.M.From, "b", s.M.To), ""}
	md = append(md, s.ratingTableMD()...)
	if l := s.costOnlyLine(); l != "" {
		md = append(md, "_"+l+"_", "")
	}
	if harm, id := s.harmLine(); harm != "" {
		md = append(md, "**"+mq(harm)+"** ["+s.T("show_ev")+"](#"+id+")", "")
	}
	for _, w := range s.X.Warnings(s.M) {
		md = append(md, "> **!** "+w, "")
	}
	if len(s.Top) > 0 {
		act, label := s.FirstAction()
		if label != "" {
			label = ": " + mq(label)
		}
		md = append(md, "**"+s.T("first_fix")+":** ["+act+"](#"+s.Top[0].ID+")"+label, "")
	}
	if len(s.Top) > 1 {
		var titles []string
		for _, f := range s.Top[1:] {
			titles = append(titles, "["+s.Plain(f).Action+"](#"+f.ID+")")
		}
		md = append(md, s.T("md_then")+": "+strings.Join(titles, " · "), "")
	}
	return append(md, "---", "")
}

func (s *Story) pictureMD() []string {
	md := []string{"## " + s.T("pic_h"), ""}
	table := []string{"| | " + s.T("md_detail") + " |", "|:--|--:|"}
	drift, cost := s.PictureRows()
	if len(drift) > 0 {
		md = append(md, "### "+s.T("pic8_drift_h"), "", s.picDriftLead(drift[0]), "")
		md = append(md, table...)
		for _, r := range drift {
			md = append(md, "| "+r.Label+" | "+s.share(r.F, "pic8_drift_val")+" |")
		}
		if drift[0].F.InBase > 0 {
			md = append(md, "", "_"+s.T("pic8_drift_cap")+"_")
		}
		md = append(md, "")
	}
	if s.M.LeakR != nil && len(cost) > 0 {
		md = append(md, "### "+s.T("pic8_cost_h"), "", s.T("pic8_cost_lead", "a", cost[0].Label, "usd", s.money(cost[0].Value, cost[0].Approx)), "")
		md = append(md, table...)
		for _, r := range cost {
			md = append(md, "| "+r.Label+" | "+s.money(r.Value, r.Approx)+" ("+Pct(r.Value/max(s.M.LeakUSD, 1e-9))+") |")
		}
		md = append(md, "", "_"+s.costCap(cost)+"_", "")
	}
	return md
}

func (s *Story) judgesMD() []string {
	md := []string{"### " + s.judgesTitle(), ""}
	if !s.DriftRun() {
		md = []string{"### " + s.T("pic8_drift_h"), "", s.NoneFact() + " " + s.T("drift_what") + " " + s.noneCmd(plain, code), ""}
	}
	for _, vs := range byTool(s.M.Verdicts) {
		if len(vs) == 1 {
			md = append(md, "- "+s.X.JudgedBy(vs)+": "+s.verdictWords(vs[0]))
			continue
		}
		md = append(md, "- "+s.X.Tool(vs[0].Tool)) // the lines under it name its judges
		for _, v := range vs {
			md = append(md, "  - "+s.X.judge(v)+": "+s.verdictWords(v))
		}
	}
	if l := s.noCompare(); l != "" {
		md = append(md, "", "_"+l+"_")
	}
	for _, l := range s.leftOutShown() {
		md = append(md, "", l)
	}
	return md
}

// othersMD are the findings that are not among the fixes.
func (s *Story) othersMD() []string {
	others := s.Others()
	if len(others) == 0 {
		return nil
	}
	md := []string{"### " + s.T("look_more"), ""}
	for _, f := range others {
		x := s.Plain(f)
		md = append(md, `<a id="`+f.ID+`"></a>`, "#### "+x.Action, "", "**"+x.Hook+"** "+x.Why+" "+x.SrcMD(x.SrcName), "")
		md = append(md, s.certainMD(f)...)
		md = append(md, s.evMD(f)...)
	}
	return md
}

// sessionsMD are the sessions with problems, worst first.
func (s *Story) sessionsMD() []string {
	sessions := sessionsWorstFirst(s.M)
	if len(sessions) == 0 {
		return nil
	}
	md := []string{"### " + s.T("look_sess"), "", s.sessLead(), ""}
	if l := s.ruleLeftLine(); l != "" {
		md = append(md, l, "")
	}
	_, harmID := s.harmLine()
	for _, r := range sessions {
		if "s-"+r.Short() == harmID {
			md = append(md, `<a id="`+harmID+`"></a>`)
		}
		facts := append([]string{s.T("leg.v_" + r.verdictKey()), mq(s.folder(r.Project)), code(r.Short()), s.X.Tool(r.Tool)}, s.tags(r)...)
		md = append(md, "#### "+strings.Join(facts, " · "), "")
		for _, e := range r.Events {
			quote := ""
			if e.Quote != "" {
				quote = ": " + s.saidBy(e.QuoteBy, r.Tool, s.saidWhen(e)) + ": " + marked(mq(e.Quote), e.QuoteBy)
			}
			md = append(md, "- "+e.Loc+" · "+s.eventName(e)+" · "+s.X.SizeWord(e.Size)+quote, "  - "+s.X.T["judge_note"]+": "+mq(e.Summary))
		}
		md = append(md, "")
	}
	return md
}

func (s *Story) methodMD() []string {
	md := []string{"### " + s.T("look_method"), ""}
	for _, r := range s.MethodRows() {
		md = append(md, "- **"+r[0]+"**: "+r[1])
	}
	notes := s.Notes()
	if len(s.M.CLIs) > 0 {
		notes = append(notes, s.X.Tr("m_cli", "v", strings.Join(s.M.RubricVersions, ", "), "x", strings.Join(s.M.CLIs, ", ")))
	}
	for _, l := range append(notes, s.idleRules()...) {
		md = append(md, "- "+l)
	}
	return append(md, "", "["+s.T("m_more")+"]("+docsURL()+")", "", "["+s.T("m_wrong")+"]("+wrongURL()+")", "")
}

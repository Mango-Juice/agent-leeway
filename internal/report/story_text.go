package report

import (
	"strings"
)

// The terminal summary and the Markdown report follow the HTML's section order.

func (s *Story) scale(lv string) string {
	if lv == "none" {
		return s.T("drift_none_word")
	}
	if lv == "na" {
		return s.T("rating.na")
	}
	if lv == "few" {
		return s.T("cost_few_word")
	}
	var w []string
	for i, l := range []string{"good", "watch", "attention"} {
		word := s.T("scale." + itoa(i))
		if l == lv {
			w = append(w, "["+strings.ToUpper(word)+"]")
		} else {
			w = append(w, strings.ToLower(word))
		}
	}
	return strings.Join(w, " ")
}

type axisRow struct{ label, lv, fact, dist string }

func (s *Story) axisRows() []axisRow {
	m, st := s.M, s.St
	rows := []axisRow{{s.T("c_drift"), st.Drift, joinDot(s.driftFact(), s.CmpTerm(true)), strings.Join(s.driftLines(), " · ")}}
	if !s.DriftRun() {
		rows[0] = axisRow{s.T("c_drift"), "none", s.NoneFact(), s.noneCmd(plain, plain)}
	}
	if m.HasLeak {
		rows = append(rows, axisRow{s.T("c_cost"), costLv(st), joinDot(s.T("f_cost", "leak", Money(m.LeakUSD), "total", Money(m.TotalUSD))+" ("+s.T("usd_note_term")+")", s.CmpTerm(false)), st.DCost})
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

func (s *Story) unit(f *Finding) string {
	if f.Side == "setup" {
		return s.setupFact(f)
	}
	if f.Side == "drift" {
		return s.share(f, "unit_s")
	}
	return s.T("unit_usd", "usd", s.money(f.USD, estimated(f)))
}

func joinDot(a, b string) string {
	if b == "" {
		return a
	}
	return a + " · " + b
}

// Terminal is the summary printed by `report` and `drift`: the rating and the two axes, the first fix with its
// example and source, the other fixes in one line each, one going-well line, warnings and the report path.
// html is the report file ("" when no report was written).
func Terminal(m *Model, md, html string) string { return NewStory(m).Terminal(md, html) }

// Terminal is the terminal summary of this story (see the function Terminal).
func (s *Story) Terminal(md, html string) string {
	m := s.M
	st := s.St
	out := []string{s.T("kicker") + ": " + strings.ToUpper(s.T("rating."+st.Overall)) + "   (" + s.T("period", "a", m.From, "b", m.To) + ")", ""}
	if pl := s.PartsLine(); pl != "" { // first, so an agent relaying the summary keeps the order: what is done, what is not
		out = append([]string{pl, ""}, out...) // one line, not wrapped: agents relay it word for word
	}
	w := 0
	rows := s.axisRows()
	for _, r := range rows {
		w = max(w, Width(r.label))
	}
	for _, r := range rows {
		if r.lv == "none" { // not checked yet: the command on a line of its own, never split
			out = append(out, Wrap(r.label+strings.Repeat(" ", w-Width(r.label))+"  "+s.scale(r.lv)+"  "+r.fact, TermWidth, "  ")...)
			out = append(out, "  "+strings.Repeat(" ", w)+"  "+r.dist)
			continue
		}
		out = append(out, Wrap(r.label+strings.Repeat(" ", w-Width(r.label))+"  "+s.scale(r.lv)+"  "+joinDot(r.fact, r.dist), TermWidth, "  ")...)
	}
	if l := s.costOnlyLine(); l != "" {
		out = append(out, Wrap(l, TermWidth, "  ")...)
	}
	if l, _ := s.harmLine(); l != "" {
		out = append(out, Wrap("! "+l, TermWidth, "  ")...)
	}
	if s.DriftRun() { // which model checked, per tool
		var js []string
		for _, vs := range byTool(m.Verdicts) {
			js = append(js, s.X.JudgedBy(vs))
		}
		out = append(out, Wrap(strings.Join(js, "; "), TermWidth, "  ")...)
	}
	if len(s.Top) > 0 {
		q := s.Plain(s.Top[0])
		out = append(out, "", s.T("first_fix")+":")
		out = append(out, Wrap("1. "+q.Action, TermWidth, "  ")...)
		switch th := s.Thing(s.Top[0]); {
		case th != nil && th.Mode == "theme": // the model's label, not the user's words: no quote marks
			// the finding's size first, then the theme inside it
			out = append(out, Wrap(s.SizeLine(s.Top[0]), TermWidth, "     ")...)
			out = append(out, Wrap(s.WithinLine(s.Top[0], th)+" "+Clip(th.Quote, 44), TermWidth, "     ")...)
		case th != nil:
			out = append(out, Wrap(s.egLead(s.Top[0], th)+" "+marked(Clip(th.Quote, 44), th.By), TermWidth, "     ")...)
		default: // cost fixes: the specific numbers; the why stays in the report
			out = append(out, Wrap(q.Hook, TermWidth, "     ")...)
			for _, l := range s.idleFix(s.Top[0]) {
				out = append(out, Wrap(l, TermWidth, "     ")...)
			}
		}
		if !q.NoSrc() {
			out = append(out, "     "+s.T("source")+": "+q.SrcText())
		}
		for i, f := range s.Top[1:] {
			out = append(out, Wrap(itoa(i+2)+". "+s.Plain(f).Action+" · "+s.unit(f), TermWidth, "  ")...)
		}
	}
	for _, x := range s.idleAlso() { // not among the fixes: one line under them
		out = append(out, "")
		out = append(out, Wrap(s.T("su.idle.also", append(s.idleArgs(x.Idle), "tool", s.X.Tool(x.Tool))...), TermWidth, "  ")...)
	}
	if len(s.Good) > 0 {
		out = append(out, "", s.T("t_good."+s.Good[0].Key, "v", s.Good[0].Value))
	}
	nj := s.NotJudgedLine()
	extra := s.X.Warnings(m)
	if l := s.earlierRulesLine(); l != "" {
		extra = append(extra, l)
	}
	if l := s.ruleLeftLine(); l != "" {
		extra = append(extra, l)
	}
	extra = append(extra, s.LeftOutLines()...)
	if len(extra) > 0 {
		out = append(out, "")
		for _, x := range extra {
			out = append(out, Wrap("! "+x, TermWidth, "")...)
		}
	}
	out = append(out, "")
	switch {
	case html != "":
		out = append(out, "→ "+html)
	case m.J == 0 && !m.HasLeak:
		out = append(out, s.X.T["no_drift"])
	default:
		out = append(out, s.X.T["scope_more"])
	}
	if nj != "" { // the command, then line ⑤ last, so an agent relays it as the closing question
		out = append(out, "", nj, "", s.AskLine())
	}
	return strings.Join(out, "\n") + "\n"
}

// Markdown is the report as Markdown, in the HTML's order: the opening (rating table, first fix, the others),
// then each fix with its cases, what is going well, the whole picture and the look-up material.
func Markdown(m *Model) string { return NewStory(m).Markdown() }

// Markdown is the Markdown report of this story (see the function Markdown).
func (s *Story) Markdown() string {
	s.mdNames = true
	defer func() { s.mdNames = false }()
	m := s.M
	st := s.St
	scl := func(lv string) string {
		if lv == "na" {
			return s.T("rating.na")
		}
		if lv == "few" {
			return s.T("cost_few_word")
		}
		return "**" + s.T("scale."+itoa(levelOrder[lv])) + "**"
	}
	md := []string{"# " + s.T("kicker") + ": " + s.T("rating."+st.Overall), "", s.T("period", "a", m.From, "b", m.To), ""}
	md = append(md,
		"| | "+s.T("md_rating")+" | "+s.T("md_detail")+" |", "|:--|:--|:--|",
		"| "+s.T("c_drift")+" | "+scl(st.Drift)+" | "+joinDot(s.driftFact(), strings.Join(s.driftLines(), " · "))+" |")
	if !s.DriftRun() {
		md[len(md)-1] = "| " + s.T("c_drift") + " | " + s.T("drift_none_word") + " | " + s.NoneFact() + " " + s.noneCmd(plain, code) + " |"
	}
	if s.CmpAny() { // a column for the comparison, when a card shows one
		n := len(md)
		md[n-3] += " " + s.T("cmp_md_col") + " |"
		md[n-2] += ":--|"
		md[n-1] += " " + s.CmpTerm(true) + " |"
	}
	if m.HasLeak {
		md = append(md, "| "+s.T("c_cost")+" | "+scl(costLv(st))+" | "+joinDot(s.T("f_cost", "leak", Money(m.LeakUSD), "total", Money(m.TotalUSD))+" ("+ratePct(st.Share, CostCuts)+") · "+s.T("usd_note"), st.DCost)+" |")
		if s.CmpAny() {
			md[len(md)-1] += " " + s.CmpTerm(false) + " |"
		}
	}
	md = append(md, "")
	if l := s.costOnlyLine(); l != "" {
		md = append(md, "_"+l+"_", "")
	}
	harm, harmID := s.harmLine()
	if harm != "" {
		md = append(md, "**"+mq(harm)+"** ["+s.T("show_ev")+"](#"+harmID+")", "")
	}
	for _, w := range s.X.Warnings(m) {
		md = append(md, "> **!** "+w, "")
	}
	if len(s.Top) > 0 {
		// the titles only: the first fix, with its thing and its reason, comes right after
		act, label := s.FirstAction()
		if label != "" {
			label = ": " + mq(label)
		}
		md = append(md, "**"+s.T("first_fix")+":** ["+act+"](#"+s.Top[0].ID+")"+label, "")
		if len(s.Top) > 1 {
			var l []string
			for _, f := range s.Top[1:] {
				l = append(l, "["+s.Plain(f).Action+"](#"+f.ID+")")
			}
			md = append(md, s.T("md_then")+": "+strings.Join(l, " · "), "")
		}
	}
	md = append(md, "---", "")
	fixMD := func(i int, f *Finding, head string) []string {
		x := s.Plain(f)
		th := s.Thing(f)
		r := []string{`<a id="` + f.ID + `"></a>`, head + " " + s.T("fix_n", "i", i+1, "n", len(s.Top)) + ": " + x.Action, ""}
		if th != nil && th.Mode == "theme" {
			_, ctx := s.ThingText(f, th)
			r = append(r, "**"+ctx+"**", "", "> "+s.WithinLine(f, th)+"  ", "> **"+mq(th.Theme.Label)+"**  ")
			if len(th.Quotes) > 0 {
				r = append(r, "> "+s.T("th_words")+":  ")
			}
			for _, q := range th.Quotes {
				r = append(r, "> “"+mq(q)+"”  ")
			}
			r = append(r, "> _"+s.T("th_by", "tool", s.X.Tool(th.Theme.Tool), "draft", map[bool]string{true: s.T("th_by_draft")}[s.Draft(f, th) != nil])+"_", "")
		} else if th != nil {
			lab, ctx := s.ThingText(f, th)
			r = append(r, "**"+ctx+"**", "", "> "+mq(lab)+": "+marked(mq(th.Quote), th.By), "")
		} else {
			r = append(r, "**"+x.Hook+"**", "")
		}
		r = append(r, x.Why+" "+x.SrcMD(s.T("source")), "", "_"+s.T("how_sure")+": "+s.X.Level(sure(f))+joinPre(s.X.Notes(f), " · ")+"_", "")
		if estimated(f) {
			r = append(r, "_"+s.T("shots_est")+"_", "")
		}
		if d := s.Draft(f, th); d != nil {
			r = append(r, d.Label, "", "```text", d.Line, "```", "")
		}
		return append(r, s.setupFixMD(f)...)
	}
	evMD := func(f *Finding) []string {
		var r []string
		for _, e := range s.CasesFor(f, s.Thing(f))[:min(2, len(s.CasesFor(f, s.Thing(f))))] {
			fn := fileOf[e.Rec.Tool]
			capKey := "cap." + Key(f)
			if _, ok := s.S[capKey]; !ok {
				capKey = "cap.MISTAKE"
			}
			r = append(r, "**"+s.T(capKey, "file", fn)+"**", "")
			add := func(lines []line6) {
				for _, l := range lines {
					r = append(r, "> "+l.label+": "+marked(mq(l.text), l.by)+"  ")
				}
			}
			before, after := s.talk(e)
			add(before)
			if e.Summary != "" {
				r = append(r, "> "+s.T("agent_did")+": "+mq(ShortText(e.Summary, 150))+"  ")
			}
			add(after)
			r = append(r, "", "→ "+s.fixedLine(e), "")
		}
		if as := s.steps(f, s.Thing(f)); len(as) > 1 && s.oneStep(as) {
			r = append(r, "**"+s.T("how_fix")+":** "+s.X.Do(as[0], code), "")
		} else {
			for _, a := range as {
				r = append(r, "**"+s.X.Tool(a.Tool)+":** "+s.X.Do(a, code), "")
			}
		}
		if eg := s.Plain(f).Eg; eg != "" {
			r = append(r, eg, "")
		}
		return r
	}
	for i, f := range s.Top {
		md = append(md, fixMD(i, f, "##")...)
		md = append(md, evMD(f)...)
	}
	if len(s.Good) > 0 {
		md = append(md, "## "+s.T("good_h"), "")
		for _, g := range s.Good {
			md = append(md, "- **"+g.Value+"** "+g.Text+" "+g.Caption)
		}
		md = append(md, "")
	}
	drows, crows := s.PictureRows()
	md = append(md, "## "+s.T("pic_h"), "")
	if len(drows) > 0 {
		md = append(md, "### "+s.T("pic8_drift_h"), "", s.picDriftLead(drows[0]), "",
			"| | "+s.T("md_detail")+" |", "|:--|--:|")
		for _, r := range drows {
			md = append(md, "| "+r.Label+" | "+s.share(r.F, "pic8_drift_val")+" |")
		}
		if drows[0].F.InBase > 0 {
			md = append(md, "", "_"+s.T("pic8_drift_cap")+"_")
		}
		md = append(md, "")
	}
	if m.HasLeak && len(crows) > 0 {
		lt := maxf(m.LeakUSD, 1e-9)
		md = append(md, "### "+s.T("pic8_cost_h"), "", s.T("pic8_cost_lead", "a", crows[0].Label, "usd", s.money(crows[0].Value, crows[0].Approx)), "",
			"| | "+s.T("md_detail")+" |", "|:--|--:|")
		for _, r := range crows {
			md = append(md, "| "+r.Label+" | "+s.money(r.Value, r.Approx)+" ("+Pct(r.Value/lt)+") |")
		}
		md = append(md, "", "_"+s.costCap(crows)+"_", "")
	}
	if !s.DriftRun() {
		md = append(md, "### "+s.T("pic8_drift_h"), "", s.NoneFact()+" "+s.T("drift_what")+" "+s.noneCmd(plain, code), "")
	} else {
		md = append(md, "### "+map[bool]string{true: s.T("pic_judge"), false: s.T("pic_judge1")}[len(m.Verdicts) > 1], "")
	}
	for _, vs := range byTool(m.Verdicts) {
		if len(vs) == 1 {
			md = append(md, "- "+s.X.JudgedBy(vs)+": "+s.verdictWords(vs[0]))
			continue
		}
		md = append(md, "- "+s.X.Tool(vs[0].Tool)) // the lines under it name its judges
		for _, v := range vs {
			md = append(md, "  - "+s.X.judge(v)+": "+s.verdictWords(v))
		}
	}
	if nc := s.noCompare(); nc != "" {
		md = append(md, "", "_"+nc+"_")
	}
	for _, l := range s.leftOutShown() {
		md = append(md, "", l)
	}
	md = append(md, "", "## "+s.T("look_h"), "", s.T("look8_sub"), "")
	if others := s.Others(); len(others) > 0 {
		md = append(md, "### "+s.T("look_more"), "")
		for _, f := range others {
			x := s.Plain(f)
			md = append(md, `<a id="`+f.ID+`"></a>`, "#### "+x.Action, "", "**"+x.Hook+"** "+x.Why+" "+x.SrcMD(x.SrcName), "",
				"_"+s.T("how_sure")+": "+s.X.Level(sure(f))+joinPre(s.X.Notes(f), " · ")+"_", "")
			if d := s.Draft(f, s.Thing(f)); d != nil {
				md = append(md, d.Label, "", "```text", d.Line, "```", "")
			}
			md = append(md, s.setupFixMD(f)...)
			md = append(md, evMD(f)...)
		}
	}
	md = append(md, s.setupMD()...)
	md = append(md, s.agyGapMD()...)
	if n := m.Split[SplitFound]; n > 0 {
		md = append(md, "### "+s.T("look_sess"), "", s.sessLead(), "")
		if l := s.ruleLeftLine(); l != "" {
			md = append(md, l, "")
		}
	}
	for _, r := range sessionsWorstFirst(m) {
		tags := ""
		if r.Partial {
			tags += " · " + s.X.T["partial"]
		}
		if r.Origin == "uncertain" {
			tags += " · " + s.X.T["origin_uncertain"]
		}
		if !r.InBase() && r.verdictKey() != foundUnrated { // the verdict says it
			tags += " · " + s.X.T["not_rated"]
		}
		if "s-"+r.Short() == harmID {
			md = append(md, `<a id="`+harmID+`"></a>`)
		}
		md = append(md, "#### "+s.T("leg.v_"+r.verdictKey())+" · "+mq(s.folder(r.Project))+" · "+code(r.Short())+" · "+s.X.Tool(r.Tool)+tags, "")
		for _, e := range r.Events {
			q := ""
			if e.Quote != "" {
				q = ": " + s.saidBy(e.QuoteBy, e.Rec.Tool, s.saidWhen(e)) + ": " + marked(mq(e.Quote), e.QuoteBy)
			}
			md = append(md, "- "+e.Loc+" · "+s.eventName(e)+" · "+s.X.SizeWord(e.Size)+q, "  - "+s.X.T["judge_note"]+": "+mq(e.Summary))
		}
		md = append(md, "")
	}
	md = append(md, "### "+s.T("look_method"), "")
	for _, r := range s.MethodRows() {
		md = append(md, "- **"+r[0]+"**: "+r[1])
	}
	notes := s.Notes()
	if len(m.CLIs) > 0 {
		notes = append(notes, s.X.Tr("m_cli", "v", strings.Join(m.RubricVersions, ", "), "x", strings.Join(m.CLIs, ", ")))
	}
	for _, n := range notes {
		md = append(md, "- "+n)
	}
	for _, l := range s.idleRules() {
		md = append(md, "- "+l)
	}
	md = append(md, "", "["+s.T("m_more")+"]("+docsURL()+")", "", "["+s.T("m_wrong")+"]("+wrongURL()+")", "")
	return strings.Join(md, "\n")
}

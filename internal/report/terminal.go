package report

import "strings"

// wrapped is a paragraph of the terminal summary, each line behind the indent.
func wrapped(text, indent string) []string { return Wrap(text, TermWidth, indent) }

// Terminal is the summary printed by `report` and `drift`; html is the report file ("" when none was written).
func (s *Story) Terminal(html string) string {
	m := s.M
	var out []string
	if l := s.PartsLine(); l != "" { // first, so an agent relaying the summary keeps the order: what is done, what is not
		out = append(out, l, "") // one line, not wrapped: agents relay it word for word
	}
	out = append(out, s.T("kicker")+": "+strings.ToUpper(s.T("rating."+s.St.Overall))+"   ("+s.T("period", "a", m.From, "b", m.To)+")", "")
	out = append(out, s.ratingTerm()...)
	out = append(out, s.fixesTerm()...)
	for _, x := range s.idleAlso() { // not among the fixes: one line under them
		out = append(out, "")
		out = append(out, wrapped(s.T("su.idle.also", append(s.idleArgs(x.Idle), "tool", s.X.Tool(x.Tool))...), "  ")...)
	}
	if len(s.Good) > 0 {
		out = append(out, "", s.T("t_good."+s.Good[0].Key, "v", s.Good[0].Value))
	}
	warnings := append(s.X.Warnings(m), said(s.earlierRulesLine(), s.ruleLeftLine())...)
	warnings = append(warnings, s.LeftOutLines()...)
	if len(warnings) > 0 {
		out = append(out, "")
	}
	for _, w := range warnings {
		out = append(out, wrapped("! "+w, "")...)
	}
	end := s.X.T["scope_more"]
	if html != "" {
		end = "→ " + html
	} else if m.J == 0 && m.LeakR == nil {
		end = s.X.T["no_drift"]
	}
	out = append(out, "", end)
	if l := s.NotJudgedLine(); l != "" { // the command, then line ⑤ last, so an agent relays it as the closing question
		out = append(out, "", l, "", s.AskLine())
	}
	return strings.Join(out, "\n") + "\n"
}

// ratingTerm is the two axes in columns, what is hard to undo, and which model checked.
func (s *Story) ratingTerm() []string {
	var out []string
	rows, w := s.axisRows(plain, " ("+s.T("usd_note_term")+")"), 0
	for _, r := range rows {
		w = max(w, Width(r.label))
	}
	for _, r := range rows {
		head := r.label + strings.Repeat(" ", w-Width(r.label)) + "  " + s.scale(r.lv) + "  "
		if r.lv == "none" { // not checked yet: the command on a line of its own, never split
			out = append(out, wrapped(head+r.fact, "  ")...)
			out = append(out, "  "+strings.Repeat(" ", w)+"  "+r.dist)
			continue
		}
		out = append(out, wrapped(head+joinDot(joinDot(r.fact, r.change), r.dist), "  ")...)
	}
	if l := s.costOnlyLine(); l != "" {
		out = append(out, wrapped(l, "  ")...)
	}
	if l, _ := s.harmLine(); l != "" {
		out = append(out, wrapped("! "+l, "  ")...)
	}
	if s.DriftRun() {
		var judges []string
		for _, vs := range byTool(s.M.Verdicts) {
			judges = append(judges, s.X.JudgedBy(vs))
		}
		out = append(out, wrapped(strings.Join(judges, "; "), "  ")...)
	}
	return out
}

// fixesTerm is the first fix with its example and source, and the others in one line each.
func (s *Story) fixesTerm() []string {
	if len(s.Top) == 0 {
		return nil
	}
	first := s.Top[0]
	q, th := s.Plain(first), s.Thing(first)
	var about []string
	switch {
	case th == nil: // cost fixes: the specific numbers; the why stays in the report
		about = append([]string{q.Hook}, s.idleFix(first)...)
	case th.Mode == "theme": // the model's label, not the user's words: no quote marks
		about = []string{s.SizeLine(first), s.WithinLine(first, th) + " " + Clip(th.Quote, 44)}
	default:
		about = []string{s.egLead(first, th) + " " + marked(Clip(th.Quote, 44), th.By)}
	}
	out := append([]string{"", s.T("first_fix") + ":"}, wrapped("1. "+q.Action, "  ")...)
	for _, l := range about {
		out = append(out, wrapped(l, "     ")...)
	}
	if !q.NoSrc() {
		out = append(out, "     "+s.T("source")+": "+q.SrcText())
	}
	for i, f := range s.Top[1:] {
		out = append(out, wrapped(itoa(i+2)+". "+s.Plain(f).Action+" · "+s.unit(f), "  ")...)
	}
	return out
}

// TermWidth is the wrap width of the terminal summary, in display columns (a Korean character counts 2).
const TermWidth = 96

// TerminalLeak is the "What to fix first" cards at the end of `leak`'s output.
func TerminalLeak(m *Model) string {
	x := NewText(m.Lang)
	out := []string{x.T["leak_only_head"]}
	top := topLeaks(m.Leak)
	if len(top) == 0 {
		out = append(out, "  "+x.T["top_none"])
	}
	for i, f := range top {
		out = append(out, wrapped(itoa(i+1)+". "+x.T["H_"+f.Habit], "")...)
		out = append(out, wrapped(x.Size(m, f)+" · "+x.Level(sure(f)), "   ")...)
		for _, a := range f.Advice {
			pre := ""
			if len(f.Advice) > 1 {
				pre = x.Tool(a.Tool) + ": "
			}
			out = append(out, wrapped(x.T["do"]+": "+pre+x.Do(a, plain), "   ")...)
		}
	}
	for _, w := range x.stale(m) {
		out = append(out, wrapped("! "+w, "")...)
	}
	return strings.Join(append(out, x.T["scope_more"]), "\n") + "\n"
}

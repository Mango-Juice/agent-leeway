package report

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// The HTML report: one self-contained page of full-screen sections. Everything is in the markup in
// reading order; the inline script only adds snapping (when every section fits), the position dots, the case
// stepper and the evidence dialog. No external resource is referenced (CSP: inline style and script only).

// E escapes text for HTML.
func E(s string) string { return html.EscapeString(s) }

func fmt1(x float64) string { return fmt.Sprintf("%.1f", x) }

// run is a number of dots of one colour, in the order they are drawn.
type run struct {
	n   int
	cls string
}

// dots is the report's one kind of grid: circles of one size, 20 a row, whatever they count. on of all is what a
// screen reader hears.
func dots(on, all int, runs ...run) string {
	const perRow, step, r = 20, 11, 4
	var b strings.Builder
	i := 0
	for _, x := range runs {
		for range x.n {
			fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" class="%s"/>`, i%perRow*step+r, i/perRow*step+r, r, x.cls)
			i++
		}
	}
	if i == 0 {
		return ""
	}
	return fmt.Sprintf(`<svg class="dots" viewBox="0 0 %d %d" role="img" aria-label="%d / %d">%s</svg>`, perRow*step-step+2*r, (i-1)/perRow*step+2*r, on, all, b.String())
}

// maxDots is the most dots a count is drawn with, ten rows; past it one dot stands for several.
const maxDots = 200

// dotUnit is how many sessions or problems one dot stands for: 1, 2, 5, 10, 20, 50 and so on.
func dotUnit(all int) int {
	for u := 1; ; u *= 10 {
		for _, k := range []int{u, 2 * u, 5 * u} {
			if all <= k*maxDots {
				return k
			}
		}
	}
}

// lit is how many of n dots stand for on of all. Rounding neither hides a few nor makes most of them all.
func lit(on, all float64, n int) int {
	switch {
	case on <= 0 || all <= 0:
		return 0
	case on >= all:
		return n
	}
	return max(min(int(math.Round(on/all*float64(n))), n-1), 1)
}

// countDots is on of all, one dot for unit of them.
func countDots(on, all int, cls string) (svg string, unit int) {
	unit = dotUnit(all)
	n := (all + unit - 1) / unit
	k := lit(float64(on), float64(all), n)
	return dots(on, all, run{k, cls}, run{n - k, "dot-off"}), unit
}

// track is the zoned scale with the exact position marked.
func track(value float64, cuts [2]float64, vmax float64, words [3]string, lv string) string {
	const W = 300.0
	pos := func(v float64) float64 { return W * math.Min(v, vmax) / vmax }
	z := [][3]any{{0.0, cuts[0], "z-good"}, {cuts[0], cuts[1], "z-watch"}, {cuts[1], vmax, "z-attention"}}
	lvs := []string{"good", "watch", "attention"}
	var b strings.Builder
	for i, x := range z {
		on := ""
		if lvs[i] == lv {
			on = " on"
		}
		a, c := pos(x[0].(float64)), pos(x[1].(float64))
		fmt.Fprintf(&b, `<rect class="%s%s" x="%s" y="10" width="%s" height="8" rx="2"/>`, x[2], on, fmt1(a), fmt1(c-a-2))
	}
	xv := pos(value)
	fmt.Fprintf(&b, `<path class="mk" d="M%s 0 L%s 0 L%s 8 Z"/><rect class="mk" x="%s" y="8" width="2" height="12"/>`, fmt1(xv-6), fmt1(xv+6), fmt1(xv), fmt1(xv-1))
	for i, x := range z {
		on := ""
		if lvs[i] == lv {
			on = " on"
		}
		fmt.Fprintf(&b, `<text class="zl%s" x="%s" y="36" text-anchor="middle">%s</text>`, on, fmt1((pos(x[0].(float64))+pos(x[1].(float64)))/2), E(words[i]))
	}
	// the cut-offs, like axis ticks: a short tick under each gap between zones, the number centred under it on the
	// row of the zone labels (same baseline); a cut-off off the axis has no gap to mark
	for _, c := range cuts {
		if c <= 0 || c >= vmax {
			continue
		}
		x := fmt1(pos(c) - 1)
		fmt.Fprintf(&b, `<line class="ztk" x1="%s" y1="20" x2="%s" y2="25"/><text class="zt" x="%s" y="36" text-anchor="middle">%s</text>`, x, x, x, cutPct(c))
	}
	return `<svg class="track" viewBox="0 -2 300 43" aria-hidden="true">` + b.String() + `</svg>`
}

// cutPct is a cut-off as a percent without trailing zeros ("5%", "12.5%"), the way the rating table in Look things
// up writes it.
func cutPct(x float64) string {
	return strconv.FormatFloat(math.Round(x*1000)/10, 'f', -1, 64) + "%"
}

type barRow struct {
	Label  string
	Value  float64
	Approx bool     // an estimate (screenshots): shown as "about $X"
	F      *Finding // the finding of an in-depth row
	Other  bool     // the rest of the cost, with no recorded cause
}

func (s *Story) badge(level string) string {
	return fmt.Sprintf(`<span class="badge %s" title="%s"><i></i>%s</span>`, level, E(s.X.T["sure_"+level+"_d"]), E(s.X.T["sure_"+level]))
}

func (s *Story) copyButton() string {
	return fmt.Sprintf(`<button type="button" hidden data-copy data-done="%s">%s<span>%s</span></button>`, E(s.X.T["copied"]), iconCopy, E(s.X.T["copy_btn"]))
}

// srcA is a card's source link ("Source: <name>"), or nothing for a card that names no source.
func (s *Story) srcA(p Plain) string {
	if p.NoSrc() {
		return ""
	}
	return aLink(p.SrcURL, s.T("source")+": "+p.SrcName)
}

func aLink(url, text string) string {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		return fmt.Sprintf(`<a href="%s" rel="noreferrer">%s</a>`, E(url), E(text))
	}
	return E(text)
}

// basis is what a source is ("Official docs"); Leeway's own validation under a tool's advice is not that tool's docs.
func (s *Story) basis(basis, title string) string {
	if strings.HasPrefix(title, "Leeway") {
		basis = "ours"
	}
	return s.X.Basis(basis)
}

func (s *Story) sourcesHTML(f *Finding) string {
	var b strings.Builder
	for _, a := range f.Advice {
		pre := ""
		if len(f.Advice) > 1 {
			pre = `<span class="tool">` + E(s.X.Tool(a.Tool)) + `</span>`
		}
		b.WriteString(`<ul class="src">`)
		for _, src := range a.A.Sources {
			fmt.Fprintf(&b, `<li>%s%s: %s <span class="t3">· %s</span><br><span class="claim">“%s”</span></li>`, pre, E(s.basis(a.A.Basis, src.Title)), aLink(src.URL, src.Title), E(src.Read), E(src.Claim))
		}
		b.WriteString(`</ul>`)
	}
	for _, x := range s.against(f) {
		fmt.Fprintf(&b, `<p class="against">%s: %s — %s</p>`, E(s.againstLabel(x)), ticks(E(pickLabel(x.Note, s.Lang))), aLink(x.URL, x.Title))
	}
	return b.String()
}

var wordRe = regexp.MustCompile(`[\p{L}\p{M}\p{N}_]+`)

// emph marks the words a message repeats from the earlier instruction: 3+ characters, and only when they are a
// minority of the message.
func emph(text, other string) string {
	shared := map[string]bool{}
	to := tokens(other)
	for t := range tokens(text) {
		if to[t] && utf8.RuneCountInString(t) >= 3 {
			shared[t] = true
		}
	}
	words := wordRe.FindAllString(text, -1)
	n := 0
	for _, w := range words {
		if shared[Norm(w)] {
			n++
		}
	}
	if len(shared) == 0 || float64(n) > float64(len(words))/2 {
		return E(text)
	}
	var b strings.Builder
	last := 0
	for _, loc := range wordRe.FindAllStringIndex(text, -1) {
		b.WriteString(E(text[last:loc[0]]))
		w := text[loc[0]:loc[1]]
		if shared[Norm(w)] {
			b.WriteString("<mark>" + E(w) + "</mark>")
		} else {
			b.WriteString(E(w))
		}
		last = loc[1]
	}
	b.WriteString(E(text[last:]))
	return b.String()
}

func (s *Story) caseHTML(f *Finding, e *Event) string {
	k := Key(f)
	fn := fileOf[e.Rec.Tool]
	capKey := "cap." + k
	if _, ok := s.S[capKey]; !ok {
		capKey = "cap.MISTAKE"
	}
	var turns []string
	add := func(lines []line6) { // a quote is a bubble of the person's only when it is theirs
		for _, l := range lines {
			cls := "me"
			switch {
			case l.by == ByFile:
				cls = "rule"
			case l.by.notYours():
				cls = "ag"
			}
			say := E(l.text)
			if l.text == e.Quote {
				say = emph(l.text, e.InstrQuote)
			}
			turns = append(turns, fmt.Sprintf(`<div class="t6 %s"><p class="who">%s</p><p class="say">%s</p></div>`, cls, E(l.label), marked(say, l.by)))
		}
	}
	before, after := s.talk(e)
	add(before)
	if e.Summary != "" {
		turns = append(turns, fmt.Sprintf(`<div class="t6 ag"><p class="who"><span class="av" aria-hidden="true"></span>%s</p><p class="say">%s</p></div>`, E(s.T("agent_did")), E(ShortText(e.Summary, 240))))
	}
	add(after)
	res := e.Resolution
	ico := map[string]string{"resolved": "✓", "user_took_over": "↺", "unresolved": "✕", "unknown": "?"}
	if _, ok := ico[res]; !ok {
		res = "unknown"
	}
	return fmt.Sprintf(`<li class="case"><p class="cap6">%s</p><div class="chat">%s</div><p class="led led-%s"><span aria-hidden="true">%s</span> %s</p><details class="which"><summary>%s</summary><p>%s · %s · <span class="mono">%s</span></p></details></li>`,
		E(s.T(capKey, "file", fn)), strings.Join(turns, ""), res, ico[res], E(s.fixedLine(e)), E(s.T("which")),
		E(orQ(s.folder(e.Rec.Project))), E(s.X.Tool(e.Rec.Tool)), E(e.Rec.Short()))
}

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func (s *Story) draftBox(d *Draft) string {
	if d == nil {
		return ""
	}
	pre := "<pre>"
	if d.Code { // only on such a box, so the stylesheet of every report stays as it is
		pre = `<pre style="font-family:var(--mono)">`
	}
	return fmt.Sprintf(`<div class="copybox draft"><div class="copyhead"><span>%s</span>%s</div>%s%s</pre></div>`, E(d.Label), s.copyButton(), pre, E(d.Line))
}

// evidenceBody is "what happened" (one case at a time), "how to fix it" and the details.
func (s *Story) evidenceBody(f *Finding, evs []*Event, wrap bool) string {
	var b strings.Builder
	if len(evs) > 0 {
		hidden := ""
		if len(evs) < 2 {
			hidden = " hidden"
		}
		fmt.Fprintf(&b, `<h3>%s</h3><div class="cases" data-cases data-fmt="%s"><div class="cnav noprint"%s><button type="button" class="cprev" aria-label="%s">←</button><p class="cpos" aria-live="polite">%s</p><button type="button" class="cnext" aria-label="%s">→</button></div><ol class="clist">`,
			E(s.T("what_hap")), E(s.S["case_of"]), hidden, E(s.T("prev")), E(s.T("case_of", "i", 1, "n", len(evs))), E(s.T("nextc")))
		for _, e := range evs {
			b.WriteString(s.caseHTML(f, e))
		}
		b.WriteString(`</ol>`)
		if f.Sessions > len(evs) { // these are a choice
			fmt.Fprintf(&b, `<p class="sel">%s</p>`, E(s.T("sel6")))
		}
		b.WriteString(`</div>`)
	}
	th := s.Thing(f)
	advice := s.steps(f, th)
	fmt.Fprintf(&b, `<h3>%s</h3>`, E(s.T("how_fix")))
	if s.saidOnce(f, th) {
		p := s.Plain(f)
		fmt.Fprintf(&b, `<p class="tooldo"><b>%s.</b> %s</p>`, E(strings.TrimRight(p.Action, ".")), E(p.Why))
	}
	one := s.oneStep(advice)
	if one && len(advice) > 1 {
		advice = advice[:1]
	}
	for _, a := range advice {
		b.WriteString(`<p class="tooldo">`)
		if len(advice) > 1 {
			b.WriteString(`<span class="tool">` + E(s.X.Tool(a.Tool)) + `</span>`)
		}
		b.WriteString(E(s.X.Action(a)))
		if len(a.A.How) > 0 {
			var hs []string
			for _, h := range a.A.How {
				hs = append(hs, "<code>"+E(h)+"</code>")
			}
			b.WriteString(" → " + strings.Join(hs, ", "))
		}
		b.WriteString(`</p>`)
	}
	if eg := s.Plain(f).Eg; eg != "" {
		b.WriteString(`<p class="tooldo">` + E(eg) + `</p>`)
	}
	b.WriteString(s.draftBox(s.Draft(f, th)))
	srcs := s.sourcesHTML(f)
	if srcs != "" { // a card whose tool has no text in the catalogue lists no sources, and no heading for them
		srcs = "<h3>" + E(s.T("all_sources")) + "</h3>" + srcs
	}
	fmt.Fprintf(&b, `<details class="more5" data-fold><summary>%s %s</summary><dl class="facts5"><dt>%s</dt><dd>%s</dd><dt>%s</dt><dd>%s</dd></dl>%s</details>`,
		iconChev, E(s.T("more")), E(s.T("how_often")), E(s.sizeLine(f)), E(s.T("how_sure")), s.badge(sure(f))+notesHTML(s.X.Notes(f)), srcs)
	if wrap {
		return `<div class="evb">` + b.String() + `</div>`
	}
	return b.String()
}

// MethodRows are the method's rows (label, text); the levels table follows the second row.
func (s *Story) MethodRows() [][2]string {
	m := s.M
	pr := m.PricesRead
	if pr == "" {
		pr = "?"
	}
	n := m.NSessions
	if n < 0 {
		n = m.J
	}
	var rows [][2]string
	for i := 0; i < 4; i++ {
		k := fmt.Sprintf("m_rows.%d.1", i)
		if i == 1 && agyJudged(m) { // Antigravity CLI sessions may be judged by another tool's model
			k += ".agy"
		}
		if i == 0 && m.LeakR != nil && m.LeakR.Agy { // the Antigravity CLI logs were read too (or only them)
			k += map[bool]string{true: ".agy_only", false: ".agy"}[m.Tool == "agy"]
		}
		if i == 3 && s.DriftRun() { // the page was built here, but the check before it sent parts of the sessions
			k += map[bool]string{true: ".agy", false: ".drift"}[agyJudged(m)]
		}
		rows = append(rows, [2]string{s.T(fmt.Sprintf("m_rows.%d.0", i)), s.T(k, "a", m.From, "b", m.To, "n", n, "d", pr)})
		if i == 0 && m.NotForCheck > 0 {
			rows[0][1] += " " + s.T("m_rows_rest", "d", n-m.NotForCheck, "n", m.NotForCheck)
		}
	}
	return rows
}

// Notes are the facts about how this report was made that apply (edited rubric, partly judged sessions, unclear
// origin, today's instruction files, problems left out as they rest only on these, masked quotes, judge programs, old
// data); shown as one extra method row. Sessions left out are named once, under the judges' results.
func (s *Story) Notes() []string {
	x, m := s.X, s.M
	var out []string
	out = append(out, x.Warnings(m)...)
	if l := s.assumedLine(); l != "" {
		out = append(out, l)
	}
	if m.PartialSessions > 0 {
		out = append(out, x.Tr("m_partial", "n", m.PartialSessions, "c", Thousands(m.OmittedChars)))
	}
	if m.OriginUncertain > 0 {
		out = append(out, x.Tr("m_origin", "n", m.OriginUncertain))
	}
	if m.InstrCurrent > 0 {
		out = append(out, x.Tr("m_instr", "n", m.InstrCurrent))
	}
	if l := s.ruleLeftLine(); l != "" {
		out = append(out, l)
	}
	if m.Masked > 0 {
		out = append(out, x.Tr("m_masked", "n", m.Masked))
	}
	if m.Unplaced > 0 {
		out = append(out, x.Tr("m_unplaced", "n", m.Unplaced))
	}
	if m.J > 0 {
		if m.Bad == 0 && m.Dropped == 0 {
			if m.Quotes > 0 {
				out = append(out, x.Tr("m_cite_all", "q", m.Quotes))
			}
		} else {
			out = append(out, x.Tr("m_cite", "q", m.Quotes, "b", m.Bad, "d", m.Dropped))
		}
	}
	if len(m.Themes) > 0 {
		out = append(out, s.T("m_themes", "n", len(m.Themes)))
	}
	return out
}

// assumedLine names the models with no row in the price table, what each was priced like and its share of the tokens
// ("" when every model has its row).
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

// LeftOutLines say which sessions of another tool were not judged, with the flag that includes them, and, in a
// report asked for one tool, that the other tool's judged results are kept out of it and how to see them.
func (s *Story) LeftOutLines() []string {
	var out []string
	for _, t := range config.ToolNames() {
		if n := s.M.LeftOut[t]; n > 0 {
			out = append(out, s.T("unjudged", "n", n, "tool", s.X.Tool(t), "flag", "agent-leeway drift --tool all"))
		}
	}
	for _, t := range config.ToolNames() {
		if n := s.M.OtherJudged[t]; n > 0 && s.M.Tool != "" {
			out = append(out, s.T("other_judged", "this", s.X.Tool(s.M.Tool), "n", n, "tool", s.X.Tool(t), "cmd", "agent-leeway report --tool "+t))
		}
	}
	if n := s.M.WentOn; n > 0 {
		out = append(out, s.T("went_on", "n", n))
	}
	return out
}

// earlierRulesLine says how many of the checked sessions were judged with earlier rules, "" when all or none were.
func (s *Story) earlierRulesLine() string {
	m := s.M
	if m.Rules.N == 0 {
		return ""
	}
	return s.T("earlier_rules", "n", m.Rules.N, "of", len(m.Records), "v", m.Rules.Names, "cmd", m.EarlierCmd)
}

// ruleLeftLine says how many problems were found and not counted, as nobody knows whether their rule stood then.
func (s *Story) ruleLeftLine() string {
	if s.M.RuleLeft == 0 {
		return ""
	}
	serious := ""
	if s.M.RuleLeftSerious > 0 {
		serious = s.T("rule_left_serious", "m", s.M.RuleLeftSerious)
	}
	return s.T("rule_left", "n", s.M.RuleLeft, "serious", serious)
}

// leftOutShown are the line on earlier rules, the LeftOutLines and the NotJudgedLine under the judges' results. With
// nothing judged, the line above them says already that the sessions are not checked and how to do it.
func (s *Story) leftOutShown() []string {
	var out []string
	if l := s.earlierRulesLine(); l != "" {
		out = append(out, l)
	}
	out = append(out, s.LeftOutLines()...)
	if l := s.NotJudgedLine(); l != "" && (s.DriftRun() || s.outdated() > 0) {
		out = append(out, l)
	}
	return out
}

// evLabel is the text of the link to a finding's evidence: "Show what happened" only when it has cases to show.
func (s *Story) evLabel(cases []*Event) string {
	if len(cases) > 0 {
		return s.T("show_ev")
	}
	return s.T("how_fix")
}

// NotJudgedLine counts the asked-for tools' sessions in the period that have no judged result, with the dry run
// that shows what would be judged (nothing is sent). It ends the terminal summary so an agent sees it.
func (s *Story) NotJudgedLine() string {
	var parts, tools []string
	for _, t := range config.ToolNames() {
		if n := s.M.Unjudged[t]; n > 0 {
			parts = append(parts, s.T("nj_one", "n", n, "tool", s.X.Tool(t)))
			tools = append(tools, t)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	cmd := "agent-leeway drift --dry-run"
	if s.M.Tool != "" {
		cmd += " --tool " + s.M.Tool
	} else if len(tools) == 1 {
		cmd += " --tool " + tools[0]
	}
	again := ""
	if n := s.outdated(); n > 0 {
		again = s.T("nj_again", "n", n)
	}
	return s.T("not_judged", "list", s.join(parts, ", ", ", "), "x", again, "cmd", fmt.Sprintf("%s --since %dd", cmd, s.days()))
}

// CmdHTML puts the agent-leeway command at the end of a line in <code>.
func CmdHTML(l string) string {
	if i := strings.Index(l, "agent-leeway "); i >= 0 {
		return E(l[:i]) + "<code>" + E(l[i:]) + "</code>"
	}
	return E(l)
}

// FirstAction is the first screen's action and, in theme mode, the theme it is about ("" otherwise).
func (s *Story) FirstAction() (action, label string) {
	f := s.Top[0]
	if th := s.Thing(f); th != nil && th.Mode == "theme" {
		label = th.Theme.Label
	}
	return s.Plain(f).Action, label
}

// whyHTML is a fix's reason in HTML: a setup fix's reason may mark `rules/` as code, as its Markdown does.
func (s *Story) whyHTML(f *Finding, why string) string {
	if f.Side == "setup" {
		return ticks(E(why))
	}
	return E(why)
}

// firstPanel is the dark "First habit to fix" panel on the first screen: the action and its theme. The size, the reason and its
// source are on the fix itself, right under it.
func (s *Story) firstPanel() string {
	act, label := s.FirstAction()
	if label != "" {
		label = `<p class="why"><strong>` + E(label) + `</strong></p>`
	}
	return fmt.Sprintf(`<div class="panel7"><div><p class="lab">%s</p><p class="act">%s</p>%s</div><a class="btn5" href="#s-fix1">%s <span aria-hidden="true">↓</span></a></div>`,
		E(s.T("first_fix")), E(act), label, E(s.T("see_fix")))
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

// HTML renders the page.
func HTML(m *Model) (string, error) { return NewStory(m).HTML(), nil }

// card is a card of the first screen: seven rows, the same in both cards, so that each starts at one height in both
// (the grid of assets_gen.go). A row with nothing to say stays, empty.
func card(label, chg, fact, sub, grid, dot, dist, track string) string {
	return fmt.Sprintf(`<div class="card5"><div class="lab"><p>%s</p>%s</div><p class="fact">%s</p><p class="dist">%s</p><div>%s</div><p class="sq">%s</p><p class="goal">%s</p><div>%s</div></div>`,
		E(label), chg, E(fact), E(sub), grid, E(dot), E(dist), track)
}

func (s *Story) driftCard(scale [3]string) string {
	m, st := s.M, s.St
	if !s.DriftRun() { // nothing judged in this period: say so, and how to run it, in the place of the dots
		return fmt.Sprintf(`<div class="card5"><div class="lab"><p>%s</p></div><p class="fact">%s</p><p class="dist"></p><div class="say"><p class="dist">%s</p><p class="dist">%s</p><p class="dist">%s</p></div></div>`,
			E(s.T("c_drift")), E(s.T("card_none")), E(s.NoneFact()), E(s.T("drift_what")), s.noneCmd(E, func(c string) string { return "<code>" + E(c) + "</code>" }))
	}
	chg, dist, sub := s.cmpPill(s.cmpOn(true), DriftCuts), st.DDrift, s.T("card_drift")
	if st.Drift == "na" {
		dist = s.T("card_drift_few", "k", MinJudged, "n", m.Base)
	}
	if m.Base == 0 {
		sub = ""
	}
	if 2*m.J < m.InWindow { // the rating rests on a part
		sub = s.T("card_drift_part", "all", m.InWindow, "n", m.J)
	}
	if m.Base == 0 {
		return card(s.T("c_drift"), chg, s.T("f_drift_none"), sub, "", "", dist, "")
	}
	share := float64(st.Serious) / float64(m.Base)
	fact, tr := s.T("cmp_of", "k", st.Serious, "n", m.Base), ""
	if st.Drift != "na" {
		fact += " (" + ratePct(share, DriftCuts) + ")"
		tr = track(share, DriftCuts, 0.4, scale, st.Drift)
	}
	grid, u := countDots(st.Serious, m.Base, "f-agent_drift")
	return card(s.T("c_drift"), chg, fact, sub, grid, s.T("dot_ok", "n", u), dist, tr)
}

func (s *Story) costCard(scale [3]string) string {
	m, st := s.M, s.St
	if !m.HasLeak {
		return ""
	}
	k, dist, tr := lit(m.LeakUSD, m.TotalUSD, 100), st.DCost, ""
	grid, dot := dots(k, 100, run{k, "f-agent_drift"}, run{100 - k, "dot-off"}), s.T("dot_usd")
	if m.TotalUSD <= 0 {
		grid, dot = "", ""
	}
	if st.CostFew || m.TotalUSD <= 0 {
		dist = s.T("cost_few_card", "usd", fmt.Sprintf("$%g", CmpMinSpend), "k", CmpMinSessions, "n", max(m.NSessions, 0))
	}
	if st.Cost != "na" {
		tr = track(st.Share, CostCuts, 0.25, scale, st.Cost)
	}
	return card(s.T("c_cost"), s.cmpPill(s.cmpOn(false), CostCuts), s.T("f_cost", "leak", Money(m.LeakUSD), "total", Money(m.TotalUSD))+" ("+ratePct(st.Share, CostCuts)+")",
		s.T("usd_note"), grid, dot, dist, tr)
}

// HTML renders the story as one self-contained page.
func (s *Story) HTML() string {
	m, st := s.M, s.St
	type secT struct{ id, name string }
	secs := []secT{{"s-verdict", s.T("n_verdict")}}
	for i := range s.Top {
		secs = append(secs, secT{fmt.Sprintf("s-fix%d", i+1), s.T("fix_n", "i", i+1, "n", len(s.Top))})
	}
	if len(s.Good) > 0 {
		secs = append(secs, secT{"s-good", s.T("n_good")})
	}
	secs = append(secs, secT{"s-pic", s.T("n_pic")}, secT{"s-look", s.T("n_look")})
	N := len(secs)
	hint := func(i int, label, text string) string {
		if i+1 >= N {
			return ""
		}
		switch label {
		case "":
			label = s.T("next")
		case "-":
			label = ""
		}
		if text == "" {
			text = secs[i+1].name
		}
		return fmt.Sprintf(`<a class="hint noprint" href="#%s"><span class="hl">%s</span><span class="ht">%s</span>%s</a>`, secs[i+1].id, E(label), E(text), iconChevDown)
	}
	sec := func(i int, cls, inner, h string) string {
		return fmt.Sprintf(`<section class="sec %s" id="%s" aria-labelledby="%s-h"><span class="pos noprint" aria-hidden="true">%d / %d</span><div class="in">%s</div>%s</section>`,
			cls, secs[i].id, secs[i].id, i+1, N, inner, h)
	}
	kLeak := lit(m.LeakUSD, m.TotalUSD, 100)
	scale := [3]string{s.T("scale.0"), s.T("scale.1"), s.T("scale.2")}
	var out strings.Builder

	// 1 overall: what is rated, the rating, two cards, the first fix
	costOnly := ""
	if l := s.costOnlyLine(); l != "" {
		costOnly = `<p class="period">` + E(l) + `</p>`
	}
	harm := "" // right under the rating: it is the one thing not to leave for later
	if l, id := s.harmLine(); l != "" {
		harm = fmt.Sprintf(`<p class="harm7">%s <a href="#%s" data-open>%s</a></p>`, E(l), E(id), E(s.T("show_ev")))
	}
	title := fmt.Sprintf(`<div class="title"><p class="kicker" id="s-verdict-h">%s</p><p class="period">%s</p><h1 class="r-%s">%s</h1>%s%s</div>`,
		E(s.T("kicker")), E(s.T("period", "a", m.From, "b", m.To)), st.Overall, E(s.T("rating."+st.Overall)), costOnly, harm)
	cards := s.driftCard(scale) + s.costCard(scale)
	v := `<div class="hero">` + title + `<div class="cards">` + cards + `</div></div>`
	next := hint(0, "-", "")
	if len(s.Top) > 0 { // its button is the way on
		v, next = v+s.firstPanel(), ""
	}
	out.WriteString(sec(0, "verdict", v, next))

	// 2-4 fixes
	for i, f := range s.Top {
		q := s.Plain(f)
		th := s.Thing(f)
		var viz string
		if f.Side == "setup" {
			viz = s.setupViz(f)
		} else if f.Side == "drift" {
			// no picture: the same dots as the serious misses above would look like the same sessions
		} else {
			kh := lit(f.USD, m.TotalUSD, 100)
			kl := max(kLeak, kh)
			viz = dots(kl, 100, run{kh, "f-agent_drift"}, run{kl - kh, "w-other"}, run{100 - kl, "dot-off"}) + `<p class="cap">` + E(s.T("cost_cap")+" "+s.T("usd_note")+".") + `</p>`
		}
		ctx, qhtml, lab := q.Hook, "", ""
		if th != nil && th.Mode == "theme" {
			lab, ctx = s.ThingText(f, th)
			by := s.T("th_by", "tool", s.X.Tool(th.Theme.Tool), "draft", map[bool]string{true: s.T("th_by_draft")}[s.Draft(f, th) != nil])
			var qs strings.Builder
			if len(th.Quotes) > 0 {
				fmt.Fprintf(&qs, `<figcaption class="ql">%s</figcaption>`, E(s.T("th_words")))
			}
			for _, x := range th.Quotes {
				fmt.Fprintf(&qs, `<p class="tq">“%s”</p>`, E(x))
			}
			qhtml = fmt.Sprintf(`<figure class="bq theme"><p class="tin">%s</p><p class="tlabel">%s</p>%s<p class="tby">%s</p></figure>`,
				E(s.WithinLine(f, th)), E(th.Theme.Label), qs.String(), E(by))
		} else if th != nil {
			lab, ctx = s.ThingText(f, th)
			then := th.E.Quote
			thenH := ""
			if then != "" && !SameWords(then, th.Quote) && utf8.RuneCountInString(then) <= 220 {
				thenH = fmt.Sprintf(`<p class="then"><span>%s</span> %s</p>`, E(s.saidBy(th.E.QuoteBy, th.E.Rec.Tool, s.saidWhen(th.E))), E(marked(then, th.E.QuoteBy)))
			}
			qhtml = fmt.Sprintf(`<figure class="bq"><figcaption class="ql">%s</figcaption><p>%s</p>%s</figure>`, E(lab), E(marked(th.Quote, th.By)), thenH)
		}
		dr := s.Draft(f, th)
		if dr != nil && th != nil && th.Mode != "theme" && SameWords(dr.Line, th.Quote) {
			// the draft is the user's own words: show them once, as the thing, ready to copy
			qhtml = fmt.Sprintf(`<figure class="bq copybox"><figcaption class="ql"><span>%s · %s</span>%s</figcaption><pre class="qpre">%s</pre></figure>`,
				E(lab), E(s.T("as_draft")), s.copyButton(), E(dr.Line))
			dr = nil
		}
		sid := secs[i+1].id
		evid := "ev-" + f.ID
		cases := s.CasesFor(f, th)
		body := s.evidenceBody(f, cases, true)
		if f.Side == "setup" {
			body = s.setupEvidence(f)
		}
		big := "big"
		if f.Side == "leak" {
			big = "big leak"
		}
		// the number and its picture, then the thing said and what to do, then the evidence (opened by the button)
		size := fmt.Sprintf(`<div><p class="%s">%s</p><p class="hk">%s</p>%s</div>`, big, E(s.BigNum(f)), E(ctx), viz)
		eg := ""
		if q.Eg != "" {
			eg = `<p class="why">` + E(q.Eg) + `</p>`
		}
		act := fmt.Sprintf(`<div class="act6"><p class="lab">%s</p><h2 id="%s-h">%s</h2>%s%s<p class="why">%s %s</p><a class="btn5" href="#%s" data-ev="%s">%s <span aria-hidden="true">→</span></a></div>`,
			E(s.T("do")), sid, E(q.Action), s.draftBox(dr), eg, s.whyHTML(f, q.Why), s.srcA(q), evid, evid, E(s.evLabel(cases)))
		ev := fmt.Sprintf(`<div class="ev6" id="%s" data-title="%s" data-kick="%s">%s</div>`, evid, E(q.Action), E(secs[i+1].name), body)
		inner := `<p class="step">` + E(secs[i+1].name) + `</p><div class="fix">` + size + `<div>` + qhtml + act + `</div></div>` + ev
		h := ""
		if i+2 < N {
			txt := secs[i+2].name
			if i+1 < len(s.Top) {
				txt = s.Plain(s.Top[i+1]).Action
			}
			h = hint(i+1, s.T("next"), txt)
		}
		out.WriteString(sec(i+1, "fix6", inner, h))
	}

	// 5 going well
	j := len(s.Top) + 1
	if len(s.Good) > 0 {
		var stats strings.Builder
		for _, g := range s.Good {
			grid, unit := countDots(g.On, g.All, "f-as_intended")
			fmt.Fprintf(&stats, `<div class="stat"><p class="v">%s</p><p class="t">%s</p>%s<p class="cap">%s</p></div>`, E(g.Value), E(g.Text),
				grid, E(s.T("dot_"+g.Key, "n", unit)+". "+g.Caption))
		}
		out.WriteString(sec(j, "good6", fmt.Sprintf(`<h2 class="sh" id="s-good-h">%s</h2><p class="sub">%s</p><div class="stats">%s</div>`, E(s.T("good_h")), E(s.T("good_sub")), stats.String()), hint(j, "", "")))
		j++
	}

	// 6 the whole picture and 7 look things up (html_sections.go); both may be taller than one screen
	out.WriteString(sec(j, "pic6 tall8", s.pictureSection(), hint(j, "", "")))
	j++
	out.WriteString(sec(j, "look6 tall8", s.lookSection(), ""))

	var nav strings.Builder
	fmt.Fprintf(&nav, `<nav class="dots6 noprint" aria-label="%s"><ol>`, E(s.T("nav")))
	for _, x := range secs {
		fmt.Fprintf(&nav, `<li><a href="#%s"><span>%s</span><i></i></a></li>`, x.id, E(x.name))
	}
	nav.WriteString(`</ol></nav>`)
	dlg := fmt.Sprintf(`<dialog class="dlg6" id="dlg6" aria-labelledby="dlg6-t"><div class="dlg-head"><div><p class="dlg-kick"></p><p class="dlg-title" id="dlg6-t"></p></div><button type="button" class="dlg-close">%s ✕</button></div><div class="dlg-body"></div></dialog>`, E(s.T("close")))
	body := nav.String() + `<main>` + out.String() + `</main>` + dlg
	return `<!doctype html><html lang="` + s.Lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:">` +
		`<meta name="referrer" content="no-referrer"><meta name="color-scheme" content="light dark"><title>` + E(s.T("kicker")+" · "+m.To) + `</title><style>` + pageCSS + sectionCSS + cmpCSS +
		setupCSS + `</style></head><body>` + body + `<script>(function(){` + pageJS + `})();</script></body></html>`
}

// PictureRows are the whole-picture bars: sessions of the base affected per problem, and money lost per habit with an
// "Other (cause not known)" row so the bars add up to the first-screen total.
func (s *Story) PictureRows() (drift, cost []barRow) {
	fs := append([]*Finding(nil), s.Findings...)
	sortBy(fs, func(f *Finding) float64 { return float64(f.Sessions) })
	sortBy(fs, func(f *Finding) float64 { return float64(f.InBase) }) // stable: ties by all their sessions
	for _, f := range fs {
		drift = append(drift, barRow{Label: s.prob(f), Value: float64(f.InBase), F: f})
	}
	lk := append([]*Finding(nil), s.Leak...)
	sortBy(lk, func(f *Finding) float64 { return f.USD })
	sum := 0.0
	for _, f := range lk {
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

func sortBy(fs []*Finding, key func(*Finding) float64) {
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0 && key(fs[j]) > key(fs[j-1]); j-- {
			fs[j], fs[j-1] = fs[j-1], fs[j]
		}
	}
}

func notesHTML(notes []string) string {
	out := ""
	for _, n := range notes {
		out += ` <span class="xs t3">· ` + E(n) + `</span>`
	}
	return out
}

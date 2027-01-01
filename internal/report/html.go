package report

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The HTML report is one self-contained page. Everything is in the markup in reading order; the inline script only adds
// snapping, the position dots, the case stepper and the evidence dialog. No external resource is referenced.

func E(s string) string { return html.EscapeString(s) }

// codeHTML is code or a command: a line of it breaks at its spaces, not inside an option ("--" and "since").
func codeHTML(s string) string {
	words := strings.Split(E(s), " ")
	if len(words) == 1 {
		return "<code>" + words[0] + "</code>"
	}
	return "<code><span>" + strings.Join(words, "</span> <span>") + "</span></code>"
}

// noBreak keeps a few words on one line (no-break in the CSS). It is an element of its own, not a hidden character or a
// span: the words are copied and found as they were written, and no rule for spans applies to it.
func noBreak(words string) string { return "<no-break>" + words + "</no-break>" }

// particleRe finds a sign with a Korean word right after it ("81%입니다"), where a browser would break the line. It
// also matches what is not to change: tags, and code and text to copy.
var particleRe = regexp.MustCompile(`(?s)<pre\b.*?</pre>|<code\b.*?</code>|<[^>]*>|[)%][가-힣]`)

// keepParticles keeps such a word on the line of its sign. Its first letter is enough: the page's Korean words do not
// break inside.
func keepParticles(page string) string {
	return particleRe.ReplaceAllStringFunc(page, func(m string) string {
		if m[0] == '<' {
			return m
		}
		return noBreak(m)
	})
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
	words := tokRe.FindAllString(text, -1)
	n := 0
	for _, w := range words {
		n += b2i(shared[Norm(w)])
	}
	if len(shared) == 0 || float64(n) > float64(len(words))/2 {
		return E(text)
	}
	var b strings.Builder
	last := 0
	for _, loc := range tokRe.FindAllStringIndex(text, -1) {
		if w := text[loc[0]:loc[1]]; shared[Norm(w)] {
			b.WriteString(E(text[last:loc[0]]) + "<mark>" + E(w) + "</mark>")
			last = loc[1]
		}
	}
	return b.String() + E(text[last:])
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

func (s *Story) doHTML(a ToolAdvice) string {
	out := E(s.X.Action(a))
	if how := s.X.How(a, codeHTML); how != "" {
		out += " → " + how
	}
	return out
}

func CmdHTML(l string) string {
	if i := strings.Index(l, "agent-leeway "); i >= 0 {
		return E(l[:i]) + codeHTML(l[i:])
	}
	return E(l)
}

// whyHTML is a fix's reason in HTML: a setup fix's reason may mark `rules/` as code, as its Markdown does.
func (s *Story) whyHTML(f *Finding, why string) string {
	if f.Side == "setup" {
		return ticks(E(why))
	}
	return E(why)
}

// firstPanel is the first fix's action and its theme; the size and the reason are on the fix itself, right under it.
func (s *Story) firstPanel() string {
	act, label := s.FirstAction()
	if label != "" {
		label = `<p class="why"><strong>` + E(label) + `</strong></p>`
	}
	return fmt.Sprintf(`<div class="panel7"><div><p class="lab">%s</p><p class="act">%s</p>%s</div><a class="btn5" href="#s-fix1">%s <span aria-hidden="true">↓</span></a></div>`,
		E(s.T("first_fix")), E(act), label, E(s.T("see_fix")))
}

func (s *Story) firstScreen() string {
	m, st := s.M, s.St
	costOnly := ""
	if l := s.costOnlyLine(); l != "" {
		costOnly = `<p class="period">` + E(l) + `</p>`
	}
	harm := "" // right under the rating: it is the one thing not to leave for later
	if l, id := s.harmLine(); l != "" {
		harm = fmt.Sprintf(`<p class="harm7">%s <a href="#%s" data-open>%s</a></p>`, E(l), E(id), E(s.T("show_ev")))
	}
	first := ""
	if len(s.Top) > 0 {
		first = s.firstPanel()
	}
	scale := [3]string{s.T("scale.0"), s.T("scale.1"), s.T("scale.2")}
	return fmt.Sprintf(`<div class="hero"><div class="title"><p class="kicker" id="s-verdict-h">%s</p><p class="period">%s</p><h1 class="r-%s">%s</h1>%s%s</div><div class="cards">%s%s</div></div>%s`,
		E(s.T("kicker")), E(s.T("period", "a", m.From, "b", m.To)), st.Overall, E(s.T("rating."+st.Overall)), costOnly, harm, s.driftCard(scale), s.costCard(scale), first)
}

// card is a card of the first screen: the same seven rows in both cards, so that each starts at one height (the grid of
// assets_gen.go). A row with nothing to say stays, empty.
func card(label, chg, fact, sub, grid, dot, dist, track string) string {
	return fmt.Sprintf(`<div class="card5"><div class="lab"><p>%s</p>%s</div><p class="fact">%s</p><p class="dist">%s</p><div>%s</div><p class="sq">%s</p><p class="goal">%s</p><div>%s</div></div>`,
		E(label), chg, E(fact), E(sub), grid, E(dot), E(dist), track)
}

// run is a number of dots of one colour, in the order they are drawn.
type run struct {
	n   int
	cls string
}

// dots is the report's one kind of grid, 20 a row; on of all is what a screen reader hears.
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

// track is the zoned scale with the exact position marked, a tick and the number at each cut-off.
func track(value float64, cuts [2]float64, vmax float64, words [3]string, lv string) string {
	// positions are of 300 (the drawing's width), so a third of one is its percent
	pos := func(v float64) float64 { return 300 * math.Min(v, vmax) / vmax }
	edges := [4]float64{0, cuts[0], cuts[1], vmax}
	var zones, names, ticks strings.Builder
	for i, zone := range levels {
		on := ""
		if zone == lv {
			on = " on"
		}
		a, c := pos(edges[i]), pos(edges[i+1])
		fmt.Fprintf(&zones, `<rect class="z-%s%s" x="%s" y="10" width="%s" height="8" rx="2"/>`, zone, on, fmt1(a), fmt1(c-a-2))
		fmt.Fprintf(&names, `<span class="zl%s" style="--x:%s%%">%s</span>`, on, fmt1((a+c)/2/3), E(words[i]))
	}
	xv := pos(value)
	mark := fmt.Sprintf(`<path class="mk" d="M%s 0 L%s 0 L%s 8 Z"/><rect class="mk" x="%s" y="8" width="2" height="12"/>`, fmt1(xv-6), fmt1(xv+6), fmt1(xv), fmt1(xv-1))
	for _, c := range cuts {
		at := pos(c) - 1
		x := fmt1(at)
		fmt.Fprintf(&ticks, `<line class="ztk" x1="%s" y1="20" x2="%s" y2="25"/>`, x, x)
		fmt.Fprintf(&names, `<span class="zt" style="--x:%s%%">%s</span>`, fmt1(at/3), cutPct(c))
	}
	return `<div class="track" aria-hidden="true"><svg viewBox="0 -2 300 27">` + zones.String() + mark + ticks.String() + `</svg><span class="zs">` + names.String() + `</span></div>`
}

// cutPct is a cut-off as a percent without trailing zeros ("5%", "12.5%").
func cutPct(x float64) string {
	return strconv.FormatFloat(math.Round(x*1000)/10, 'f', -1, 64) + "%"
}

func pctW(x float64) string { return fmt.Sprintf("%.1f%%", math.Max(0, math.Min(100, x*100))) }

func (s *Story) driftCard(scale [3]string) string {
	m, st := s.M, s.St
	if !s.DriftRun() { // nothing judged in this period: say so, and how to run it, in the place of the dots
		return fmt.Sprintf(`<div class="card5"><div class="lab"><p>%s</p></div><p class="fact">%s</p><p class="dist"></p><div class="say"><p class="dist">%s</p><p class="dist">%s</p><p class="dist">%s</p></div></div>`,
			E(s.T("c_drift")), E(s.T("card_none")), E(s.NoneFact()), E(s.T("drift_what")), s.noneCmd(E, codeHTML))
	}
	sub := ""
	if 2*m.J < m.InWindow { // the rating rests on a part
		sub = s.T("card_drift_part", "all", m.InWindow, "n", m.J)
	} else if m.Base > 0 {
		sub = s.T("card_drift")
	}
	fact, grid, dot, dist, tr := s.T("f_drift_none"), "", "", st.DDrift, ""
	if m.Base > 0 {
		fact = s.T("cmp_of", "k", st.Serious, "n", m.Base)
		unit := 0
		grid, unit = countDots(st.Serious, m.Base, "f-agent_drift")
		dot = s.T("dot_ok", "n", unit)
	}
	if st.Drift == "na" {
		dist = s.T("card_drift_few", "k", MinJudged, "n", m.Base)
	} else {
		share := float64(st.Serious) / float64(m.Base)
		fact += " (" + ratePct(share, DriftCuts) + ")"
		tr = track(share, DriftCuts, 0.4, scale, st.Drift)
	}
	return card(s.T("c_drift"), s.cmpPill(s.cmpOn(true), DriftCuts), fact, sub, grid, dot, dist, tr)
}

func (s *Story) costCard(scale [3]string) string {
	m, st := s.M, s.St
	if m.LeakR == nil {
		return ""
	}
	grid, dot, dist, tr := "", "", st.DCost, ""
	if m.TotalUSD > 0 {
		k := lit(m.LeakUSD, m.TotalUSD, 100)
		grid, dot = dots(k, 100, run{k, "f-agent_drift"}, run{100 - k, "dot-off"}), s.T("dot_usd")
	}
	if st.Cost == "na" {
		dist = s.T("cost_few_card", "usd", fmt.Sprintf("$%g", CmpMinSpend), "k", CmpMinSessions, "n", max(m.NSessions, 0))
	} else {
		tr = track(st.Share, CostCuts, 0.25, scale, st.Cost)
	}
	return card(s.T("c_cost"), s.cmpPill(s.cmpOn(false), CostCuts), s.T("f_cost", "leak", Money(m.LeakUSD), "total", Money(m.TotalUSD))+" ("+ratePct(st.Share, CostCuts)+")",
		s.T("usd_note"), grid, dot, dist, tr)
}

// fixSection is one fix: its number and picture, the thing said and what to do, then the evidence behind the button.
func (s *Story) fixSection(f *Finding, id, name string) string {
	q, th, dr := s.Plain(f), s.Thing(f), s.Draft(f, s.Thing(f))
	big, viz := "big", "" // a drift finding has no picture: the dots of the first screen would look like the same sessions
	switch f.Side {
	case "setup":
		viz = s.setupViz(f)
	case "leak":
		big = "big leak"
		k := lit(f.USD, s.M.TotalUSD, 100)
		all := max(lit(s.M.LeakUSD, s.M.TotalUSD, 100), k)
		viz = dots(all, 100, run{k, "f-agent_drift"}, run{all - k, "w-other"}, run{100 - all, "dot-off"}) + `<p class="cap">` + E(s.T("cost_cap")+" "+s.T("usd_note")+".") + `</p>`
	}
	ctx, thing := q.Hook, ""
	switch {
	case th == nil:
	case th.Mode == "theme":
		_, ctx = s.ThingText(f, th)
		quotes := ""
		if len(th.Quotes) > 0 {
			quotes = `<figcaption class="ql">` + E(s.T("th_words")) + `</figcaption>`
		}
		for _, x := range th.Quotes {
			quotes += `<p class="tq">“` + E(x) + `”</p>`
		}
		thing = fmt.Sprintf(`<figure class="bq theme"><p class="tin">%s</p><p class="tlabel">%s</p>%s<p class="tby">%s</p></figure>`,
			E(s.WithinLine(f, th)), E(th.Theme.Label), quotes, E(s.themeBy(f, th)))
	default:
		var lab string
		lab, ctx = s.ThingText(f, th)
		if dr != nil && SameWords(dr.Line, th.Quote) { // the draft is the user's own words: shown once, as the thing, ready to copy
			thing = fmt.Sprintf(`<figure class="bq copybox"><figcaption class="ql"><span>%s · %s</span>%s</figcaption><pre class="qpre">%s</pre></figure>`,
				E(lab), E(s.T("as_draft")), s.copyButton(), E(dr.Line))
			dr = nil
			break
		}
		then := ""
		if e := th.E; e.Quote != "" && !SameWords(e.Quote, th.Quote) && utf8.RuneCountInString(e.Quote) <= 220 {
			then = fmt.Sprintf(`<p class="then"><span>%s</span> %s</p>`, E(s.saidBy(e.QuoteBy, e.Rec.Tool, s.saidWhen(e))), E(marked(e.Quote, e.QuoteBy)))
		}
		thing = fmt.Sprintf(`<figure class="bq"><figcaption class="ql">%s</figcaption><p>%s</p>%s</figure>`, E(lab), E(marked(th.Quote, th.By)), then)
	}
	eg := ""
	if q.Eg != "" {
		eg = `<p class="why">` + E(q.Eg) + `</p>`
	}
	cases, evid := s.CasesFor(f, th), "ev-"+f.ID
	size := fmt.Sprintf(`<div><p class="step">%s</p><p class="%s">%s</p><p class="hk">%s</p>%s</div>`, E(name), big, E(s.BigNum(f)), E(ctx), viz)
	act := fmt.Sprintf(`<div class="act6"><p class="lab">%s</p><h2 id="%s-h">%s</h2>%s%s<p class="why">%s %s</p><a class="btn5" href="#%s" data-ev="%s">%s <span aria-hidden="true">→</span></a></div>`,
		E(s.T("do")), id, E(q.Action), s.draftBox(dr), eg, s.whyHTML(f, q.Why), s.srcA(q), evid, evid, E(s.evLabel(cases)))
	ev := fmt.Sprintf(`<div class="ev6" id="%s" data-title="%s" data-kick="%s">%s</div>`, evid, E(q.Action), E(name), s.evidence(f, cases))
	return `<div class="fix">` + size + `<div>` + thing + act + `</div></div>` + ev
}

func (s *Story) goodSection() string {
	var stats strings.Builder
	for _, g := range s.Good {
		grid, unit := countDots(g.On, g.All, "f-as_intended")
		fmt.Fprintf(&stats, `<div class="stat"><p class="v">%s</p><p class="t">%s</p>%s<p class="cap">%s</p></div>`, E(g.Value), E(g.Text),
			grid, E(s.T("dot_"+g.Key, "n", unit)+". "+g.Caption))
	}
	return fmt.Sprintf(`<h2 class="sh" id="s-good-h">%s</h2><p class="sub">%s</p><div class="stats">%s</div>`, E(s.T("good_h")), E(s.T("good_sub")), stats.String())
}

func (s *Story) HTML() string {
	type section struct{ id, cls, name, inner, act string }
	secs := []section{{"s-verdict", "verdict", s.T("n_verdict"), s.firstScreen(), ""}}
	for i, f := range s.Top {
		id, name := fmt.Sprintf("s-fix%d", i+1), s.T("fix_n", "i", i+1, "n", len(s.Top))
		secs = append(secs, section{id, "fix6", name, s.fixSection(f, id, name), s.Plain(f).Action})
	}
	if len(s.Good) > 0 {
		secs = append(secs, section{"s-good", "good6", s.T("n_good"), s.goodSection(), ""})
	}
	// the last two may be taller than one screen
	secs = append(secs, section{"s-pic", "pic6 tall8", s.T("n_pic"), s.pictureSection(), ""}, section{"s-look", "look6 tall8", s.T("n_look"), s.lookSection(), ""})
	var out, nav strings.Builder
	for i, x := range secs {
		hint := ""
		if i+1 < len(secs) && (i > 0 || len(s.Top) == 0) { // the first fix has its own button on the first screen
			next, label := secs[i+1], ""
			if i > 0 {
				label = s.T("next")
			}
			hint = fmt.Sprintf(`<a class="hint noprint" href="#%s"><span class="hl">%s</span><span class="ht">%s</span>%s</a>`, next.id, E(label), E(cmp.Or(next.act, next.name)), iconChevDown)
		}
		fmt.Fprintf(&out, `<section class="sec %s" id="%s" aria-labelledby="%s-h"><span class="pos noprint" aria-hidden="true">%d / %d</span><div class="in">%s</div>%s</section>`,
			x.cls, x.id, x.id, i+1, len(secs), x.inner, hint)
		fmt.Fprintf(&nav, `<li><a href="#%s"><span>%s</span><i></i></a></li>`, x.id, E(x.name))
	}
	dlg := fmt.Sprintf(`<dialog class="dlg6" id="dlg6" aria-labelledby="dlg6-t"><div class="dlg-head"><div><p class="dlg-kick"></p><p class="dlg-title" id="dlg6-t"></p></div><button type="button" class="dlg-close">%s ✕</button></div><div class="dlg-body"></div></dialog>`, E(s.T("close")))
	body := `<nav class="dots6 noprint" aria-label="` + E(s.T("nav")) + `"><ol>` + nav.String() + `</ol></nav><main>` + out.String() + `</main>` + dlg
	return `<!doctype html><html lang="` + s.Lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:">` +
		`<meta name="referrer" content="no-referrer"><meta name="color-scheme" content="light dark"><title>` + E(s.T("kicker")+" · "+s.M.To) + `</title><style>` + pageCSS + sectionCSS + cmpCSS +
		setupCSS + `</style></head><body>` + keepParticles(body) + `<script>(function(){` + pageJS + `})();</script></body></html>`
}

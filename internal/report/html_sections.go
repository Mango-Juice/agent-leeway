package report

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
)

// The HTML report's last two sections. Only the session list is cut, to the five worst, with "show all" for the rest.

const sectionCSS = `.sec.tall8{padding-bottom:120px}
.sec.fix6{padding-bottom:124px}
.lead8{font-size:19px;line-height:1.45;margin-top:6px;max-width:34em}.lead8 b{font-weight:650}
.pic8{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:24px;margin-top:28px}.pic8>:only-child{grid-column:1/-1}
.blk8{background:var(--card);border:1px solid var(--line);border-radius:18px;padding:22px 24px 20px}
.blk8 h3{font-size:14px;font-weight:650;color:var(--t2);letter-spacing:.01em}
.bars8{list-style:none;margin:16px 0 0;padding:0;display:grid;gap:12px}
.bars8 li{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:4px 12px;align-items:baseline}
.bars8 .bl{font-size:16px;line-height:1.35}.bars8 .bv{font-size:15px;font-weight:650;white-space:nowrap;text-align:right}
.bars8 .bv small{font-weight:400;color:var(--t3);margin-left:6px;font-size:13px}
.bars8 .bt{grid-column:1/-1;height:10px;border-radius:5px;background:var(--well);overflow:hidden}
.bars8 .bt i{display:block;height:100%;border-radius:5px;min-width:3px}
.bars8 .d i{background:var(--v-agent_drift)}.bars8 .c i{background:var(--leak)}.bars8 .o i{background:var(--t3);opacity:.55}
.cap8{font-size:13.5px;line-height:1.5;color:var(--t3);margin-top:16px}
.judges8{margin-top:24px}.judges8 .jrow{margin-top:16px}.judges8 .jtool{font-size:15.5px;font-weight:600;margin-top:16px}.judges8 .jtool+.jrow{margin-top:8px}.judges8 .jname{font-size:15.5px;font-weight:600}.judges8 .jname span{font-weight:400;color:var(--t3)}
.stack8{display:flex;height:26px;border-radius:7px;overflow:hidden;margin-top:8px;gap:2px}
.stack8 i{display:flex;align-items:center;justify-content:center;font:600 12.5px/1 var(--sans);color:#fff;font-style:normal;min-width:4px}
.judges8 .f-found_unrated,.sl8 .f-found_unrated{background:var(--poor-t)}.stack8 .f-minor_drift,.stack8 .f-found_unrated,.stack8 .f-undeterminable{color:var(--t1)}
@media (prefers-color-scheme:dark){.stack8 i,.stack8 .f-minor_drift{color:#161410}}
.leg8{list-style:none;margin:8px 0 0;padding:0;display:flex;flex-wrap:wrap;gap:4px 18px;font-size:14px;color:var(--t2)}
.leg8 b{color:var(--t1);font-weight:650;margin-left:4px}
.jnote8{font-size:14px;color:var(--t3);margin-top:14px}.jnote8 code{white-space:nowrap}
.look8{display:grid;gap:40px;margin-top:28px}
.look8 h3{font-size:20px;font-weight:650;letter-spacing:-.01em}.look8 h3 .n{font-weight:400;color:var(--t3);margin-left:8px;font-size:16px}
.look8 .lsub{font-size:15px;color:var(--t2);margin-top:4px}
.cards8{display:grid;grid-template-columns:repeat(auto-fill,minmax(300px,1fr));gap:16px;margin-top:16px}
.card8{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:18px 20px;display:flex;flex-direction:column;gap:6px}
.card8 .k{font-size:13px;color:var(--t3)}.card8 h4{margin:0;font-size:17.5px;line-height:1.35;font-weight:650}
.card8 .hk8{font-size:15px;color:var(--t2);line-height:1.45}.card8 .why8{font-size:14px;color:var(--t3);line-height:1.45}
.card8 .btn8{align-self:flex-start;margin-top:6px;font-size:14px;font-weight:600;color:var(--ink);text-decoration:none}
.card8 .btn8:hover{text-decoration:underline}
.sl8{list-style:none;margin:16px 0 0;padding:0;border-top:1px solid var(--line2)}
.sl8>li{border-bottom:1px solid var(--line)}
.sl8 details>summary{display:grid;grid-template-columns:auto minmax(0,1fr) fit-content(40%);gap:2px 12px;align-items:baseline;padding:14px 4px}
.which>summary{padding:4px 0}.sl8 .sv{font-size:14px;font-weight:650;white-space:nowrap}.sl8 .sv .chev{margin-right:6px}
.sl8 .sw8{font-size:15.5px;line-height:1.4}.sl8 .sm8{font-size:13px;color:var(--t3);text-align:right}
.sl8 .sbody{padding:0 4px 16px 4px}.sl8 .ev p{font-size:14px;color:var(--t2);margin-top:4px}
.more8>summary{display:inline-flex;align-items:center;gap:6px;margin-top:12px;font-size:15px;font-weight:600;color:var(--ink);padding:8px 0}
.meth8{display:grid;grid-template-columns:repeat(auto-fill,minmax(300px,1fr));gap:16px;margin-top:16px}
.meth8 .m{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:16px 18px}
.meth8 .m b{display:block;font-size:14.5px;font-weight:650;margin-bottom:4px}.meth8 .m p,.meth8 .m li{font-size:14.5px;line-height:1.5;color:var(--t2)}
.meth8 .wide{grid-column:1/-1}.mtab8{width:100%;border-collapse:collapse;font-size:14.5px;margin-top:4px}
.mtab8 th,.mtab8 td{overflow-wrap:normal;text-align:left;padding:7px 12px 7px 0;border-top:1px solid var(--line)}.mtab8 th{color:var(--t3);font-weight:500;font-size:13px}.mtab8 td:first-child{font-weight:650}.meth8 ul{margin:0;padding-left:18px}
@media (max-width:860px){.jnote8 code{white-space:normal}.pic8{grid-template-columns:minmax(0,1fr);gap:16px;margin-top:20px}.blk8{padding:18px 16px}.lead8{font-size:17px}
.bars8 .bl{font-size:15px}.cards8,.meth8{grid-template-columns:minmax(0,1fr)}.look8 h3{font-size:18px}
.sl8 details>summary{display:flex;flex-wrap:wrap}.sl8 .sm8{margin-left:auto}.sl8 .sw8{flex:0 0 100%;order:3}.sec.tall8,.sec.good6{padding-bottom:110px}
.copyhead button,.dlg-close{min-height:44px;padding:0 14px}.card8 .btn8{padding:11px 0;margin:-2px 0 -8px}.which>summary{display:inline-block;padding:13px 0}.idle9>summary{padding:12px 0}.more8>summary{padding:12px 0}.why a{padding:10px 0}.why8 a,.su9 .ln a,.cap8 a,.toplink a{padding:6px 0}}
@media print{.sec.fix6,.sec.tall8,.sec.good6{padding:8px 0 0}.blk8,.meth8 .m,.t6{break-inside:avoid}.look8 h3{break-after:avoid}.card8 .btn8{display:none}.sl8 details>summary .chev{display:none}}`

func (s *Story) pictureSection() string {
	drift, cost := s.PictureRows()
	return `<h2 class="sh" id="s-pic-h">` + E(s.T("pic_h")) + `</h2><div class="pic8">` + s.driftBars(drift) + s.costBars(cost) + `</div>` + s.judgesBlock()
}

// driftBars are the problems, as shares of the rated sessions.
func (s *Story) driftBars(rows []barRow) string {
	if len(rows) == 0 {
		return ""
	}
	var bars strings.Builder
	for _, r := range rows {
		bar, share := "", s.share(r.F, "pic8_drift_val")
		if r.F.InBase > 0 {
			bar = fmt.Sprintf(`<span class="bt" role="img" aria-label="%s"><i style="width:%s"></i></span>`, E(r.Label+": "+share), pctW(r.Value/math.Max(float64(s.M.Base), 1)))
		}
		fmt.Fprintf(&bars, `<li class="d"><span class="bl">%s</span><span class="bv">%s</span>%s</li>`, E(r.Label), E(share), bar)
	}
	caption := ""
	if rows[0].F.InBase > 0 { // else there is no bar
		caption = `<p class="cap8">` + E(s.T("pic8_drift_cap")) + `</p>`
	}
	return fmt.Sprintf(`<div class="blk8"><h3>%s</h3><p class="lead8">%s</p><ul class="bars8">%s</ul>%s%s</div>`,
		E(s.T("pic8_drift_h")), E(s.picDriftLead(rows[0])), bars.String(), s.cmpDetail(true), caption)
}

// costBars are the habits, as shares of the money lost.
func (s *Story) costBars(rows []barRow) string {
	if s.M.LeakR == nil || len(rows) == 0 {
		return ""
	}
	var bars strings.Builder
	for _, r := range rows {
		cls, usd, share := "c", s.money(r.Value, r.Approx), r.Value/math.Max(s.M.LeakUSD, 1e-9)
		if r.Other {
			cls = "o"
		}
		fmt.Fprintf(&bars, `<li class="%s"><span class="bl">%s</span><span class="bv">%s<small>%s</small></span><span class="bt" role="img" aria-label="%s"><i style="width:%s"></i></span></li>`,
			cls, E(r.Label), E(usd), E(Pct(share)), E(r.Label+": "+usd), pctW(share))
	}
	return fmt.Sprintf(`<div class="blk8"><h3>%s</h3><p class="lead8">%s</p><ul class="bars8">%s</ul>%s<p class="cap8">%s</p></div>`, E(s.T("pic8_cost_h")),
		E(s.T("pic8_cost_lead", "a", rows[0].Label, "usd", s.money(rows[0].Value, rows[0].Approx))), bars.String(), s.cmpDetail(false), E(s.costCap(rows)))
}

// judgesBlock is each judge on its own line, never on a shared axis, or how to run the check when nothing was judged.
func (s *Story) judgesBlock() string {
	if !s.DriftRun() {
		return fmt.Sprintf(`<div class="blk8 judges8"><h3>%s</h3><p class="lead8">%s</p><p class="jnote8">%s</p>%s</div>`, E(s.T("pic8_drift_h")), E(s.NoneFact()+" "+s.T("drift_what")),
			s.noneCmd(E, codeHTML), s.leftOutHTML())
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="blk8 judges8"><h3>%s</h3>`, E(s.judgesTitle()))
	if l := s.driftBasis(); l != "" {
		fmt.Fprintf(&b, `<p class="jnote8">%s</p>`, E(l))
	}
	for _, vs := range byTool(s.M.Verdicts) {
		if len(vs) == 1 {
			b.WriteString(s.judgeRow(s.X.JudgedBy(vs), vs[0]))
			continue
		}
		fmt.Fprintf(&b, `<p class="jtool">%s</p>`, E(s.X.Tool(vs[0].Tool))) // the rows under it name its judges
		for _, v := range vs {
			b.WriteString(s.judgeRow(s.X.judge(v), v))
		}
	}
	if l := s.noCompare(); l != "" {
		fmt.Fprintf(&b, `<p class="jnote8">%s</p>`, E(l))
	}
	b.WriteString(s.leftOutHTML() + `</div>`)
	return b.String()
}

// judgeRow is one judge's results as a bar with its key.
func (s *Story) judgeRow(name string, v JudgeVerdicts) string {
	if len(v.Counts) == 1 { // one colour is no picture: a line says it
		return fmt.Sprintf(`<p class="jrow jname">%s <span>%s</span></p>`, E(name), noBreak("· "+E(s.verdictWords(v))))
	}
	var b, leg strings.Builder
	fmt.Fprintf(&b, `<div class="jrow"><p class="jname">%s <span>%s</span></p><div class="stack8" role="img" aria-label="%s">`,
		E(name), noBreak("· "+E(s.T("pic8_sessions", "n", v.Total))), E(name+": "+s.verdictWords(v)))
	for _, k := range verdictParts {
		c := v.Counts[k]
		if c == 0 {
			continue
		}
		num := ""
		if float64(c)/math.Max(float64(v.Total), 1) >= 0.05 {
			num = itoa(c)
		}
		fmt.Fprintf(&b, `<i class="f-%s" style="flex:%d 1 0">%s</i>`, k, c, num)
		fmt.Fprintf(&leg, `<li><span class="sw f-%s"></span>%s<b>%d</b></li>`, k, E(s.T("leg.v_"+k)), c)
	}
	fmt.Fprintf(&b, `</div><ul class="leg8">%s</ul></div>`, leg.String())
	return b.String()
}

func (s *Story) leftOutHTML() string {
	out := ""
	for _, l := range s.leftOutShown() {
		out += `<p class="jnote8">` + CmdHTML(l) + `</p>`
	}
	return out
}

func (s *Story) lookSection() string {
	m := s.M
	var b strings.Builder
	fmt.Fprintf(&b, `<h2 class="sh" id="s-look-h">%s</h2><p class="sub">%s</p><div class="look8">`, E(s.T("look_h")), E(s.T("look8_sub")))
	if others := s.Others(); len(others) > 0 {
		fmt.Fprintf(&b, `<div><h3>%s<span class="n">%d</span></h3><div class="cards8">`, E(s.T("look_more")), len(others))
		for _, f := range others {
			p, th := s.Plain(f), s.Thing(f)
			cases, evid := s.CasesFor(f, th), "ev-"+f.ID
			head, hook := s.prob(f)+" · "+s.unit(f), ""
			if f.Side == "setup" {
				head = s.setupCardK(f)
			}
			if f.Side == "setup" || s.automated(f) { // what the title leaves out: whose runs they were
				hook = `<p class="hk8">` + E(p.Hook) + `</p>`
			}
			fmt.Fprintf(&b, `<article class="card8" id="%s"><p class="k">%s</p><h4>%s</h4>%s<p class="why8">%s %s</p><a class="btn8 noprint" href="#%s" data-ev="%s">%s →</a><div class="ev6" id="%s" data-title="%s">%s</div></article>`,
				f.ID, E(head), E(p.Action), hook+s.draftBox(s.Draft(f, th)), s.whyHTML(f, p.Why), s.srcA(p),
				evid, evid, E(s.evLabel(cases)), evid, E(p.Action), s.evidence(f, cases))
		}
		b.WriteString(`</div></div>`)
	}
	b.WriteString(s.setupBlock())
	b.WriteString(s.agyGapBlock())
	rs := sessionsWorstFirst(m)
	if len(rs) > 0 {
		fmt.Fprintf(&b, `<div><h3>%s<span class="n">%d</span></h3><p class="lsub">%s</p>`, E(s.T("look_sess")), len(rs), E(s.sessLead()))
		if l := s.ruleLeftLine(); l != "" {
			fmt.Fprintf(&b, `<p class="lsub">%s</p>`, E(l))
		}
		b.WriteString(`<ul class="sl8">`)
		for i, r := range rs {
			if i == 5 {
				fmt.Fprintf(&b, `</ul><details class="more8" data-fold open><summary>%s %s</summary><ul class="sl8">`, iconChev, E(s.T("look8_show_all", "n", len(rs))))
			}
			b.WriteString(s.sessionRow(r))
		}
		b.WriteString(`</ul>`)
		if len(rs) > 5 {
			b.WriteString(`</details>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(s.methodBlock())
	fmt.Fprintf(&b, `</div><p class="toplink noprint"><a href="#s-verdict">↑ %s</a></p>`, E(s.T("top")))
	return b.String()
}

// sessionRow is one session: verdict, what went wrong in plain words, project and tool; its problems unfold.
func (s *Story) sessionRow(r *Record) string {
	x := s.X
	// the first serious problem names the session, else the first
	first := r.Events[max(0, slices.IndexFunc(r.Events, func(e *Event) bool { return e.Size == "major" }))]
	tags := ""
	for _, t := range s.tags(r) {
		tags += ` <span class="badge">` + E(t) + `</span>`
	}
	var ev strings.Builder
	for _, e := range r.Events {
		said := ""
		if e.Quote != "" {
			said = fmt.Sprintf(`<blockquote><span class="who">%s</span>%s</blockquote>`, E(s.saidBy(e.QuoteBy, r.Tool, s.saidWhen(e))), E(e.Quote))
		}
		fmt.Fprintf(&ev, `<li><span class="evmeta">%s · %s</span>%s<p>%s: %s</p></li>`,
			E(s.eventName(e)), E(x.SizeWord(e.Size)), said, E(x.T["judge_note"]), E(e.Summary))
	}
	if r.Defects > 0 {
		fmt.Fprintf(&ev, `<li class="xs t3">%s</li>`, E(x.Tr("defects", "n", r.Defects)))
	}
	if r.Weak > 0 {
		fmt.Fprintf(&ev, `<li class="xs t3">%s</li>`, E(x.Tr("weak", "n", r.Weak)))
	}
	return fmt.Sprintf(`<li id="s-%s"><details data-fold open><summary><span class="sv">%s<span class="dot f-%s"></span>%s</span><span class="sw8">%s%s</span><span class="sm8">%s %s %s</span></summary><ul class="ev sbody">%s</ul></details></li>`,
		E(r.Short()), iconChev, E(r.verdictKey()), E(s.T("leg.v_"+r.verdictKey())), E(s.caseTitle(first.Kind, r.Tool)), tags, E(cmp.Or(s.folder(r.Project), "?")), noBreak("· "+E(x.Tool(r.Tool))), noBreak("· "+E(s.T("look8_problems", "n", len(r.Events)))), ev.String())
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
			fmt.Fprintf(&b, `<li>%s%s: %s <span class="t3">%s</span><br><span class="claim">“%s”</span></li>`, pre, E(s.basis(a.A.Basis, src.Title)), aLink(src.URL, src.Title), noBreak("· "+E(src.Read)), E(src.Claim))
		}
		b.WriteString(`</ul>`)
	}
	for _, x := range s.against(f) {
		fmt.Fprintf(&b, `<p class="against">%s: %s — %s</p>`, E(s.againstLabel(x)), ticks(E(advice.Pick(x.Note, s.Lang))), aLink(x.URL, x.Title))
	}
	return b.String()
}

func (s *Story) caseHTML(f *Finding, e *Event) string {
	var turns strings.Builder
	for _, l := range s.talk(e, 240) {
		cls, who, say := "me", "", E(l.text) // a quote is a bubble of the person's only when it is theirs
		switch {
		case l.by == ByJudge:
			cls, who = "ag", `<span class="av" aria-hidden="true"></span>`
		case l.text == e.Quote:
			say = emph(l.text, e.InstrQuote)
		}
		if l.by == ByFile {
			cls = "rule"
		} else if l.by.notYours() {
			cls = "ag"
		}
		fmt.Fprintf(&turns, `<div class="t6 %s"><p class="who">%s%s</p><p class="say">%s</p></div>`, cls, who, E(l.label), marked(say, l.by))
	}
	res := e.Resolution
	ico := map[string]string{"resolved": "✓", "user_took_over": "↺", "unresolved": "✕", "unknown": "?"}
	if _, ok := ico[res]; !ok {
		res = "unknown"
	}
	return fmt.Sprintf(`<li class="case"><p class="cap6">%s</p><div class="chat">%s</div><p class="led led-%s"><span aria-hidden="true">%s</span> %s</p><details class="which"><summary>%s</summary><p>%s · %s · <span class="mono">%s</span></p></details></li>`,
		E(s.caseTitle(Key(f), e.Rec.Tool)), turns.String(), res, ico[res], E(s.fixedLine(e)), E(s.T("which")),
		E(cmp.Or(s.folder(e.Rec.Project), "?")), E(s.X.Tool(e.Rec.Tool)), E(e.Rec.Short()))
}

// evidence is what the button of a card opens.
func (s *Story) evidence(f *Finding, cases []*Event) string {
	if f.Side == "setup" {
		return s.setupEvidence(f)
	}
	return s.evidenceBody(f, cases)
}

// evidenceBody is "what happened" (one case at a time), "how to fix it" and the details.
func (s *Story) evidenceBody(f *Finding, evs []*Event) string {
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
	steps := s.steps(f, th)
	fmt.Fprintf(&b, `<h3>%s</h3>`, E(s.T("how_fix")))
	if s.saidOnce(f, th) {
		p := s.Plain(f)
		fmt.Fprintf(&b, `<p class="tooldo"><b>%s.</b> %s</p>`, E(strings.TrimRight(p.Action, ".")), E(p.Why))
	}
	for _, a := range steps {
		tool := ""
		if len(steps) > 1 {
			tool = `<span class="tool">` + E(s.X.Tool(a.Tool)) + `</span>`
		}
		b.WriteString(`<p class="tooldo">` + tool + s.doHTML(a) + `</p>`)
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
	return `<div class="evb">` + b.String() + `</div>`
}

// evLabel is the text of the link to a finding's evidence: "Show what happened" only when it has cases to show.
func (s *Story) evLabel(cases []*Event) string {
	if len(cases) > 0 {
		return s.T("show_ev")
	}
	return s.T("how_fix")
}

package report

import (
	"fmt"
	"slices"
	"strings"
)

type setupRow struct {
	Name, Value, State, Line, DocName, URL, FixID string
	Over                                          bool
	Tool                                          string
	Idle                                          *SkillIdle // the unused-skills row
}

func (s *Story) setupRows() []setupRow {
	fix := map[*SetupItem]string{}
	for _, f := range s.Setup {
		fix[f.Setup] = f.ID
	}
	// an Antigravity CLI fix among the first three links to its place there: it has no card then
	for i, f := range s.Top {
		if f.Side == "setup" && f.Setup.Tool == "agy" {
			fix[f.Setup] = fmt.Sprintf("s-fix%d", i+1)
		}
	}
	var rows []setupRow
	for _, x := range s.setupShown() {
		r := s.setupRow(x)
		r.FixID = fix[x]
		if x.Kind != "idle" { // else a tool whose list is not checked against a budget: only its unused skills
			rows = append(rows, r)
		}
		// a card under Other things worth fixing says the same as the unused-skills row
		if x.Idle != nil && !slices.ContainsFunc(s.Idle, func(f *Finding) bool { return f.Setup == x }) {
			rows = append(rows, s.idleRow(x, r))
		}
	}
	return rows
}

func (s *Story) setupRow(x *SetupItem) setupRow {
	kv, tool := s.setupArgs(x), s.X.Tool(x.Tool)
	r := setupRow{DocName: s.T("su.docs", "tool", tool), URL: setupSrc[x.Tool+"/"+x.Kind][1], Over: x.Over, State: s.T(setupState(x))}
	key, state := "su."+x.Tool+"."+x.Kind, ".ok"
	if x.Over {
		state = ".over"
	}
	switch {
	case x.Kind == "skills":
		r.Name, r.Value, r.Line = tool+" · "+s.T("su.skill"), s.T(key+state, kv...), s.T(key+".line", kv...)
	case x.Tool == "agy":
		r.Name, r.Value, r.Line = tool+" · "+s.T(key+".name"), s.T(key+state, kv...), s.T(key+".line", kv...)
	case x.Kind == "instr":
		r.Name, r.Value, r.Line = tool+" · "+fileOf[x.Tool], s.T(key+".val", kv...), s.T(key+".line", kv...)
	}
	switch {
	case x.Tool == "codex" && x.Kind == "instr" && x.N < 1024:
		r.Value = s.T("su.codex.instr.small", kv...)
	case x.Kind == "rulesize" && x.Over:
		r.Line = s.T("su.agy.rulesize.line.over", kv...)
	case x.Kind == "rulefmt" && x.N == 0: // only files not judged: no line to hold them to
		r.Value, r.Line = s.T("su.agy.rulefmt.none", "n", x.Skipped), ""
	case x.Kind == "rulefmt":
		if x.Skipped > 0 {
			r.Value += s.T("su.agy.rulefmt.skipped", kv...)
		}
		if !x.Over { // every file checked is read: it has the line
			r.Line = s.T("su.agy.rulefmt.line.ok", kv...)
		}
	}
	return r
}

func setupState(x *SetupItem) string {
	switch {
	case x.Kind == "rulesize" && x.Over:
		return "su.agy.over"
	case x.Kind == "rulesize":
		return "su.agy.ok"
	case x.Kind == "rulefmt" && x.Over:
		return "su.notread"
	case x.Kind == "rulefmt" && x.N == 0:
		return "su.agy.notjudged"
	case x.Kind == "rulefmt":
		return "su.fmtok"
	case x.Over && x.Tool == "codex" && x.Kind == "instr":
		return "su.atlimit"
	case x.Over:
		return "su.over"
	}
	return "su.ok"
}

// stateLine is a row's state and, when it has one, the line it is held to ("Over: 200 lines").
func (r setupRow) stateLine(state string) string {
	if r.Line == "" {
		return state
	}
	return state + ": " + r.Line
}

// setupSub names the Antigravity CLI rows apart: they are the files as they are now, not the logs of the period.
func (s *Story) setupSub() string {
	for _, x := range s.setupShown() {
		if x.Tool == "agy" {
			return s.T("su.sub") + " " + s.T("su.sub.agy")
		}
	}
	return s.T("su.sub")
}

func (s *Story) setupBlock() string {
	rows := s.setupRows()
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="setup9" id="setup"><h3>%s</h3><p class="lsub">%s</p><ul class="su9">`, E(s.T("su.h")), E(s.setupSub()))
	for _, r := range rows {
		cls, ic := "ok", "✓"
		if r.Over {
			cls, ic = "over", "!"
		}
		fx := ""
		if r.FixID != "" {
			fx = " " + noBreak(fmt.Sprintf(`· <a href="#%s">%s</a>`, r.FixID, E(s.T("su.fixlink"))))
		}
		id := ""
		if r.Idle != nil {
			id = ` id="setup-idle-` + E(r.Tool) + `"`
			if r.Idle.Unused > 0 {
				cls, ic = "idle", "i"
			}
		}
		fmt.Fprintf(&b, `<li class="%s"%s><span class="ci" role="img" aria-label="%s">%s</span><span class="nm">%s</span><span class="vv">%s</span><span class="ln">%s %s%s</span>`,
			cls, id, E(r.State), ic, E(r.Name), E(r.Value), E(r.stateLine(r.State)), noBreak("· "+aLink(r.URL, r.DocName)), fx)
		if r.Idle != nil {
			b.WriteString(s.idleHTML(r))
		}
		b.WriteString(`</li>`)
	}
	b.WriteString(`</ul></div>`)
	return b.String()
}

func (s *Story) setupMD() []string {
	was := s.mdNames
	s.mdNames = false // the table's cells go through mq
	rows := s.setupRows()
	s.mdNames = was
	if len(rows) == 0 {
		return nil
	}
	md := []string{"### " + s.T("su.h"), "", s.setupSub(), "", "| | | |", "|:--|:--|:--|"}
	for _, r := range rows {
		st := r.State
		if r.Over {
			st = "**" + st + "**"
		}
		md = append(md, "| "+r.Name+" | "+mq(r.Value)+" | "+r.stateLine(st)+" · "+link(r.DocName, r.URL)+" |")
	}
	md = append(md, "")
	for _, r := range rows {
		if r.Idle != nil {
			md = append(md, s.idleMD(r)...)
		}
	}
	return md
}

const setupCSS = `.su9{list-style:none;margin:16px 0 0;padding:0;border-top:1px solid var(--line)}.su9 li{display:grid;grid-template-columns:22px minmax(150px,.8fr) minmax(0,1.1fr) minmax(0,1.6fr);gap:4px 12px;align-items:baseline;padding:11px 0;border-bottom:1px solid var(--line);font-size:14.5px}.su9 .ci{display:inline-grid;place-items:center;width:18px;height:18px;border-radius:50%;font-size:11px;font-weight:700;border:1.5px solid currentColor;align-self:center}.su9 li.ok .ci{color:var(--good)}.su9 li.over .ci{color:var(--poor)}.su9 .nm{font-weight:600}.su9 .vv{color:var(--t1)}.su9 li.ok .vv{color:var(--t2)}.su9 .ln{font-size:13px;color:var(--t3)}.su9 li.over .ln{color:var(--t2)}.su9 li.idle .ci{color:var(--t2)}.su9 .idle9{grid-column:2/-1;font-size:13.5px;color:var(--t2)}.su9 .idle9 summary{cursor:pointer;color:var(--t2)}.su9 .idle9 ul{margin:6px 0;padding-left:18px}.su9 .idle9 li{display:list-item;padding:2px 0;border:0;font-size:13.5px}.su9 .idle9 p{margin:6px 0}.su9 li.plain .nm{grid-column:1/3}.hk8{font-size:14.5px;margin-top:4px}@media (max-width:760px){.su9 li{grid-template-columns:22px minmax(0,1fr)}.su9 .vv,.su9 .ln{grid-column:2}.su9 li.plain .nm,.su9 li.plain .vv{grid-column:1/-1}}`

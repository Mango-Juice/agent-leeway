package report

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// IdleCardShare is when unused skills become a card of their own (our rule of thumb, not a vendor's line).
const IdleCardShare = 0.5

func (x *SkillIdle) mostUnused() bool {
	return x != nil && x.Listed > 0 && float64(x.Unused) >= IdleCardShare*float64(x.Listed)
}

// idleFindings are the cards for unused skills, except where the skill-list fix carries the count. They go last in Other
// things worth fixing, never into the first three fixes or the rating.
func (s *Story) idleFindings() []*Finding {
	var out []*Finding
	for _, x := range s.setupShown() {
		if !x.Idle.mostUnused() || (x.Kind == "skills" && x.Over) {
			continue
		}
		f := &Finding{Side: "setup", Kind: "SETUP_IDLE", ID: "f-setup-idle-" + x.Tool, AdviceID: "setup.unused", Tools: []string{x.Tool},
			Level: "measured", Tier: "A", Share: x.Idle.Share(), Setup: x}
		Advise(f, s.M.Advice)
		out = append(out, f)
	}
	return out
}

// idleAlso are the tools whose unused skills get the terminal's "also" line: each card, and an over-budget list whose
// fix is not among the first three.
func (s *Story) idleAlso() []*SetupItem {
	var out []*SetupItem
	for _, f := range s.Idle {
		out = append(out, f.Setup)
	}
	for _, f := range s.Setup {
		if f.Kind == "SETUP_SKILLS" && !slices.Contains(s.Top, f) && f.Setup.Idle.mostUnused() {
			out = append(out, f.Setup)
		}
	}
	return out
}

func (s *Story) idleRules() []string {
	var out []string
	for _, x := range s.setupShown() {
		if x.Idle == nil {
			continue
		}
		if len(out) == 0 {
			out = append(out, s.T("su.idle.rule", "pct", int(IdleCardShare*100)))
		}
		if x.Tool == "codex" {
			out = append(out, s.T("su.idle.rule.codex"))
		}
	}
	return out
}

// idleRow is the unused-skills row under a tool's skill list: a count to look at, not a vendor line crossed.
func (s *Story) idleRow(x *SetupItem, list setupRow) setupRow {
	kv := s.idleArgs(x.Idle)
	r := setupRow{Name: s.X.Tool(x.Tool) + " · " + s.T("su.idle.name"), DocName: list.DocName, URL: list.URL, Tool: x.Tool, Idle: x.Idle,
		Value: s.T("su.idle.val0", kv...), State: s.T("su.idle.state0"), Line: s.T("su.idle.line0", kv...)}
	if x.Idle.New > 0 { // "none unused" is of the skills counted: say how many were not
		r.Line += s.T("su.idle.line.new", "n", x.Idle.New)
	}
	if x.Idle.Unused > 0 {
		r.Value, r.State, r.Line = s.T("su.idle.val", kv...), s.T("su.idle.state"), s.T("su.idle.line", kv...)
	}
	return r
}

func (s *Story) idleArgs(x *SkillIdle) []any {
	return []any{"u", x.Unused, "n", x.Listed, "days", x.Days, "s", x.Sessions, "pct", idlePct(x), "k", x.New, "min", IdleMinSessions}
}

// idlePct is the unused skills' share of the list in whole percent (at least 1 when there is any).
func idlePct(x *SkillIdle) int {
	p := int(math.Round(x.Share() * 100))
	if p == 0 && x.Idle > 0 {
		p = 1
	}
	return p
}

// idleGroups are the plugins none of whose skills was used, in one sentence (turning the plugin off is the step to
// take), then the other sources with every name.
func (s *Story) idleGroups(x *SkillIdle, allOnly bool) []string {
	var out, whole []string
	for _, g := range x.Groups {
		switch {
		case g.All():
			whole = append(whole, s.T("su.idle.all_src", "src", g.Source, "n", g.Listed))
		case allOnly:
		case g.Source != "":
			out = append(out, s.T("su.idle.some", "src", g.Source, "u", len(g.Names), "n", g.Listed, "names", strings.Join(g.Names, ", ")))
		default:
			out = append(out, s.T("su.idle.rest", "names", strings.Join(g.Names, ", ")))
		}
	}
	if len(whole) > 0 {
		out = append([]string{s.T("su.idle.all", "days", x.Days, "list", strings.Join(whole, ", "))}, out...)
	}
	return out
}

func (s *Story) idleAdvice(tool string) *ToolAdvice {
	e := s.M.Advice.Get("setup.unused")
	if e == nil {
		return nil
	}
	a, ok := e.Tools[tool]
	if !ok {
		return nil
	}
	return &ToolAdvice{tool, a}
}

func (s *Story) idleHTML(r setupRow) string {
	x := r.Idle
	if x.Unused == 0 {
		return ""
	}
	return fmt.Sprintf(`<details class="idle9"><summary>%s %s</summary><p>%s</p>%s</details>`, iconChev, E(s.T("su.idle.more")), E(s.idleWhy(r.Tool)),
		s.idleBody(r.Tool, x, true))
}

func (s *Story) idleWhy(tool string) string { return s.T("su.idle.why." + tool) }

// idleNotes are the lines on what was not counted: skills listed lately, sessions whose list was hidden or cut.
func (s *Story) idleNotes(x *SkillIdle) []string {
	var out []string
	if x.New > 0 {
		out = append(out, s.T("su.idle.new", "n", x.New, "min", IdleMinSessions))
	}
	if x.Uncertain > 0 {
		out = append(out, s.T("su.idle.unsure", "n", x.Uncertain))
	}
	return out
}

func (s *Story) idleBody(tool string, x *SkillIdle, sources bool) string {
	var b strings.Builder
	a := s.idleAdvice(tool)
	if a != nil { // first: the list under it can be long
		fmt.Fprintf(&b, `<p class="tooldo">%s</p>`, s.doHTML(*a))
	}
	b.WriteString(`<ul>`)
	for _, l := range s.idleGroups(x, false) {
		fmt.Fprintf(&b, `<li>%s</li>`, E(l))
	}
	b.WriteString(`</ul>`)
	for _, n := range s.idleNotes(x) {
		fmt.Fprintf(&b, `<p class="t3">%s</p>`, E(n))
	}
	if a != nil && sources {
		b.WriteString(s.sourcesHTML(&Finding{Advice: []ToolAdvice{*a}}))
	}
	return b.String()
}

func (s *Story) idleMD(r setupRow) []string {
	x := r.Idle
	if x.Unused == 0 {
		return nil
	}
	md := append([]string{"**" + r.Name + "**: " + s.idleWhy(r.Tool), ""}, s.idleListMD(s.X.T["do"], r.Tool, x)...)
	if a := s.idleAdvice(r.Tool); a != nil {
		for _, src := range a.A.Sources {
			md = append(md, "- "+s.X.Basis(a.A.Basis)+": "+link(src.Title, src.URL)+" · "+src.Read+" · “"+mq(src.Claim)+"”")
		}
		md = append(md, "")
	}
	return md
}

func (s *Story) idleListMD(lead, tool string, x *SkillIdle) []string {
	var md []string
	if a := s.idleAdvice(tool); a != nil {
		md = append(md, "**"+lead+":** "+s.X.Do(*a, code), "")
	}
	for _, l := range s.idleGroups(x, false) {
		md = append(md, "- "+mq(l))
	}
	md = append(md, "")
	for _, n := range s.idleNotes(x) {
		md = append(md, n, "")
	}
	return md
}

func (s *Story) idleFix(f *Finding) []string {
	if f.Side != "setup" || f.Setup == nil || f.Setup.Kind != "skills" {
		return nil
	}
	x := f.Setup.Idle
	if x == nil || x.Unused == 0 {
		return nil
	}
	return append([]string{s.T("pl.SETUP_SKILLS.idle", s.idleArgs(x)...)}, s.idleGroups(x, true)...)
}

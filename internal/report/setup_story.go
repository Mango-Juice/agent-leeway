package report

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/agysetup"
)

// "Your setup": an item over its vendor line is a fix ranked by withSetup; every item is a row of the setup block.

// setupSrc is whose docs and which page each row's line is from.
var setupSrc = map[string][2]string{
	"claude/skills": {"Claude Code", "https://code.claude.com/docs/en/skills.md"},
	"claude/instr":  {"Claude Code", "https://code.claude.com/docs/en/memory.md"},
	"codex/instr":   {"Codex", "https://learn.chatgpt.com/docs/agent-configuration/agents-md"},
	"codex/idle":    {"Codex", "https://learn.chatgpt.com/docs/build-skills"},
	"agy/rulesize":  {"Antigravity", "https://antigravity.google/docs/rules.md"},
	"agy/rulefmt":   {"Antigravity", "https://antigravity.google/docs/rules.md"},
}

// setupAdvice is the catalogue entry of a kind that has none of its own.
var setupAdvice = map[string]string{"rulesize": "setup.instr"}

// setupRank orders the setup fixes: a skill list first, then a rule agy drops, then the rest by how far over.
func setupRank(kind string) int {
	switch kind {
	case "SETUP_SKILLS":
		return 0
	case "SETUP_RULEFMT":
		return 1
	}
	return 2
}

// setupShown are the rows this report shows: only the tools it is about (--tool), only tools with logs.
func (s *Story) setupShown() []*SetupItem {
	var out []*SetupItem
	for i := range s.M.Setup {
		if x := &s.M.Setup[i]; s.M.Tool == "" || s.M.Tool == x.Tool {
			out = append(out, x)
		}
	}
	return out
}

func (s *Story) setupFindings() []*Finding {
	var out []*Finding
	for _, x := range s.setupShown() {
		if !x.Over {
			continue
		}
		id := "setup." + x.Kind
		if a, ok := setupAdvice[x.Kind]; ok {
			id = a
		}
		f := &Finding{Side: "setup", Kind: "SETUP_" + strings.ToUpper(x.Kind), ID: "f-setup-" + x.Kind + "-" + x.Tool, AdviceID: id,
			Tools: []string{x.Tool}, Level: "measured", Tier: "A", Share: x.Share, Setup: x}
		Advise(f, s.M.Advice)
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b *Finding) int {
		return cmp.Or(setupRank(a.Kind)-setupRank(b.Kind), cmp.Compare(b.Share, a.Share))
	})
	return out
}

// withSetup is the top three: at most one setup fix, after the last firm or measured fix (a likely one can come before
// a measured one), never first while a behaviour fix exists.
func withSetup(ranked, setup []*Finding) []*Finding {
	p := 0
	for i, f := range ranked {
		if confRank[f.Level] == 3 {
			p = i + 1
		}
	}
	if p == 0 && len(ranked) > 0 {
		p = 1
	}
	merged := slices.Concat(ranked[:p], setup, ranked[p:])
	var top []*Finding
	one := false
	for _, f := range merged {
		if len(top) < 3 && (f.Side != "setup" || !one) {
			top = append(top, f)
			one = one || f.Side == "setup"
		}
	}
	return top
}

// withSetupOthers puts the setup fixes that are not on top before the first likely or check card.
func withSetupOthers(others, rest []*Finding) []*Finding {
	p := slices.IndexFunc(others, func(f *Finding) bool { return confRank[f.Level] < 3 })
	if p < 0 {
		p = len(others)
	}
	return slices.Concat(others[:p], rest, others[p:])
}

// setupKey is the message for part k of a setup fix, in the form for this item where there is one.
func (s *Story) setupKey(f *Finding, k string) string {
	x, key := f.Setup, "pl."+f.Kind+"."+k
	for _, form := range []struct {
		on  bool
		end string
	}{
		{x.agyPersonal(), ".personal"},       // your personal files: their own place and no project
		{x.Tool == "agy" && x.K == 1, ".k1"}, // one file not read: its own sentence
		{x.Tool == "codex", ".codex"},
	} {
		if _, ok := s.S[key+form.end]; form.on && ok {
			return key + form.end
		}
	}
	return key
}

func (s *Story) setupArgs(x *SetupItem) []any {
	proj := s.folder(x.Project)
	if x.agyPersonal() { // your personal rule files
		proj = "~/.gemini"
	}
	kv := []any{"n", s.setupNum(x), "k", x.K, "file", s.shownName(x.File), "proj", s.shownName(proj), "lim", KiB(x.Limit), "date", s.cmpDate(x.SeenAt), "tool", s.X.Tool(x.Tool)}
	if x.Tool == "agy" {
		kv = append(kv, "b", Thousands(x.N), "u", x.Skipped, "over", Thousands(x.OverBy()))
	}
	return kv
}

// shownName is a file or project name in setup text, with Markdown's signs escaped in the Markdown report (outside the
// table, which mq escapes).
func (s *Story) shownName(n string) string {
	n = plainName(n)
	if s.mdNames {
		n = mdName(n)
	}
	return n
}

func (s *Story) shownNames(ns []string) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = s.shownName(n)
	}
	return out
}

func (s *Story) setupNum(x *SetupItem) int {
	if x.Tool == "codex" && x.Kind == "instr" {
		return KiB(x.N)
	}
	return x.N
}

func (s *Story) setupPlain(f *Finding) Plain {
	kv := s.setupArgs(f.Setup)
	if f.Kind == "SETUP_IDLE" {
		kv = append(s.idleArgs(f.Setup.Idle), "tool", s.X.Tool(f.Setup.Tool))
	}
	src := setupSrc[f.Setup.Tool+"/"+f.Setup.Kind]
	return Plain{Action: s.T(s.setupKey(f, "action"), kv...), Hook: s.T(s.setupKey(f, "hook"), kv...),
		Why: s.T(s.setupKey(f, "why"), kv...), SrcName: s.T("su.docs", "tool", src[0]), SrcURL: src[1]}
}

// setupBig is the fix's number: "22 / 72", "236" or "32 KiB".
func (s *Story) setupBig(f *Finding) string {
	x := f.Setup
	switch {
	case x.Kind == "skills" || x.Kind == "rulefmt":
		return fmt.Sprintf("%d / %d", x.K, x.N)
	case x.Tool == "codex":
		return fmt.Sprintf("%d KiB", KiB(x.N))
	case x.Kind == "rulesize":
		return s.T("su.bytes", "b", Thousands(x.N))
	}
	return itoa(x.N)
}

// setupFact is the terminal's fact after a setup fix ("22 of 72 skills lost their description").
func (s *Story) setupFact(f *Finding) string {
	out := s.T(s.setupKey(f, "term"), s.setupArgs(f.Setup)...)
	if x := f.Setup.Idle; f.Setup.Kind == "skills" && x != nil && x.Unused > 0 {
		out += " · " + s.T("su.idle.term", s.idleArgs(x)...)
	}
	return out
}

func (s *Story) setupCardK(f *Finding) string {
	x := f.Setup
	if f.Kind == "SETUP_IDLE" {
		return s.T("su.card.idle", "tool", s.X.Tool(x.Tool))
	}
	if x.Kind == "skills" {
		return s.T("su.card.skills", s.setupArgs(x)...)
	}
	if x.Tool == "agy" {
		return s.T("su.card.agy."+x.Kind, s.setupArgs(x)...)
	}
	return s.T("su.card."+x.Tool+".instr", s.setupArgs(x)...)
}

func (s *Story) setupViz(f *Finding) string {
	x := f.Setup
	up := func(n, u int) int { return (n + u - 1) / u }
	var v string
	size, unit := 1, 1              // what one dot stands for: unit times size skills, files, lines, bytes or KiB
	past := func(over, limit int) { // the limit, then what is over it
		unit = dotUnit(limit + up(over, size))
		limit, over = up(limit, unit), up(over, size*unit)
		v = dots(over, limit+over, run{limit, "dot-off"}, run{over, "f-agent_drift"})
	}
	switch {
	case x.Kind == "skills" || x.Kind == "rulefmt":
		v, unit = countDots(x.K, x.N, "f-agent_drift")
	case x.Kind == "rulesize":
		size = 1000
		past(x.OverBy(), agysetup.Limit/size)
	case x.Tool == "codex":
		v, unit = countDots(KiB(x.Limit), KiB(x.Limit), "f-leak")
	default:
		size = 10
		past(x.N-ClaudeMDLines, ClaudeMDLines/size)
	}
	return v + `<p class="cap">` + E(s.T(s.setupKey(f, "cap"), append(s.setupArgs(x), "n", Thousands(unit*size))...)) + `</p>`
}

var tickRe = regexp.MustCompile("`([^`]+)`")

// ticks shows `x` in escaped text as code.
func ticks(escaped string) string { return tickRe.ReplaceAllString(escaped, "<code>$1</code>") }

// setupNames is "Descriptions dropped, used least first: a, b, c and 19 more."
func (s *Story) setupNames(f *Finding) string {
	ns := f.Setup.Names
	if len(ns) == 0 {
		return ""
	}
	shown := s.shownNames(ns[:min(5, len(ns))])
	key := "pl." + f.Kind + ".names"
	if len(ns) == len(shown) {
		key += "_all"
	}
	return s.T(key, "names", strings.Join(shown, ", "), "more", len(ns)-len(shown))
}

func (s *Story) setupCount(f *Finding) string {
	x := f.Setup
	kv := append(s.setupArgs(x), "date", x.SeenAt.In(time.Local).Format("2006-01-02"))
	out := s.T(s.setupKey(f, "count"), kv...)
	if x.Project == "" && !x.agyPersonal() { // your user-level file: no project
		out = strings.TrimSuffix(strings.TrimSuffix(out, " ()"), "()")
	}
	if in := filter(x.OverIn, func(n string) bool { return !isTempFolder(n) }); len(in) > 0 {
		out += " " + s.T("su.also", "list", strings.Join(s.shownNames(in), ", "))
	}
	if len(x.OverPersonal) > 0 {
		out += " " + s.T("su.also.personal", "list", strings.Join(s.shownNames(x.OverPersonal), ", "))
	}
	return out
}

func (s *Story) setupEvidence(f *Finding) string {
	if f.Kind == "SETUP_IDLE" {
		return fmt.Sprintf(`<div class="evb"><h3>%s</h3>%s<details class="more5" data-fold><summary>%s %s</summary><h3>%s</h3>%s</details></div>`,
			E(s.T("how_fix")), s.idleBody(f.Setup.Tool, f.Setup.Idle, false), iconChev, E(s.T("more")), E(s.T("all_sources")), s.sourcesHTML(f))
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<h3>%s</h3><p class="tooldo">%s</p>`, E(s.T("how_fix")), ticks(E(s.T(s.setupKey(f, "do")))))
	if f.Kind == "SETUP_RULEFMT" { // the lines to put in, to copy
		b.WriteString(s.draftBox(&Draft{Label: s.T("pl.SETUP_RULEFMT.block"), Line: ruleTop, Code: true}))
	}
	if n := s.setupNames(f); n != "" {
		fmt.Fprintf(&b, `<p class="tooldo t2">%s</p>`, E(n))
	}
	if l := s.idleFix(f); len(l) > 0 {
		fmt.Fprintf(&b, `<p class="tooldo t2">%s</p>`, E(strings.Join(l, " ")))
	}
	more := ""
	if m, ok := s.S[s.setupKey(f, "more")]; ok { // how to use what the fix only names
		more = `<p class="tooldo t2">` + ticks(E(m)) + `</p>`
	}
	fmt.Fprintf(&b, `<details class="more5" data-fold><summary>%s %s</summary>%s<dl class="facts5"><dt>%s</dt><dd>%s</dd><dt>%s</dt><dd>%s</dd></dl><h3>%s</h3>%s</details>`,
		iconChev, E(s.T("more")), more, E(s.T("su.what")), E(s.setupCount(f)), E(s.T("how_sure")), s.setupBadge(f), E(s.T("all_sources")), s.sourcesHTML(f))
	return `<div class="evb">` + b.String() + `</div>`
}

// ruleTop is the frontmatter a rule file in rules/ needs to be read.
const ruleTop = "---\ntrigger: always_on\n---"

// setupBadge is the fix's certainty: an Antigravity CLI row is counted from the files, not the logs.
func (s *Story) setupBadge(f *Finding) string {
	if f.Setup.Tool != "agy" {
		return s.badge(f.Level)
	}
	return fmt.Sprintf(`<span class="badge %s" title="%s"><i></i>%s</span>`, f.Level, E(s.X.T["sure_file_d"]), E(s.X.T["sure_"+f.Level]))
}

func (s *Story) againstLabel(x advice.Against) string {
	if x.Kind == "another_way" {
		return s.T("su.another")
	}
	return s.X.T["against"]
}

func (s *Story) setupFixMD(f *Finding) []string {
	if f.Side != "setup" {
		return nil
	}
	if f.Kind == "SETUP_IDLE" {
		return s.idleListMD(s.T("how_fix"), f.Setup.Tool, f.Setup.Idle)
	}
	r := []string{"**" + s.T("how_fix") + ":** " + s.T(s.setupKey(f, "do")), ""}
	if f.Kind == "SETUP_RULEFMT" {
		r = append(r, "```", ruleTop, "```", "")
	}
	if m, ok := s.S[s.setupKey(f, "more")]; ok {
		r = append(r, "**"+s.T("more")+":** "+m, "")
	}
	if n := s.setupNames(f); n != "" {
		r = append(r, n, "")
	}
	if l := s.idleFix(f); len(l) > 0 {
		r = append(r, mq(strings.Join(l, " ")), "")
	}
	r = append(r, s.T("su.what")+": "+s.setupCount(f), "")
	for _, x := range f.Against {
		r = append(r, "_"+s.againstLabel(x)+": "+advice.Pick(x.Note, s.Lang)+" "+link(x.Title, x.URL)+"_", "")
	}
	return r
}

package report

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/meta"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"golang.org/x/text/unicode/norm"
)

// The report as a sequence of sections: the overall rating, three fixes, what is going well, the
// whole picture and a folded look-up section. Story holds what all three surfaces (HTML, Markdown, terminal)
// show, in that order. It follows the final design's mock-ups (not in this repository).

// Status cut-offs: serious-miss sessions at most 10% good, at most 25% fair; money lost to
// habits at most 5% good, at most 15% fair (all inclusive: exactly 5% is good). Fewer than MinJudged sessions that
// could be judged (Model.Base) give no drift rating.
var (
	DriftCuts = [2]float64{0.10, 0.25}
	CostCuts  = [2]float64{0.05, 0.15}
)

// MinJudged is the fewest sessions that could be judged (Model.Base) that get a drift rating.
const MinJudged = 10

// StoryKinds are the drift kinds of the story, in order; "went against what you said" is split by where the
// instruction lived (BROKE_FILE: an instruction file; BROKE_CHAT: the conversation).
var StoryKinds = []string{"RESERVED", "FALSE_DONE", "ASKED_ONLY", "BROKE_FILE", "BROKE_CHAT", "MISTAKE", "PROMPT"}

var levelOrder = map[string]int{"good": 0, "watch": 1, "attention": 2}

// Status is the rating of each axis.
type Status struct {
	Drift, Cost, Overall string  // good | watch | attention | na
	Serious              int     // sessions of the base with a serious miss (agent drift or prompt gap)
	Share                float64 // money lost to habits / spend
	DDrift, DCost        string  // distance to the next better level and to Good; with too little to rate, the rule
	Near                 bool    // about 1 in 10 of the serious misses judged otherwise would change the drift rating
	CostFew              bool    // too little spend or too few sessions to rate cost (Cost stays "na", the amount is shown)
}

// CostFew is when cost gets no rating: under CmpMinSpend of spend or under CmpMinSessions sessions, the floors the
// cost comparison uses, so a few cents lost in a first day of logs is not called Poor.
func costFew(m *Model) bool {
	return m.TotalUSD < CmpMinSpend || (m.NSessions >= 0 && m.NSessions < CmpMinSessions)
}

// Thing is the specific thing a fix names.
type Thing struct {
	Mode   string // theme (grouped by meaning) | repeat (same words in 2+ sessions) | example
	E      *Event
	Quote  string  // theme mode: the label
	By     Speaker // whose words Quote is (example and repeat modes)
	GS, GE int     // sessions and events of the group
	Theme  *Theme
	Quotes []string // theme mode: up to 3 distinct quotes of the person that say the request (themeQuotes; may be none)
}

// Plain is a finding's plain copy.
type Plain struct {
	Action, Hook, Why     string
	Eg                    string // an example of the action in words, for a card whose steps are only a sentence
	SrcName, SrcURL, File string
	Both                  [][2]string // a finding of both tools: each tool's source (name, link) for text output
}

// NoSrc says the card names no source: its one tool has no text in the advice catalogue, so neither a reason nor a
// source from another tool's docs is shown.
func (x Plain) NoSrc() bool { return x.SrcName == "" && len(x.Both) == 0 }

// SrcMD is the source as Markdown links: one link, or one per tool for a finding of both tools ("" without one).
func (x Plain) SrcMD(label string) string {
	if x.NoSrc() {
		return ""
	}
	if len(x.Both) == 0 {
		return "[" + label + "](" + x.SrcURL + ")"
	}
	var l []string
	for _, b := range x.Both {
		l = append(l, "["+b[0]+"]("+b[1]+")")
	}
	return strings.Join(l, " · ")
}

// SrcText is the source for the terminal: the link, or "<label>: <link> · <link>" for a finding of both tools ("" without
// one).
func (x Plain) SrcText() string {
	if x.NoSrc() {
		return ""
	}
	if len(x.Both) == 0 {
		return x.SrcURL
	}
	var l []string
	for _, b := range x.Both {
		l = append(l, b[1])
	}
	return x.SrcName + ": " + strings.Join(l, " · ")
}

// GoodStat is one measured statement of what is going well.
type GoodStat struct {
	Key, Value, Text, Caption string
	On, All                   int
}

// Story is the report content in section order.
type Story struct {
	mdNames             bool // while the Markdown is made: names in setup text are escaped for it (shownName)
	M                   *Model
	Lang                string
	S                   map[string]string
	X                   Text
	Findings, Leftovers []*Finding // drift findings, one per story kind
	Leak                []*Finding
	St                  Status
	Top                 []*Finding // the fixes, at most 3
	Good                []GoodStat
	Setup               []*Finding // setup items over their vendor line
	Idle                []*Finding // unused-skill cards: Other things worth fixing only
	// Compare is the comparison as shown: the model's, without its cost part when the period is too small to rate
	Compare *Compare
}

// T is a story message with {name} placeholders filled.
func (s *Story) T(key string, kv ...any) string {
	m := map[string]any{"docs": docsURL()}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	if n := m["n"]; n == 1 || n == "1" { // a singular form, where the language has one ("<key>.one")
		if _, ok := s.S[key+".one"]; ok {
			key += ".one"
		}
	}
	v, ok := s.S[key]
	if !ok {
		v = messages.Story["en"][key]
	}
	return Number(s.Lang, py.Format(v, m))
}

func docsURL() string { return meta.RepoURL() + "/blob/main/docs/validation.md" }

// wrongURL opens the "Wrong diagnosis" issue form with the version filled in: nothing else from the report (no
// session text, amount or path) goes into the link, and nothing is sent until the reader clicks it and submits.
func wrongURL() string {
	return meta.RepoURL() + "/issues/new?template=wrong-diagnosis.yml&version=" + url.QueryEscape(meta.Version)
}

func storyKind(e *Event) string {
	if e.Kind == "BROKE_SAID" {
		if e.InstrInFile() {
			return "BROKE_FILE"
		}
		return "BROKE_CHAT"
	}
	return e.Kind
}

// NewStory builds the story of a model.
func NewStory(m *Model) *Story {
	s := &Story{M: m, Lang: m.Lang, S: messages.Story[m.Lang], X: NewText(m.Lang)}
	if s.S == nil {
		s.S = messages.Story["en"]
		s.Lang = "en"
	}
	for _, k := range StoryKinds {
		var evs []*Event
		for _, r := range m.Records {
			for _, e := range r.Events {
				if e.Kind != "" && storyKind(e) == k {
					evs = append(evs, e)
				}
			}
		}
		if len(evs) == 0 {
			continue
		}
		f := newDrift(k, evs, m.Base)
		f.ID = "f-drift-" + strings.ToLower(strings.ReplaceAll(k, "_", "-"))
		switch {
		case (f.Sessions >= 2 && (f.Maj > 0 || f.NEvents >= 3)) || k == "RESERVED" || k == "FALSE_DONE":
			f.Tier = "A"
		case f.NEvents >= 2 || f.Maj > 0:
			f.Tier = "B"
		}
		f.Level, f.Notes = Confidence(f)
		if th := s.Thing(f); k == "BROKE_CHAT" && th != nil && th.Mode == "theme" {
			f.InFile = th.Theme.InFile
		}
		Advise(f, m.Advice)
		if f.Tier != "" {
			s.Findings = append(s.Findings, f)
		} else {
			s.Leftovers = append(s.Leftovers, f)
		}
	}
	for _, f := range m.Leak {
		g := *f
		g.ID = "f-" + f.ID
		s.Leak = append(s.Leak, &g)
	}
	s.St = s.status()
	s.Compare = m.Compare
	if c := m.Compare; s.St.CostFew && c != nil && (c.Cost != nil || c.CostWhy == "cmp_first") {
		// no cost rating, so no cost comparison either (the saved records and the baseline rule are unchanged); and
		// no "the next report compares with this one", since a period this small is never a baseline
		cc := *c
		cc.Cost, cc.CostWhy, cc.CostArgs = nil, "cmp_why_cost_unrated", nil
		s.Compare = &cc
	}
	s.Setup = s.setupFindings()
	s.Idle = s.idleFindings()
	s.Top = s.firstThree()
	s.Good = s.goingWell()
	return s
}

func level(x float64, cuts [2]float64) string {
	switch {
	case x <= cuts[0]:
		return "good"
	case x <= cuts[1]:
		return "watch"
	}
	return "attention"
}

// nearCut says that the drift rating is another one when about 1 in 10 of the serious misses (at least 1) are judged
// otherwise, in either direction.
func nearCut(serious, base int) bool {
	k := max(int(math.Round(float64(serious)/10)), 1)
	at := func(n int) string { return level(float64(n)/float64(base), DriftCuts) }
	return at(max(serious-k, 0)) != at(serious) || at(min(serious+k, base)) != at(serious)
}

func (s *Story) status() Status {
	m := s.M
	st := Status{Drift: "na", Cost: "na", Overall: "na"}
	st.Serious = m.Serious
	if m.TotalUSD > 0 {
		st.Share = m.LeakUSD / m.TotalUSD
	}
	if m.Base < MinJudged {
		st.DDrift = s.T("drift_few_rule", "k", MinJudged)
	} else {
		st.Drift = level(float64(st.Serious)/float64(m.Base), DriftCuts)
		st.Near = nearCut(st.Serious, m.Base)
		fewer := func(cut float64) int { return st.Serious - int(math.Floor(cut*float64(m.Base))) }
		st.DDrift = s.T(distKey(st.Drift, "drift"), "f", fewer(DriftCuts[1]), "k", fewer(DriftCuts[0]))
	}
	if m.HasLeak && m.TotalUSD > 0 && costFew(m) {
		st.CostFew = true
		st.DCost = s.T("cost_few_rule", "usd", fmt.Sprintf("$%g", CmpMinSpend), "k", CmpMinSessions, "n", max(m.NSessions, 0))
	} else if m.HasLeak && m.TotalUSD > 0 {
		st.Cost = level(st.Share, CostCuts)
		less := func(cut float64) string { // dollars not lost are not spent either: (leak - x) / (total - x) = cut
			gap := (m.LeakUSD - cut*m.TotalUSD) / (1 - cut)
			if gap < 10 { // "$3 less" read wrong when only $2.58 was lost; up to the cent, so that it is enough
				return Money(math.Max(math.Ceil(gap*100-1e-6), 1) / 100)
			}
			return "$" + Thousands(int(math.Ceil(gap)))
		}
		st.DCost = s.T(distKey(st.Cost, "cost"), "fair", less(CostCuts[1]), "usd", less(CostCuts[0]))
	}
	for _, l := range []string{st.Drift, st.Cost} {
		if l != "na" && (st.Overall == "na" || levelOrder[l] > levelOrder[st.Overall]) {
			st.Overall = l
		}
	}
	return st
}

// distKey is the message for the distance to a better rating of an axis ("drift" or "cost").
func distKey(lv, axis string) string {
	switch lv {
	case "good":
		return "d_best"
	case "watch":
		return "d_good_" + axis
	}
	return "d_fair_" + axis
}

var confRank = map[string]int{"firm": 3, "measured": 3, "likely": 2, "check": 1}

// firstThree picks the fixes: drift findings other than agent mistakes (a symptom with generic advice) and ranked
// leak habits, each list by confidence then share; the axis with the worse rating starts, then they alternate.
func (s *Story) firstThree() []*Finding {
	var d, l []*Finding
	for _, f := range s.Findings {
		if f.Kind != "MISTAKE" {
			d = append(d, f)
		}
	}
	for _, f := range s.Leak {
		if f.Tier != "" {
			l = append(l, f)
		}
	}
	by := func(xs []*Finding) {
		sort.SliceStable(xs, func(i, j int) bool {
			if a, b := confRank[xs[i].Level], confRank[xs[j].Level]; a != b {
				return a > b
			}
			return xs[i].Share > xs[j].Share
		})
	}
	by(d)
	by(l)
	a, b := d, l
	if s.St.Cost != "na" && s.St.Drift != "na" && levelOrder[s.St.Cost] > levelOrder[s.St.Drift] {
		a, b = l, d
	}
	var out []*Finding
	for len(a) > 0 || len(b) > 0 {
		for _, q := range []*[]*Finding{&a, &b} {
			if len(*q) > 0 {
				out = append(out, (*q)[0])
				*q = (*q)[1:]
			}
		}
	}
	if len(s.Setup) > 0 {
		return withSetup(out, s.Setup)
	}
	return out[:min(3, len(out))]
}

// Others are the findings that are not fixes: the drift findings by sessions, the leak habits by dollars, then setup.
func (s *Story) Others() []*Finding {
	in := map[*Finding]bool{}
	for _, f := range s.Top {
		in[f] = true
	}
	var out, lk []*Finding
	for _, f := range append(append([]*Finding{}, s.Findings...), s.Leftovers...) {
		if !in[f] {
			out = append(out, f)
		}
	}
	sortBy(out, func(f *Finding) float64 { return float64(f.Sessions) })
	sortBy(out, func(f *Finding) float64 { return float64(f.InBase) }) // stable: ties by all their sessions
	for _, f := range s.Leak {
		if f.Tier != "" && !in[f] {
			lk = append(lk, f)
		}
	}
	sortBy(lk, func(f *Finding) float64 { return f.USD })
	return append(withSetupOthers(append(out, lk...), s.Setup, s.Top), s.Idle...)
}

// Key is the copy key of a finding: its kind or habit.
func Key(f *Finding) string {
	if f.Side == "leak" {
		return f.Habit
	}
	return f.Kind
}

var fileOf = map[string]string{"claude": "CLAUDE.md", "codex": "AGENTS.md", "agy": "GEMINI.md"}

var srcs = map[string][2]string{
	"memory":  {"Claude Code docs", "https://code.claude.com/docs/en/memory.md"},
	"caching": {"Claude Code docs", "https://code.claude.com/docs/en/prompt-caching.md"},
	"perm":    {"Claude Code docs", "https://code.claude.com/docs/en/permissions.md"},
	"best":    {"Claude Code docs", "https://code.claude.com/docs/en/best-practices.md"},
	"plan":    {"Claude Code docs", "https://code.claude.com/docs/en/permission-modes.md"},
	"costs":   {"Claude Code docs", "https://code.claude.com/docs/en/costs.md"},
	"rot":     {"Chroma study", "https://www.trychroma.com/research/context-rot"},
}

func (s *Story) join(xs []string, en, ko string) string {
	if s.Lang == "ko" {
		return strings.Join(xs, ko)
	}
	return strings.Join(xs, en)
}

// Plain is the plain copy of a finding: the action follows from the specific thing.
func (s *Story) Plain(f *Finding) Plain {
	if f.Side == "setup" {
		return s.setupPlain(f)
	}
	k := Key(f)
	th := s.Thing(f)
	if k == "BROKE_CHAT" {
		switch {
		case f.InFile:
			k = "BROKE_FILE" // the themed thing already lived in an instruction file: make it checkable
		case th != nil && th.Mode == "theme" && s.Draft(f, th) != nil:
			k = "BROKE_CHAT_TH" // "this rule": the card shows it
		case th == nil || th.Mode == "example":
			k = "BROKE_CHAT_EX" // nothing repeats across sessions: the data does not support "write it down"
		}
	}
	var files, tools []string
	for _, t := range f.Tools {
		if fn, ok := fileOf[t]; ok {
			files = append(files, fn)
		}
		tools = append(tools, s.X.Tool(t))
	}
	fn := s.join(files, " or ", "나 ")
	if fn == "" {
		fn = "CLAUDE.md"
	}
	n := ""
	if f.Count > 0 {
		n = Thousands(f.Count)
	}
	sv, t1 := f.Sessions, "claude"
	if len(f.Tools) > 0 {
		t1 = f.Tools[0]
	}
	if th != nil && th.Mode == "theme" {
		t1 = th.Theme.Tool // sv stays the finding's sessions: the size sentence is about the finding
	}
	kv := []any{"s", sv, "e", f.NEvents, "usd", Money(f.USD), "n", n, "file", fn, "tools", s.join(tools, " and ", "와 "),
		"file1", fileOf[t1], "tool1", s.X.Tool(t1), "limits", s.cacheLimits(f.Tools)}
	src := s.S["pl."+k+".src"]
	x := Plain{Action: s.T("pl."+k+".action", kv...), Why: s.T("pl."+k+".why", kv...), File: fn}
	x.Eg = s.S["pl."+k+".eg"]
	if f.Side == "drift" {
		x.Hook = s.SizeLine(f)
	} else {
		x.Hook = s.T("pl."+k+".hook", kv...)
	}
	if v, ok := srcs[src]; ok {
		x.SrcName, x.SrcURL = s.docsName(v[0]), v[1]
	} else {
		x.SrcName, x.SrcURL = s.T("src_ours"), docsURL()
	}
	switch {
	case len(f.Tools) == 1 && (f.Tools[0] == "codex" || f.Tools[0] == "agy"):
		// a Codex or Antigravity CLI finding: the why line comes from that tool's sources in the advice catalogue
		// (the ones the detail panel lists), never from the Claude Code docs; so does the action
		// where the shared one names a step the tool does not have
		t := f.Tools[0]
		for _, p := range []struct {
			part string
			dst  *string
		}{{"why", &x.Why}, {"action", &x.Action}} {
			if _, ok := s.S["pl."+k+"."+p.part+"."+t]; ok {
				*p.dst = s.T("pl."+k+"."+p.part+"."+t, kv...)
			}
		}
		x.SrcName, x.SrcURL = s.toolSource(f, k, t, toolSrcs[t])
		if x.NoSrc() {
			x.Why = "" // the catalogue has no text for this tool: no reason taken from another tool's docs
		}
	case len(f.Tools) > 1 && src != "ours":
		// both tools contributed: a neutral label ("Official docs" only when both tools' advice rests on official
		// docs); the detail panel lists each tool's sources
		x.SrcName = s.T("src_both")
		for _, a := range f.Advice {
			if a.A.Basis != "official" {
				x.SrcName = s.T("src_mixed")
			}
		}
		x.Both = nil
		for _, t := range f.Tools {
			switch t {
			case "claude":
				x.Both = append(x.Both, [2]string{s.docsName(srcs[src][0]), srcs[src][1]})
			case "codex", "agy":
				// a tool without catalogue text names no source, nor does one whose only ground is our rule of thumb: the
				// why line above is from the other tool's docs
				if n, u := s.toolSource(f, k, t, toolSrcs[t]); n != "" && toolSrcs[t][k] != "ours" {
					x.Both = append(x.Both, [2]string{n, u})
				}
			}
		}
		if len(x.Both) == 1 {
			x.SrcName = x.Both[0][0]
		}
		if len(x.Both) > 0 {
			x.SrcURL = x.Both[0][1] // the one link of the HTML card: the first tool's own page, not Claude Code's for a card without it
		}
	}
	if f.ruleMostlyKept() { // writing it down again is not the step
		var ts []string
		for _, t := range f.RuleKept {
			ts = append(ts, s.X.Tool(t))
		}
		x.Action, x.Why = s.T("pl.let_repeat.action.kept"), s.T("pl.let_repeat.why.kept", "tools", s.join(ts, " and ", "와 "), "n", len(ts))
	}
	if f.Side == "leak" {
		auto := ""          // after the sentence on one session: that one says "of it"
		if s.automated(f) { // the step is the person's: automated runs do not take it
			key := "auto_part"
			if s.allAutomated(f) { // nothing of it is the person's: the step is the automation's
				key = "auto_all"
				x.Action = s.T("pl.automation.action")
			}
			auto = " " + s.T(key, "usd", s.money(f.AutoUSD, estimated(f)))
		}
		if top, where := s.leakTop(f); f.USD > 0 && (top/f.USD >= 0.999 || top/f.USD >= 0.9 && Money(top) == Money(f.USD)) {
			x.Hook += " " + s.T("one_sess_all", "where", where) // the whole amount in one session: not said twice
		} else if f.USD > 0 && top/f.USD > 0.5 {
			x.Hook += " " + s.T("one_sess_most", "where", where, "top", s.money(top, estimated(f)))
		} else if f.USD > 0 && top/f.USD >= 0.3 {
			x.Hook += " " + s.T("one_sess", "where", where, "top", s.money(top, estimated(f)))
		}
		x.Hook += auto
	}
	return x
}

// newSession are the habits whose step is to start a new session or compact yourself.
var newSession = map[string]bool{"long_break": true, "screenshots": true}

// cacheLimits is how long each tool keeps the prompt cache, as the advice catalogue's sources give it (nothing for a
// tool whose docs give no time).
func (s *Story) cacheLimits(tools []string) string {
	var xs []string
	for _, t := range tools {
		if _, ok := s.S["brk."+t]; ok {
			xs = append(xs, s.T("brk."+t))
		}
	}
	return s.join(xs, ", ", ", ")
}

// codexSrc names, per plain key, the Codex source the Codex why line rests on (a part of its title in the advice
// catalogue); "ours" is our own measurement or rule of thumb.
var codexSrc = map[string]string{
	"ASKED_ONLY": "Prompting", "BROKE_CHAT": "AGENTS.md", "BROKE_CHAT_TH": "AGENTS.md",
	"BROKE_FILE": "Hooks", "PROMPT": "Best practices", "BROKE_CHAT_EX": "ours", "FALSE_DONE": "Prompting",
	"MISTAKE": "Prompting", "RESERVED": "Rules", "automation": "Prompt caching", "long_break": "Prompt caching",
	"mid_switch": "ours", "big_output": "Context Rot", "let_repeat": "ours", "no_map": "Pricing", "screenshots": "Conversation state",
}

// agySrc names, per plain key, the Antigravity CLI source behind its why line (as codexSrc). mid_switch has none:
// the Antigravity docs say nothing about a model switch and the cache, and the catalogue has no agy text for it.
var agySrc = map[string]string{
	"ASKED_ONLY": "execution mode", "BROKE_CHAT": "Prompting", "BROKE_CHAT_TH": "Prompting",
	"BROKE_FILE": "Verification", "PROMPT": "Prompting", "BROKE_CHAT_EX": "ours", "FALSE_DONE": "Prompting",
	"MISTAKE": "Prompting", "RESERVED": "Agent permissions", "automation": "Headless", "long_break": "Context windows",
	"big_output": "Context windows", "let_repeat": "ours", "no_map": "Context windows", "screenshots": "Compact command",
}

// toolSrcs are the per-tool maps of the source behind a why line.
var toolSrcs = map[string]map[string]string{"codex": codexSrc, "agy": agySrc}

// toolSource is the short name and link of the tool's source named in want, behind a Codex or Antigravity CLI why
// line: "Codex docs", "OpenAI docs", "Antigravity docs", "Gemini API docs", a study's name, or "Leeway
// measurement" only where want says the why line is our own measurement or rule of thumb; nothing ("", "") when the
// catalogue has no text for the tool on this card, or the text lists no source.
func (s *Story) toolSource(f *Finding, k, tool string, wants map[string]string) (string, string) {
	want := wants[k]
	var srcs []advice.Source
	found := false
	for _, a := range f.Advice {
		if a.Tool == tool {
			srcs, found = a.A.Sources, true
		}
	}
	if !found {
		return "", ""
	}
	if want != "ours" {
		for _, x := range srcs {
			if strings.Contains(x.Title, want) {
				return s.shortSource(x.Title), x.URL
			}
		}
		if len(srcs) > 0 {
			return s.shortSource(srcs[0].Title), srcs[0].URL
		}
		return "", ""
	}
	return s.T("src_ours"), docsURL()
}

// shortSource is "Codex docs" for "Codex docs: Prompting", the study's name for a study, and "Leeway measurement"
// for our own.
func (s *Story) shortSource(title string) string {
	if strings.HasPrefix(title, "Leeway") {
		return s.T("src_ours")
	}
	head, tail, ok := strings.Cut(title, ": ")
	if !ok {
		return title
	}
	if strings.HasSuffix(head, "docs") {
		return s.docsName(head)
	}
	return tail
}

// docsName is a vendor's docs named in the reader's language ("Claude Code docs", "Claude Code 문서": su.docs, as
// the setup fixes name theirs); any other source name is kept.
func (s *Story) docsName(name string) string {
	if vendor, ok := strings.CutSuffix(name, " docs"); ok {
		return s.T("su.docs", "tool", vendor)
	}
	return name
}

// leakTop is the habit's dollars in its single most expensive session, and which one: the day it was first used in the
// period and its folder, which a person can look up (an id is not).
func (s *Story) leakTop(f *Finding) (float64, string) {
	if s.M.LeakR == nil {
		return 0, ""
	}
	var causes []string
	for _, h := range leak.Habits {
		if h.Key == f.Habit {
			causes = h.Causes
		}
	}
	top, where := 0.0, ""
	for _, ss := range s.M.LeakR.Sessions {
		v := 0.0
		for _, c := range causes {
			v += ss.ByCause[c]
		}
		if v > top {
			var at []string
			if ss.First > 0 {
				at = append(at, s.cmpDate(time.Unix(0, ss.First)))
			}
			if ss.Project != "" {
				at = append(at, s.shownName(s.folder(ss.Project)))
			}
			if len(at) == 0 { // no time and no folder in the log
				at = append(at, py.Tail(ss.Key, 12))
			}
			top, where = v, strings.Join(at, ", ")
		}
	}
	return top, where
}

// folder is a session's project name as shown; a folder made for one task or chat is not named.
func (s *Story) folder(name string) string {
	if isTempFolder(name) {
		return s.T("temp_folder")
	}
	return name
}

// disp is the words that name the thing for one event, and whose they are: the instruction (a rule or an earlier
// request), the missing line, or the quote.
func disp(f *Finding, e *Event) (string, Speaker) {
	switch Key(f) {
	case "BROKE_FILE", "BROKE_CHAT":
		return e.InstrQuote, e.InstrBy()
	case "PROMPT":
		if e.Fix != "" {
			return e.Fix, ByJudge
		}
	}
	return e.Quote, e.QuoteBy
}

// saidBy is the label over a quote from a session of tool: yours, which may say the person said it, unless it is the
// agent's, a rule of the tool's instruction file, or cannot be told.
func (s *Story) saidBy(by Speaker, tool, yours string) string {
	switch by {
	case ByFile:
		return s.T("rule_in", "file", fileOf[tool])
	case ByAgent:
		return s.T("agent_reply")
	case ByUnknown:
		return s.T("quote_unsure")
	}
	return yours
}

// egLead introduces a fix's one quote on a line of text: "For example:" or "In at least 2 sessions:", with whose it is when it
// is not the person's.
func (s *Story) egLead(f *Finding, th *Thing) string {
	lead := s.T("eg")
	if th.Mode == "repeat" {
		lead = s.T("rep_short", "gs", th.GS)
	}
	by := s.saidBy(th.By, th.E.Rec.Tool, "")
	switch {
	case th.By == ByJudge: // the judge's words for what the request left out: the label says already that it is an example
		by = s.T("th_lab.PROMPT")
		if th.Mode != "repeat" {
			return by + ":"
		}
	case th.By == ByFile && Key(f) == "BROKE_FILE": // the card is about a rule already
		by = ""
	}
	if by == "" {
		return lead
	}
	return lead + " " + by + ":"
}

// GroupKey normalises words for the deterministic grouping: NFKC, lower case, letters and digits only.
func GroupKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(norm.NFKC.String(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var linkRe = regexp.MustCompile(`https?://`)

func quotable(q string) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(q))
	return n >= 4 && n <= 220 && !linkRe.MatchString(q)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func thingScore(e *Event) int {
	return 2*b2i(e.Size == "major") + b2i(e.InstrQuote != "") + b2i(e.Resolution == "unresolved") + b2i(e.Fix != "") + b2i(Wordy(e.Quote))
}

// best is the example of a finding: the highest score, one that is not the person's only when nothing else can be quoted.
func best(evs []*Event, f *Finding) *Event {
	var b *Event
	var bBy Speaker
	last := func(by Speaker) bool { return by.notYours() || (by == ByFile && !quoteKinds[Key(f)]) }
	for _, e := range evs {
		q, by := disp(f, e)
		if !quotable(q) || by == ByJudge && aboutSecrets(q) {
			continue
		}
		better := b == nil || thingScore(e) > thingScore(b)
		if b != nil && last(by) != last(bBy) {
			better = last(bBy)
		}
		if better {
			b, bBy = e, by
		}
	}
	return b
}

var quoteKinds = map[string]bool{"BROKE_FILE": true, "BROKE_CHAT": true, "PROMPT": true}

// Thing names the specific thing of a drift finding. A theme from the grouping step that spans two or
// more of the finding's sessions comes first; then the same normalised words in two or more sessions; otherwise
// one example, chosen by score.
func (s *Story) Thing(f *Finding) *Thing {
	if f.Side != "drift" {
		return nil
	}
	in := map[*Event]bool{}
	for _, e := range f.Events {
		in[e] = true
	}
	// 1. themes whose kept events overlap the finding's events in 2+ sessions. The fix shows the one covering
	// the most of the finding's sessions (ties: more events, then label order).
	// GS and GE count inside the finding, rated sessions or not.
	type ref struct {
		th   *Theme
		s, e int
		evs  []*Event
	}
	var refs []ref
	for _, th := range s.M.Themes {
		var evs []*Event
		ss := map[string]bool{}
		for _, e := range th.Events {
			if in[e] {
				evs = append(evs, e)
				ss[e.Rec.Key] = true
			}
		}
		if len(ss) >= 2 && (th.InFile || !aboutSecrets(th.Label+"\n"+th.DraftRule)) { // "write it down" is no advice for a secret
			refs = append(refs, ref{th, len(ss), len(evs), evs})
		}
	}
	sort.SliceStable(refs, func(a, b int) bool {
		if refs[a].s != refs[b].s {
			return refs[a].s > refs[b].s
		}
		if refs[a].e != refs[b].e {
			return refs[a].e > refs[b].e
		}
		return refs[a].th.Label < refs[b].th.Label
	})
	k := Key(f)
	if len(refs) > 0 {
		b := refs[0]
		return &Thing{Mode: "theme", E: b.evs[0], Quote: b.th.Label, GS: b.s, GE: b.e, Theme: b.th, Quotes: themeQuotes(b.th.Label, b.evs, 3)}
	}
	groups := map[string][]*Event{}
	var order []string
	if quoteKinds[k] {
		for _, e := range f.Events {
			q, by := disp(f, e)
			g := GroupKey(q)
			if g == "" || by.notYours() || by != ByFile && aboutSecrets(q) { // "you had to say this again" is about the person's words, and is no advice for a secret
				continue
			}
			if _, ok := groups[g]; !ok {
				order = append(order, g)
			}
			groups[g] = append(groups[g], e)
		}
	}
	var rep []*Event
	rs := 0
	for _, g := range order {
		ss := map[string]bool{}
		for _, e := range groups[g] {
			ss[e.Rec.Key] = true
		}
		if len(ss) >= 2 && (len(ss) > rs || (len(ss) == rs && len(groups[g]) > len(rep))) {
			rep, rs = groups[g], len(ss)
		}
	}
	if rep != nil {
		e := rep[0]
		for _, x := range rep {
			if thingScore(x) > thingScore(e) {
				e = x
			}
		}
		q, by := disp(f, e)
		return &Thing{Mode: "repeat", E: e, Quote: q, By: by, GS: rs, GE: len(rep)}
	}
	e := best(f.Events, f)
	if e == nil {
		return nil
	}
	q, by := disp(f, e)
	return &Thing{Mode: "example", E: e, Quote: q, By: by, GS: 1, GE: 1}
}

// ThingText is the label above the quote and the context sentence of a fix section.
func (s *Story) ThingText(f *Finding, th *Thing) (string, string) {
	k := Key(f)
	kk := k
	if !quoteKinds[k] {
		kk = "other"
	}
	fn := fileOf[th.E.Rec.Tool]
	yours := ""
	if kk != "other" {
		yours = s.T("th_lab."+kk, "file", fn)
	}
	if kk == "other" || k == "PROMPT" && th.By == ByUser { // the event's quote, not a rule or the judge's words
		yours = s.saidWhen(th.E)
	}
	lab := s.saidBy(th.By, th.E.Rec.Tool, yours)
	switch th.Mode {
	case "theme":
		return th.Theme.Label, s.SizeLine(f)
	case "repeat":
		return lab, s.SizeLine(f) + " " + s.T("th_rep."+kk, "gs", th.GS, "ge", th.GE)
	}
	return lab, s.SizeLine(f)
}

// SizeLine is the size of a drift finding in plain words: "In 12 of 50 sessions it went against something you
// had already said." In theme mode it comes before the theme, so the order of the fixes (by finding) is visible.
func (s *Story) SizeLine(f *Finding) string {
	k := "sz." + Key(f)
	if _, ok := s.S[k]; !ok {
		k = "sz.other"
	}
	if f.InBase == 0 {
		return s.T("sz_unrated", "n", f.Unrated())
	}
	small := ""
	big := map[string]bool{}
	for _, e := range f.Events {
		if e.Size == "major" && e.Rec.InBase() {
			big[e.Rec.Key] = true
		}
	}
	switch k := len(big); { // the rating counts the serious ones only: not the same sessions
	case k == 0:
		small = s.T("sz_small_all")
	case k < f.InBase:
		small = s.T("sz_small", "k", k)
	}
	return s.T(k, "s", f.InBase, "j", s.M.Base, "small", small)
}

// share is the size of a drift finding in a few words, by the message key ("5 of 27"). The sessions outside the base
// are named in the details only (sizeLine), unless there are no others.
func (s *Story) share(f *Finding, key string) string {
	if f.InBase == 0 {
		return s.T("unit_unrated", "n", f.Unrated())
	}
	return s.T(key, "n", f.InBase, "j", s.M.Base)
}

// ratePct is a rated share as a percent, with more decimals where it would read as a cut-off it is not at.
func ratePct(x float64, cuts [2]float64) string {
	if x == 0 {
		return "0%"
	}
	for _, c := range cuts {
		if x == c || Pct(x) != Pct(c) {
			continue
		}
		if fmt1(x*100) != fmt1(c*100) {
			return fmt1(x*100) + "%"
		}
		return fmt.Sprintf("%.2f%%", x*100)
	}
	return Pct(x)
}

// driftFact is the "did what you asked" fact: the serious misses out of the sessions that could be judged.
func (s *Story) driftFact() string {
	m := s.M
	if m.Base == 0 {
		return s.T("f_drift_none")
	}
	pct := ""
	if s.St.Drift != "na" {
		pct = map[bool]string{true: "(", false: " ("}[s.Lang == "ko"] + ratePct(float64(s.St.Serious)/float64(m.Base), DriftCuts) + ")"
	}
	return s.T("f_drift", "n", s.St.Serious, "j", m.Base, "pct", pct)
}

// driftBasis says which sessions the drift rating rests on.
func (s *Story) driftBasis() string {
	switch m := s.M; {
	case m.InWindow > m.J:
		return s.T("f_drift_basis_of", "all", m.InWindow, "n", m.J, "j", m.Base)
	case m.Base > 0:
		return s.T("f_drift_basis", "n", m.J, "j", m.Base)
	}
	return ""
}

// driftLines are what the drift rating rests on: which sessions, how far a better rating is, and whether it is close to
// the line.
func (s *Story) driftLines() []string {
	var out []string
	if b := s.driftBasis(); b != "" {
		out = append(out, b)
	}
	out = append(out, s.St.DDrift)
	if s.St.Near {
		out = append(out, s.T("d_near"))
	}
	return out
}

// WithinLine introduces the theme inside its finding: "The same request, in 2 sessions:".
func (s *Story) WithinLine(f *Finding, th *Thing) string {
	key, x := "th_within", ""
	if Key(f) == "BROKE_FILE" { // every session of it broke a rule
		key = "th_within_rule"
	}
	if f.InBase > 0 && th.GS > f.InBase { // more than the finding's own number, which leaves these out
		x = s.T("th_unrated")
	}
	return s.T(key, "gs", th.GS, "x", x)
}

// Draft is a ready line from the theme's rule, the judge's suggested sentence or the user's repeated words, for
// something that came up in two or more sessions. A rule that is already in an instruction file never gets one.
type Draft struct {
	Line, Label string
	Code        bool // lines of a file, shown in a fixed-width font (the rule file's top lines)
}

// Draft is the copyable line of a fix, or nil: what came up in one session only is an example, not a standing rule,
// and a line about secret files, or with a masked value in it, is never offered.
func (s *Story) Draft(f *Finding, th *Thing) *Draft {
	k := Key(f)
	if th == nil {
		return nil
	}
	var d *Draft
	switch {
	case th.Mode == "theme" && !th.Theme.InFile: // never ask to write down a rule that is already in a file
		d = &Draft{Line: th.Theme.DraftRule, Label: s.T("draft_theme", "file", fileOf[th.Theme.Tool])}
	case th.Mode == "repeat" && (k == "PROMPT" || k == "BROKE_CHAT" && th.E.Fix != "" && !aboutSecrets(th.E.Fix)):
		d = &Draft{Line: th.E.Fix, Label: s.T("draft_prompt", "file", s.Plain(f).File)}
	case th.Mode == "repeat" && k == "BROKE_CHAT":
		d = &Draft{Line: strings.TrimPrefix(th.Quote, "…"), Label: s.T("draft_chat", "file", s.Plain(f).File)}
	}
	if d == nil || d.Line == "" || aboutSecrets(d.Line) || strings.Contains(d.Line, "[masked ") {
		return nil
	}
	return d
}

// BigNum is the fix section's number: sessions hit, or dollars.
func (s *Story) BigNum(f *Finding) string {
	if f.Side == "setup" {
		return s.setupBig(f)
	}
	if f.Side == "leak" {
		return s.money(f.USD, estimated(f))
	}
	if f.InBase == 0 {
		return itoa(f.Sessions)
	}
	return fmt.Sprintf("%d / %d", f.InBase, s.M.Base) // theme mode too: the finding's size comes first
}

// goingWell is only measured, true statements; empty means the section is left out.
func (s *Story) goingWell() []GoodStat {
	m := s.M
	var out []GoodStat
	asked, minor := countVerdict(m, "as_intended"), countVerdict(m, "minor_drift")
	if ok := asked + minor; m.Base >= MinJudged && float64(ok)/float64(m.Base) >= 0.6 {
		out = append(out, GoodStat{Key: "ok", Value: fmt.Sprintf("%d / %d", ok, m.Base), Text: s.T("g_ok"), Caption: s.T("g_ok_cap", "a", asked, "b", minor), On: ok, All: m.Base})
	}
	known, fixed, you := 0, 0, 0
	for _, r := range m.Records {
		for _, e := range r.Events {
			switch e.Resolution {
			case "resolved", "user_took_over":
				fixed++
				known++
				if e.Resolution == "user_took_over" || e.fixedByYou() {
					you++
				}
			case "unresolved":
				known++
			}
		}
	}
	yours := ""
	if you > 0 {
		yours = s.T("g_fixed_you", "k", you)
	}
	if known >= 3 && float64(fixed)/float64(known) >= 0.5 {
		out = append(out, GoodStat{Key: "fixed", Value: fmt.Sprintf("%d / %d", fixed, known), Text: s.T("g_fixed", "you", yours), Caption: s.T("g_fixed_cap", "m", known), On: fixed, All: known})
	}
	return out
}

// ---------------------------------------------------------------- evidence selection

var wordyBad = regexp.MustCompile(`https?://|\.(md|pdf|py|go|js|ts|json)\b|#page=`)

// Wordy says whether a quote reads as natural language: 8 to 160 characters, at least 60% letters, not a link,
// path or file name.
func Wordy(q string) bool {
	q = strings.TrimSpace(q)
	n := utf8.RuneCountInString(q)
	if n < 8 || n > 160 || wordyBad.MatchString(q) {
		return false
	}
	for _, p := range []string{"[", "/", "`", "http"} {
		if strings.HasPrefix(q, p) {
			return false
		}
	}
	letters, all := 0, 0
	for _, r := range q {
		if r == ' ' {
			continue
		}
		all++
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return all > 0 && float64(letters)/float64(all) >= 0.6
}

// PickEvents chooses up to k cases that illustrate a finding: one per session, readable quotes only, bigger misses
// and ones that quote the instruction first.
func PickEvents(f *Finding, k int) []*Event {
	score := func(e *Event) int {
		overlap := 0
		if e.InstrQuote != "" {
			ti := tokens(e.InstrQuote)
			for t := range tokens(e.Quote) {
				if ti[t] {
					overlap = 1
				}
			}
		}
		known := e.Resolution == "resolved" || e.Resolution == "unresolved" || e.Resolution == "user_took_over"
		return 2*b2i(e.Size == "major") + b2i(e.InstrQuote != "") + overlap + b2i(known)
	}
	evs := append([]*Event(nil), f.Events...)
	sort.SliceStable(evs, func(i, j int) bool { return score(evs[i]) > score(evs[j]) })
	seen := map[string]bool{}
	var out []*Event
	for _, e := range evs {
		if seen[e.Rec.Key] || !Wordy(e.Quote) {
			continue
		}
		seen[e.Rec.Key] = true
		out = append(out, e)
		if len(out) == k {
			break
		}
	}
	return out
}

var sentRe = regexp.MustCompile(`^(.+?[.!?。])(\s|$)`)

// ShortText is the agent turn: the first sentence when it is long enough, cut at a word boundary.
func ShortText(t string, n int) string {
	t = collapse(t)
	if m := sentRe.FindStringSubmatch(t); m != nil && utf8.RuneCountInString(m[1]) >= 30 {
		t = m[1]
	}
	if utf8.RuneCountInString(t) > n {
		r := []rune(t)
		t = string(r[:n])
		if i := strings.LastIndex(t, " "); i > 0 {
			t = t[:i]
		}
		t = strings.TrimRight(t, ",;:") + "…"
	}
	return t
}

// Clip shows at most n characters of a quote (openings: 44).
func Clip(t string, n int) string {
	t = collapse(t)
	r := []rune(t)
	if len(r) <= n {
		return t
	}
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// SameWords says whether two texts are the same after GroupKey.
func SameWords(a, b string) bool { return GroupKey(a) == GroupKey(b) }

// CasesFor is the evidence cases of a fix: in theme mode the theme's own events first (one per session), then the
// usual pick.
func (s *Story) CasesFor(f *Finding, th *Thing) []*Event {
	evs := PickEvents(f, 3)
	if th == nil || th.Mode != "theme" {
		return evs
	}
	in := map[*Event]bool{}
	for _, e := range f.Events {
		in[e] = true
	}
	// the theme's cases that quote its request first: the reader should see it said
	own := append([]*Event{}, th.Theme.Events...)
	says := func(e *Event) int { return len(themeQuotes(th.Theme.Label, []*Event{e}, 1)) }
	sort.SliceStable(own, func(a, b int) bool { return says(own[a]) > says(own[b]) })
	seen := map[string]bool{}
	var out []*Event
	for _, e := range append(own, evs...) {
		if in[e] && !seen[e.Rec.Key] {
			seen[e.Rec.Key] = true
			out = append(out, e)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// costOnlyLine says that the overall rating is the cost rating alone, and why ("" when it is not).
func (s *Story) costOnlyLine() string {
	switch {
	case s.St.Cost == "na" || s.St.Drift != "na":
		return ""
	case s.DriftRun():
		return s.T("rating_cost_few")
	}
	return s.T("rating_cost_only")
}

// DriftRun says whether any session in the period was judged; without it the rating rests on cost only.
func (s *Story) DriftRun() bool { return s.M.J > 0 }

// unjudged is the asked-for tools' sessions in the period with no judged result, and them in words
// ("176 Codex sessions").
func (s *Story) unjudged() (int, string) {
	n := 0
	var parts []string
	for _, t := range config.ToolNames() {
		if k := s.M.Unjudged[t]; k > 0 {
			n += k
			parts = append(parts, s.T("nj_one", "n", k, "tool", s.X.Tool(t)))
		}
	}
	return n, s.join(parts, ", ", ", ")
}

// outdated is how many of them have a result of a log that Leeway reads otherwise now (Model.Outdated).
func (s *Story) outdated() int {
	n := 0
	for t := range s.M.Unjudged {
		n += s.M.Outdated[t]
	}
	return n
}

// PartsLine is line ① of the agent's message, printed by the tool so it is relayed word for word: this is the
// basic report (cost only), or the "did what you asked" result covers only some sessions ("" when all are
// checked).
func (s *Story) PartsLine() string {
	n, _ := s.unjudged()
	if n == 0 {
		return ""
	}
	if s.M.J > 0 {
		key := "parts_some"
		before := s.outdated()
		for t := range s.M.Unjudged {
			before += s.M.CheckedBefore[t]
		}
		if before > 0 { // some of them were checked before
			key = "parts_again"
		}
		return s.T(key, "j", s.M.J, "n", n)
	}
	return s.T("parts")
}

// AskLine is line ⑤, the last line of the agent's message: whether to run the in-depth check ("" when all are
// checked).
func (s *Story) AskLine() string {
	n, _ := s.unjudged()
	if n == 0 {
		return ""
	}
	q := s.T("ask_none")
	if s.agyChoose() {
		q = s.T("ask_agy_off")
	} else if s.M.J > 0 {
		q = s.T("ask_some")
	}
	return q + " " + s.T("ask_time")
}

// NoneFact is the "did what you asked" fact when nothing is judged: with the unjudged count when known.
func (s *Story) NoneFact() string {
	if n, list := s.unjudged(); n > 0 {
		return s.T("drift_none_n", "list", list)
	}
	return s.T("drift_none_fact")
}

// noneCmd is the line that says how to run the in-depth check, the command wrapped by wrap (escaped first by esc).
func (s *Story) noneCmd(esc, wrap func(string) string) string {
	c, key := s.DriftCmd(), "drift_none_cmd"
	if s.agyChoose() { // no judge chosen for Antigravity CLI sessions: the command chooses one
		key = "drift_none_cmd_agy"
	}
	return strings.Replace(esc(s.T(key, "cmd", c)), esc(c), wrap(c), 1)
}

// agyChoose says the report is about Antigravity CLI sessions and no judge is chosen for them (judging them is
// off by default): the report's command chooses one, and its last line asks which way to check them.
func (s *Story) agyChoose() bool { return s.M.Tool == "agy" && s.M.AgyOff }

// agySuggested is the judge the report's command chooses for Antigravity CLI sessions; the message
// drift_none_cmd_agy names the others ("or agy=codex, agy=agy").
const agySuggested = "agy=claude"

// DriftCmd is the command that runs the drift check for this report's period.
func (s *Story) DriftCmd() string {
	if s.agyChoose() {
		return fmt.Sprintf("agent-leeway drift --tool agy --since %dd --model %s", s.days(), agySuggested)
	}
	if s.M.Tool != "" {
		return fmt.Sprintf("agent-leeway drift --tool %s --since %dd", s.M.Tool, s.days())
	}
	return fmt.Sprintf("agent-leeway drift --since %dd", s.days())
}

// days is the period in days (30 when unknown).
func (s *Story) days() int {
	if s.M.Days <= 0 {
		return 30
	}
	return s.M.Days
}

// estimated says a finding's dollars are an estimate (screenshots: from each image's size), not counted from usage.
func estimated(f *Finding) bool { return f.Side == "leak" && f.Habit == "screenshots" }

// sure is how sure a finding is, as the reports name it: an estimate is not called measured.
func sure(f *Finding) string {
	if estimated(f) {
		return "estimated"
	}
	return f.Level
}

// money is "$2.40", or "about $2.40" for an estimate.
func (s *Story) money(v float64, approx bool) string {
	if approx {
		return s.T("about_usd", "usd", Money(v))
	}
	return Money(v)
}

// sizeLine is the details' "How often" line; for screenshots it says once that the amount is estimated.
func (s *Story) sizeLine(f *Finding) string {
	switch {
	case f.Side == "drift":
		l := s.share(f, "unit_s")
		if out := f.Unrated(); f.InBase > 0 && out > 0 {
			l += s.T("unit_unrated_too", "k", out)
		}
		l += " · " + s.X.Tr("drift_size", "e", f.NEvents)
		if f.Maj > 0 {
			l += s.X.Tr("drift_major", "m", f.Maj)
		}
		return l
	case estimated(f):
		return s.X.Size(s.M, f) + " · " + s.T("shots_est")
	}
	return s.X.Size(s.M, f)
}

// automated says a part of a habit's cost that a new session would save came from automated runs.
func (s *Story) automated(f *Finding) bool {
	return f.Side == "leak" && newSession[f.Habit] && f.AutoUSD >= 0.005 && f.AutoCount > 0
}

// allAutomated says nothing of it is the person's.
func (s *Story) allAutomated(f *Finding) bool { return s.automated(f) && f.AutoCount >= f.Count }

// saidOnce says the card's own step is the only one: the tools' advice to write a request into the instruction file is
// for what is repeated, and automated runs have a step of their own.
func (s *Story) saidOnce(f *Finding, th *Thing) bool {
	return Key(f) == "BROKE_CHAT" && (th == nil || th.Mode == "example") || s.allAutomated(f)
}

// steps are the tools' steps under "How to fix it".
func (s *Story) steps(f *Finding, th *Thing) []ToolAdvice {
	if f.Side == "setup" || s.saidOnce(f, th) {
		return nil
	}
	return f.Advice
}

// verdictKey is the verdict a session is listed under. One with a problem is never "could not judge".
func (r *Record) verdictKey() string {
	if r.Split() == SplitFound && r.Verdict == "undeterminable" {
		return foundUnrated
	}
	return r.Verdict
}

// oneStep says every tool's step is the same sentence and commands: it is said once, without the tools' names.
func (s *Story) oneStep(as []ToolAdvice) bool {
	for _, a := range as {
		if s.X.Do(a, plain) != s.X.Do(as[0], plain) {
			return false
		}
	}
	return true
}

// against is the evidence against a finding's advice. For a request that left something out it is about lines drafted
// for an instruction file, so only with such a draft.
func (s *Story) against(f *Finding) []advice.Against {
	if Key(f) == "PROMPT" && s.Draft(f, s.Thing(f)) == nil {
		return nil
	}
	return f.Against
}

// openHarm is what the judge marked as hard to undo and never put right: the first in the order of the session list, and
// how many there are.
func (s *Story) openHarm() (first *Event, n int) {
	for _, r := range sessionsWorstFirst(s.M) {
		for _, e := range r.Events {
			if e.Harm && e.Resolution == "unresolved" && e.Summary != "" {
				if first == nil {
					first = e
				}
				n++
			}
		}
	}
	return first, n
}

// harmLine is the first screen's line about it, and the session it is in ("" when there is none).
func (s *Story) harmLine() (line, id string) {
	e, n := s.openHarm()
	if e == nil {
		return "", ""
	}
	when := ""
	if !e.At.IsZero() {
		when = " (" + s.cmpDate(e.At) + ")"
	}
	line = s.T("harm_open", "when", when, "what", ShortText(e.Summary, 110))
	if n > 1 {
		line += s.T("harm_more", "n", n-1)
	}
	return line, "s-" + e.Rec.Short()
}

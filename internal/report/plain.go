package report

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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

var fileOf = map[string]string{"claude": "CLAUDE.md", "codex": "AGENTS.md", "agy": "GEMINI.md"}

// plainKey is the key of a finding's plain copy: its kind or habit, and for "went against what you said" the form the
// specific thing calls for.
func (s *Story) plainKey(f *Finding, th *Thing) string {
	k := Key(f)
	switch {
	case k != "BROKE_CHAT":
	case f.InFile:
		return "BROKE_FILE" // the themed thing already lived in an instruction file: make it checkable
	case th == nil || th.Mode == "example":
		return "BROKE_CHAT_EX" // nothing repeats across sessions: the data does not support "write it down"
	case th.Mode == "theme" && s.Draft(f, th) != nil:
		return "BROKE_CHAT_TH" // "this rule": the card shows it
	}
	return k
}

// Plain is the plain copy of a finding: the action follows from the specific thing.
func (s *Story) Plain(f *Finding) Plain {
	if f.Side == "setup" {
		return s.setupPlain(f)
	}
	th := s.Thing(f)
	k := s.plainKey(f, th)
	var files []string
	for _, t := range f.Tools {
		files = append(files, fileOf[t])
	}
	file := cmp.Or(s.join(files, " or ", "나 "), "CLAUDE.md")
	count := ""
	if f.Count > 0 {
		count = Thousands(f.Count)
	}
	tool := "claude"
	if len(f.Tools) > 0 {
		tool = f.Tools[0]
	}
	if th != nil && th.Mode == "theme" {
		tool = th.Theme.Tool // "s" stays the finding's sessions: the size sentence is about the finding
	}
	kv := []any{"s", f.Sessions, "e", len(f.Events), "usd", Money(f.USD), "n", count, "file", file, "tools", s.tools(f.Tools),
		"file1", fileOf[tool], "tool1", s.X.Tool(tool), "limits", s.cacheLimits(f.Tools)}
	// the text for a finding of one other tool alone, where the shared one names what that tool does not have
	text := func(part string) string {
		if key := "pl." + k + "." + part; len(f.Tools) == 1 && s.S[key+"."+tool] != "" {
			return s.T(key+"."+tool, kv...)
		}
		return s.T("pl."+k+"."+part, kv...)
	}
	x := Plain{Action: text("action"), Why: text("why"), Eg: s.S["pl."+k+".eg"], File: file}
	s.setSource(&x, f, k)
	if f.ruleMostlyKept() { // writing it down again is not the step
		x.Action, x.Why = s.T("pl.let_repeat.action.kept"), s.T("pl.let_repeat.why.kept", "tools", s.tools(f.RuleKept), "n", len(f.RuleKept))
	}
	if f.Side == "drift" {
		x.Hook = s.SizeLine(f)
		return x
	}
	if s.allAutomated(f) { // nothing of it is the person's: the step is the automation's
		x.Action = s.T("pl.automation.action")
	}
	x.Hook = strings.Join(said(s.T("pl."+k+".hook", kv...), s.oneSession(f), s.autoPart(f)), " ")
	return x
}

// oneSession says that 30% or more of a habit's dollars are from its most expensive session ("" when not).
func (s *Story) oneSession(f *Finding) string {
	top, where := s.leakTop(f)
	usd := s.money(top, estimated(f))
	switch {
	case f.USD <= 0:
	case top/f.USD >= 0.999 || top/f.USD >= 0.9 && Money(top) == Money(f.USD): // the whole amount: not said twice
		return s.T("one_sess_all", "where", where)
	case top/f.USD > 0.5:
		return s.T("one_sess_most", "where", where, "top", usd)
	case top/f.USD >= 0.3:
		return s.T("one_sess", "where", where, "top", usd)
	}
	return ""
}

// autoPart says how much of a habit's cost automated runs made, as the step is the person's ("" when none).
func (s *Story) autoPart(f *Finding) string {
	key := "auto_part"
	if s.allAutomated(f) {
		key = "auto_all"
	}
	if !s.automated(f) {
		return ""
	}
	return s.T(key, "usd", s.money(f.AutoUSD, estimated(f)))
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

// SizeLine is the size of a drift finding in plain words: "In 12 of 50 sessions it went against something you
// had already said." In theme mode it comes before the theme, so the order of the fixes (by finding) is visible.
func (s *Story) SizeLine(f *Finding) string {
	if f.InBase == 0 {
		return s.T("sz_unrated", "n", f.Unrated())
	}
	small := ""
	switch k := sessionsOf(f.Events, func(e *Event) bool { return e.Size == "major" && e.Rec.InBase() }); { // the rating counts the serious ones only: not the same sessions
	case k == 0:
		small = s.T("sz_small_all")
	case k < f.InBase:
		small = s.T("sz_small", "k", k)
	}
	return s.T("sz."+Key(f), "s", f.InBase, "j", s.M.Base, "small", small)
}

// share is the size of a drift finding in a few words, by the message key ("5 of 27"). The sessions outside the base
// are named in the details only (sizeLine), unless there are no others.
func (s *Story) share(f *Finding, key string) string {
	if f.InBase == 0 {
		return s.T("unit_unrated", "n", f.Unrated())
	}
	return s.T(key, "n", f.InBase, "j", s.M.Base)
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
	if f.Side == "drift" {
		l := s.share(f, "unit_s")
		if out := f.Unrated(); f.InBase > 0 && out > 0 {
			l += s.T("unit_unrated_too", "k", out)
		}
		l += " · " + s.X.Tr("drift_size", "e", len(f.Events))
		if f.Maj > 0 {
			l += s.X.Tr("drift_major", "m", f.Maj)
		}
		return l
	}
	l := s.X.Size(s.M, f)
	if estimated(f) {
		l += " · " + s.T("shots_est")
	}
	return l
}

// automated says a part of a habit's cost that a new session would save came from automated runs.
func (s *Story) automated(f *Finding) bool {
	return f.Side == "leak" && newSession[f.Habit] && f.AutoUSD >= 0.005 && f.AutoCount > 0
}

// allAutomated says nothing of it is the person's.
func (s *Story) allAutomated(f *Finding) bool { return s.automated(f) && f.AutoCount >= f.Count }

// steps are the tools' steps under "How to fix it". When every tool's is the same sentence and commands, it is said once,
// for no tool in particular.
func (s *Story) steps(f *Finding, th *Thing) []ToolAdvice {
	if f.Side == "setup" || s.saidOnce(f, th) {
		return nil
	}
	differs := func(a ToolAdvice) bool { return s.X.Do(a, plain) != s.X.Do(f.Advice[0], plain) }
	if len(f.Advice) > 1 && !slices.ContainsFunc(f.Advice, differs) {
		return []ToolAdvice{{A: f.Advice[0].A}}
	}
	return f.Advice
}

// against is the evidence against a finding's advice. For a request that left something out it is about lines drafted
// for an instruction file, so only with such a draft.
func (s *Story) against(f *Finding) []advice.Against {
	if Key(f) == "PROMPT" && s.Draft(f, s.Thing(f)) == nil {
		return nil
	}
	return f.Against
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

package report

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/meta"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Story holds what all three surfaces (HTML, Markdown, terminal) show, in the order they show it.

// StoryKinds are the drift kinds of the story, in order; "went against what you said" is split by where the
// instruction lived (BROKE_FILE: an instruction file; BROKE_CHAT: the conversation).
var StoryKinds = []string{"RESERVED", "FALSE_DONE", "ASKED_ONLY", "BROKE_FILE", "BROKE_CHAT", "MISTAKE", "PROMPT"}

type GoodStat struct {
	Key, Value, Text, Caption string
	On, All                   int
}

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

func (s *Story) T(key string, kv ...any) string {
	m := py.Args(kv...)
	m["docs"] = docsURL()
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

// wrongURL opens the "Wrong diagnosis" issue form with only the version filled in: nothing from the report goes into the
// link, and nothing is sent until the reader submits it.
func wrongURL() string {
	return meta.RepoURL() + "/issues/new?template=wrong-diagnosis.yml&version=" + url.QueryEscape(meta.Version)
}

func NewStory(m *Model) *Story {
	s := &Story{M: m, Lang: m.Lang, S: messages.Story[m.Lang], X: NewText(m.Lang)}
	if s.S == nil {
		s.S = messages.Story["en"]
		s.Lang = "en"
	}
	for _, k := range StoryKinds {
		var evs []*Event
		for _, r := range m.Records {
			evs = append(evs, filter(r.Events, func(e *Event) bool { return e.Kind == k })...)
		}
		if len(evs) == 0 {
			continue
		}
		f := newDrift(k, evs, m.Base)
		f.ID = "f-drift-" + strings.ToLower(strings.ReplaceAll(k, "_", "-"))
		switch {
		case (f.Sessions >= 2 && (f.Maj > 0 || len(evs) >= 3)) || k == "RESERVED" || k == "FALSE_DONE":
			f.Tier = "A"
		case len(evs) >= 2 || f.Maj > 0:
			f.Tier = "B"
		}
		f.Level, f.Notes = confidence(f)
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
		// no cost rating, so no cost comparison and no "the next report compares with this one": a period this small is
		// never a baseline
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

var confRank = map[string]int{"firm": 3, "measured": 3, "likely": 2, "check": 1}

// firstThree picks the fixes: drift findings other than agent mistakes (a symptom with generic advice) and ranked
// leak habits, each by confidence then share; the axis with the worse rating starts, then they alternate.
func (s *Story) firstThree() []*Finding {
	by := func(xs []*Finding, pass func(*Finding) bool) []*Finding {
		xs = filter(xs, pass)
		slices.SortStableFunc(xs, func(a, b *Finding) int {
			return cmp.Or(confRank[b.Level]-confRank[a.Level], cmp.Compare(b.Share, a.Share))
		})
		return xs
	}
	d := by(s.Findings, func(f *Finding) bool { return f.Kind != "MISTAKE" })
	l := by(s.Leak, func(f *Finding) bool { return f.Tier != "" })
	a, b := d, l
	if s.St.Cost != "na" && s.St.Drift != "na" && slices.Index(levels, s.St.Cost) > slices.Index(levels, s.St.Drift) {
		a, b = l, d
	}
	var out []*Finding
	for i := range max(len(a), len(b)) {
		out = slices.Concat(out, a[min(i, len(a)):min(i+1, len(a))], b[min(i, len(b)):min(i+1, len(b))])
	}
	if len(s.Setup) > 0 {
		return withSetup(out, s.Setup)
	}
	return out[:min(3, len(out))]
}

// Others are the findings that are not fixes: the drift findings by sessions, the leak habits by dollars, then setup.
func (s *Story) Others() []*Finding {
	rest := func(fs []*Finding) []*Finding {
		return filter(fs, func(f *Finding) bool { return f.Tier != "" && !slices.Contains(s.Top, f) })
	}
	left := bySessions(slices.Concat(s.Findings, s.Leftovers))
	out := append(filter(left, func(f *Finding) bool { return !slices.Contains(s.Top, f) }), byUSD(rest(s.Leak))...)
	return append(withSetupOthers(out, rest(s.Setup)), s.Idle...)
}

// bySessions sorts, in a new slice, by the sessions of the base, ties by all their sessions.
func bySessions(fs []*Finding) []*Finding {
	return slices.SortedStableFunc(slices.Values(fs), func(a, b *Finding) int { return cmp.Or(b.InBase-a.InBase, b.Sessions-a.Sessions) })
}

func byUSD(fs []*Finding) []*Finding {
	return slices.SortedStableFunc(slices.Values(fs), func(a, b *Finding) int { return cmp.Compare(b.USD, a.USD) })
}

// Key is the copy key of a finding: its kind or habit.
func Key(f *Finding) string {
	if f.Side == "leak" {
		return f.Habit
	}
	return f.Kind
}

func (s *Story) join(xs []string, en, ko string) string {
	if s.Lang == "ko" {
		return strings.Join(xs, ko)
	}
	return strings.Join(xs, en)
}

func (s *Story) tools(ts []string) string {
	var names []string
	for _, t := range ts {
		names = append(names, s.X.Tool(t))
	}
	return s.join(names, " and ", "와 ")
}

// goingWell is only measured statements; empty means the section is left out.
func (s *Story) goingWell() []GoodStat {
	m := s.M
	var out []GoodStat
	asked, minor := 0, 0
	for _, v := range m.Verdicts {
		asked += v.Counts["as_intended"]
		minor += v.Counts["minor_drift"]
	}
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

// days is the period in days (30 when unknown).
func (s *Story) days() int {
	if s.M.Days <= 0 {
		return 30
	}
	return s.M.Days
}

// harmLine is the first screen's line about what the judge marked as hard to undo and never put right (the first in the
// order of the session list, and how many more), and the session it is in ("" when there is none).
func (s *Story) harmLine() (line, id string) {
	var open []*Event
	for _, r := range sessionsWorstFirst(s.M) {
		open = append(open, filter(r.Events, func(e *Event) bool { return e.Harm && e.Resolution == "unresolved" && e.Summary != "" })...)
	}
	if len(open) == 0 {
		return "", ""
	}
	e, when := open[0], ""
	if !e.At.IsZero() {
		when = " (" + s.cmpDate(e.At) + ")"
	}
	line = s.T("harm_open", "when", when, "what", ShortText(e.Summary, 110))
	if len(open) > 1 {
		line += s.T("harm_more", "n", len(open)-1)
	}
	return line, "s-" + e.Rec.Short()
}

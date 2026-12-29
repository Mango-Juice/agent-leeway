package report

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
)

type ToolAdvice struct {
	Tool string
	A    advice.ToolAdvice
}

// Finding is one card or detail block.
type Finding struct {
	Side     string   // drift | leak
	ID       string   // anchor id, unique
	AdviceID string   // catalogue id
	Kind     string   // drift kind
	Habit    string   // leak habit
	InFile   bool     // BROKE_CHAT: the repeated thing is a rule an instruction file has, so its step is that of BROKE_FILE
	RuleKept []string // let_repeat: the tools whose instruction file already has the rule the card asks for
	Tier     string   // A | B | "" (leftover)

	// drift
	Events        []*Event
	Sessions, Maj int
	InBase        int // of Sessions, those that count for the rating (Record.InBase)
	Partial       bool

	// leak
	USD   float64
	Count int // 0 for automation
	// of USD and Count, the part from automated runs (leak.Habit)
	AutoUSD   float64
	AutoCount int
	ByTool    map[string]float64 // dollars per tool, automated runs included

	Tools []string
	Share float64 // drift: InBase / Model.Base; leak: dollars / spend
	Level string
	Notes []string // message keys

	Advice  []ToolAdvice
	Against []advice.Against

	Setup *SetupItem // setup: the item over its vendor line
}

// Unrated is how many sessions of an in-depth finding are outside the base.
func (f *Finding) Unrated() int {
	if f.Side != "drift" {
		return 0
	}
	return f.Sessions - f.InBase
}

// sessionsOf is how many sessions the events that pass are in.
func sessionsOf(evs []*Event, pass func(*Event) bool) int {
	ss := map[string]bool{}
	for _, e := range evs {
		if pass(e) {
			ss[e.Rec.Key] = true
		}
	}
	return len(ss)
}

func anyEvent(*Event) bool { return true }

func newDrift(kind string, evs []*Event, base int) *Finding {
	f := &Finding{Side: "drift", Kind: kind, Events: evs, Sessions: sessionsOf(evs, anyEvent),
		InBase: sessionsOf(evs, func(e *Event) bool { return e.Rec.InBase() })}
	for _, e := range evs {
		f.Maj += b2i(e.Size == "major")
		f.Partial = f.Partial || e.Rec.Partial
	}
	f.Tools = filter(config.ToolNames(), func(t string) bool {
		return slices.ContainsFunc(evs, func(e *Event) bool { return e.Rec.Tool == t })
	})
	f.Share = float64(f.InBase) / math.Max(float64(base), 1)
	return f
}

// confidence is the badge and the notes of a drift finding.
func confidence(f *Finding) (string, []string) {
	lvl := 0
	switch {
	case f.Sessions >= 2 && len(f.Events) >= 3:
		lvl = 2
	case f.Sessions >= 2 || f.Maj > 0:
		lvl = 1
	}
	var notes []string
	if !slices.ContainsFunc(f.Events, func(e *Event) bool { return !strings.HasPrefix(e.Rec.Tier, "codex:") }) {
		notes = append(notes, "note_codex_only")
		lvl = max(lvl-1, 0)
	}
	if f.Kind == "PROMPT" {
		notes = append(notes, "note_under")
	}
	if f.Partial {
		notes = append(notes, "note_partial")
	}
	return []string{"check", "likely", "firm"}[lvl], notes
}

// leakFindings are the habits with a leak, and the automations when they lose at least 2% of spend. Tier A: at least 2%
// of spend and $1; tier B: at least 0.5%.
func leakFindings(R *leak.Report) []*Finding {
	if R == nil {
		return nil
	}
	total := math.Max(R.TotalUSD, 1e-9)
	var out []*Finding
	for _, h := range R.Habits {
		if h.USD <= 0 {
			continue
		}
		f := &Finding{Side: "leak", ID: "leak-" + strings.ReplaceAll(h.Habit, "_", "-"), AdviceID: "leak." + h.Habit, Habit: h.Habit, USD: h.USD, Count: h.Count,
			AutoUSD: h.AutoUSD, AutoCount: h.AutoCount, Share: h.USD / total, Level: "measured"}
		switch {
		case f.Share >= 0.02 && h.USD >= 1:
			f.Tier = "A"
		case f.Share >= 0.005:
			f.Tier = "B"
		}
		usd := func(s leak.SessionLeak) float64 {
			v := 0.0
			for _, c := range h.Causes {
				v += s.ByCause[c]
			}
			return v
		}
		f.ByTool, _ = usdByTool(R, usd)
		f.Tools = habitTools(R, func(s leak.SessionLeak) float64 {
			if h.AutoCount >= h.Count { // automated runs made all of it
				return usd(s)
			}
			return usd(s) * (1 - s.AutoShare)
		})
		out = append(out, f)
	}
	auto := 0.0
	for _, a := range R.AutomationFixes {
		auto += a.Leak
	}
	if auto > 0 && auto/total >= 0.02 {
		out = append(out, &Finding{Side: "leak", ID: "leak-automation", AdviceID: "leak.automation", Habit: "automation", USD: auto, Share: auto / total,
			Tier: "A", Level: "measured", Tools: habitTools(R, func(s leak.SessionLeak) float64 { return s.Leak * s.AutoShare })})
	}
	return out
}

// habitTools are the tools with at least 10% of the dollars usd counts, or all of them when none has.
func habitTools(R *leak.Report, usd func(leak.SessionLeak) float64) []string {
	by, all := usdByTool(R, usd)
	out := filter(config.ToolNames(), func(t string) bool { return all > 0 && by[t]/all >= 0.1 })
	if len(out) == 0 {
		out = filter(config.ToolNames(), func(t string) bool { _, ok := by[t]; return ok })
	}
	return out
}

func usdByTool(R *leak.Report, usd func(leak.SessionLeak) float64) (by map[string]float64, all float64) {
	by = map[string]float64{}
	for _, s := range R.Sessions {
		by[s.Tool] += usd(s)
		all += usd(s)
	}
	return by, all
}

// topLeaks are the cards at the end of `leak`: at most 3 habits of tiers A and B.
func topLeaks(leaks []*Finding) []*Finding {
	c := filter(leaks, func(f *Finding) bool { return f.Tier != "" })
	slices.SortStableFunc(c, func(a, b *Finding) int {
		if math.Abs(a.Share-b.Share) > 1e-12 {
			return cmp.Compare(b.Share, a.Share)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return c[:min(3, len(c))]
}

// advisedForAgy keeps the Antigravity CLI on a card only where the catalogue has its own text; a card left with no tool
// is not shown.
func advisedForAgy(fs []*Finding, cat *advice.Catalogue) []*Finding {
	return filter(fs, func(f *Finding) bool {
		if e := cat.Get(f.AdviceID); !slices.Contains(f.Tools, "agy") || e != nil && e.Tools["agy"].Action != nil {
			return true
		}
		f.Tools = filter(f.Tools, func(t string) bool { return t != "agy" })
		return len(f.Tools) > 0
	})
}

// Advise sets the per-tool advice (claude, then codex) and the evidence against it.
func Advise(f *Finding, cat *advice.Catalogue) {
	if f.Side == "drift" { // "went against what you said" has one entry per place the instruction lived
		switch f.AdviceID = "drift." + f.Kind; {
		case f.Kind == "BROKE_FILE" || f.InFile:
			f.AdviceID = "drift.BROKE_SAID.file"
		case f.Kind == "BROKE_CHAT":
			f.AdviceID = "drift.BROKE_SAID.chat"
		}
	}
	e := cat.Get(f.AdviceID)
	f.Advice, f.Against = nil, nil
	if e == nil {
		return
	}
	for _, t := range f.Tools {
		if a, ok := e.Tools[t]; ok {
			f.Advice = append(f.Advice, ToolAdvice{t, a})
		}
	}
	f.Against = filter(e.Against, func(x advice.Against) bool { return x.Tool == "" || slices.Contains(f.Tools, x.Tool) })
}

// Package leak is the leak check: mechanical cost leaks by cause and by habit, split into direct
// conversations and automations. No model calls.
package leak

import (
	"cmp"
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// CauseKeys in display order.
var CauseKeys = []string{"expiry", "reset_known", "reset_unknown", "repeat", "fail", "reread", "oversize", "image"}

// CauseSet numbers the set of causes counted: a cost from another set is not compared as if equal. 1: up to 0.1.7;
// 2: screenshots left in the conversation ("image") added.
const CauseSet = 2

// fixableEvents are reset causes the user can avoid (switching model, effort, settings or tools mid-session).
var fixableEvents = []string{"model_change", "effort_change", "config_update", "tools_change", "shape_change"}

// HabitCauses is a habit and the causes it groups.
type HabitCauses struct {
	Key    string
	Causes []string
}

// Habits group causes (reset_unknown is not a habit).
var Habits = []HabitCauses{
	{"long_break", []string{"expiry"}}, {"mid_switch", []string{"reset_known"}}, {"let_repeat", []string{"repeat", "fail"}},
	{"no_map", []string{"reread"}}, {"big_output", []string{"oversize"}}, {"screenshots", []string{"image"}},
}

// AgyGap is Antigravity CLI cache re-processing in one gap bucket since the previous response. Gemini publishes
// no cache lifetime, so the cause is not known: these amounts are a reference table only, outside the leak, the
// causes, the habits and the rating.
type AgyGap struct {
	Gap   string // "short" (< 5 min), "mid" (5 to 60 min), "long"
	USD   float64
	Count int
}

// Cause is one row of the by-cause table.
type Cause struct {
	Cause string  `json:"cause"`
	Label string  `json:"label"`
	USD   float64 `json:"usd"`
	Count int     `json:"count"`
	Fix   string  `json:"fix"`
}

// Where says where a habit happens most (largest share by amount).
type Where struct {
	Top   string  `json:"top"`
	Share float64 `json:"share"`
}

// Habit is one row of the by-habit table.
type Habit struct {
	Habit  string           `json:"habit"`
	Label  string           `json:"label"`
	Causes []string         `json:"causes"`
	USD    float64          `json:"usd"`
	Count  int              `json:"count"`
	Per100 float64          `json:"per100"`
	Where  map[string]Where `json:"where"`
	Tip    string           `json:"tip"`
	// of USD and Count, the part from automated runs; for the report's cards, not in the JSON output
	AutoUSD   float64 `json:"-"`
	AutoCount int     `json:"-"`
}

// AutoFix is a "fix it in the automation settings" block.
type AutoFix struct {
	Reason string   `json:"reason"`
	Label  string   `json:"label"`
	Cost   float64  `json:"cost"`
	Leak   float64  `json:"leak"`
	Tips   []string `json:"tips"`
}

// SessionLeak is one session's in-window leak and spend.
type SessionLeak struct {
	Key           string
	ByCause       map[string]float64
	Leak, Cost    float64
	First, Last   int64
	Tool, Project string
	Start         int64
	StartedBefore bool
	AutoShare     float64
	CappedFrom    float64 // the causes' sum before it was scaled down to the session's spend (0: not capped)
}

// Report is one window's result (leak.compute).
type Report struct {
	WindowStart, WindowEnd time.Time
	Tool, Origin           string
	TotalUSD               float64
	AutomationFixes        []AutoFix
	ByTool                 [][2]any // (tool, usd) in the tool table's order
	LeakUSD                float64
	Causes                 []Cause
	Habits                 []Habit
	Info                   struct {
		Subagent, PartialMiss float64
		PartialCount          int
		// Assumed lists models without a price row (priced with the provider's fallback row).
		Assumed []Assumed
		// Uncertain counts in-window sessions whose origin could not be told (counted as direct).
		Uncertain    int
		UncertainUSD float64
	}
	Sessions []SessionLeak // sorted by leak, largest first
	// Capped counts the sessions whose causes added up to more than their spend in the window and were scaled down
	// to it; CappedUSD is the amount taken off (before rounding).
	Capped    int
	CappedUSD float64
	Agy       bool     // the report holds Antigravity CLI responses (experimental)
	AgyGaps   []AgyGap // with Agy: cache re-processing by gap, a reference outside the leak
}

// Compute builds the report for responses with since <= ts < until (origin "" | "human" | "auto").
func Compute(all *Events, since, until time.Time, tool, origin string, loc *time.Location) *Report {
	E := all.within(since.UnixNano(), until.UnixNano(), origin)
	R := &Report{WindowStart: since, WindowEnd: until, Tool: cmp.Or(tool, "all"), Origin: cmp.Or(origin, "all")}
	capped, over := capToSpend(E.Ev, E.SW) // session -> its causes' sum before the cap
	R.Capped, R.CappedUSD = len(capped), over
	spend := total(E.SW, func(r Resp) float64 { return r.WCost })
	R.TotalUSD = py.Round(spend, 2)
	R.LeakUSD = py.Round(total(E.Ev, func(e Event) float64 { return e.USD }), 2)
	R.ByTool = spendByTool(E.SW)
	R.Causes = causeRows(E.Ev)
	for _, h := range Habits {
		R.Habits = append(R.Habits, E.habit(h, spend, loc))
	}
	R.Sessions = E.sessionRows(capped, since.UnixNano())
	R.fillInfo(E)
	R.Agy = slices.ContainsFunc(E.SW, func(r Resp) bool { return r.Tool == "agy" })
	if R.Agy {
		R.AgyGaps = agyGaps(E.SW)
	}
	if origin == "auto" {
		R.AutomationFixes = automationFixes(E.Ev, E.SW)
	}
	return R
}

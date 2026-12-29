package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"iter"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// comparison is one report's "compared with": what the cost side and the in-depth side both read.
type comparison struct {
	store      *compareStore
	cache      string
	src        map[string]string // tool -> the log folders its numbers come from (snapSources)
	since, now time.Time
	hours      int // the window's length

	// the Antigravity CLI's cost in a window, from its logs; false when they do not reach back over it
	agyCost func(from, to time.Time) (report.Agg, bool)

	all   []py.Value     // every stored result
	inWin map[string]int // tool -> its sessions in the window
	scope string         // the sessions the checks are about (scopeOf)
}

// compareWithPrevious is "compared with" in the report (docs/how-it-works.md).
//   - Cost: the previous window of the same length from the logs when they cover it; otherwise the most recent
//     earlier report of the same length that saved its numbers (at most 60 days old, its window ending before this
//     one starts), labelled with its date; otherwise nothing. This report's numbers are saved, per tool, when the
//     logs cover its whole window.
//   - In-depth: this window's checked sessions (one judge, one result per session, through this report's own
//     filters) against the most recent earlier check record with the same selection, scope, window length, judging
//     model family and rubric, at most 60 days old and sharing no session.
//
// Windows under a day: nil. judged are the results of the window's sessions, per judge; all is every cached result,
// read once by the caller.
func compareWithPrevious(o *driftOpts, tb *pipeline.Tables, x leakSet, judged []*report.Record, since, now time.Time, inWin map[string]int, all []py.Value) *report.Compare {
	span := now.Sub(since)
	if span < report.CmpMinHours*time.Hour {
		return nil
	}
	c := &comparison{store: o.store, cache: o.cacheDir(), src: snapSources(&o.logOpts), since: since, now: now, hours: int(math.Round(span.Hours())),
		all: all, inWin: inWin}
	spent := func(tool string, from, to time.Time) report.Agg {
		return report.AggOf(leak.Compute(x.E.ForTool(tool), from, to, tool, "", time.Local))
	}
	// No record is saved for the Antigravity CLI: its part of a baseline comes from its logs, for the baseline's own
	// window. When they do not reach back, the two sides would cover different tools: there is no cost comparison.
	c.agyCost = func(from, to time.Time) (report.Agg, bool) {
		if !agyCovers(tb, from) {
			return report.Agg{}, false
		}
		return spent("agy", from, to), true
	}
	toSave := map[string]report.Agg{"codex": spent("codex", since, now)}
	if claudeCovers(tb, since, now) {
		toSave["claude"] = spent("claude", since, now)
	}

	res := &report.Compare{Hours: c.hours, CostArgs: map[string]any{}, DriftArgs: map[string]any{}}
	// the baseline is chosen before this report's own numbers are saved
	if claudeCovers(tb, prevWindow(since, now), now) {
		res.Cost, res.CostWhy = c.costFromLogs(report.AggOf(x.R), report.AggOf(x.P))
	} else {
		saving := toSave["claude"].Total > 0 // these numbers will be a later baseline
		res.Cost, res.CostWhy = c.costFromReport(report.AggOf(x.R), saving, res.CostArgs)
	}
	c.store.unsaved(saveSnapshots(c.cache, c.src, since, now, c.hours, toSave))

	c.scope = scopeOf(c.cache, o)
	if o.project != "" {
		res.DriftArgs["project"] = o.project
	}
	res.Drift, res.DriftWhy = c.inDepth(judged, res.DriftArgs)
	return res
}

// agyCovers says whether the Antigravity CLI logs read reach back to start, as claudeCovers does for Claude Code:
// none were read (not used, or not read), or the oldest transcript is at most a day after start. agy has no
// retention setting.
// The window must also lie inside what was read: a file older than ReadFrom was found but not read, so a window
// starting before it would get no agy spend at all, not its real spend.
func agyCovers(tb *pipeline.Tables, start time.Time) bool {
	if tb.OldestAgy == 0 {
		return true
	}
	return tb.OldestAgy <= start.Add(24*time.Hour).UnixNano() && (tb.ReadFrom == 0 || start.UnixNano() >= tb.ReadFrom)
}

// claudeCovers says whether the Claude Code logs read reach back to start: there are none (Claude Code is not
// used), or the oldest transcript is at most a day after start, or Claude Code's retention setting reaches back past
// start and has not changed since before start (a raised setting does not bring back logs deleted before).
func claudeCovers(tb *pipeline.Tables, start, now time.Time) bool {
	if tb.OldestClaude == 0 || tb.OldestClaude <= start.Add(24*time.Hour).UnixNano() {
		return true
	}
	days, changed := config.ClaudeCleanupDays()
	return !now.AddDate(0, 0, -days).After(start) && changed.Before(start)
}

// costFromLogs compares with the previous window from the logs, which hold the Antigravity CLI's part too when its
// logs reach back.
func (c *comparison) costFromLogs(cur, prev report.Agg) (*report.CmpSide, string) {
	if _, ok := c.agyCost(prevWindow(c.since, c.now), c.since); !ok {
		return nil, "cmp_why_cost_agy"
	}
	side := report.CostSide(cur, prev)
	if side == nil {
		return nil, whyFewCosts(cur, prev)
	}
	side.Base = report.BasePrior
	return side, ""
}

// costFromReport compares with the numbers an earlier report saved. saving: this report's numbers are saved, so a
// first visit can say the next report compares with it.
func (c *comparison) costFromReport(cur report.Agg, saving bool, args map[string]any) (*report.CmpSide, string) {
	snaps := readSnapshots(c.cache, "claude", c.src["claude"])
	if len(snaps) == 0 {
		if saving {
			return nil, "cmp_first"
		}
		return nil, ""
	}
	best, why := c.pickSnapshot(snaps, args)
	if best == nil {
		return nil, why
	}
	base := best.agg()
	for _, s := range readSnapshots(c.cache, "codex", c.src["codex"]) { // the same report's Codex numbers (none: no Codex use then)
		if s.Start == best.Start && s.Hours == best.Hours && s.causes() == best.causes() {
			base = base.Add(s.agg())
		}
	}
	agy, ok := c.agyCost(best.start(), best.end())
	if !ok {
		return nil, "cmp_why_cost_agy"
	}
	if agy.Total > 0 {
		base = base.Add(agy)
	}
	side := report.CostSide(cur, base)
	if side == nil {
		return nil, whyFewCosts(cur, base)
	}
	side.Base, side.BaseAt, side.BaseFrom, side.BaseTo = report.BaseReport, best.end(), best.start(), best.end()
	return side, ""
}

// pickSnapshot is the most recent record this report can be compared with: the same window length and set of causes, not
// too old, its window ending before this one starts. nil, with a reason, when there is none.
func (c *comparison) pickSnapshot(snaps []snapshot, args map[string]any) (best *snapshot, why string) {
	tooOld := func(s *snapshot) bool { return c.now.Sub(s.end()) > report.CmpMaxAgeDays*24*time.Hour }
	otherCauses := false // a record that would do but counted another set of causes
	for i := range snaps {
		s := &snaps[i]
		switch {
		case s.Hours != c.hours || s.end().After(c.since.Add(report.CmpSessionSlack)) || tooOld(s):
		case s.causes() != leak.CauseSet:
			otherCauses = true
		case best == nil || s.end().After(best.end()):
			best = s
		}
	}
	if best != nil {
		return best, ""
	}
	if otherCauses {
		return nil, "cmp_why_cost_causes"
	}
	newest := slices.MaxFunc(snaps, func(a, b snapshot) int { return a.end().Compare(b.end()) })
	if tooOld(&newest) {
		args["date"] = newest.end()
		return nil, "cmp_why_cost_old"
	}
	return nil, "cmp_why_cost_gone"
}

// whyFewCosts says which side had too little to compare: this window alone, or the baseline too.
func whyFewCosts(cur, prev report.Agg) string {
	if cur.Sessions < report.CmpMinSessions && prev.Total >= report.CmpMinSpend && prev.Sessions >= report.CmpMinSessions {
		return "cmp_why_cost_few_now"
	}
	return "cmp_why_cost_few"
}

// snapshot is a report's cost in numbers only, saved so a later report can compare with it when the logs of the
// previous window are gone (Claude Code deletes transcripts after 30 days by default).
type snapshot struct {
	Start    string             `json:"start"` // RFC 3339, UTC
	Hours    int                `json:"hours"`
	End      string             `json:"end,omitempty"` // the report's time (earlier versions: start + hours)
	TotalUSD float64            `json:"total_usd"`
	LeakUSD  float64            `json:"leak_usd"`
	MaxLeak  float64            `json:"max_session_leak_usd"`
	MaxShare float64            `json:"max_session_share,omitempty"`
	Sessions int                `json:"sessions"`
	Habits   map[string]float64 `json:"habits_usd"`
	Causes   int                `json:"cause_set,omitempty"` // leak.CauseSet the numbers were counted with (absent: 1)
}

// causes is the set of causes the numbers were counted with (records before 0.1.8 have none: set 1).
func (s snapshot) causes() int { return max(s.Causes, 1) }

func (s snapshot) start() time.Time { t, _ := time.Parse(time.RFC3339, s.Start); return t }

func (s snapshot) end() time.Time {
	if t, err := time.Parse(time.RFC3339, s.End); err == nil {
		return t
	}
	return s.start().Add(time.Duration(s.Hours) * time.Hour)
}

func (s snapshot) agg() report.Agg {
	return report.Agg{Total: s.TotalUSD, Leak: s.LeakUSD, MaxLeak: s.MaxLeak, Sessions: s.Sessions, Habits: s.Habits}
}

// snapName is the file name of a record counted with this set of causes. Set 2 or later is in the name
// ("…-720h.c2.json"), so a 0.1.7 binary, which reads only "…h.json", never compares it with its own numbers as if equal.
func snapName(tool, src string, start time.Time, hours, set int) string {
	name := fmt.Sprintf("%s-%s-%s-%dh", tool, src, start.UTC().Format("2006-01-02"), hours)
	if set > 1 {
		name += fmt.Sprintf(".c%d", set)
	}
	return name + ".json"
}

// saveSnapshots writes each tool's window that has any spend; the error is the first write that failed (the others are
// still tried).
func saveSnapshots(cache string, src map[string]string, since, now time.Time, hours int, aggs map[string]report.Agg) error {
	for f, s := range snapshots(cache, "") {
		if now.Sub(s.end()) > keepDays*24*time.Hour {
			_ = os.Remove(f)
		}
	}
	var first error
	for tool, a := range aggs {
		if a.Total <= 0 {
			continue
		}
		_ = os.MkdirAll(snapDir(cache), 0o700) // a failure shows in the write
		s := snapshot{Start: since.UTC().Format(time.RFC3339), Hours: hours, End: now.UTC().Format(time.RFC3339), TotalUSD: a.Total, LeakUSD: a.Leak,
			MaxLeak: a.MaxLeak, MaxShare: a.MaxLeak / a.Total, Sessions: a.Sessions, Habits: a.Habits, Causes: leak.CauseSet}
		b, _ := json.MarshalIndent(s, "", " ")
		first = cmp.Or(first, os.WriteFile(filepath.Join(snapDir(cache), snapName(tool, src[tool], since, hours, s.Causes)), b, 0o600))
	}
	return first
}

// snapshots are the saved report windows by file, of the files whose name starts with prefix.
func snapshots(cache, prefix string) iter.Seq2[string, snapshot] {
	return func(yield func(string, snapshot) bool) {
		files, _ := filepath.Glob(filepath.Join(snapDir(cache), prefix+"*h.json"))
		more, _ := filepath.Glob(filepath.Join(snapDir(cache), prefix+"*h.c*.json"))
		for _, f := range append(files, more...) {
			var s snapshot
			if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &s) == nil && s.Hours > 0 && !yield(f, s) {
				return
			}
		}
	}
}

// readSnapshots is every saved report window of a tool from these log folders whose file name agrees with its fields
// and whose numbers can be right.
func readSnapshots(cache, tool, src string) []snapshot {
	var out []snapshot
	for f, s := range snapshots(cache, tool+"-"+src+"-") {
		st, err := time.Parse(time.RFC3339, s.Start)
		if err == nil && filepath.Base(f) == snapName(tool, src, st, s.Hours, s.causes()) && snapSane(s) {
			out = append(out, s)
		}
	}
	return out
}

func snapSane(s snapshot) bool {
	const eps = 1e-6
	if s.TotalUSD < 0 || s.LeakUSD < 0 || s.LeakUSD > s.TotalUSD+eps || s.Sessions < 0 || s.MaxLeak < 0 || s.MaxLeak > s.LeakUSD+eps {
		return false
	}
	for _, v := range s.Habits {
		if v < 0 || v > s.LeakUSD+eps {
			return false
		}
	}
	return true
}

package leak

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// list is a JSON array of what of makes of each item.
func list[T any](items []T, of func(T) any) py.Value {
	out := py.Value{K: py.Arr, A: []py.Value{}}
	for _, x := range items {
		out.A = append(out.A, py.ValueOf(of(x)))
	}
	return out
}

// isoTime is a time in UTC as the JSON output spells it: no fraction, or one of 6 or 9 digits.
func isoTime(t time.Time) string {
	t = t.UTC()
	s := t.Format("2006-01-02T15:04:05")
	if ns := t.Nanosecond(); ns != 0 {
		if ns%1000 == 0 {
			s += fmt.Sprintf(".%06d", ns/1000)
		} else {
			s += fmt.Sprintf(".%09d", ns)
		}
	}
	return s + "+00:00"
}

// tsStr is isoTime with a space for the "T", "NaT" when missing.
func tsStr(ns int64) string {
	if ns == logs.NaT {
		return "NaT"
	}
	return strings.Replace(isoTime(time.Unix(0, ns)), "T", " ", 1)
}

// ToValue is the JSON form of one window's report.
func (R *Report) ToValue(withSessions bool) py.Value {
	byTool := py.NewObject()
	for _, x := range R.ByTool {
		py.SetAll(byTool, x[0].(string), x[1])
	}
	doc := py.NewObject("window_start", isoTime(R.WindowStart), "window_end", isoTime(R.WindowEnd),
		"tool", R.Tool, "origin", R.Origin, "total_usd", R.TotalUSD,
		"automation_fixes", list(R.AutomationFixes, func(f AutoFix) any {
			return py.NewObject("reason", f.Reason, "label", f.Label, "cost", f.Cost, "leak", f.Leak, "tips", f.Tips)
		}),
		"by_tool", byTool, "leak_usd", R.LeakUSD,
		"causes", list(R.Causes, func(c Cause) any {
			return py.NewObject("cause", c.Cause, "label", c.Label, "usd", c.USD, "count", c.Count, "fix", c.Fix)
		}),
		"habits", list(R.Habits, habitValue), "info", R.infoValue())
	if withSessions {
		py.SetAll(doc, "sessions", list(R.Sessions, sessionValue))
	}
	return doc
}

func habitValue(h Habit) any {
	where := py.NewObject()
	for _, k := range []string{"weekday", "time", "project"} {
		if x, ok := h.Where[k]; ok {
			py.SetAll(where, k, py.NewObject("top", x.Top, "share", x.Share))
		}
	}
	return py.NewObject("habit", h.Habit, "label", h.Label, "causes", h.Causes, "usd", h.USD,
		"count", h.Count, "per100", h.Per100, "where", where, "tip", h.Tip)
}

func (R *Report) infoValue() py.Value {
	info := py.NewObject("subagent", R.Info.Subagent, "partial_miss", R.Info.PartialMiss, "partial_count", R.Info.PartialCount)
	py.SetAll(info, "origin_uncertain", py.NewObject("sessions", R.Info.Uncertain, "usd", R.Info.UncertainUSD))
	if len(R.Info.Assumed) > 0 {
		py.SetAll(info, "assumed_prices", list(R.Info.Assumed, func(a Assumed) any {
			return py.NewObject("model", a.Model, "responses", a.Responses, "token_share", py.Round(a.TokenShare, 4))
		}))
	}
	if R.Agy { // Antigravity CLI only: a Claude Code or Codex record is unchanged
		py.SetAll(info, "agy_cache_gaps", list(R.AgyGaps, func(g AgyGap) any {
			return py.NewObject("gap", g.Gap, "usd", g.USD, "count", g.Count)
		}))
	}
	if R.Capped > 0 { // sessions whose causes passed their spend, scaled down to it
		py.SetAll(info, "capped", py.NewObject("sessions", R.Capped, "usd", py.Round(R.CappedUSD, 2)))
	}
	return info
}

func sessionValue(s SessionLeak) any {
	round := func(x float64) any { return py.RoundNumpy(x, 4) }
	o := py.NewObject("key", s.Key)
	for _, c := range slices.Sorted(slices.Values(CauseKeys)) {
		py.SetAll(o, c, round(s.ByCause[c]))
	}
	py.SetAll(o, "leak", round(s.Leak), "cost", round(s.Cost), "first", tsStr(s.First), "last", tsStr(s.Last),
		"tool", s.Tool, "project", s.Project, "start", tsStr(s.Start), "started_before", s.StartedBefore, "auto_share", round(s.AutoShare))
	if s.CappedFrom > 0 { // its causes added up to more than its spend and were scaled down to it
		py.SetAll(o, "capped_from", round(s.CappedFrom))
	}
	return o
}

// JSON is the `leak --json` document: the window with its sessions, the direct/automation split and,
// when given, the previous window.
func JSON(R, H, A, P, PH, PA *Report) py.Value {
	doc := R.ToValue(true)
	py.SetAll(doc, "by_origin", py.NewObject("human", H.ToValue(false), "auto", A.ToValue(false)))
	if P != nil {
		previous := P.ToValue(false)
		py.SetAll(previous, "by_origin", py.NewObject("human", PH.ToValue(false), "auto", PA.ToValue(false)))
		py.SetAll(doc, "previous", previous)
	}
	py.SetAll(doc, "currency", "USD (API list-price equivalent)")
	py.SetAll(doc, "cause_set", CauseSet)
	prices := config.Prices()
	days, stale := config.Staleness(prices.Read, config.Now())
	table := py.NewObject("read", prices.Read, "age_days", days, "stale", stale)
	if id, end := prices.EndedPromotion(config.Now()); id != "" {
		py.SetAll(table, "ended_promotion", py.NewObject("model", id, "until", end))
	}
	py.SetAll(doc, "price_table", table)
	return doc
}

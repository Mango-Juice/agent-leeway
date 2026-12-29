package leak

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// page is a text output, line by line.
type page struct{ lines []string }

func (p *page) add(lines ...string)         { p.lines = append(p.lines, lines...) }
func (p *page) line(tmpl string, kv ...any) { p.add(py.Fill(tmpl, kv...)) }
func (p *page) String() string              { return strings.Join(p.lines, "\n") }

func toolName(t string) string { return cmp.Or(messages.Tool[t], t) }

func dollars(x any) string { return " $" + py.FormatValue(x, ",.2f") }

func pct(X *Report) float64 {
	if X.TotalUSD != 0 {
		return X.LeakUSD / X.TotalUSD
	}
	return 0
}

func date(ns int64, loc *time.Location) string { return time.Unix(0, ns).In(loc).Format("2006-01-02") }

// when is a session's in-window activity range (ISO dates, local time), noting an earlier start.
func when(s SessionLeak, loc *time.Location) string {
	f, l := date(s.First, loc), date(s.Last, loc)
	rng := f
	if f != l {
		rng = f + ".." + l
	}
	if s.StartedBefore && s.Start != logs.NaT {
		return py.Fill(messages.Leak["started_before"], "rng", rng, "start", date(s.Start, loc))
	}
	return rng
}

// Render is the terminal text of the leak check. P, H, A, PH, PA may be nil (no previous window / no split).
func Render(R *Report, top int, P, H, A, PH, PA *Report, now time.Time, loc *time.Location) string {
	T := messages.Leak
	var p page
	p.head(R, now, loc)
	p.spend(R, P)
	if H != nil && A != nil {
		p.line(T["origin_line"], "name", T["origin_human"], "total", H.TotalUSD, "leak", H.LeakUSD, "pct", pct(H))
		p.line(T["origin_line"], "name", T["origin_auto"], "total", A.TotalUSD, "leak", A.LeakUSD, "pct", pct(A))
		p.add(T["origin_note"])
	}
	if H != nil {
		p.add("", T["habits_title"])
		p.habits(H, PH)
	} else {
		p.add("", T["habits_title_all"])
		p.habits(R, P)
	}
	if A != nil && len(A.AutomationFixes) > 0 {
		p.add("", T["auto_title"])
		for _, f := range A.AutomationFixes {
			p.line(T["auto_line"], "label", f.Label, "cost", f.Cost, "leak", f.Leak)
			for _, tip := range f.Tips {
				p.add("      - " + tip)
			}
		}
	}
	p.causes(R, H, A)
	p.info(R)
	p.sessions(R, top, loc)
	p.add("", T["keys_note"])
	return p.String()
}

func (p *page) head(R *Report, now time.Time, loc *time.Location) {
	until := R.WindowEnd
	if now.Before(until) {
		until = now
	}
	title := py.Fill(messages.Leak["title"], "since", R.WindowStart.In(loc).Format("2006-01-02 15:04"), "until", until.In(loc).Format("2006-01-02 15:04 -0700"))
	if R.Tool != "all" {
		title += py.Fill(messages.Leak["only_tool"], "tool", messages.Tool[R.Tool])
	}
	p.add(title, messages.Money(config.Prices().Read), messages.WindowNote)
	if note := config.StalePricesNote(now); note != "" {
		p.add(note)
	}
}

func (p *page) spend(R, P *Report) {
	T := messages.Leak
	var tools []string
	for _, x := range R.ByTool {
		tools = append(tools, toolName(x[0].(string))+dollars(x[1]))
	}
	if len(tools) == 0 {
		p.add(T["spend_none"])
	} else {
		p.line(T["spend"], "total", R.TotalUSD, "by_tool", strings.Join(tools, " · "), "leak", R.LeakUSD, "pct", pct(R))
	}
	if P != nil && P.TotalUSD != 0 {
		p.line(T["prev"], "total", P.TotalUSD, "leak", P.LeakUSD, "pct", pct(P), "a", 100*pct(P), "b", 100*pct(R))
	}
}

// habits lists the habits by amount, each with its rate in the previous window (P may be nil).
func (p *page) habits(R, P *Report) {
	T := messages.Leak
	before := map[string]string{}
	if P != nil && P.TotalUSD != 0 {
		for _, h := range P.Habits {
			before[h.Habit] = py.Fill(T["habit_prev"], "v", h.Per100)
		}
	}
	habits := slices.Clone(R.Habits)
	slices.SortStableFunc(habits, func(a, b Habit) int { return cmp.Compare(b.USD, a.USD) })
	for _, h := range habits {
		if h.Count == 0 {
			continue
		}
		p.line(T["habit_line"], "label", h.Label, "n", h.Count, "usd", h.USD, "per100", h.Per100, "prev", before[h.Habit])
		if len(h.Where) > 0 {
			day, hour, project := h.Where["weekday"], h.Where["time"], h.Where["project"]
			p.line(T["habit_where"], "wd", day.Top, "wds", day.Share, "tb", hour.Top, "tbs", hour.Share, "pj", project.Top, "pjs", project.Share)
		}
		p.line(T["habit_change"], "tip", h.Tip)
	}
}

// causes lists the causes, split into direct (H) and automated (A) sessions when these are given.
func (p *page) causes(R, H, A *Report) {
	T := messages.Leak
	split := map[string]string{}
	title := T["causes_title"]
	if H != nil {
		title += T["causes_split"]
		for i, h := range H.Causes { // every report has the same causes
			var a Cause
			if A != nil {
				a = A.Causes[i]
			}
			split[h.Cause] = py.Fill(T["cause_split"], "hu", h.USD, "hn", h.Count, "au", a.USD, "an", a.Count)
		}
	}
	p.add("", title)
	for _, c := range R.Causes {
		p.line(T["cause_line"], "usd", c.USD, "n", c.Count, "label", c.Label, "extra", split[c.Cause])
	}
	for _, c := range R.Causes {
		if c.Cause == "reset_unknown" && c.Count != 0 {
			p.line(T["unknown_note"], "usd", c.USD)
		}
	}
}

func (p *page) info(R *Report) {
	T := messages.Leak
	p.add("", T["info_title"])
	if R.TotalUSD != 0 {
		p.line(T["info_subagent"], "usd", R.Info.Subagent, "share", R.Info.Subagent/R.TotalUSD)
	}
	p.line(T["info_partial"], "usd", R.Info.PartialMiss, "n", R.Info.PartialCount)
	if g := R.AgyGaps; len(g) == 3 {
		p.line(T["info_agy_gaps"], "a", g[0].USD, "na", g[0].Count, "b", g[1].USD, "nb", g[1].Count, "c", g[2].USD, "nc", g[2].Count)
	}
	if R.Info.Uncertain > 0 {
		p.line(T["info_uncertain"], "n", R.Info.Uncertain, "usd", R.Info.UncertainUSD)
	}
	for _, a := range R.Info.Assumed {
		p.line(T["info_assumed"], "n", a.Responses, "share", a.TokenShare, "model", a.Model, "fallback", a.PricedLike())
	}
}

// sessions lists the sessions with the largest leak, at most top of them, each with its three largest causes.
func (p *page) sessions(R *Report, top int, loc *time.Location) {
	T := messages.Leak
	p.add("", T["sessions_title"])
	n := 0
	for _, s := range R.Sessions {
		if s.Leak < 0.01 {
			continue
		}
		if n >= top {
			break
		}
		n++
		causes := pick(CauseKeys, func(k string) bool { return s.ByCause[k] >= 0.01 })
		slices.SortStableFunc(causes, func(a, b string) int { return cmp.Compare(s.ByCause[b], s.ByCause[a]) })
		var parts []string
		for _, k := range causes[:min(3, len(causes))] {
			parts = append(parts, messages.ShortCause[k]+dollars(s.ByCause[k]))
		}
		tag := ""
		if s.AutoShare > 0.5 {
			tag = T["tag_auto"]
		} else if s.AutoShare != 0 {
			tag = py.Fill(T["tag_mixed"], "share", s.AutoShare)
		}
		p.line(T["session_line"], "when", when(s, loc), "tag", tag, "tool", toolName(s.Tool), "project", s.Project,
			"leak", s.Leak, "cost", s.Cost, "parts", strings.Join(parts, ", "))
	}
}

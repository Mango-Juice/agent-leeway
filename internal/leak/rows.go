package leak

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// sums are amounts added up by name.
type sums map[string]*pipeline.Sum

func (s sums) add(name string, usd float64) {
	if s[name] == nil {
		s[name] = &pipeline.Sum{}
	}
	s[name].Add(usd)
}

func (s sums) of(name string) float64 {
	if x := s[name]; x != nil {
		return x.Total
	}
	return 0
}

// names are the names in alphabetical order.
func (s sums) names() []string { return slices.Sorted(maps.Keys(s)) }

func total[T any](rows []T, usd func(T) float64) float64 {
	var s pipeline.Sum
	for _, r := range rows {
		s.Add(usd(r))
	}
	return s.Total
}

// spendByTool is the spend per tool in the tool table's order (claude, codex, agy), any other name after.
func spendByTool(sw []Resp) (out [][2]any) {
	by := sums{}
	for _, r := range sw {
		by.add(r.Tool, r.WCost)
	}
	tools := by.names()
	slices.SortStableFunc(tools, func(a, b string) int { return config.ToolRank(a) - config.ToolRank(b) })
	for _, tool := range tools {
		out = append(out, [2]any{tool, py.Round(by.of(tool), 2)})
	}
	return out
}

func causeRows(ev []Event) (out []Cause) {
	usd, n := sums{}, map[string]int{}
	for _, e := range ev {
		usd.add(e.Cause, e.USD)
		n[e.Cause] += e.N
	}
	detail := resetDetail(ev)
	for _, k := range CauseKeys {
		text := messages.Causes[k]
		c := Cause{Cause: k, Label: text[0], USD: py.Round(usd.of(k), 2), Count: n[k]}
		if c.Count != 0 {
			c.Fix = py.Fill(text[1], "n", c.Count, "detail", detail)
		}
		out = append(out, c)
	}
	return out
}

// resetDetail says what came before the avoidable resets, the most frequent first (ties in order of first appearance).
func resetDetail(ev []Event) string {
	var events, out []string
	n := map[string]int{}
	for _, e := range ev {
		if e.Cause != "reset_known" {
			continue
		}
		if n[e.Event] == 0 {
			events = append(events, e.Event)
		}
		n[e.Event]++
	}
	slices.SortStableFunc(events, func(a, b string) int { return n[b] - n[a] })
	for _, k := range events {
		out = append(out, py.Fill(messages.EventCount, "name", cmp.Or(messages.Events[k], k), "n", n[k]))
	}
	return cmp.Or(strings.Join(out, ", "), messages.EventFallback)
}

// habit is one habit's row: its amount and count, and where it happens most (weekday, time of day, project; local time).
func (E *Events) habit(h HabitCauses, spend float64, loc *time.Location) Habit {
	text := messages.Habits[h.Key]
	row := Habit{Habit: h.Key, Label: text[0], Causes: h.Causes, Where: map[string]Where{}, Tip: text[1]}
	var all, auto pipeline.Sum
	places := map[string]sums{"weekday": {}, "time": {}, "project": {}}
	for _, e := range E.Ev {
		if !slices.Contains(h.Causes, e.Cause) {
			continue
		}
		all.Add(e.USD)
		row.Count += e.N
		if e.Origin == "auto" {
			auto.Add(e.USD)
			row.AutoCount += e.N
		}
		project := "?"
		if s, ok := E.Sessions[e.Key]; ok {
			project = s.Project
		}
		at := time.Unix(0, e.TS).In(loc)
		places["weekday"].add(messages.Weekdays[(int(at.Weekday())+6)%7], e.USD)
		places["time"].add(messages.HourBands[min(at.Hour()/6, 3)], e.USD)
		places["project"].add(project, e.USD)
	}
	if all.Total > 0 {
		for k, by := range places {
			row.Where[k] = topShare(by, all.Total)
		}
	}
	if spend != 0 {
		row.Per100 = py.Round(100*all.Total/spend, 3)
	}
	row.USD, row.AutoUSD = py.Round(all.Total, 2), py.Round(auto.Total, 2)
	return row
}

// topShare is the name with the largest amount and its share of all (ties: the alphabetically first).
func topShare(by sums, all float64) Where {
	names := by.names()
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(by.of(b), by.of(a)) })
	return Where{Top: names[0], Share: py.Round(by.of(names[0])/all, 3)}
}

// sessionRows are the sessions with a response or a leak in the window: leak, spend and the activity range, sorted by leak.
func (E *Events) sessionRows(capped map[string]float64, since int64) (out []SessionLeak) {
	type session struct {
		first, last     int64
		cost, leak, own pipeline.Sum // own: the leak of automated runs
		causes          sums
	}
	rows := map[string]*session{}
	get := func(key string) *session {
		if rows[key] == nil {
			rows[key] = &session{first: logs.NaT, last: logs.NaT, causes: sums{}}
		}
		return rows[key]
	}
	for _, e := range E.Ev {
		s := get(e.Key)
		s.causes.add(e.Cause, e.USD)
		s.leak.Add(e.USD)
		if e.Origin == "auto" {
			s.own.Add(e.USD)
		}
	}
	for _, r := range E.SW {
		s := get(r.Key)
		s.cost.Add(r.WCost)
		if s.first == logs.NaT || r.TS < s.first {
			s.first = r.TS
		}
		s.last = max(s.last, r.TS)
	}
	for _, key := range slices.Sorted(maps.Keys(rows)) {
		s := rows[key]
		row := SessionLeak{Key: key, ByCause: map[string]float64{}, Cost: s.cost.Total, First: s.first, Last: s.last,
			Start: logs.NaT, CappedFrom: capped[key]}
		for _, c := range CauseKeys {
			row.ByCause[c] = s.causes.of(c)
			row.Leak += row.ByCause[c]
		}
		if x, ok := E.Sessions[key]; ok {
			row.Tool, row.Project, row.Start = x.Tool, x.Project, x.Start
		}
		row.StartedBefore = row.Start != logs.NaT && row.Start < since
		if s.leak.Total != 0 {
			row.AutoShare = s.own.Total / s.leak.Total
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b SessionLeak) int { return cmp.Compare(b.Leak, a.Leak) })
	return out
}

// fillInfo fills the amounts told beside the leak.
func (R *Report) fillInfo(E *Events) {
	usd := func(r Resp) float64 { return r.WCost }
	R.Info.Subagent = py.Round(total(pick(E.SW, func(r Resp) bool { return r.Sub }), usd), 2)
	R.Info.PartialMiss = py.Round(total(E.Partial, func(p Partial) float64 { return p.Mid }), 2)
	R.Info.PartialCount = len(E.Partial)
	R.Info.Assumed = assumedPrices(E.SW)
	uncertain := pick(E.SW, func(r Resp) bool { return E.Uncertain[r.Key] })
	sessions := map[string]bool{}
	for _, r := range uncertain {
		sessions[r.Key] = true
	}
	R.Info.Uncertain, R.Info.UncertainUSD = len(sessions), py.Round(total(uncertain, usd), 2)
}

func agyGaps(sw []Resp) []AgyGap {
	gaps := []AgyGap{{Gap: "short"}, {Gap: "mid"}, {Gap: "long"}}
	for i := range gaps {
		g := &gaps[i]
		for _, r := range sw {
			if r.MissCost > 0 && r.Gap == g.Gap {
				g.USD += r.MissCost
				g.Count++
			}
		}
		g.USD = py.Round(g.USD, 2)
	}
	return gaps
}

// Assumed is one model whose responses were priced with a fallback row.
type Assumed struct {
	Tool       string
	Model      string
	Responses  int
	TokenShare float64
}

// PricedLike is the id of the price row that stood in for the model.
func (a Assumed) PricedLike() string {
	return config.Prices().FallbackRow(a.Tool).ID
}

// assumedPrices are the models without a price row, per tool: each tool has a fallback row of its own.
func assumedPrices(sw []Resp) []Assumed {
	type model struct{ name, tool string }
	var all int64
	by := map[model]*Assumed{}
	tokens := map[model]int64{}
	for _, r := range sw {
		all += r.Tokens
		if r.Assumed == "" {
			continue
		}
		k := model{r.Assumed, r.Tool}
		if by[k] == nil {
			by[k] = &Assumed{Tool: r.Tool, Model: r.Assumed}
		}
		by[k].Responses++
		tokens[k] += r.Tokens
	}
	var out []Assumed
	for k, a := range by {
		if all > 0 {
			a.TokenShare = float64(tokens[k]) / float64(all)
		}
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b Assumed) int { return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Tool, b.Tool)) })
	return out
}

// automationFixes are the leaks of automated runs by what started them, with what to change in its settings.
func automationFixes(ev []Event, sw []Resp) (out []AutoFix) {
	cost, leak := sums{}, sums{}
	for _, r := range sw {
		cost.add(r.Reason, r.WCost)
	}
	for _, e := range ev {
		leak.add(e.Reason, e.USD)
	}
	for _, reason := range leak.names() {
		if leak.of(reason) < 0.01 {
			continue
		}
		usd, n := sums{}, map[string]int{}
		for _, e := range ev {
			if e.Reason == reason {
				usd.add(e.Cause, e.USD)
				n[e.Cause] += e.N
			}
		}
		var tips []string
		tip := func(name string, times int, amount float64) {
			tips = append(tips, py.Fill(messages.AutoTips[name], "times", messages.Times(times), "usd", amount))
		}
		if usd["expiry"] != nil {
			tip("expiry", n["expiry"], usd.of("expiry"))
		}
		if loops := usd.of("repeat") + usd.of("fail"); loops >= 0.01 {
			tip("loops", n["repeat"]+n["fail"], loops)
		}
		if usd["reset_known"] != nil {
			tip("reset_known", n["reset_known"], usd.of("reset_known"))
		}
		if other := usd.of("reread") + usd.of("oversize") + usd.of("image"); other >= 0.01 {
			tip("other", 0, other) // names no number of times
		}
		out = append(out, AutoFix{Reason: reason, Label: cmp.Or(messages.Automation[reason], reason),
			Cost: py.Round(cost.of(reason), 2), Leak: py.Round(leak.of(reason), 2), Tips: tips})
	}
	slices.SortStableFunc(out, func(a, b AutoFix) int { return cmp.Compare(b.Leak, a.Leak) })
	return out
}

package report

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/secrets"
)

// Theme is a stored grouping (drift.GroupAll) checked against this report's events: member ids that do not exist here or
// belong to another tool are dropped, and it is kept only when two or more sessions are left. The report shows the
// members' stored quotes, never text of the grouping call except the label and the draft rule.
type Theme struct {
	Tool, Label, DraftRule string
	Events                 []*Event
	Sessions               int
	InFile                 bool // a member event cites a rule from an instruction file, also one outside the period
}

// themes maps the newest usable grouping of each tool onto the events of recs.
func themes(groups []py.Value, recs []*Record) []*Theme {
	if len(groups) == 0 {
		return nil
	}
	byID := map[string]*Event{}
	for _, r := range recs {
		for _, e := range r.Events {
			byID[r.Key+"#"+strconv.Itoa(e.Idx)] = e
		}
	}
	latest := drift.LatestGroups(groups)
	var out []*Theme
	for _, tool := range config.ToolNames() {
		for _, t := range latest[tool].Get("themes").A {
			if th := ValidTheme(t, byID); th != nil {
				out = append(out, th)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *Theme) int { return b.Sessions - a.Sessions })
	return out
}

// ValidTheme applies the validation rule to one stored theme (nil when it does not hold).
func ValidTheme(t py.Value, byID map[string]*Event) *Theme {
	th := &Theme{Tool: t.Get("tool").S, Label: strings.TrimSpace(secrets.Mask(t.Get("label").S)),
		DraftRule: strings.TrimSpace(secrets.Mask(t.Get("draft_rule").S)), InFile: t.Get(drift.InFileField).Truthy()}
	for _, id := range t.Get("events").A {
		if e := byID[id.S]; e != nil && e.Rec.Tool == th.Tool && !slices.Contains(th.Events, e) {
			th.Events = append(th.Events, e)
			th.InFile = th.InFile || e.InstrInFile()
		}
	}
	th.Sessions = sessionsOf(th.Events, anyEvent)
	if th.Sessions < 2 || th.Label == "" {
		return nil
	}
	return th
}

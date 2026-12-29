package report

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// CheckAgg is one in-depth check in numbers only, as stored: no text, no project names, no paths.
type CheckAgg struct {
	Tool        string         `json:"tool"`
	CheckedAt   time.Time      `json:"checked_at"`
	WindowStart time.Time      `json:"window_start"`
	WindowHours int            `json:"window_hours"`
	Checked     int            `json:"checked"`
	Base        int            `json:"base_in_window"` // of Checked, those that count for the rating (Record.InBase); Serious and Kinds count these; -1: a record of a version that kept none
	Serious     int            `json:"serious"`
	Kinds       map[string]int `json:"kinds"`
	AsBase      int            `json:"-"` // of this period's check, the sessions its record offers a later one to compare with (its saved Base); 0: it is no baseline, as its record has no Base or its counts were corrected
	InWindow    int            `json:"sessions_in_window"`
	Tier        string         `json:"tier"`
	Model       string         `json:"model"`
	Family      string         `json:"model_family"`
	Rubric      string         `json:"rubric"`
	Rule        int            `json:"most_recent"`            // the N most recent sessions not checked yet; 0 = all in the window
	Scope       string         `json:"scope"`                  // "all", or "project:<hash>"; "+auto" when automations were included
	First       time.Time      `json:"first_session,omitzero"` // left out when unknown
	Last        time.Time      `json:"last_session,omitzero"`
	Keys        []string       `json:"sessions"`
	Source      string         `json:"source,omitempty"`      // which log folders (a hash), so other folders never mix
	LastResult  float64        `json:"last_result,omitempty"` // when the newest result it knew of was made (Unix seconds)
}

var versionPart = regexp.MustCompile(`[-.]?\d+(?:[.-]\d+)*`)

// ModelFamily is a judging model without its version numbers.
func ModelFamily(tier, model string) string {
	m := drift.JudgedModel(tier, model)
	if m == "" {
		_, m, _ = strings.Cut(tier, ":")
	}
	m = strings.ToLower(versionPart.ReplaceAllString(m, ""))
	if p, _, ok := strings.Cut(tier, ":"); ok {
		return p + ":" + strings.Trim(m, "-.")
	}
	return strings.Trim(m, "-.")
}

func (c *CheckAgg) Count(recs []*Record) {
	c.Checked, c.Base, c.Serious, c.Kinds = len(recs), 0, 0, map[string]int{}
	for _, r := range recs {
		if !r.InBase() {
			continue
		}
		c.Base++
		if r.Serious() {
			c.Serious++
		}
		seen := map[string]bool{}
		for _, e := range r.Events {
			if k := e.Kind; k != "" && !seen[k] {
				seen[k] = true
				c.Kinds[k]++
			}
		}
	}
}

// PickCheck chooses the baseline of one tool's in-depth side: the most recent check before cur with the same selection
// rule, scope, window length, judging model family and rubric, at most 60 days old and sharing no session with cur. When
// none qualifies, why names the cause found on the most recent one that shares no session.
func PickCheck(cur *CheckAgg, recs []CheckAgg, now time.Time) (*CheckAgg, string, map[string]any) {
	earlier := filter(recs, func(r CheckAgg) bool {
		return r.Tool == cur.Tool && r.Source == cur.Source && r.CheckedAt.Before(cur.CheckedAt.Add(-CmpSessionSlack))
	})
	if len(earlier) == 0 {
		return nil, "cmp_first", nil
	}
	slices.SortStableFunc(earlier, func(a, b CheckAgg) int { return b.CheckedAt.Compare(a.CheckedAt) })
	keys := map[string]bool{}
	for _, k := range cur.Keys {
		keys[k] = true
	}
	why := func(r CheckAgg) (string, map[string]any) {
		switch {
		case now.Sub(r.CheckedAt) > CmpMaxAgeDays*24*time.Hour:
			return "cmp_why_old", map[string]any{"date": r.CheckedAt}
		case r.Scope != cur.Scope:
			return ScopeWhy(r.Scope, cur.Scope), nil
		case r.WindowHours != cur.WindowHours:
			return "cmp_why_window", map[string]any{"then": r.WindowHours / 24, "now": cur.WindowHours / 24}
		case r.Rule != cur.Rule:
			return "cmp_why_rule", nil
		case r.Family == cur.Family && r.Base < 0:
			return "cmp_why_counted", nil
		case r.Family != cur.Family || r.Rubric != cur.Rubric:
			return "cmp_why_judge", nil
		}
		return "", nil
	}
	first := "cmp_why_overlap"
	var firstArgs map[string]any
	for _, r := range earlier {
		if slices.ContainsFunc(r.Keys, func(k string) bool { return keys[k] }) {
			continue
		}
		w, a := why(r)
		if w == "" {
			return &r, "", nil
		}
		if first == "cmp_why_overlap" {
			first, firstArgs = w, a
		}
	}
	return nil, first, firstArgs
}

// ScopeWhy names how two scopes differ ("all" or "project:<hash>", each with "+auto" when automations were included):
// the projects first, then the automations.
func ScopeWhy(then, now string) string {
	pt, at := strings.CutSuffix(then, "+auto")
	pn, an := strings.CutSuffix(now, "+auto")
	switch {
	case pt != pn && pt == "all":
		return "cmp_why_scope_one"
	case pt != pn && pn == "all":
		return "cmp_why_scope_all"
	case pt != pn:
		return "cmp_why_scope_other"
	case at && !an:
		return "cmp_why_auto_then"
	case an && !at:
		return "cmp_why_auto_now"
	}
	return ""
}

// JudgeChange says which version of the same model family judged cur: a newer one (updated), or an older or unknown one
// (other).
func JudgeChange(cur, base *CheckAgg) (updated, other bool) {
	if cur.Model == base.Model {
		return false, false
	}
	updated = newerModel(cur.Model, base.Model)
	return updated, !updated
}

// DriftCompare is the in-depth side (nil when either side has fewer than CmpMinDetail rated sessions). The card line
// needs CmpMinPill on each side and the same exact judging model; its word, a significant change.
func DriftCompare(cur, base *CheckAgg) *CmpSide {
	if cur.Base < CmpMinDetail || base.Base < CmpMinDetail {
		return nil
	}
	c := &CmpSide{Now: float64(cur.Serious) / float64(cur.Base), Prev: float64(base.Serious) / float64(base.Base),
		NNow: cur.Base, NPrv: base.Base, Checked: cur.Checked, Base: BaseCheck, BaseAt: base.CheckedAt, BaseFrom: base.WindowStart,
		BaseTo: base.CheckedAt, Counts: true, State: "neutral"}
	c.Updated, c.OtherModel = JudgeChange(cur, base) // the detail only, with a note
	c.Pill = !c.Updated && !c.OtherModel && cur.Base >= CmpMinPill && base.Base >= CmpMinPill
	if Significant(cur.Serious, cur.Base, base.Serious, base.Base) {
		c.State = map[bool]string{true: "better", false: "worse"}[c.Now < c.Prev]
	}
	if cur.InWindow > cur.Checked || base.InWindow > base.Checked {
		c.InWindow = max(cur.InWindow, cur.Checked)
	}
	c.Rows = append(c.Rows, CmpRow{"SERIOUS", float64(cur.Serious), float64(base.Serious), cur.Base, base.Base})
	var kinds []CmpRow
	for _, k := range []string{"BROKE_CHAT", "BROKE_FILE", "RESERVED", "FALSE_DONE", "ASKED_ONLY", "MISTAKE", "PROMPT"} {
		x, y := cur.Kinds[k], base.Kinds[k]
		if x > 0 || y > 0 {
			kinds = append(kinds, CmpRow{k, float64(x), float64(y), cur.Base, base.Base})
		}
	}
	c.Rows = append(c.Rows, sortRows(kinds)...)
	return c
}

// Combine adds two tools' in-depth comparisons against the same check (one check run covering both tools).
func Combine(a, b *CheckAgg) *CheckAgg {
	out := *a
	out.Checked, out.Base, out.Serious, out.InWindow = a.Checked+b.Checked, a.Base+b.Base, a.Serious+b.Serious, a.InWindow+b.InWindow
	out.Kinds = map[string]int{}
	addTo(out.Kinds, a.Kinds)
	addTo(out.Kinds, b.Kinds)
	out.Keys = slices.Concat(a.Keys, b.Keys)
	if b.WindowStart.Before(out.WindowStart) {
		out.WindowStart = b.WindowStart
	}
	if b.CheckedAt.After(out.CheckedAt) {
		out.CheckedAt = b.CheckedAt
	}
	if a.Model != b.Model { // two judges: "same model" is decided per tool before combining
		out.Model = ""
	}
	return &out
}

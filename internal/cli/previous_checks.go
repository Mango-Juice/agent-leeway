package cli

import (
	"maps"
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// toolCheck is one tool's check in this report, the earlier one it compares with, and the comparison or why there is
// none.
type toolCheck struct {
	tool      string
	cur, base *report.CheckAgg
	side      *report.CmpSide
	why       string
	args      map[string]any
}

// inDepth is the in-depth side: per tool, the current checked sessions against the baseline check. Two tools are
// combined when both compare with one check run; otherwise the one that can be compared is named (no card line) and
// one line says why the other is not.
func (c *comparison) inDepth(judged []*report.Record, args map[string]any) (*report.CmpSide, string) {
	recs := loadChecks(c.cache)
	misled := givenUpSessions(c.all)
	var got []*toolCheck // of the tools with checked sessions: Claude Code, Codex
	for _, tool := range config.RecordedTools() {
		var mine []*report.Record
		for _, r := range judged {
			if r.Tool == tool {
				mine = append(mine, r)
			}
		}
		if len(mine) > 0 {
			got = append(got, c.compareTool(tool, mine, recs, misled))
		}
	}
	if len(got) == 0 {
		return nil, ""
	}
	if len(got) == 1 {
		dropSmallPromise(got[0], got[0].cur)
		return got[0].alone(args)
	}
	a, b := got[0], got[1]
	if oneRun(a.cur, b.cur) && a.cur.AsBase > 0 && b.cur.AsBase > 0 { // they will be compared together
		dropSmallPromise(a, a.cur, b.cur)
		dropSmallPromise(b, a.cur, b.cur)
	} else {
		dropSmallPromise(a, a.cur)
		dropSmallPromise(b, b.cur)
	}
	if oneRun(a.base, b.base) {
		return combined(a, b)
	}
	if a.side == nil && (b.side != nil || a.why == "") { // the one that was compared, else the one with a reason
		a, b = b, a
	}
	return a.besides(b, args)
}

// compareTool compares one tool's checked sessions with the most recent earlier check that is like theirs.
func (c *comparison) compareTool(tool string, mine []*report.Record, recs []report.CheckAgg, misled map[string]bool) *toolCheck {
	t := &toolCheck{tool: tool}
	if t.cur, t.why, t.args = c.currentCheck(tool, mine, recs, misled); t.cur == nil {
		return t
	}
	if t.base, t.why, t.args = report.PickCheck(t.cur, withoutMisledRubric(recs, misled), c.now); t.base == nil {
		return t
	}
	if t.side = report.DriftCompare(t.cur, t.base); t.side == nil {
		t.why = "cmp_why_few"
	}
	return t
}

// oneRun says whether two tools' checks were made in one run.
func oneRun(x, y *report.CheckAgg) bool {
	return x != nil && y != nil && x.CheckedAt.Sub(y.CheckedAt).Abs() < 2*time.Hour
}

// dropSmallPromise takes back "the next report compares with this check" when the checks that will be the baseline are
// too small for it.
func dropSmallPromise(t *toolCheck, base ...*report.CheckAgg) {
	if t.why != "cmp_first" {
		return
	}
	n := 0
	for _, c := range base {
		n += c.AsBase
	}
	if n < report.CmpMinDetail {
		t.why = ""
	}
}

// combined compares the totals of two tools whose baselines come from one check run (the thresholds apply to the
// totals).
func combined(a, b *toolCheck) (*report.CmpSide, string) {
	if drift.MixedRules([]string{a.cur.Rubric, b.cur.Rubric}) { // after --recheck of one tool
		return nil, "cmp_why_rules"
	}
	side := report.DriftCompare(report.Combine(a.cur, b.cur), report.Combine(a.base, b.base))
	if side == nil {
		return nil, "cmp_why_few"
	}
	aNew, aOther := report.JudgeChange(a.cur, a.base) // per tool, also for one too small to compare alone
	bNew, bOther := report.JudgeChange(b.cur, b.base)
	side.Updated, side.OtherModel = aNew || bNew, aOther || bOther
	side.Pill = side.Pill && !side.Updated && !side.OtherModel
	return side, ""
}

// alone is the comparison of t, or why there is none.
func (t *toolCheck) alone(args map[string]any) (*report.CmpSide, string) {
	if t.side == nil {
		maps.Copy(args, t.args)
		return nil, t.why
	}
	return t.side, ""
}

// besides is the comparison of t alone when other was checked too: no card line, the tool named in the detail, with why
// the other is not compared.
func (t *toolCheck) besides(other *toolCheck, args map[string]any) (*report.CmpSide, string) {
	side, why := t.alone(args)
	if side == nil {
		return nil, why
	}
	side.Tool, side.Pill = t.tool, false
	side.OtherWhy, side.OtherArgs = other.why, other.args
	if other.side != nil { // both comparable, but against checks made on different days
		side.OtherWhy = "cmp_why_other_day"
	}
	if side.OtherWhy != "" { // without a known reason none is given
		side.Other = other.tool
	}
	return side, ""
}

// checkedSince says whether a session of keys got a result after check c was saved: a later check was not saved
// (oneJudgeCovers), so c is an older judgment of this report's sessions and does not stand for them.
// A record of a version that did not keep LastResult was saved after every check of that version, so only results of
// a later rubric version are later. other: another model gave one of them; updated: one has another rubric version.
func checkedSince(c *report.CheckAgg, keys map[string]bool, all []py.Value) (since, other, updated bool) {
	for _, r := range all {
		if !keys[r.Get("key").S] || !drift.Succeeded(r) {
			continue
		}
		ts := drift.ResultTime(r)
		ver := r.Get("rubric_version").S
		if c.LastResult > 0 && ts > c.LastResult || c.LastResult == 0 && ver != c.Rubric && drift.CountsUnder(c.Rubric, ver) {
			since, other, updated = true, other || r.Get("tier").S != c.Tier, updated || ver != c.Rubric
		}
	}
	return since, other, updated
}

// countsMisled says whether a check's saved numbers may count a given-up judgment: it was made with a rubric version
// before the correction and has such a session.
func countsMisled(c *report.CheckAgg, misled map[string]bool) bool {
	return drift.BeforeCorrection(c.Rubric) && slices.ContainsFunc(c.Keys, func(k string) bool { return misled[k] })
}

// withoutMisledRubric is recs with no rubric version on the checks that count a given-up judgment, so that none of
// them is a baseline (cmp_why_judge): the corrected sessions would look like the user's improvement.
func withoutMisledRubric(recs []report.CheckAgg, misled map[string]bool) []report.CheckAgg {
	out := slices.Clone(recs)
	for i := range out {
		if countsMisled(&out[i], misled) {
			out[i].Rubric = ""
		}
	}
	return out
}

// currentCheck is this report's checked sessions of one tool as a check, taken from the check record that made them
// (the most recent record sharing a session with them): only that record's judge and rubric count, one result per
// session, through this report's own filters. nil, with a reason, when this report cannot stand for that check: its
// sessions checked with more than one version of the rules, no record ("" reason: nothing was stored), sessions
// checked with more than one model or again since that record, another scope or window.
func (c *comparison) currentCheck(tool string, mine []*report.Record, recs []report.CheckAgg, misled map[string]bool) (*report.CheckAgg, string, map[string]any) {
	keys := map[string]bool{}
	for _, r := range mine {
		keys[r.Key] = true
	}
	families, models := map[string]bool{}, map[string]bool{}
	var rules []string
	for _, r := range drift.Latest(c.all) { // the one that stands for each session, not one it replaced
		if keys[r.Get("key").S] {
			models[r.Get("tier").S] = true
			rules = append(rules, r.Get("rubric_version").S)
			families[report.ModelFamily(r.Get("tier").S, drift.ResultModel(r))] = true
		}
	}
	made := c.recordOf(tool, keys, recs)
	since, other, updated := false, false, false
	if made != nil {
		since, other, updated = checkedSince(made, keys, c.all)
	}
	switch {
	case drift.MixedRules(rules):
		return nil, "cmp_why_rules", nil
	case made == nil && len(models) < 2:
		return nil, "", nil
	case made == nil || len(families) > 1 || other:
		return nil, "cmp_why_mixed", nil
	case made.WindowHours != c.hours:
		return nil, "cmp_why_report_window", map[string]any{"then": made.WindowHours / 24, "now": c.hours / 24}
	case made.Scope != c.scope:
		return nil, "cmp_why_report_scope", nil
	case updated: // the same model, another rubric version
		return nil, "cmp_why_judge", nil
	case since:
		return nil, "", nil
	}
	judged := oneJudge(mine, made.Tier, made.Rubric)
	cur := *made
	if countsMisled(made, misled) { // counted again here without them: comparable with no saved check
		cur.Rubric = made.Rubric + " corrected"
	}
	if cur.AsBase = 0; cur.Rubric == made.Rubric {
		cur.AsBase = max(made.Base, 0)
	}
	cur.Count(judged)
	cur.Keys = nil
	for _, r := range judged {
		cur.Keys = append(cur.Keys, r.Key)
	}
	cur.InWindow = max(c.inWin[tool], cur.Checked)
	return &cur, "", nil
}

// recordOf is the check record that made the results of these sessions: the most recent one sharing a session with them.
func (c *comparison) recordOf(tool string, keys map[string]bool, recs []report.CheckAgg) (made *report.CheckAgg) {
	for i := range recs {
		r := &recs[i]
		if r.Tool == tool && r.Source == c.src[tool] && slices.ContainsFunc(r.Keys, func(k string) bool { return keys[k] }) &&
			(made == nil || r.CheckedAt.After(made.CheckedAt)) {
			made = r
		}
	}
	return made
}

package cli

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// printPlan says what the run would judge, with which models, where the sessions go and what it costs.
func (r *driftRun) printPlan() (int, bool) {
	r.planScope()
	r.planDestination()
	r.planLeftOut()
	r.listSessions()
	r.planContents()
	r.planCost()
	return 0, false
}

// planScope says how many sessions are judged, by which rules and models, and how many the window has.
func (r *driftRun) planScope() {
	scope, limit := messages.Drift["scope_all"], ""
	if !r.o.includeAuto {
		scope = messages.Drift["scope_direct"]
	}
	if r.o.maxSessions > 0 {
		limit = py.Fill(messages.Drift["limit"], "n", r.o.maxSessions)
	}
	n := len(r.todo) // the sessions this run would judge (judged ones are skipped, said below)
	if r.o.groupOnly {
		n = len(r.items)
	}
	r.say("head", "n", n, "scope", scope, "limit", limit, "ver", r.rb.Version)
	perTool, key := r.countTools(), "by_tool"
	if r.o.tool == "agy" {
		key = "by_tool_agy_only"
	} else if r.agyRead {
		key = "by_tool_agy"
	}
	r.say(key, "claude", perTool["claude"], "codex", perTool["codex"], "agy", perTool["agy"])
	if drift.JudgeCmd() == "" {
		toJudge := slices.DeleteFunc(config.ToolNames(), func(t string) bool { return countTool(r.todo, t) == 0 })
		key := "judge_model"
		if len(toJudge) > 1 { // say which tool
			key = "judge_model_tool"
		}
		for _, t := range toJudge {
			r.say(key, "tool", messages.Tool[t], "name", modelLabel(r.tiers[t]))
		}
	}
	if l := r.earlierLine(); l != "" {
		say(r.errw, l)
	}
}

// planDestination says where Antigravity CLI sessions go, and what that means (consent text).
func (r *driftRun) planDestination() {
	n := countTool(r.todo, "agy")
	if n == 0 {
		return
	}
	if p := judgeProvider(r.tiers["agy"]); p == "agy" { // chosen by the user: the check note first, every time
		say(r.errw, messages.Drift["agy_notice"]+" "+py.Fill(messages.Drift["agy_consent_agy"], "n", n))
	} else {
		r.say("agy_consent_ext", "n", n, "provider", config.ToolCompany(p), "cli", messages.Tool[p])
	}
}

// planLeftOut says which of the window's sessions this run does not judge, or judges again, and why.
func (r *driftRun) planLeftOut() {
	for _, t := range config.ToolNames() {
		if n := r.leftOut[t]; n > 0 {
			r.say("left_out", "n", n, "tool", messages.Tool[t])
		}
	}
	for _, l := range drift.PlanLines(len(r.all)+len(r.callers), r.pendingTotal, r.o.maxSessions, r.todo, r.o.budget) {
		say(r.errw, l)
	}
	if r.agyCap > 0 {
		r.say("cut_agy", "k", r.agyCap, "total", r.agyPending)
	}
	if r.nAgain == 1 {
		r.say("plan_again.one", "n", 1)
	} else if r.nAgain > 1 {
		r.say("plan_again", "n", r.nAgain)
	}
	r.sayCallerLeftOut(r.done)
	if r.nCopies > 0 {
		r.say("copies_left_out", "n", r.nCopies)
	}
}

// planContents says what goes with each session.
func (r *driftRun) planContents() {
	if r.o.tool != "agy" {
		r.say("includes_instructions")
	}
	r.say("includes_notes")
	if countTool(r.todo, "agy") > 0 && !r.o.noCurrent {
		r.say("includes_instructions_agy")
	}
}

// planCost gives the estimate, and what may make it wrong.
func (r *driftRun) planCost() {
	for _, l := range r.lines {
		say(r.errw, l)
	}
	if len(r.todo) > 0 {
		r.say("est_upper")
	}
	if len(r.todo) > 20 && !slices.ContainsFunc(r.everRead, drift.Succeeded) { // nothing checked before
		r.say("start_smaller")
	}
	prices := config.Prices()
	if days, stale := config.Staleness(prices.Read, r.now); stale {
		r.say("stale_prices", "days", days, "read", prices.Read)
	} else if id, end := prices.EndedPromotion(r.now); id != "" {
		r.say("ended_promo", "model", id, "date", end)
	}
}

// earlierLine says how many of the sessions already checked were judged with earlier rules, as this run adds results of
// the rules in use to them, or that the rubric in use is an old copy; "" when this run adds none, or judges all of those
// again (--recheck).
func (r *driftRun) earlierLine() string {
	if len(r.todo) == 0 {
		return ""
	}
	todo := map[string]bool{}
	for _, it := range r.todo {
		todo[it.Key] = true
	}
	done := drift.DoneIDs(r.results())
	var vers []string
	for _, x := range drift.Latest(drift.ResultsOf(r.results(), r.all)) {
		if k := x.Get("key").S; !todo[k] && drift.IsDoneAnyModel(done, k, r.rb.Version, r.rb.Settings) { // not one a later run judges
			vers = append(vers, x.Get("rubric_version").S)
		}
	}
	note, key := drift.NoteOnRules(vers, r.rb.Version, true), "earlier_rules"
	if r.o.recheck { // the advice to use --recheck is already followed: the limit leaves these for the next one
		key = "earlier_rules_left"
	}
	switch {
	case note.Copy != "":
		return py.Fill(messages.ReportText[config.Language(r.o.lang)]["w_old_rubric"], "v", note.Copy) + "."
	case note.N == 0:
		return ""
	case note.N == 1:
		key += ".one"
	}
	return py.Fill(messages.Drift[key], "n", note.N, "of", len(vers), "v", note.Names, "cmd", recheckCmd(r.o))
}

// listSessions shows what the run would send: date, tool, project and approximate size of each session.
func (r *driftRun) listSessions() {
	bodies := map[string]string{}
	for _, it := range r.todo {
		bodies[it.Key] = it.Body
	}
	n := 0
	for _, s := range r.sel {
		body, ok := bodies[s.Key]
		if !ok {
			continue
		}
		if n == 40 {
			r.say("list_more", "n", len(r.todo)-40)
			break
		}
		n++
		r.say("list_line", "date", time.Unix(0, s.Last).In(time.Local).Format("2006-01-02"), "tool", messages.Tool[s.Tool],
			"project", s.Project, "ktok", float64(py.Len(body))/drift.CharsPerTokenEst/1000, "kb", float64(len(body))/1024)
	}
	r.countProjects()
}

// countProjects counts every session to judge by project (the list stops at 40), so an agent can sum up all of them.
func (r *driftRun) countProjects() {
	by := map[string]int{}
	for _, it := range r.todo {
		by[it.Project]++
	}
	if len(by) == 0 {
		return
	}
	names := slices.SortedFunc(maps.Keys(by), func(a, b string) int {
		return cmp.Or(cmp.Compare(by[b], by[a]), cmp.Compare(a, b))
	})
	shown := len(names)
	if shown > 9 {
		shown = 8
	}
	var parts []string
	rest := len(r.todo)
	for _, p := range names[:shown] {
		parts = append(parts, py.Fill(messages.Drift["by_project_one"], "project", p, "n", by[p]))
		rest -= by[p]
	}
	if shown < len(names) {
		parts = append(parts, py.Fill(messages.Drift["by_project_rest"], "k", len(names)-shown, "n", rest))
	}
	r.say("by_project", "n", len(r.todo), "list", strings.Join(parts, " · "))
}

// groupingPlan is the plan of the grouping step (one call per provider after judging, under the same agreement): which
// tools are grouped, and whether grouping alone is needed when nothing is left to judge.
func (r *driftRun) groupingPlan() (int, bool) {
	r.gTiers = map[string]string{}
	recs, stored := r.groupRecs(), drift.LoadGroups(r.cache)
	var state, names []string
	est, key := 0.0, "grouping_plan"
	for _, t := range config.GroupedTools() {
		tier, judged := r.tiers[t]
		if !judged {
			continue
		}
		if !r.groupOn[t] {
			state = append(state, messages.Tool[t]+" "+messages.Drift["state_off"])
			continue
		}
		state = append(state, messages.Tool[t]+" "+messages.Drift["state_on"])
		r.gTiers[t] = tier
		n := 0
		for _, s := range r.sel {
			if s.Tool == t {
				n++
			}
		}
		if n == 0 {
			continue
		}
		usd, ok := drift.GroupEstimateUSD(tier, n, r.now)
		if est += usd; !ok {
			key = "grouping_plan_unpriced"
		}
		names = append(names, messages.Tool[t])
		r.mayGroup = r.mayGroup || countTool(r.todo, t) > 0
		if evs := drift.GroupInput(recs, t); drift.Groupable(evs) {
			h := drift.GroupHash(tier, drift.GroupPrompt(evs))
			r.needGroup = r.needGroup || !slices.ContainsFunc(stored, func(g py.Value) bool {
				return g.Get("input_hash").S == h && !g.Get("error").Truthy()
			})
		}
	}
	r.mayGroup = r.mayGroup || r.needGroup
	if len(state) > 0 { // Antigravity CLI sessions are not grouped (yet)
		r.say("grouping_state", "state", strings.Join(state, ", "))
	}
	if r.o.groupOnly && len(r.gTiers) == 0 {
		r.say("grouping_none_on")
		return 0, true
	}
	if len(names) > 0 {
		r.say(key, "n", len(names), "tools", strings.Join(names, ", "), "usd", est)
	}
	return 0, false
}

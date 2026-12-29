package cli

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// judge writes the inputs when asked, asks before judging (or ends a dry run), judges, and groups.
func (r *driftRun) judge() (int, bool) {
	o := r.o
	say(r.errw, privacyLine(countTool(r.todo, "agy") > 0))
	if o.writeInputs != "" {
		n, err := drift.WriteInputs(o.writeInputs, r.todo, r.rb)
		if err != nil {
			return r.fail(err, 1)
		}
		r.say("inputs_written", "n", n, "dir", o.writeInputs)
	}
	if len(r.todo) == 0 && !r.needGroup {
		r.say("nothing")
		return 0, false
	}
	if o.dryRun {
		r.say("dry_run")
		r.say("scope_change")
		return 0, true
	}
	if !o.yes {
		if rc, end := r.ask(); end {
			return rc, true
		}
	}
	ctx, stop := notifyContext()
	defer stop()
	if o.debugLog || os.Getenv("LEEWAY_DEBUG") == "1" {
		if p, err := drift.EnableDebug(filepath.Join(r.cache, "debug")); err == nil {
			r.say("debug_on", "path", p)
		}
	}
	var res drift.Outcome
	if len(r.todo) == 0 {
		r.say("nothing")
	} else if res = r.judgeSessions(ctx); res.Refused != "" {
		stop() // the next model may be asked for: Ctrl-C ends the question
		return r.modelRefused(res), true
	}
	if res.Failed || res.StoppedReason != "" {
		if p := drift.DebugPath(); p != "" {
			r.say("debug_at", "path", p)
		} else {
			r.say("debug_hint")
		}
	}
	// grouping runs unless it is switched off or judging stopped for a limit, a setup problem or a cancel
	if len(r.gTiers) > 0 && !res.Failed && ctx.Err() == nil {
		r.group(ctx, res.Spent)
	}
	return 0, false
}

// privacyLine is the privacy note of a check; when Antigravity CLI sessions are judged, it says where they go.
func privacyLine(agy bool) string {
	if agy {
		return messages.PrivacyAgy
	}
	return messages.Privacy
}

// group groups the judged problems by meaning. spent is what judging took of the budget.
func (r *driftRun) group(ctx context.Context, spent float64) {
	r.reread()
	g := drift.GroupAll(ctx, r.cache, r.groupRecs(), r.gTiers, drift.Options{Timeout: r.o.timeout, Budget: r.o.budget, CLIVersions: r.versions}, spent)
	for _, l := range g.Lines {
		say(r.errw, l)
	}
	if g.Unsaved {
		r.rc = 1
	}
}

// ask asks for the agreement to judge, in a terminal.
func (r *driftRun) ask() (int, bool) {
	if !isTerminal(os.Stdin) {
		r.say("need_yes")
		return 2, true
	}
	fmt.Fprint(r.errw, messages.Drift["ask"])
	ans, err := bufio.NewReader(os.Stdin).ReadString('\n')
	ans = strings.ToLower(strings.TrimSpace(ans))
	if err != nil && ans == "" {
		r.say("need_yes")
		return 2, true
	}
	if ans != "y" && ans != "yes" {
		r.say("cancelled")
		return 0, true
	}
	return 0, false
}

// judgeSessions judges the sessions, says how it went and saves the check's record for later comparisons.
func (r *driftRun) judgeSessions(ctx context.Context) drift.Outcome {
	o := r.o
	start := float64(time.Now().UnixNano()) / 1e9 // results written from here on are this run's
	res := drift.JudgeAll(ctx, r.cache, r.todo, r.rb, drift.Options{Concurrency: o.concurrency, Timeout: o.timeout, Budget: o.budget, CLIVersions: r.versions,
		Log: func(s string) { say(r.errw, s) }})
	reason := ""
	if res.StoppedReason != "" {
		reason = py.Fill(messages.Drift["stopped"], "reason", res.StoppedReason)
	}
	r.say("judged", "n", res.Done, "usd", res.Spent, "reason", reason)
	if res.Done > 0 {
		tiers := map[string]string{}
		for _, it := range r.todo {
			tiers[it.Tool] = r.tiers[it.Tool]
		}
		r.saveCheckRecords(tiers, start)
	}
	if res.Unsaved { // the same command would stop at the same place, after another paid call
		r.say("resume_hint_unsaved")
	} else if res.StoppedReason != "" {
		r.say("resume_hint")
	}
	if res.Failed {
		r.rc = 1
	}
	return res
}

// modelRefused is a run whose judging model the CLI refused: the refusal is remembered and the next model named, and
// asked for in a terminal. For agy the user chooses the model.
func (r *driftRun) modelRefused(res drift.Outcome) int {
	t := judgeProvider(res.Refused)
	if t == "agy" {
		if res.RefusedTaken {
			r.say("agy_model_other", "done", res.Done)
		} else {
			r.say("agy_model_not_taken", "model", drift.ModelName(res.Refused), "done", res.Done)
		}
		return 4
	}
	drift.MarkUnavailable(r.cache, t, r.versions[t], res.Refused)
	cands := expectedCandidates(t, r.versions[t], r.cache)
	if len(cands) == 0 {
		r.say("no_model_left", "tool", messages.Tool[t])
		return 4
	}
	model := nextModel(r.o.model, res.Refused, cands[0])
	r.say("model_next", "name", modelLabel(cands[0].Tier), "done", res.Done, "cmd", followUp(r.o, model))
	if !r.o.yes && isTerminal(os.Stdin) { // the dry run of the next model, then the usual approval question
		o2 := *r.o
		o2.model = model
		return runDrift(&o2, r.out, r.errw, r.quietSummary)
	}
	return 4
}

// groupRecs are the stored results to group, those of the selected sessions, each finding counted once, as in the
// report: what a copy shares with the conversation running this command counts there, though that one is not grouped.
func (r *driftRun) groupRecs() []py.Value {
	recs, _ := r.copies.Results(r.results(), slices.Concat(r.sel, r.callers))
	return drift.ResultsOf(recs, r.sel)
}

// printSummary is the result of the run: its verdicts and the terminal summary of the report.
func (r *driftRun) printSummary() {
	all := r.copies.LoadResults(r.cache)
	read := r.copies.ReadSince(all, r.since, r.now)
	sel := shownSessions(r.o, r.tb, r.copies, read, r.tools, r.since, r.now)
	once, unplaced := r.copies.Results(read, sel)
	recs := drift.ResultsInOrder(once, sel)
	if unplaced > 0 {
		r.say("copies_unplaced", "n", unplaced)
	}
	sum := drift.Summarize(recs)
	if sum.Sessions == 0 {
		say(r.out, messages.Drift["none_judged"])
		return
	}
	extra := "" // partly judged sessions and a custom rubric
	if sum.Partial > 0 {
		extra = py.Fill(messages.Drift["result_partial"], "n", sum.Partial)
	}
	if sum.Custom > 0 {
		extra += messages.Drift["result_custom"]
	}
	say(r.out, py.Fill(messages.Drift["result"], "n", sum.Sessions, "verdicts", verdictCounts(sum.Verdicts), "defects", sum.Defects,
		"models", judgeModels(recs, sum.Models), "extra", extra))
	groups := shownGroups(drift.MarkFileRules(drift.LoadGroups(r.cache), all), recs, r.groupOn)
	m := newModel(nil, recs, config.Language(r.o.lang), r.now, r.since, 0, groups, r.leftOut, r.errw)
	m.InWindow = len(sel)
	m.NoteRules(r.rb.Version, recheckCmd(r.o))
	say(r.out, "")
	fmt.Fprint(r.out, py.ReplaceSurrogates(report.NewStory(m).Terminal(""), "�"))
}

// shownGroups keeps the stored groupings of the tools whose grouping is on: themes from a tool whose grouping is
// off are never shown, even if they were stored earlier, nor is a theme's member whose record
// is no longer the one shown (CurrentGroups).
func shownGroups(groups, records []py.Value, on map[string]bool) []py.Value {
	var out []py.Value
	for _, g := range drift.CurrentGroups(groups, records) {
		if on[g.Get("tool").S] {
			out = append(out, g)
		}
	}
	return out
}

func verdictCounts(n map[string]int) string {
	var parts []string
	for _, k := range slices.SortedFunc(maps.Keys(n), func(a, b string) int {
		return cmp.Or(cmp.Compare(report.VerdictRank(a), report.VerdictRank(b)), cmp.Compare(a, b))
	}) {
		parts = append(parts, fmt.Sprintf("%s %d", cmp.Or(messages.Verdict[k], k), n[k]))
	}
	return strings.Join(parts, ", ")
}

// judgeModels are the judging models of the records, by tool (Claude Code, Codex, Antigravity CLI), then name. A
// model that judges several tools' sessions goes with the first of those tools.
func judgeModels(recs []py.Value, models map[string]int) string {
	rank := map[string]int{}
	for m := range models {
		rank[m] = len(config.Tools)
	}
	for _, r := range recs {
		m := drift.ResultJudge(r)
		rank[m] = min(rank[m], config.ToolRank(r.Get("tool").S))
	}
	return strings.Join(slices.SortedFunc(maps.Keys(models), func(a, b string) int {
		return cmp.Or(cmp.Compare(rank[a], rank[b]), cmp.Compare(a, b))
	}), ", ")
}

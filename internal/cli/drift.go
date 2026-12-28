package cli

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

func init() {
	register(command{name: "drift", help: "in-depth check: judge sessions with the rubric through each provider's official CLI (asks first)", run: func(a []string, o, e io.Writer) int { return cmdDrift(a, o, e, false) }})
	register(command{name: "report", help: "combined leak + drift report (terminal summary + Markdown/HTML files)", run: cmdReport})
	register(command{name: "rubric", help: "show the rubric file and settings S1..S10, or copy it for editing", run: cmdRubric})
}

type driftOpts struct {
	logOpts
	setFlags    [][2]string // the flags given on the command line (name, value; "" for a bool), for a follow-up command
	recheck     bool
	project     string
	includeAuto bool
	maxSessions int
	budget      float64
	model       string
	rubric      string
	settings    string
	noCurrent   bool
	agyUnlock   bool
	yes         bool
	dryRun      bool
	concurrency int
	timeout     time.Duration
	writeInputs string
	debugLog    bool
	noGroup     bool
	groupOnly   bool
	grouping    string
	store       *compareStore // this run's comparison records (salt once, a failed write said once)
}

func addDrift(fs *flag.FlagSet, o *driftOpts) {
	fs.StringVar(&o.project, "project", "", "only projects whose name contains this text")
	fs.BoolVar(&o.includeAuto, "include-auto", false, "also judge automation sessions (default: direct conversations only)")
	fs.IntVar(&o.maxSessions, "max-sessions", drift.DefaultMaxSessions, "judge at most this many sessions not judged yet, most recent first (0 = all sessions in the window; default 50, and 30 for Antigravity CLI sessions)")
	fs.Float64Var(&o.budget, "budget", 0, "optional spending cap for this run (USD at list prices), checked before each call starts; unset = no dollar limit")
	fs.StringVar(&o.model, "model", "", "judging models, e.g. claude=opus,codex=gpt-6.2-astra (a session is judged only by its own provider; Antigravity CLI sessions only when a judge is chosen for them: agy=agy for agy itself, or agy=claude / agy=codex)")
	fs.StringVar(&o.rubric, "rubric", "", "rubric file (default: settings.json \"rubric\", else the bundled rubric)")
	fs.StringVar(&o.settings, "settings", "", "JSON file overriding S1..S10")
	fs.BoolVar(&o.noCurrent, "no-current-instructions", false, "do not add the current instruction files to Claude sessions")
	fs.BoolVar(&o.yes, "yes", false, "skip the cost confirmation")
	fs.BoolVar(&o.dryRun, "dry-run", false, "show the estimate only; judge nothing")
	fs.IntVar(&o.concurrency, "concurrency", 3, "judge calls running at the same time")
	fs.BoolVar(&o.groupOnly, "group-only", false, "judge nothing; run only the grouping step on the sessions already judged in the window")
	fs.StringVar(&o.grouping, "grouping", "", "turn the grouping step on or off per tool, e.g. claude=off or codex=off (default: on for both; settings.json \"grouping\")")
	fs.BoolVar(&o.noGroup, "no-grouping", false, "skip the grouping step (after judging, one call per provider that groups the problems by meaning)")
	fs.BoolVar(&o.agyUnlock, "agy-unlock", false, "record that agy judging is allowed again after it was refused because a judge run ran a tool or ran in another permission mode (check why first), then end: nothing is judged in the same command, and not with --dry-run")
	fs.BoolVar(&o.recheck, "recheck", false, "check sessions again that only another model or Leeway's earlier rules checked (by default a session is checked once); those this model already checked under the current rules are skipped")
	fs.BoolVar(&o.debugLog, "debug-log", false, "write a diagnostics file of the judge calls (CLI version, arguments, exit status, stderr, event types; no prompt or session text) under the cache folder; also LEEWAY_DEBUG=1")
	fs.StringVar(&o.writeInputs, "write-inputs", "", "write the exact judge input of each session (and the system prompt) to this folder, to read before agreeing")
	fs.DurationVar(&o.timeout, "timeout", drift.DefaultTimeout, "time limit per judge call (the call and everything it started are ended)")
}

func parseModels(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "agy" && slices.Contains(config.ToolNames(), v) {
			// Antigravity CLI sessions judged by another provider's expected model (or agy's default)
		} else if !strings.Contains(v, ":") {
			v = k + ":" + v
		}
		out[k] = v
	}
	return out
}

func loadRubric(o *driftOpts) (*drift.Rubric, error) {
	rb, err := drift.LoadRubric(drift.RubricPath(o.rubric))
	if err != nil {
		return nil, err
	}
	rb.Settings = rb.Settings.ApplyOverrides(config.UserSettings().RubricSettings)
	if o.settings != "" {
		ov, err := drift.LoadOverrides(o.settings)
		if err != nil {
			return nil, err
		}
		rb.Settings = rb.Settings.ApplyOverrides(ov)
	}
	return rb, nil
}

func say(w io.Writer, s string) { fmt.Fprintln(w, py.ReplaceSurrogates(s, "�")) }

func verdictCounts(D py.Value) string {
	v := D.Get("verdicts")
	rank := map[string]int{}
	for i, k := range drift.Verdicts { // a fixed order, the rubric's (R11), not the order the records came in
		rank[k] = i
	}
	idx := make([]int, len(v.O.Keys))
	for i := range idx {
		idx[i] = i
	}
	r := func(k string) int {
		if x, ok := rank[k]; ok {
			return x
		}
		return len(rank)
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ka, kb := v.O.Keys[idx[a]], v.O.Keys[idx[b]]
		if ra, rb := r(ka), r(kb); ra != rb {
			return ra < rb
		}
		return ka < kb
	})
	var parts []string
	for _, i := range idx {
		k := v.O.Keys[i]
		l := k
		if x, ok := messages.Verdict[k]; ok {
			l = x
		}
		parts = append(parts, l+" "+py.PyStr(v.O.Vals[i]))
	}
	return strings.Join(parts, ", ")
}

// judgeModels are the judging models of the records, by tool (Claude Code, Codex, Antigravity CLI), then name. A
// model that judges several tools' sessions (opus for Claude Code and, with agy=claude, Antigravity CLI sessions)
// goes with the first of those tools.
func judgeModels(recs []py.Value, D py.Value) string {
	best := map[string]int{}
	for _, r := range recs {
		m := drift.ResultJudge(r)
		x := config.ToolRank(r.Get("tool").S)
		if b, seen := best[m]; !seen || x < b {
			best[m] = x
		}
	}
	r := func(m string) int {
		if x, ok := best[m]; ok {
			return x
		}
		return len(config.Tools)
	}
	ms := append([]string(nil), D.Get("models").O.Keys...)
	sort.SliceStable(ms, func(a, b int) bool {
		if ra, rb := r(ms[a]), r(ms[b]); ra != rb {
			return ra < rb
		}
		return ms[a] < ms[b]
	})
	return strings.Join(ms, ", ")
}

func cmdDrift(args []string, out, errw io.Writer, quietSummary bool) int {
	fs := flag.NewFlagSet("drift", flag.ContinueOnError)
	fs.SetOutput(errw)
	var o driftOpts
	o.store = newCompareStore(errw)
	addCommon(fs, &o.logOpts)
	addDrift(fs, &o)
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	o.setFlags = givenFlags(fs, nil)
	if !o.checkTool(errw) {
		return 2
	}
	return runDrift(&o, out, errw, quietSummary)
}

// driftRun is one run of drift (and of the judging part of report): each step's findings, for the steps after it.
type driftRun struct {
	o            *driftOpts
	out, errw    io.Writer
	quietSummary bool
	T            map[string]string
	rc           int // the exit code when the run goes to the end

	now, since time.Time
	lo         logOpts // the log options the logs were read with
	tb         *pipeline.Tables
	copies     *drift.Copies
	tools      []string // the tools whose sessions are judged

	tiers              map[string]string // tool -> judging tier (agy left out when its judging is off)
	userSet            map[string]bool   // --model or settings.json "judge" chose the model: no automatic choice
	agyNoModel, agyOff bool              // "agy=" names no model; no judge chosen for Antigravity CLI sessions

	groupOn    map[string]bool
	rb         *drift.Rubric
	cache      string
	agyBlocked string // why agy judging is refused ("" when it is not)

	all, callers, sel []drift.Selected // the window's sessions, the calling conversation, the ones to judge
	selectedTotal     int              // the window's sessions, the calling conversation included
	nCopies           int              // sessions left out as copies of another (not in selectedTotal)

	versions                         map[string]string // judge CLI -> version
	items, todo                      []drift.Item      // the judge inputs, and the ones this run judges
	done                             map[string]bool   // judged already
	lines                            []string          // the estimate's lines
	pendingTotal, agyCap, agyPending int
	nAgain                           int // of pendingTotal, those checked before whose log reads differently now (drift.Outdated)

	stored    []py.Value        // results.jsonl as last read before judging (see results)
	everRead  []py.Value        // stored with the results that read nothing of the window
	leftOut   map[string]int    // other tools' sessions read but not judged (tool -> count)
	gTiers    map[string]string // the judged tools whose grouping is on
	needGroup bool              // nothing left to judge, but grouping is to run
}

func runDrift(o *driftOpts, out, errw io.Writer, quietSummary bool) int {
	messages.SetLang(config.Language(o.lang))
	if o.agyUnlock { // only records the release: nothing is judged in the same command
		return agyUnlock(o, errw)
	}
	r := &driftRun{o: o, out: out, errw: errw, quietSummary: quietSummary, T: messages.Drift}
	// each step says what it found to the steps after it; a step that ends the run gives its exit code
	for _, step := range []func() (int, bool){r.readLogs, r.chooseTiers, r.loadRules, r.agyRefusal, r.splitSessions,
		r.preflightJudges, r.limitSessions, r.printPlan, r.groupingPlan, r.judge} {
		if rc, stop := step(); stop {
			return rc
		}
	}
	if !quietSummary {
		r.printSummary()
	}
	return r.rc
}

// agyUnlock is --agy-unlock: it records that agy judging is allowed again, and judges nothing.
func agyUnlock(o *driftOpts, errw io.Writer) int {
	T := messages.Drift
	if o.dryRun {
		say(errw, T["agy_unlock_dry"])
		return 2
	}
	drift.AgyCache = o.cacheDir()
	res, err := drift.AgyUnlock()
	if err != nil {
		say(errw, fmtT(T["agy_log_unreadable"], "msg", err.Error()))
		return 1
	}
	if len(res.Released) == 0 {
		say(errw, T["agy_unlock_none"])
		return 0
	}
	say(errw, fmtT(T["agy_unlock_list"], "n", len(res.Released)))
	for _, f := range releasedInOrder(res.Released) {
		say(errw, fmtT(T["agy_unlock_item"], "id", f.ID, "at", f.At, "kind", T["agy_refusal_"+f.Kind], "v", f.Version))
	}
	if len(res.Failed) > 0 {
		sayUnwritten(errw, res.Failed)
		if len(res.Written) == 0 {
			return 1
		}
		k := "agy_unlock_partial"
		if res.DefaultWritten {
			k = "agy_unlock_in_default"
		}
		say(errw, fmtT(T[k], "paths", strings.Join(res.Written, ", ")))
		return 1
	}
	say(errw, T["agy_unlocked"])
	return 0
}

// readLogs reads the logs of the window and of the one before it, and names the tools to judge.
func (r *driftRun) readLogs() (int, bool) {
	o, T, errw := r.o, r.T, r.errw
	if o.timeout <= 0 {
		say(errw, T["timeout_positive"])
		return 2, true
	}
	now := config.Now()
	since, err := parseSince(o.since, now)
	if err != nil {
		say(errw, err.Error())
		return 2, true
	}
	lo := o.logOpts
	if o.tool != "agy" {
		lo.tool = "" // both tools' logs are read, so the sessions left out by --tool can be counted
	}
	lo.readFrom = prevWindow(since, now)
	tb, err := loadTables(&lo, since, errw)
	if err != nil {
		say(errw, err.Error())
		return 1, true
	}
	tools := config.ReadTools(len(o.agy()) > 0)
	if o.tool != "" {
		tools = []string{o.tool}
	}
	r.now, r.since, r.lo, r.tb, r.tools = now, since, lo, tb, tools
	r.copies = drift.NewCopies(tb)
	return 0, false
}

// chooseTiers picks the judging tier of each tool (the expected model comes later, from the CLI's version).
func (r *driftRun) chooseTiers() (int, bool) {
	o, T, errw, tools := r.o, r.T, r.errw, r.tools
	ov := parseModels(o.model)
	tiers := map[string]string{}
	userSet := map[string]bool{} // --model or settings.json "judge" chose the model: no automatic choice
	agyNoModel := false          // "agy=" names no model: agy's own default would be used unnamed, so it is not
	agyOff := false              // no judge chosen for Antigravity CLI sessions: judging them is off by default
	for _, t := range tools {
		tiers[t] = drift.JudgeTier(t, ov)
		userSet[t] = ov[t] != "" || config.UserSettings().Judge[t] != ""
		if t == "agy" {
			var st agyJudgeState
			tiers[t], st = agyJudge(ov)
			agyOff, agyNoModel = st == agyJudgeOff, st == agyJudgeNoModel
		}
		if t == "agy" && tiers[t] == "" {
			delete(tiers, t) // not judged in this run: said below when there are any
			continue
		}
		if p := judgeProvider(tiers[t]); !drift.Available(p) {
			say(errw, fmtT(T["no_cli"], "tool", p))
		}
	}
	r.tiers, r.userSet, r.agyNoModel, r.agyOff = tiers, userSet, agyNoModel, agyOff
	return 0, false
}

// checkTiers checks the final tiers: an exit code 2 when one cannot judge, after its reason.
func (r *driftRun) checkTiers() int {
	T, errw, tools, tiers := r.T, r.errw, r.tools, r.tiers
	for _, t := range tools {
		tier := tiers[t]
		if t == "agy" && tier == "" {
			continue
		}
		if _, m, _ := strings.Cut(tier, ":"); t == "agy" && judgeProvider(tier) == "agy" && !config.AgyEffortNamed(m) {
			say(errw, fmtT(T["agy_no_effort"], "model", m))
			return 2
		}
		if p := judgeProvider(tier); p != t && !(t == "agy" && (p == "claude" || p == "codex")) {
			say(errw, fmtT(T["wrong_provider"], "tool", t, "tier", tier))
			return 2
		}
		if strings.Contains(strings.ToLower(tier), "fable") {
			say(errw, T["fable_refused"])
			return 2
		}
		if drift.LowerTier(tier) {
			say(errw, fmtT(T["lower_tier"], "tier", tier, "msg", messages.LowerTierWarning))
		}
	}
	return 0
}

// loadRules reads the grouping switches and the rubric.
func (r *driftRun) loadRules() (int, bool) {
	o, T, errw := r.o, r.T, r.errw
	groupOn, err := groupingState(o)
	if err != nil {
		say(errw, err.Error())
		return 2, true
	}
	rb, err := loadRubric(o)
	if err != nil {
		say(errw, err.Error())
		return 1, true
	}
	cache := o.cacheDir()
	if _, ok := config.UserSettings().Grouping["agy"]; ok {
		say(errw, T["grouping_agy"])
	}
	r.groupOn, r.rb, r.cache = groupOn, rb, cache
	return 0, false
}

// agyRefusal is why agy judging is refused ("" when it is not), when agy itself judges.
func (r *driftRun) agyRefusal() (int, bool) {
	o, T, errw, tiers, cache := r.o, r.T, r.errw, r.tiers, r.cache
	// agy judging refused after a judge run ran a tool or ran in another permission mode (drift.AgyBlocked)
	agyBlocked := ""
	if judgeProvider(tiers["agy"]) == "agy" && drift.JudgeCmd() == "" {
		drift.AgyCache = cache
		v, _ := drift.Preflight("agy") // "" when agy cannot run: a refusal of any version is said
		// a real run records the closing of judge runs a killed Leeway left (a dry run only reads); the answer below is
		// the same either way
		if !o.dryRun {
			if err := drift.CloseCutAgyRuns(time.Now()); err != nil {
				say(errw, T["agy_cut_unrecorded"]+" "+err.Error())
				return 1, true
			}
		}
		if agyBlocked = drift.AgyBlocked(v); agyBlocked == "" {
			agyBlocked = drift.AgyStillGoing(time.Now())
		}
	}
	r.agyBlocked = agyBlocked
	return 0, false
}

// window is the window's sessions of the tools ("" = all), without the conversation running this command, which is
// given apart, and without the sessions that are only a copy of another (copies says how many).
func (r *driftRun) window(tools []string) (all, callers []drift.Selected, copies int) {
	all = drift.Select(r.tb, r.since, windowEnd(r.now), tools, r.o.project, r.o.includeAuto, 0)
	all, callers = drift.WithoutCaller(all, drift.CallerKeys(r.tb, drift.CallerIDs(os.Getenv)))
	done, read := drift.DoneIDs(r.results()), drift.Read(r.results())
	counts := func(key string) int { // a result that will be replaced or is not taken holds nothing
		if r.o.recheck || !drift.IsDoneAnyModel(done, key, r.rb.Version, r.rb.Settings) {
			return 0
		}
		return read(key)
	}
	// a caller is not judged now, so its result stays, also with --recheck, and the report shows it for its copies
	own := r.copies.WithoutCopiesOf(r.copies.Sessions(all, counts), callers, read)
	return own, callers, len(all) - len(own)
}

// splitSessions selects the window's sessions and sorts them into those to judge and those left out (no judge
// CLI, agy judging off or refused), with what is said about the ones left out.
func (r *driftRun) splitSessions() (int, bool) {
	o, T, errw, tiers, rb := r.o, r.T, r.errw, r.tiers, r.rb
	agyOff, agyNoModel, agyBlocked := r.agyOff, r.agyNoModel, r.agyBlocked
	// --max-sessions counts sessions not judged yet (most recent first), so a second run continues with older
	// sessions instead of finding the most recent ones already judged; the cut is made after the estimate below
	// the conversation running this command is still going: it stays "not checked yet" for a later check, and the
	// next session takes its place under --max-sessions (its cost is counted as before)
	all, callers, copies := r.window(r.tools)
	r.nCopies = copies
	selectedTotal := len(all) + len(callers)
	var sel []drift.Selected
	missing := map[string]int{}
	noAgyJudge, nAgyBlocked, agyOffDone := 0, 0, 0
	// with judging off, an Antigravity CLI session already checked (by 0.2.0's agy judge, or by a judge chosen
	// before) is not counted as not checked: the same rule as the sessions a run skips (--recheck: none is skipped,
	// since no model is chosen to check them again)
	offDone := drift.DoneIDs(r.results())
	if o.recheck {
		offDone = map[string]bool{}
	}
	for _, s := range all {
		switch {
		case s.Tool == "agy" && tiers["agy"] == "" && agyOff && drift.IsDoneAnyModel(offDone, s.Key, rb.Version, rb.Settings):
			agyOffDone++
		case s.Tool == "agy" && tiers["agy"] == "":
			noAgyJudge++ // no judge for Antigravity CLI sessions: the user picks one (with its consent text)
		case s.Tool == "agy" && agyBlocked != "":
			nAgyBlocked++
		case drift.Available(judgeProvider(tiers[s.Tool])):
			sel = append(sel, s)
		default:
			missing[judgeProvider(tiers[s.Tool])]++
		}
	}
	for _, t := range config.ToolNames() {
		if missing[t] > 0 && len(sel) > 0 {
			say(errw, fmtT(T["no_cli_skipped"], "n", missing[t], "tool", t))
		}
	}
	if noAgyJudge > 0 {
		switch {
		case agyOff: // not an error: the same lines in a dry run and a real run, and the run goes on with the others
			say(errw, fmtT(T["agy_off"], "n", noAgyJudge))
			if o.tool == "agy" {
				say(errw, T["agy_off_why"])
			}
		case agyNoModel: // the only other way to leave tiers["agy"] empty (agyJudge)
			say(errw, fmtT(T["agy_no_judge_model"], "n", noAgyJudge))
		}
		if len(sel) == 0 && !agyOff {
			return 2, true
		}
	}
	// judging is off for the agy sessions and nothing else is left to judge: not an error, unless other sessions
	// are there without their judge CLI (said below with exit code 1, as before)
	if len(sel) == 0 && agyOff && noAgyJudge+agyOffDone > 0 && nAgyBlocked == 0 && len(missing) == 0 {
		if noAgyJudge == 0 {
			say(errw, T["nothing"])
		}
		sayCallerLeftOut(errw, callers, tiers, drift.DoneIDs(r.results()), rb)
		r.storedSummary()
		return 0, true
	}
	if nAgyBlocked > 0 {
		say(errw, agyBlocked)
		if len(sel) == 0 {
			return 2, true
		}
	}
	if len(all) == 0 {
		sayCallerLeftOut(errw, callers, tiers, drift.DoneIDs(r.results()), rb)
		if len(callers) > 0 {
			say(errw, T["nothing"])
		} else {
			say(errw, T["none"])
		}
		r.storedSummary()
		return 0, true
	}
	if len(sel) == 0 {
		n := len(all)
		if agyOff { // the agy sessions do not wait for a judge CLI
			n -= noAgyJudge + agyOffDone
		}
		say(errw, fmtT(T["no_cli_any"], "n", n))
		return 1, true
	}
	r.all, r.callers, r.sel, r.selectedTotal = all, callers, sel, selectedTotal
	return 0, false
}

// preflightJudges checks each judge CLI in use and settles the tiers on the model expected for its version
// (r.tiers is changed in place).
func (r *driftRun) preflightJudges() (int, bool) {
	T, errw, tiers, sel, userSet, cache := r.T, r.errw, r.tiers, r.sel, r.userSet, r.cache
	if drift.JudgeCmd() != "" {
		say(errw, fmtT(T["judge_cmd_set"], "cmd", drift.JudgeCmd()))
	}
	versions := map[string]string{}
	expected := map[string]drift.Candidate{}
	for _, t := range config.ToolNames() { // each judge CLI in use (a provider, not a session's tool)
		need := false
		for _, s := range sel {
			need = need || judgeProvider(tiers[s.Tool]) == t
		}
		if !need {
			continue
		}
		v, err := drift.Preflight(t)
		if err != nil {
			say(errw, fmtT(T["preflight_failed"], "msg", err.Error()))
			return 1, true
		}
		older := drift.OlderThanTested(t, v)
		switch {
		case older && t == "codex":
			// below 0.171.0 the CLI has no catalog entry for GPT-6.2 Astra: it still asks for that model, with
			// default settings ("Model metadata ... not found", seen with 0.169.0); the validated model is kept
			say(errw, fmtT(T["cli_older_codex"], "v", drift.BareVersion(v), "tested", drift.BareVersion(drift.TestedCLIs[t])))
		case older:
			say(errw, fmtT(T["cli_older"], "tool", messages.Tool[t], "v", drift.BareVersion(v), "tested", drift.BareVersion(drift.TestedCLIs[t])))
		}
		versions[t] = v
		if t == "agy" && drift.JudgeCmd() == "" && drift.BareVersion(v) != drift.AgyTested {
			say(errw, fmtT(T["agy_untested"], "v", drift.BareVersion(v), "tested", drift.AgyTested))
		}
		if _, judged := tiers[t]; judged && !userSet[t] && drift.JudgeCmd() == "" && t != "agy" { // the expected judging model (judges.json)
			cands := expectedCandidates(t, v, older, cache)
			if len(cands) == 0 {
				say(errw, fmtT(T["no_model_left"], "tool", messages.Tool[t]))
				return 1, true
			}
			tiers[t] = cands[0].Tier
			expected[t] = cands[0]
		}
		if tiers["agy"] == t && t != "agy" { // "agy=claude": the model expected for that provider
			if c, ok := expected[t]; ok {
				tiers["agy"] = c.Tier
			} else if cands := expectedCandidates(t, v, older, cache); len(cands) > 0 && drift.JudgeCmd() == "" {
				tiers["agy"] = cands[0].Tier
			} else {
				tiers["agy"] = drift.ResolveTier(config.JudgeDefault[t])
			}
		}
	}
	if tiers["agy"] == "agy" {
		tiers["agy"] = config.JudgeDefault["agy"] // agy itself, with the model validated for its sessions
	}
	if rc := r.checkTiers(); rc != 0 {
		return rc, true
	}
	r.versions = versions
	r.tiers = tiers // the same map, with each judged tool settled on its expected model
	return 0, false
}

// limitSessions makes the judge inputs and keeps the sessions this run judges (not judged yet, up to
// --max-sessions and the Antigravity CLI cap). With --tool agy and no --max-sessions it sets o.maxSessions to the
// Antigravity CLI default, which the plan and a rerun after a refused model read.
func (r *driftRun) limitSessions() (int, bool) {
	o, T, errw, tiers, sel, rb, tb := r.o, r.T, r.errw, r.tiers, r.sel, r.rb, r.tb
	items := drift.Prepare(drift.NewRenderer(tb), sel, rb, tiers, !o.noCurrent)
	if o.budget > 0 {
		for _, tool := range sortedKeys(tiers) { // the first unpriced tier in a fixed order
			t := tiers[tool]
			if _, ok := config.JudgeUSD(t, config.Usage{}); !ok && config.MeasuredUSDPerSession(t) == 0 {
				say(errw, fmtT(T["budget_unpriced"], "tier", t, "b", o.budget))
				return 2, true
			}
		}
	}
	r.reread()                         // as it is now, after the judge CLI checks (see results)
	done := drift.DoneIDs(r.results()) // checked by any model of the tool counts (no paying twice)
	if o.recheck {
		done = drift.DoneIDsExact(r.results())
	}
	lines, todo, _ := drift.EstimateLines(items, done, rb.Version, rb.Settings, o.budget)
	pendingTotal, nAgain := len(todo), drift.Outdated(r.everRead, sel) // before the limit
	// Antigravity CLI sessions have a smaller default (drift.AgyDefaultMaxSessions) unless --max-sessions is given;
	// with --tool agy it is the run's limit, in a run of several tools it caps the agy sessions among the others
	agyCap, agyPending := 0, countTool(todo, "agy")
	if !flagGiven(o, "max-sessions") && agyPending > 0 {
		if o.tool == "agy" {
			o.maxSessions = drift.AgyDefaultMaxSessions // the option itself: the plan's limit line and a rerun see it
		} else if agyPending > drift.AgyDefaultMaxSessions {
			agyCap = drift.AgyDefaultMaxSessions
		}
	}
	if (o.maxSessions > 0 && len(todo) > o.maxSessions) || agyCap > 0 {
		keep := map[string]bool{}
		nAgy := 0
		for _, it := range todo {
			if o.maxSessions > 0 && len(keep) >= o.maxSessions {
				break
			}
			if it.Tool == "agy" && agyCap > 0 {
				if nAgy >= agyCap {
					continue
				}
				nAgy++
			}
			keep[it.Key] = true
		}
		pending := map[string]bool{}
		for _, it := range todo {
			pending[it.Key] = true
		}
		var items2 []drift.Item
		var sel2 []drift.Selected
		for i, it := range items {
			if !pending[it.Key] || keep[it.Key] { // judged ones stay (counted as skipped); pending ones up to the limit
				items2, sel2 = append(items2, it), append(sel2, sel[i])
			}
		}
		items, sel = items2, sel2
		lines, todo, _ = drift.EstimateLines(items, done, rb.Version, rb.Settings, o.budget)
	}
	if o.groupOnly {
		if o.noGroup {
			say(errw, T["group_only_conflict"])
			return 2, true
		}
		lines, todo, nAgain = nil, nil, 0
	}
	r.items, r.sel, r.done, r.lines, r.todo = items, sel, done, lines, todo
	r.nAgain = nAgain
	r.pendingTotal, r.agyCap, r.agyPending = pendingTotal, agyCap, agyPending
	return 0, false
}

// printPlan says what the run would judge, with which models, where the sessions go and what it costs.
func (r *driftRun) printPlan() (int, bool) {
	o, T, errw, tiers, sel, rb, items, todo, done := r.o, r.T, r.errw, r.tiers, r.sel, r.rb, r.items, r.todo, r.done
	lo, now, lines := r.lo, r.now, r.lines
	selectedTotal, pendingTotal, agyCap, agyPending, callers := r.selectedTotal, r.pendingTotal, r.agyCap, r.agyPending, r.callers
	scope, limit := T["scope_all"], ""
	if !o.includeAuto {
		scope = T["scope_direct"]
	}
	if o.maxSessions > 0 {
		limit = fmtT(T["limit"], "n", o.maxSessions)
	}
	nHead := len(items)
	if !o.groupOnly {
		nHead = len(todo) // the sessions this run would judge (judged ones are skipped, said below)
	}
	say(errw, fmtT(T["head"], "n", nHead, "scope", scope, "limit", limit, "ver", rb.Version))
	perTool := r.countTools()
	switch {
	case o.tool == "agy":
		say(errw, fmtT(T["by_tool_agy_only"], "agy", perTool["agy"]))
	case len(lo.agy()) > 0: // the Antigravity CLI logs were read: the third tool is counted too
		say(errw, fmtT(T["by_tool_agy"], "claude", perTool["claude"], "codex", perTool["codex"], "agy", perTool["agy"]))
	default:
		say(errw, fmtT(T["by_tool"], "claude", perTool["claude"], "codex", perTool["codex"]))
	}
	nTools := 0
	for _, t := range config.ToolNames() {
		if countTool(todo, t) > 0 {
			nTools++
		}
	}
	for _, t := range config.ToolNames() { // the model expected to judge: name and checked status only
		tier, ok := tiers[t]
		if !ok || drift.JudgeCmd() != "" || countTool(todo, t) == 0 {
			continue
		}
		key := "judge_model"
		if nTools > 1 { // --tool all: say which tool
			key = "judge_model_tool"
		}
		say(errw, fmtT(T[key], "tool", messages.Tool[t], "name", modelLabel(judgeProvider(tier), tier)))
	}
	if l := r.earlierLine(); l != "" {
		say(errw, l)
	}
	if n := countTool(todo, "agy"); n > 0 { // where Antigravity CLI sessions go, and what that means (consent text)
		if p := judgeProvider(tiers["agy"]); p == "agy" { // chosen by the user: the check note first, every time
			say(errw, T["agy_notice"]+" "+fmtT(T["agy_consent_agy"], "n", n))
		} else {
			say(errw, fmtT(T["agy_consent_ext"], "n", n, "provider", config.ToolCompany(p), "cli", messages.Tool[p]))
		}
	}
	for _, ot := range config.ToolNames() {
		if n := r.leftOut[ot]; n > 0 {
			say(errw, fmtT(T["left_out"], "n", n, "tool", messages.Tool[ot]))
		}
	}
	for _, l := range drift.PlanLines(selectedTotal, pendingTotal, o.maxSessions, todo, o.budget) {
		say(errw, l)
	}
	if agyCap > 0 {
		say(errw, fmtT(T["cut_agy"], "k", agyCap, "total", agyPending))
	}
	if n := r.nAgain; n > 0 {
		key := "plan_again"
		if n == 1 {
			key += ".one"
		}
		say(errw, fmtT(T[key], "n", n))
	}
	sayCallerLeftOut(errw, callers, tiers, done, rb)
	if r.nCopies > 0 {
		say(errw, fmtT(T["copies_left_out"], "n", r.nCopies))
	}
	listSessions(errw, sel, items, todo)
	if o.tool != "agy" {
		say(errw, T["includes_instructions"])
	}
	say(errw, T["includes_notes"])
	if countTool(todo, "agy") > 0 && !o.noCurrent {
		say(errw, T["includes_instructions_agy"])
	}
	for _, l := range lines {
		say(errw, l)
	}
	if len(todo) > 0 {
		say(errw, T["est_upper"])
	}
	if len(todo) > 20 && !slices.ContainsFunc(r.everRead, drift.Succeeded) { // nothing checked before
		say(errw, T["start_smaller"])
	}
	if note := stalePricesNote(now); note != "" {
		say(errw, note)
	}
	return 0, false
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
	switch {
	case note.Copy != "":
		return fmtT(messages.ReportText[config.Language(r.o.lang)]["w_old_rubric"], "v", note.Copy) + "."
	case note.N == 0:
		return ""
	case note.N == 1:
		key += ".one"
	}
	return fmtT(r.T[key], "n", note.N, "of", len(vers), "v", note.Names, "cmd", recheckCmd(r.o))
}

// countTools counts the window's sessions per tool, and sets leftOut: those of the tools --tool leaves out.
func (r *driftRun) countTools() map[string]int {
	perTool := map[string]int{}
	r.leftOut = map[string]int{}
	others, running, _ := r.window(nil)
	for _, s := range append(others, running...) {
		perTool[s.Tool]++
		if r.o.tool != "" && s.Tool != r.o.tool {
			r.leftOut[s.Tool]++
		}
	}
	return perTool
}

// results is results.jsonl as last read before judging (read on first use). This run writes it only when it
// judges, but another Leeway on the same cache may write it at any time: limitSessions reads it again (reread)
// after the judge CLIs were checked, which takes seconds, so a session another run judged meanwhile is skipped.
// After judging it is read again where the new results count.
func (r *driftRun) results() []py.Value {
	if r.stored == nil {
		r.reread()
	}
	return r.stored
}

// reread reads results.jsonl now, for results and the steps after.
func (r *driftRun) reread() {
	r.everRead = r.copies.LoadResults(r.cache)
	r.stored = r.copies.ReadSince(r.everRead, r.since, windowEnd(r.now))
	if r.stored == nil {
		r.stored = []py.Value{}
	}
}

// groupRecs are the results to group, those of the selected sessions among results, each finding counted once, as in the
// report: what a copy shares with the conversation running this command counts there, though that one is not grouped.
func (r *driftRun) groupRecs(results []py.Value) []py.Value {
	recs, _ := r.copies.Results(results, slices.Concat(r.sel, r.callers))
	return drift.ResultsOf(recs, r.sel)
}

// groupingPlan is the grouping step's plan: which tools are grouped after judging, and whether grouping alone
// is needed when nothing is left to judge.
func (r *driftRun) groupingPlan() (int, bool) {
	o, T, errw, tiers, sel, todo, groupOn, cache := r.o, r.T, r.errw, r.tiers, r.sel, r.todo, r.groupOn, r.cache
	// the grouping step: one call per provider after judging, under the same agreement
	needGroup := false
	gTiers := map[string]string{} // the judged tools whose grouping is on
	for t, tier := range tiers {
		if groupOn[t] {
			gTiers[t] = tier
		}
	}
	if len(tiers) > 0 {
		var st []string
		for _, t := range config.GroupedTools() {
			if _, ok := tiers[t]; ok {
				st = append(st, messages.Tool[t]+" "+map[bool]string{true: T["state_on"], false: T["state_off"]}[groupOn[t]])
			}
		}
		if len(st) > 0 { // Antigravity CLI sessions are not grouped (yet)
			say(errw, fmtT(T["grouping_state"], "state", strings.Join(st, ", ")))
		}
	}
	if o.groupOnly && len(gTiers) == 0 {
		say(errw, T["grouping_none_on"])
		return 0, true
	}
	if len(gTiers) > 0 {
		perTool := map[string]int{}
		for _, s := range sel {
			perTool[s.Tool]++
		}
		est, names, key := 0.0, []string{}, "grouping_plan"
		for _, t := range config.GroupedTools() {
			if perTool[t] > 0 && groupOn[t] {
				usd, ok := drift.GroupEstimateUSD(tiers[t], perTool[t])
				if est += usd; !ok {
					key = "grouping_plan_unpriced"
				}
				names = append(names, messages.Tool[t])
			}
		}
		if len(names) > 0 {
			say(errw, fmtT(T[key], "n", len(names), "tools", strings.Join(names, ", "), "usd", est))
		}
		if len(todo) == 0 {
			stored := drift.LoadGroups(cache)
			recs := r.groupRecs(r.results())
			for _, t := range config.GroupedTools() {
				evs := drift.GroupInput(recs, t)
				if perTool[t] == 0 || !groupOn[t] || !drift.Groupable(evs) {
					continue
				}
				h := drift.GroupHash(tiers[t], drift.GroupPrompt(evs))
				hit := false
				for _, g := range stored {
					hit = hit || (g.Get("input_hash").S == h && !g.Get("error").Truthy())
				}
				needGroup = needGroup || !hit
			}
		}
	}
	r.gTiers, r.needGroup = gTiers, needGroup
	return 0, false
}

// judge writes the inputs when asked, asks before judging (or ends a dry run), judges, and groups.
func (r *driftRun) judge() (int, bool) {
	o, T, errw, tiers, todo, rb, cache := r.o, r.T, r.errw, r.tiers, r.todo, r.rb, r.cache
	tb, since, now, versions, gTiers, needGroup := r.tb, r.since, r.now, r.versions, r.gTiers, r.needGroup
	say(errw, privacyLine(countTool(todo, "agy") > 0))
	if o.writeInputs != "" {
		n, err := drift.WriteInputs(o.writeInputs, todo, rb)
		if err != nil {
			say(errw, err.Error())
			return 1, true
		}
		say(errw, fmtT(T["inputs_written"], "n", n, "dir", o.writeInputs))
	}
	switch {
	case len(todo) == 0 && !needGroup:
		say(errw, T["nothing"])
	case o.dryRun:
		say(errw, T["dry_run"])
		say(errw, T["scope_change"])
		return 0, true
	default:
		if !o.yes {
			if !isTerminal(os.Stdin) {
				say(errw, T["need_yes"])
				return 2, true
			}
			fmt.Fprint(errw, T["ask"])
			ans, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil && strings.TrimSpace(ans) == "" {
				say(errw, T["need_yes"])
				return 2, true
			}
			if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
				say(errw, T["cancelled"])
				return 0, true
			}
		}
		ctx, stop := notifyContext()
		var res drift.Outcome
		if o.debugLog || os.Getenv("LEEWAY_DEBUG") == "1" {
			if p, err := drift.EnableDebug(filepath.Join(cache, "debug")); err == nil {
				say(errw, fmtT(T["debug_on"], "path", p))
			}
		}
		runStart := float64(time.Now().UnixNano()) / 1e9 // results written from here on are this run's
		if len(todo) > 0 {
			res = drift.JudgeAll(ctx, cache, todo, rb, drift.Options{Concurrency: o.concurrency, Timeout: o.timeout, Budget: o.budget, CLIVersions: versions,
				Log: func(s string) { say(errw, s) }})
			reason := ""
			if res.StoppedReason != "" {
				reason = fmtT(T["stopped"], "reason", res.StoppedReason)
			}
			say(errw, fmtT(T["judged"], "n", res.Done, "usd", res.Spent, "reason", reason))
			if res.Done > 0 && !config.Legacy { // a numbers-only record of this check, for later comparisons
				judgedTiers := map[string]string{}
				for _, it := range todo {
					if t, ok := tiers[it.Tool]; ok {
						judgedTiers[it.Tool] = t
					}
				}
				saveCheckRecords(o, tb, r.copies, since, now, judgedTiers, rb, runStart)
			}
			if res.Unsaved { // the same command would stop at the same place, after another paid call
				say(errw, T["resume_hint_unsaved"])
			} else if res.StoppedReason != "" {
				say(errw, T["resume_hint"])
			}
			if res.Failed {
				r.rc = 1
			}
			if t, _, _ := strings.Cut(res.Refused, ":"); t == "agy" { // agy answered with another model, or did not take it: the user chooses
				stop()
				if res.RefusedTaken {
					say(errw, fmtT(T["agy_model_other"], "done", res.Done))
				} else {
					say(errw, fmtT(T["agy_model_not_taken"], "model", drift.ModelName(res.Refused), "done", res.Done))
				}
				return 4, true
			}
			if res.Refused != "" { // the model was refused: remember it, name the next one, ask before using it
				t, _, _ := strings.Cut(res.Refused, ":")
				drift.MarkUnavailable(cache, t, versions[t], res.Refused)
				cands := expectedCandidates(t, versions[t], drift.OlderThanTested(t, versions[t]), cache)
				stop()
				if len(cands) == 0 {
					say(errw, fmtT(T["no_model_left"], "tool", messages.Tool[t]))
					return 4, true
				}
				model := nextModel(o.model, res.Refused, cands[0])
				say(errw, fmtT(T["model_next"], "name", modelLabel(t, cands[0].Tier), "done", res.Done, "cmd", followUp(o, model)))
				if !o.yes && isTerminal(os.Stdin) { // the dry run of the next model, then the usual approval question
					o2 := *o
					o2.model = model
					return runDrift(&o2, r.out, r.errw, r.quietSummary), true
				}
				return 4, true
			}
			if res.Failed || res.StoppedReason != "" {
				if p := drift.DebugPath(); p != "" {
					say(errw, fmtT(T["debug_at"], "path", p))
				} else {
					say(errw, T["debug_hint"])
				}
			}
		} else {
			say(errw, T["nothing"])
		}
		// grouping runs unless it is switched off or judging stopped for a limit, a setup problem or a cancel
		if len(gTiers) > 0 && !res.Failed && ctx.Err() == nil {
			r.reread()
			recs := r.groupRecs(r.results())
			g := drift.GroupAll(ctx, cache, recs, gTiers, drift.Options{Timeout: o.timeout, Budget: o.budget, CLIVersions: versions}, res.Spent)
			for _, l := range g.Lines {
				say(errw, l)
			}
			if g.Unsaved {
				r.rc = 1
			}
		}
		stop()
	}
	return 0, false
}

// storedSummary is printSummary for a run that ends early with nothing to judge, when there are results to show.
func (r *driftRun) storedSummary() {
	sel := shownSessions(r.o, r.tb, r.copies, r.results(), r.tools, r.since, r.now)
	if len(drift.ResultsOf(r.results(), sel)) > 0 && !r.o.dryRun && !r.quietSummary {
		r.countTools()
		r.printSummary()
	}
}

// printSummary is the result of the run: its verdicts and the terminal summary of the report.
func (r *driftRun) printSummary() {
	o, T, out, errw, cache, now, since, groupOn, leftOut := r.o, r.T, r.out, r.errw, r.cache, r.now, r.since, r.groupOn, r.leftOut
	all := r.copies.LoadResults(cache)
	read := r.copies.ReadSince(all, since, windowEnd(now))
	sel := shownSessions(o, r.tb, r.copies, read, r.tools, since, now)
	once, unplaced := r.copies.Results(read, sel)
	recs := drift.ResultsInOrder(once, sel)
	if unplaced > 0 {
		say(errw, fmtT(T["copies_unplaced"], "n", unplaced))
	}
	D := drift.Summarize(recs, 60)
	if D.Get("n_sessions").Truthy() {
		say(out, fmtT(T["result"], "n", D.Get("n_sessions"), "verdicts", verdictCounts(D), "defects", D.Get("n_defects"),
			"models", judgeModels(recs, D), "extra", summaryExtra(D)))
		if !config.Legacy {
			m := newModel(nil, recs, config.Language(o.lang), now, since, 0, shownGroups(drift.MarkFileRules(drift.LoadGroups(cache), all), recs, groupOn), leftOut, errw)
			m.InWindow = len(sel)
			m.NoteRules(r.rb.Version, recheckCmd(o))
			say(out, "")
			fmt.Fprint(out, py.ReplaceSurrogates(report.Terminal(m, "", ""), "�"))
		} else {
			say(out, T["see_report"])
		}
	} else {
		say(out, T["none_judged"])
	}
}

// listSessions shows what the run would send: date, tool, project and approximate size of each session.
func listSessions(w io.Writer, sel []drift.Selected, items []drift.Item, todo []drift.Item) {
	pending := map[string]bool{}
	for _, it := range todo {
		pending[it.Key] = true
	}
	n := 0
	for i, it := range items {
		if !pending[it.Key] {
			continue
		}
		if n == 40 {
			say(w, fmtT(messages.Drift["list_more"], "n", len(todo)-40))
			break
		}
		n++
		chars := py.Len(it.Body)
		say(w, fmtT(messages.Drift["list_line"], "date", time.Unix(0, sel[i].Last).In(time.Local).Format("2006-01-02"), "tool", messages.Tool[it.Tool],
			"project", it.Project, "ktok", float64(chars)/drift.CharsPerTokenEst/1000, "kb", float64(len(it.Body))/1024))
	}
	// every session to judge counted by project (the list above stops at 40), so an agent can summarise all of them
	by := map[string]int{}
	for _, it := range todo {
		by[it.Project]++
	}
	if len(by) == 0 {
		return
	}
	names := make([]string, 0, len(by))
	for p := range by {
		names = append(names, p)
	}
	sort.Slice(names, func(a, b int) bool {
		if by[names[a]] != by[names[b]] {
			return by[names[a]] > by[names[b]]
		}
		return names[a] < names[b]
	})
	var parts []string
	rest, restN := 0, 0
	for i, p := range names {
		if i >= 8 && len(names) > 9 {
			rest, restN = rest+by[p], restN+1
			continue
		}
		parts = append(parts, fmtT(messages.Drift["by_project_one"], "project", p, "n", by[p]))
	}
	if restN > 0 {
		parts = append(parts, fmtT(messages.Drift["by_project_rest"], "k", restN, "n", rest))
	}
	say(w, fmtT(messages.Drift["by_project"], "n", len(todo), "list", strings.Join(parts, " · ")))
}

func fmtT(tmpl string, kv ...any) string { return leak.F(tmpl, kv...) }

func cmdReport(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(errw)
	var o driftOpts
	o.store = newCompareStore(errw)
	addCommon(fs, &o.logOpts)
	addDrift(fs, &o)
	runDriftFirst := fs.Bool("run-drift", false, "run the in-depth check first (default: use results already checked)")
	dir := fs.String("out", "", "report folder (default: "+config.ReportDir()+")")
	quoteChars := fs.Int("quote-chars", 160, "maximum length of evidence excerpts")
	asJSON := fs.Bool("json", false, "print the report paths and, per tool, the sessions in the window, judged and not judged, as JSON instead of the summary")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	o.setFlags = givenFlags(fs, map[string]bool{"run-drift": true, "out": true, "quote-chars": true, "json": true})
	if !o.checkTool(errw) {
		return 2
	}
	messages.SetLang(config.Language(o.lang))
	now := config.Now()
	since, err := parseSince(o.since, now)
	if err != nil {
		say(errw, err.Error())
		return 2
	}
	if *runDriftFirst {
		if rc := runDrift(&o, out, errw, true); rc != 0 {
			return rc
		}
	}
	// the leak side always reads both tools; --tool limits the drift side (which sessions are judged and shown)
	lo := o.logOpts
	if lo.tool != "agy" { // --tool agy reads only the Antigravity CLI logs (the others would cost minutes for nothing)
		lo.tool = ""
	}
	// the Antigravity CLI logs back to the oldest window a saved cost record may cover (60 days, then one window),
	// so its part of that record's window is read, not missing (agyCovers); they are small, and keep every conversation
	lo.agyFrom = now.AddDate(0, 0, -report.CmpMaxAgeDays).Add(-now.Sub(since)).Add(-24 * time.Hour)
	x, tb, err := leakReports(&lo, since, now, true, errw)
	if err != nil {
		say(errw, err.Error())
		return 1
	}
	var tools []string
	if o.tool != "" {
		tools = []string{o.tool}
	}
	copies := drift.NewCopies(tb)
	all := copies.LoadResults(o.cacheDir()) // read once: the comparison uses all of it, the window what was read of it
	read := copies.ReadSince(all, since, windowEnd(now))
	sel := shownSessions(&o, tb, copies, read, tools, since, now)
	once, unplaced := copies.Results(read, sel)
	recs := drift.ResultsInOrder(once, sel)
	// Per tool: sessions in the window, and how many have a judged result. A report asked for one tool shows
	// only that tool's drift results and says how many of the other tool's are kept out; the summary ends with
	// the asked-for tools' sessions that were never judged (an agent offers the drift check from it).
	inWin, judged, outdated, checkedBefore := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, t := range reportTools(&lo) {
		selT := shownSessions(&o, tb, copies, read, []string{t}, since, now)
		ks := map[string]bool{}
		for _, s := range selT {
			ks[s.Key] = true
		}
		inWin[t] = len(ks)
		judged[t] = len(drift.Latest(drift.ResultsOf(read, selT)))
		outdated[t] = drift.Outdated(all, selT) // all: also one given up whose later messages no check has read
		checkedBefore[t] = len(drift.Latest(drift.ResultsOf(all, selT))) - judged[t]
	}
	unjudged, otherJudged, inWindow := map[string]int{}, map[string]int{}, 0
	for _, t := range reportTools(&lo) {
		if o.tool == "" || t == o.tool {
			inWindow += inWin[t]
			if n := inWin[t] - judged[t]; n > 0 {
				unjudged[t] = n
			}
		} else if judged[t] > 0 {
			otherJudged[t] = judged[t]
		}
	}
	groupOn, err := groupingState(&o)
	if err != nil {
		say(errw, err.Error())
		return 2
	}
	m := newModel(x.R, recs, config.Language(o.lang), now, since, *quoteChars, shownGroups(drift.MarkFileRules(drift.LoadGroups(o.cacheDir()), all), recs, groupOn), nil, errw)
	m.Tool, m.Unjudged, m.OtherJudged, m.Unplaced = o.tool, unjudged, otherJudged, unplaced
	m.Outdated, m.CheckedBefore, m.InWindow = outdated, checkedBefore, inWindow
	if rb, err := loadRubric(&o); err == nil {
		m.NoteRules(rb.Version, recheckCmd(&o))
	}
	ended, _ := drift.WithoutCaller(sel, drift.CallerKeys(tb, drift.CallerIDs(os.Getenv)))
	m.WentOn = copies.WentOn(read, ended)
	if o.tool == "" && o.project == "" && !o.includeAuto { // the check is then for every session with a request of the person
		m.NotForCheck = m.NSessions
		for _, n := range inWin {
			m.NotForCheck -= n
		}
	}
	agyJudge := ""
	for _, t := range reportTools(&lo) {
		if t == "agy" && (o.tool == "" || o.tool == "agy") {
			agyJudge = agyJudgeChoice(&o)
		}
	}
	m.AgyOff = agyJudge == "off"
	m.Setup = setupItems(&o, tb, sel, since, now)
	m.Compare = compareWithPrevious(&o, tb, copies, x, report.RecordsByJudge(recs), since, now, inWin, all)
	st := report.NewStory(m) // one story for the files, the summary and --json
	md, html := report.Build(st)
	pm, ph, err := report.Write(md, html, *dir, now)
	if err != nil {
		say(errw, err.Error())
		return 1
	}
	if *asJSON {
		return reportJSON(out, st, reportFiles{tool: o.tool, read: reportTools(&lo), md: pm, html: ph, inWin: inWin, judged: judged, agyJudge: agyJudge})
	}
	fmt.Fprint(out, py.ReplaceSurrogates(st.Terminal(pm, ph), "�"))
	return 0
}

// shownSessions are the window's sessions of the tools (nil = all) that the report and drift's summary show, given all
// stored results. The conversation running the command is one of them, since a result it has is a result, though drift
// does not judge it now.
func shownSessions(o *driftOpts, tb *pipeline.Tables, copies *drift.Copies, all []py.Value, tools []string, since, now time.Time) []drift.Selected {
	return copies.Sessions(drift.Select(tb, since, windowEnd(now), tools, o.project, o.includeAuto, 0), drift.Read(all))
}

// reportFiles is what report --json says besides the story's own lines.
type reportFiles struct {
	tool          string         // --tool ("" = every tool)
	read          []string       // the tools whose sessions the report counts
	md, html      string         // the report files written
	inWin, judged map[string]int // per tool: the sessions in the window, and those judged
	agyJudge      string         // the judge of Antigravity CLI sessions ("" when they are not in the report)
}

// reportJSON is `report --json`: the report files and, per asked-for tool, the sessions in the window, judged and
// not judged, so an agent can tell "nothing judged for this tool" from "judged" without reading the summary.
func reportJSON(out io.Writer, st *report.Story, f reportFiles) int {
	tool, read, inWin, judged := f.tool, f.read, f.inWin, f.judged
	type counts struct {
		Sessions int `json:"sessions"`
		Judged   int `json:"judged"`
		Unjudged int `json:"unjudged"`
		Outdated int `json:"outdated"` // of unjudged, those with a judgment of an input that was not right
	}
	tools := map[string]counts{}
	for _, t := range read {
		if tool == "" || t == tool {
			tools[t] = counts{inWin[t], judged[t], inWin[t] - judged[t], st.M.Outdated[t]}
		}
	}
	// the check-up's two parts: "cost" (money lost to habits) is always done; "asked" (did the agent do what you
	// asked) is done, partial or not_started for the asked-for tools
	j, u := 0, 0
	for _, c := range tools {
		j, u = j+c.Judged, u+c.Unjudged
	}
	asked := "done"
	switch {
	case u > 0 && j == 0:
		asked = "not_started"
	case u > 0:
		asked = "partial"
	}
	v := struct {
		Markdown  string            `json:"markdown"`
		HTML      string            `json:"html"`
		From      string            `json:"from"`
		To        string            `json:"to"`
		Parts     map[string]string `json:"parts"`
		PartsLine string            `json:"parts_line,omitempty"`
		Tools     map[string]counts `json:"tools"`
		NotJudged string            `json:"not_judged,omitempty"`
		First     string            `json:"message_first,omitempty"` // line ①: relay word for word
		Last      string            `json:"message_last,omitempty"`  // line ⑤: the last line of the message
		// the judge of Antigravity CLI sessions when they are in the report: "off" (none chosen, the default),
		// "agy", "claude" or "codex"
		AgyJudge string `json:"agy_judge,omitempty"`
	}{Markdown: f.md, HTML: f.html, From: st.M.From, To: st.M.To, Parts: map[string]string{"cost": "done", "asked": asked}, PartsLine: st.PartsLine(),
		Tools: tools, NotJudged: st.NotJudgedLine(), First: st.PartsLine(), Last: st.AskLine(), AgyJudge: f.agyJudge}
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(out, string(b))
	return 0
}

func cmdRubric(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("rubric", flag.ContinueOnError)
	fs.SetOutput(errw)
	path := fs.String("rubric", "", "rubric file (default: the bundled rubric)")
	copyTo := fs.String("copy-to", "", "copy the rubric to this file for editing")
	force := fs.Bool("force", false, "with --copy-to: replace an existing file (it is backed up first)")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	p := drift.RubricPath(*path)
	if *copyTo != "" {
		b := assets.Rubric
		if p != "" {
			var err error
			if b, err = os.ReadFile(p); err != nil {
				say(errw, err.Error())
				return 1
			}
		}
		if _, err := os.Lstat(*copyTo); err == nil {
			if !*force {
				say(errw, fmtT(messages.Cli["rubric_exists"], "path", *copyTo))
				return 1
			}
			bak, err := backupName(*copyTo, time.Now())
			if err == nil {
				err = os.Rename(*copyTo, bak)
			}
			if err != nil {
				say(errw, err.Error())
				return 1
			}
			say(out, fmtT(messages.Cli["rubric_backed_up"], "path", bak))
		}
		f, err := os.OpenFile(*copyTo, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, err = f.Write(b)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			say(errw, err.Error())
			return 1
		}
		say(out, fmtT(messages.Cli["rubric_copied"], "path", *copyTo))
		return 0
	}
	rb, err := drift.LoadRubric(p)
	if err != nil {
		say(errw, err.Error())
		return 1
	}
	name := p
	if name == "" {
		name = "(bundled)"
	}
	say(out, fmtT(messages.Cli["rubric_file"], "path", name, "ver", rb.Version))
	v := rb.Settings.Value()
	for i, k := range v.O.Keys {
		say(out, "  "+k+": "+v.O.Vals[i].Get("name").S+" = "+v.O.Vals[i].Get("value").S)
	}
	return 0
}

// summaryExtra adds the short notes to the summary line: partly judged sessions and a custom rubric.
func summaryExtra(D py.Value) string {
	x := ""
	if n, _ := D.Get("partial_sessions").Num(); n > 0 {
		x += fmtT(messages.Drift["result_partial"], "n", int(n))
	}
	if n, _ := D.Get("custom_rubric_sessions").Num(); n > 0 {
		x += messages.Drift["result_custom"]
	}
	return x
}

// groupingState is the grouping step's state per tool for this run (defaults, settings.json, --grouping;
// --no-grouping turns every tool off).
func groupingState(o *driftOpts) (map[string]bool, error) {
	on, err := config.Grouping(o.grouping)
	if err != nil {
		return nil, err
	}
	if o.noGroup {
		for t := range on {
			on[t] = false
		}
	}
	return on, nil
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

// stalePricesNote is config.StalePricesNote in the interface language.
func stalePricesNote(now time.Time) string {
	t := config.Prices()
	if days, stale := config.Staleness(t.Read, now); stale {
		return fmtT(messages.Drift["stale_prices"], "days", days, "read", t.Read)
	}
	if id, end := t.EndedPromotion(now); id != "" {
		return fmtT(messages.Drift["ended_promo"], "model", id, "date", end)
	}
	return ""
}

// countTool counts the items of one tool.
func countTool(items []drift.Item, tool string) int {
	n := 0
	for _, it := range items {
		if it.Tool == tool {
			n++
		}
	}
	return n
}

// expectedCandidates are the judging models to try for a tool, best first (judges.json order), from what can
// be known without a model call: the Codex catalog (`codex debug models`, not read for a CLI older than the
// tested one, whose bundled list lacks newer models) and the models this CLI version refused before.
func expectedCandidates(tool, version string, older bool, cache string) []drift.Candidate {
	var cat []string
	def := ""
	if tool == "codex" {
		cat, def = drift.CodexCatalog()
		if older { // an older CLI's list lacks newer models: only its default is used
			cat = nil
		}
	}
	return drift.Candidates(tool, cat, def, drift.Unavailable(cache, tool, version))
}

// modelLabel is the readable name of the model expected to judge ("GPT-6.2 Astra", "the Codex default model").
// The checked status is not shown here (only in --json and in the report's "checked by" line).
func modelLabel(tool, tier string) string {
	if strings.HasSuffix(tier, ":default") {
		return fmtT(messages.Drift["model_cli_default"], "tool", messages.Tool[tool])
	}
	return drift.ModelName(tier)
}

// nextModel is --model with c in place of the refused judge: for the provider's own sessions unless another model was
// chosen for them, and for Antigravity CLI sessions when their judge was chosen as that same model ("agy=claude:opus";
// a bare "agy=claude" takes the next model by itself).
func nextModel(cur, refused string, c drift.Candidate) string {
	t, ov, next := judgeProvider(refused), parseModels(cur), cur
	chosen := ov[t] != "" || config.UserSettings().Judge[t] != ""
	if !chosen || drift.JudgeTier(t, ov) == refused {
		next = joinModels(next, t+"="+c.Arg())
	}
	if tier, _ := agyJudge(ov); tier == refused {
		next = joinModels(next, "agy="+t+":"+c.Arg())
	}
	return next
}

// joinModels adds or replaces one tool=model entry of --model.
func joinModels(cur, add string) string {
	t, _, _ := strings.Cut(add, "=")
	var keep []string
	for _, p := range strings.Split(cur, ",") {
		if k, _, _ := strings.Cut(p, "="); p != "" && k != t {
			keep = append(keep, p)
		}
	}
	return strings.Join(append(keep, add), ",")
}

// givenFlags lists the flags set on a command line, leaving out those in skip.
func givenFlags(fs *flag.FlagSet, skip map[string]bool) [][2]string {
	var out [][2]string
	fs.Visit(func(f *flag.Flag) {
		if skip[f.Name] {
			return
		}
		v := f.Value.String()
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			if v != "true" {
				return
			}
			v = ""
		}
		out = append(out, [2]string{f.Name, v})
	})
	return out
}

// followUp is the dry run to repeat with another model: every option the user gave, --model merged, without
// --yes (the user agrees after seeing it) and the options in without.
func followUp(o *driftOpts, model string, without ...string) string {
	a := []string{"agent-leeway", "drift", "--dry-run"}
	for _, f := range o.setFlags {
		if slices.Contains([]string{"yes", "dry-run", "model"}, f[0]) || slices.Contains(without, f[0]) {
			continue
		}
		a = append(a, "--"+f[0])
		if f[1] != "" {
			a = append(a, argQuote(f[1], runtime.GOOS))
		}
	}
	if model != "" {
		a = append(a, "--model", argQuote(model, runtime.GOOS))
	}
	return strings.Join(a, " ")
}

// recheckCmd is the dry run that judges again the sessions a run or report with these options covers.
func recheckCmd(o *driftOpts) string {
	return followUp(o, o.model, "recheck", "group-only", "agy-unlock") + " --recheck"
}

// shellSafe are the arguments a POSIX shell passes on as they are; psSafe the same for PowerShell (Windows), which
// also splits an argument at a comma.
var shellSafe, psSafe = regexp.MustCompile(`^[A-Za-z0-9_./=:,-]+$`), regexp.MustCompile(`^[A-Za-z0-9_./=:-]+$`)

// argQuote quotes an argument of a command to copy into a shell: as it is when it holds only safe characters, else in
// single quotes, so nothing in it ($(...), backquotes, ;, |, *) is run or expanded. A single quote inside is closed,
// escaped and reopened in POSIX shells, and doubled in PowerShell, which also reads the curly single quotes
// (U+2018 to U+201B) as single quotes: each of them is doubled too.
func argQuote(v, goos string) string {
	if goos == "windows" {
		if psSafe.MatchString(v) {
			return v
		}
		var b strings.Builder
		b.WriteByte('\'')
		for _, r := range v {
			b.WriteRune(r)
			switch r {
			case '\'', '\u2018', '\u2019', '\u201A', '\u201B':
				b.WriteRune(r)
			}
		}
		b.WriteByte('\'')
		return b.String()
	}
	if shellSafe.MatchString(v) {
		return v
	}
	return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'"
}

// backupName is the name a file is moved to before it is replaced: the time to the second, and a number after it
// when that name is taken (a second backup in the same second must not replace the first). It always ends: a name
// that cannot be looked up for another reason than not being there (too long, say) is returned as it is, so the
// rename that follows reports that error, and when 1000 names are all taken it is an error (no backup is replaced).
func backupName(p string, now time.Time) (string, error) {
	base := p + ".bak-" + now.Format("20060102-150405")
	for i := 1; i <= 1000; i++ {
		bak := base
		if i > 1 {
			bak = fmt.Sprintf("%s-%d", base, i)
		}
		if _, err := os.Lstat(bak); err != nil {
			return bak, nil // free, or an error the rename will say
		}
	}
	return "", fmt.Errorf("no free backup name for %s (%s-2 to -1000 are taken)", p, base)
}

// agyJudgeState says whether a judge is chosen for Antigravity CLI sessions.
type agyJudgeState int

const (
	agyJudgeChosen  agyJudgeState = iota // a judge tier is chosen
	agyJudgeOff                          // none chosen: judging them is off by default
	agyJudgeNoModel                      // "agy=" (or agy:default) names no model: agy's default would be used unnamed, so it is not
)

// agyJudge is the one answer to whether and how Antigravity CLI sessions are judged (--model agy=..., then
// settings.json "judge"), for drift and for report --json alike: the tier, or "" with why there is none.
func agyJudge(ov map[string]string) (string, agyJudgeState) {
	if ov["agy"] == "" && config.UserSettings().Judge["agy"] == "" {
		return "", agyJudgeOff
	}
	if tier := drift.JudgeTier("agy", ov); tier != "agy:" && tier != "agy:default" {
		return tier, agyJudgeChosen
	}
	return "", agyJudgeNoModel
}

// agyJudgeChoice is the judge chosen for Antigravity CLI sessions: "agy", "claude" or "codex", or "off" when none
// is (judging them is off by default; "agy=" with no model counts as none).
func agyJudgeChoice(o *driftOpts) string {
	tier, st := agyJudge(parseModels(o.model))
	if st != agyJudgeChosen {
		return "off"
	}
	return judgeProvider(tier)
}

// judgeProvider is the CLI that runs a judge tier ("claude:opus" -> claude; a bare "claude" for agy sessions).
func judgeProvider(tier string) string {
	p, _, _ := strings.Cut(tier, ":")
	return p
}

// privacyLine is the privacy note of a check; when Antigravity CLI sessions are judged, it says where they go.
func privacyLine(agy bool) string {
	if agy {
		return messages.PrivacyAgy
	}
	return messages.Privacy
}

// flagGiven says whether a flag was set on the command line.
func flagGiven(o *driftOpts, name string) bool {
	for _, f := range o.setFlags {
		if f[0] == name {
			return true
		}
	}
	return false
}

// reportTools are the tools a report counts sessions for: Claude Code and Codex, and Antigravity CLI when its logs
// are read (--tool agy reads only those).
func reportTools(o *logOpts) []string {
	if o.tool == "agy" {
		return []string{"agy"}
	}
	return config.ReadTools(len(o.agy()) > 0)
}

// sayCallerLeftOut says the conversation running this command was left out, only when it is not checked yet:
// otherwise nothing was left out.
func sayCallerLeftOut(errw io.Writer, callers []drift.Selected, tiers map[string]string, done map[string]bool, rb *drift.Rubric) {
	for _, c := range callers {
		if t, ok := tiers[c.Tool]; ok && !drift.IsDone(done, c.Key, t, rb.Version, rb.Settings) {
			say(errw, messages.Drift["caller_left_out"])
			return
		}
	}
}

// sortedKeys are a map's keys in order, for output that must be the same on every run.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// releasedInOrder are the released refusals by when they happened, then id: the judge log has them in the order
// the judge runs ended, which several runs at once do not keep from one check to the next.
func releasedInOrder(rs []drift.AgyRefusal) []drift.AgyRefusal {
	out := append([]drift.AgyRefusal(nil), rs...)
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].At != out[b].At {
			return out[a].At < out[b].At
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// sayUnwritten says which judge logs a release could not be written to, by path (the same order on every run).
func sayUnwritten(errw io.Writer, failed map[string]error) {
	for _, p := range sortedKeys(failed) {
		say(errw, fmtT(messages.Drift["agy_unlock_unwritten"], "path", p, "msg", failed[p].Error()))
	}
}

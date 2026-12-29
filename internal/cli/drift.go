package cli

import (
	"flag"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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

func cmdDrift(args []string, out, errw io.Writer) int {
	fs := newFlags("drift", errw)
	o := driftOpts{store: &compareStore{errw: errw}}
	addCommon(fs, &o.logOpts)
	addDrift(fs, &o)
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	o.setFlags = givenFlags(fs)
	if !o.checkTool(errw) {
		return 2
	}
	return runDrift(&o, out, errw, false)
}

// driftRun is one run of drift (and of the judging part of report): each step's findings, for the steps after it.
type driftRun struct {
	o            *driftOpts
	out, errw    io.Writer
	quietSummary bool
	rc           int // the exit code when the run goes to the end

	now, since time.Time
	agyRead    bool // the Antigravity CLI logs were read
	tb         *pipeline.Tables
	copies     *drift.Copies
	tools      []string // the tools whose sessions are judged

	tiers    map[string]string // tool -> judging tier (agy left out when its judging is off)
	userSet  map[string]bool   // --model or settings.json "judge" chose the model: no automatic choice
	agyState agyJudgeState     // why Antigravity CLI sessions have no judging tier

	groupOn    map[string]bool
	rb         *drift.Rubric
	cache      string
	agyBlocked string // why agy judging is refused ("" when it is not)

	all, callers, sel []drift.Selected // the window's sessions, the calling conversation, the ones to judge
	nCopies           int              // sessions left out as copies of another (in neither all nor callers)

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
	needGroup bool              // results judged before are still to be grouped
	mayGroup  bool              // a grouping call may be made: needGroup, or what this run judges can be grouped
	groupsErr error             // why the earlier groupings cannot be read (nil when they can)
}

func runDrift(o *driftOpts, out, errw io.Writer, quietSummary bool) int {
	messages.SetLang(config.Language(o.lang))
	r := &driftRun{o: o, out: out, errw: errw, quietSummary: quietSummary, cache: o.cacheDir()}
	if o.agyUnlock {
		return r.agyUnlock()
	}
	for _, step := range []func() (rc int, end bool){r.readLogs, r.chooseTiers, r.loadRules, r.checkStored, r.agyRefusal,
		r.splitSessions, r.preflightJudges, r.limitSessions, r.printPlan, r.groupingPlan, r.checkGroups, r.judge} {
		if rc, end := step(); end {
			return rc
		}
	}
	if !quietSummary {
		r.printSummary()
	}
	return r.rc
}

// say prints a drift text on standard error.
func (r *driftRun) say(key string, kv ...any) { say(r.errw, py.Fill(messages.Drift[key], kv...)) }

// fail says an error that ends the run.
func (r *driftRun) fail(err error, rc int) (int, bool) {
	say(r.errw, err.Error())
	return rc, true
}

// readLogs reads the logs of the window and of the one before it, and names the tools to judge.
func (r *driftRun) readLogs() (int, bool) {
	if r.o.timeout <= 0 {
		r.say("timeout_positive")
		return 2, true
	}
	r.now = config.Now()
	var err error
	if r.since, err = parseSince(r.o.since, r.now); err != nil {
		return r.fail(err, 2)
	}
	lo := r.o.logOpts
	if lo.tool != "agy" {
		lo.tool = "" // every tool's logs are read, so the sessions left out by --tool can be counted
	}
	lo.readFrom = prevWindow(r.since, r.now)
	if r.tb, err = loadTables(&lo, r.since, r.errw); err != nil {
		return r.fail(err, 1)
	}
	r.agyRead = len(lo.agy()) > 0
	r.tools = config.ReadTools(len(r.o.agy()) > 0)
	if r.o.tool != "" {
		r.tools = []string{r.o.tool}
	}
	r.copies = drift.NewCopies(r.tb)
	return 0, false
}

// loadRules reads the grouping switches and the rubric.
func (r *driftRun) loadRules() (int, bool) {
	var err error
	if r.groupOn, err = groupingState(r.o); err != nil {
		return r.fail(err, 2)
	}
	if r.rb, err = loadRubric(r.o); err != nil {
		return r.fail(err, 1)
	}
	if _, ok := config.UserSettings().Grouping["agy"]; ok {
		r.say("grouping_agy")
	}
	return 0, false
}

// checkStored stops the run when the results of earlier checks are there but cannot be read: their sessions would be
// judged, and paid for, again.
func (r *driftRun) checkStored() (int, bool) {
	if err := drift.ResultsUnreadable(r.cache); err != nil {
		r.say("stored_unreadable", "msg", err.Error())
		return 1, true
	}
	r.groupsErr = drift.GroupsUnreadable(r.cache)
	return 0, false
}

// checkGroups stops the run when the earlier groupings cannot be read and it may make a grouping call: the same grouping
// would be paid for again. A dry run says so, and a run that groups nothing goes on without them.
func (r *driftRun) checkGroups() (int, bool) {
	switch {
	case r.groupsErr == nil:
	case !r.mayGroup:
		r.sayGroupsLeftOut()
	case r.o.dryRun:
		r.say("groups_unreadable_dry", "msg", r.groupsErr.Error())
	default:
		r.say("groups_unreadable", "msg", r.groupsErr.Error())
		return 1, true
	}
	return 0, false
}

// sayGroupsLeftOut says that earlier groupings are not shown, as they cannot be read. In report --run-drift the report
// says it.
func (r *driftRun) sayGroupsLeftOut() {
	if r.groupsErr != nil && !r.quietSummary {
		r.say("groups_left_out", "msg", r.groupsErr.Error())
	}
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

// window is the window's sessions of the tools (nil = all), without the conversation running this command, which is
// given apart, and without the sessions that are only a copy of another (copies says how many).
func (r *driftRun) window(tools []string) (all, callers []drift.Selected, copies int) {
	all = drift.Select(r.tb, r.since, r.now, tools, r.o.project, r.o.includeAuto, 0)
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
// CLI, agy judging off or refused), with what is said about the ones left out. The conversation running this command is
// still going: it stays "not checked yet" for a later check, and the next session takes its place under --max-sessions.
func (r *driftRun) splitSessions() (int, bool) {
	agyOff := r.agyState == agyJudgeOff
	r.all, r.callers, r.nCopies = r.window(r.tools)
	missing := map[string]int{}
	agyNoJudge, agyRefused := 0, 0
	done := drift.DoneIDs(r.results())
	for _, s := range r.all {
		p := judgeProvider(r.tiers[s.Tool])
		switch {
		case s.Tool == "agy" && p == "":
			// with judging off, a session already checked is not counted as not checked: the same rule as the sessions a
			// run skips (--recheck skips none)
			if !agyOff || r.o.recheck || !drift.IsDoneAnyModel(done, s.Key, r.rb.Version, r.rb.Settings) {
				agyNoJudge++
			}
		case s.Tool == "agy" && r.agyBlocked != "":
			agyRefused++
		case drift.Available(p):
			r.sel = append(r.sel, s)
		default:
			missing[p]++
		}
	}
	for _, t := range config.ToolNames() {
		if missing[t] > 0 && len(r.sel) > 0 {
			r.say("no_cli_skipped", "n", missing[t], "tool", t)
		}
	}
	if agyNoJudge > 0 && agyOff { // not an error: the run goes on with the others
		r.say("agy_off", "n", agyNoJudge)
		if r.o.tool == "agy" {
			r.say("agy_off_why")
		}
	} else if agyNoJudge > 0 {
		r.say("agy_no_judge_model", "n", agyNoJudge)
	}
	if agyRefused > 0 {
		say(r.errw, r.agyBlocked)
	}
	if len(r.sel) > 0 {
		return 0, false
	}
	if agyRefused > 0 || agyNoJudge > 0 && !agyOff {
		return 2, true
	}
	if len(missing) > 0 {
		n := 0
		for _, k := range missing {
			n += k
		}
		r.say("no_cli_any", "n", n)
		return 1, true
	}
	r.sayNoSessions(done, agyNoJudge)
	r.showStored()
	return 0, true
}

// sayNoSessions says that the window has no session to judge. nOff are its sessions left out as agy judging is off.
func (r *driftRun) sayNoSessions(done map[string]bool, nOff int) {
	if len(r.all) > 0 { // only Antigravity CLI sessions, whose judging is off
		if nOff == 0 {
			r.say("nothing")
		}
		r.sayCallerLeftOut(done)
		return
	}
	r.sayCallerLeftOut(done)
	if len(r.callers) > 0 {
		r.say("nothing")
	} else {
		r.say("none")
	}
}

// showStored shows the results there are although nothing is left to judge.
func (r *driftRun) showStored() {
	if r.o.dryRun || r.quietSummary {
		return
	}
	shown := shownSessions(r.o, r.tb, r.copies, r.results(), r.tools, r.since, r.now)
	if len(drift.ResultsOf(r.results(), shown)) > 0 {
		r.countTools()
		r.sayGroupsLeftOut()
		r.printSummary()
	}
}

// limitSessions makes the judge inputs and keeps the sessions this run judges (not judged yet, most recent first, up to
// --max-sessions and the Antigravity CLI cap), so a second run continues with older sessions.
func (r *driftRun) limitSessions() (int, bool) {
	o := r.o
	r.items = drift.Prepare(drift.NewRenderer(r.tb), r.sel, r.rb, r.tiers, !o.noCurrent)
	if tier := r.unpricedTier(); tier != "" && o.budget > 0 {
		r.say("budget_unpriced", "tier", tier, "b", o.budget)
		return 2, true
	}
	r.reread()                          // as it is now, after the judge CLI checks (see results)
	r.done = drift.DoneIDs(r.results()) // checked by any model of the tool counts (no paying twice)
	if o.recheck {
		r.done = drift.DoneIDsExact(r.results())
	}
	estimate := func() {
		r.lines, r.todo, _ = drift.EstimateLines(r.items, r.done, r.rb.Version, r.rb.Settings, o.budget)
	}
	estimate()
	r.pendingTotal, r.agyPending = len(r.todo), countTool(r.todo, "agy") // before the limit
	r.nAgain = drift.Outdated(r.everRead, r.sel)
	// Antigravity CLI sessions have a smaller default unless --max-sessions is given; with --tool agy it is the run's
	// limit, in a run of several tools it caps the agy sessions among the others
	if !slices.ContainsFunc(o.setFlags, func(f [2]string) bool { return f[0] == "max-sessions" }) && r.agyPending > 0 {
		if o.tool == "agy" {
			o.maxSessions = drift.AgyDefaultMaxSessions // the option itself: the plan's limit line and a rerun see it
		} else if r.agyPending > drift.AgyDefaultMaxSessions {
			r.agyCap = drift.AgyDefaultMaxSessions
		}
	}
	if over := r.overLimit(); len(over) > 0 { // judged ones stay (counted as skipped)
		r.items = slices.DeleteFunc(r.items, func(it drift.Item) bool { return over[it.Key] })
		r.sel = slices.DeleteFunc(r.sel, func(s drift.Selected) bool { return over[s.Key] })
		estimate()
	}
	if o.groupOnly {
		if o.noGroup {
			r.say("group_only_conflict")
			return 2, true
		}
		r.lines, r.todo, r.nAgain = nil, nil, 0
	}
	return 0, false
}

// overLimit are the sessions to judge that --max-sessions or the Antigravity CLI cap leaves for a later run.
func (r *driftRun) overLimit() map[string]bool {
	over := map[string]bool{}
	n, nAgy := 0, 0
	for _, it := range r.todo {
		if r.o.maxSessions > 0 && n >= r.o.maxSessions || it.Tool == "agy" && r.agyCap > 0 && nAgy >= r.agyCap {
			over[it.Key] = true
			continue
		}
		n++
		if it.Tool == "agy" {
			nAgy++
		}
	}
	return over
}

// unpricedTier is a judging tier without a price, which a budget cannot cap ("" when all have one).
func (r *driftRun) unpricedTier() string {
	for _, tool := range slices.Sorted(maps.Keys(r.tiers)) {
		t := r.tiers[tool]
		if _, ok := config.JudgeUSD(t, config.Usage{}); !ok && config.MeasuredUSDPerSession(t) == 0 {
			return t
		}
	}
	return ""
}

// sayCallerLeftOut says the conversation running this command was left out, only when it is not checked yet:
// otherwise nothing was left out.
func (r *driftRun) sayCallerLeftOut(done map[string]bool) {
	if slices.ContainsFunc(r.callers, func(c drift.Selected) bool {
		t, ok := r.tiers[c.Tool]
		return ok && !drift.IsDone(done, c.Key, t, r.rb.Version, r.rb.Settings)
	}) {
		r.say("caller_left_out")
	}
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

// shownSessions are the window's sessions of the tools (nil = all) that the report and drift's summary show, given all
// stored results. The conversation running the command is one of them, since a result it has is a result, though drift
// does not judge it now.
func shownSessions(o *driftOpts, tb *pipeline.Tables, copies *drift.Copies, all []py.Value, tools []string, since, now time.Time) []drift.Selected {
	return copies.Sessions(drift.Select(tb, since, now, tools, o.project, o.includeAuto, 0), drift.Read(all))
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
	r.stored = r.copies.ReadSince(r.everRead, r.since, r.now)
	if r.stored == nil {
		r.stored = []py.Value{}
	}
}

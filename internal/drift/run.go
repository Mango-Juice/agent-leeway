// Package drift is the in-depth check: a judge model reads a session by the rubric, and code checks its answer.
//
// One judgment, in the order to read it:
//  1. select.go picks the sessions and makes each judge input (Prepare). render.go writes the session's text, with the
//     agent's work from activity.go, the instruction files from instructions.go and the numbers U1, A1 from turns.go;
//     prompt.go is the instruction around the rubric (rubric.go).
//  2. run.go calls the judge for each session, stops when it must and stores the record (JudgeAll, judgeOne).
//  3. call.go runs the CLI, for claude and codex as claude_codex.go says, for agy as agy_judge.go says. judges.go picks
//     the model.
//  4. answer.go checks the quotes and works out the sizes and the verdict.
//  5. results.go reads the records back. outdated.go and rules_version.go say which still stand, copies.go and window.go
//     what of them a report counts. group.go then groups the problems of several sessions.
package drift

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Options of a judging run.
type Options struct {
	Concurrency int           // calls in flight at once (default 3)
	Timeout     time.Duration // per call (default 30 min)
	Budget      float64       // 0 = no cap
	Log         func(string)
	Now         func() float64    // stamps records (Unix seconds; default the clock)
	CLIVersions map[string]string // the preflight-checked version of each judge CLI, recorded with every judgment
}

func (o *Options) setDefaults() {
	if o.Concurrency <= 0 {
		o.Concurrency = 3
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Log == nil {
		o.Log = func(string) {}
	}
	if o.Now == nil {
		o.Now = func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	}
}

// stampTime is a stamp of Options.Now as a time.
func stampTime(ts float64) time.Time { return time.Unix(0, int64(ts*1e9)).UTC() }

// cliVersion is the judge CLI's version as recorded, null when it is not known.
func (o *Options) cliVersion(tool string) py.Value {
	if v, ok := o.CLIVersions[tool]; ok {
		return py.String(v)
	}
	return py.Value{}
}

// Outcome of a run.
type Outcome struct {
	Done          int
	Spent         float64 // list price of finished calls; a failed call without usage counts at its estimate
	StoppedReason string
	Failed        bool   // stopped by failures, a usage limit, a configuration error, a refused model or a cancel
	Refused       string // the tier whose model the CLI refused (unknown or not allowed for the account)
	RefusedTaken  bool   // agy: it answered with another model than Refused (false: it did not take the model at all)
	Unsaved       bool   // stopped because a judgment could not be saved: a rerun helps only once the cache can be written
}

// JudgeAll judges items, Concurrency at a time, appending one record per finished call.
//
// Stopping rules (calls in flight finish and are recorded, no new one starts):
//   - Budget: the actual cost of finished calls plus the estimates of calls in flight plus the next call's estimate
//     must stay within the budget.
//   - Limit: a provider answered with a usage-limit or rate-limit message.
//   - Failures: two sessions next to each other in the judging order have both failed, whichever call ended first.
//   - Cancel (ctx): every child process tree is ended; calls in flight are not recorded (a rerun judges them).
//
// A call that runs longer than Timeout is ended (with its process tree) and recorded as failed.
func JudgeAll(ctx context.Context, cache string, todo []Item, rb *Rubric, o Options) Outcome {
	o.setDefaults()
	system := BuildSystem(rb.Body, rb.Settings)
	j := &judging{Options: o, cache: cache, todo: todo, failed: make([]bool, len(todo)), said: map[string]bool{}}
	var mu sync.Mutex // guards j
	ended := sync.NewCond(&mu)
	takeAgyLogLost() // one left from before this run is not this run's: dropped

	mu.Lock()
	defer mu.Unlock()
	for idx, it := range todo {
		for j.inFlight >= o.Concurrency && j.StoppedReason == "" && ctx.Err() == nil {
			ended.Wait()
		}
		if ctx.Err() != nil {
			j.stop(messages.Drift["stop_cancel"])
		}
		if o.Budget > 0 && j.Spent+j.reserved+it.EstUSD > o.Budget && j.stop(py.Fill(messages.Drift["stop_budget"], "b", o.Budget)) {
			j.Failed = false
		}
		if j.StoppedReason != "" {
			break
		}
		j.inFlight++
		j.reserved += it.EstUSD
		go func() {
			rec, notes, err := judgeOne(ctx, it, system, rb, o)
			mu.Lock()
			defer mu.Unlock()
			j.sayNotes(it.Tool, notes)
			if endsCheck(err) {
				j.stopFor(err)
			} else {
				j.save(idx, rec, err)
			}
			j.inFlight--
			j.reserved -= it.EstUSD
			ended.Broadcast()
		}()
	}
	for j.inFlight > 0 {
		ended.Wait()
	}
	if ctx.Err() != nil {
		j.stop(messages.Drift["stop_cancel"])
	}
	return j.Outcome
}

// judging is the state of one JudgeAll run.
type judging struct {
	Options
	Outcome
	cache    string
	todo     []Item
	inFlight int
	reserved float64         // the estimates of the calls in flight
	failed   []bool          // by the item's place in todo
	said     map[string]bool // notices already shown: each is shown once per run
}

// stop ends the run as failed for a reason, unless it already has one.
func (j *judging) stop(reason string) bool {
	if j.StoppedReason != "" {
		return false
	}
	j.StoppedReason, j.Failed = reason, true
	return true
}

// stopFor stops the run for an error that ends the check (endsCheck). A cancel is said by JudgeAll itself.
func (j *judging) stopFor(err error) {
	var lim *ErrLimit
	var model *ErrModel
	var cfg *ErrConfig
	switch {
	case errors.Is(err, context.Canceled):
	case errors.As(err, &lim):
		j.stop(py.Fill(messages.Drift["stop_limit"], "msg", py.Head(lim.Msg, 120)))
	case errors.As(err, &model): // never switch models silently
		if j.stop(py.Fill(messages.Drift["stop_model"], "model", ModelName(model.Tier), "msg", py.Head(model.Msg, 300))) {
			j.Refused, j.RefusedTaken = model.Tier, !model.NotTaken
		}
	case errors.As(err, &cfg):
		j.stop(py.Fill(messages.Drift["stop_config"], "msg", py.Head(cfg.Shown(), 300)))
	}
}

// sayNotes shows what a call's CLI had to say, and that an agy judge record could not be written.
func (j *judging) sayNotes(tool string, notes []string) {
	if e := takeAgyLogLost(); e != nil && !j.said["agy log"] {
		j.said["agy log"] = true
		j.Log(py.Fill(messages.Drift["agy_log_unwritten"], "msg", e.Error()))
	}
	for _, n := range notes {
		if n != "" && !j.said["note "+n] {
			j.said["note "+n] = true
			j.Log(py.Fill(messages.Drift["cli_note"], "tool", strings.TrimSuffix(messages.Tool[tool], " CLI"), "msg", n))
		}
	}
}

// save writes a finished call's record, counts its cost and shows how it went. err is its ordinary failure, if any.
func (j *judging) save(idx int, rec py.Value, err error) {
	it := j.todo[idx]
	saveErr := appendJSONL(ResultsPath(j.cache), rec)
	usd, ok := rec.Get("usd").Num()
	if ok {
		j.Spent += usd
	} else {
		j.Spent += it.EstUSD // a failed or timed-out call may still have been billed: count its estimate
	}
	if saveErr != nil { // paid for but not on disk: say so, and spend no more
		if j.stop(py.Fill(messages.Drift["stop_unsaved"], "msg", saveErr.Error())) {
			j.Unsaved = true
		}
		return
	}
	if e := rec.Get("error"); e.Truthy() {
		j.failed[idx] = true
		shown := e.S // the stored error is English; the screen gets the user's language where there is one
		if err != nil && !errors.Is(err, proc.ErrTimeout) {
			shown = shownText(err)
		}
		j.Log(py.Fill(messages.Drift["failed"], "tier", it.Tier, "err", py.Head(shown, 300)))
		if idx > 0 && j.failed[idx-1] || idx+1 < len(j.failed) && j.failed[idx+1] {
			j.stop(py.Fill(messages.Drift["stop_fail"], "err", py.Head(shown, 300)))
		}
		return
	}
	j.Done++
	v := rec.Get("derived").S
	j.Log(py.Fill(messages.Drift["progress"], "i", j.Done, "n", len(j.todo), "tool", it.Tool, "project", it.Project,
		"verdict", cmp.Or(messages.Verdict[v], v), "usd", usd))
}

// judgeCall is the judge call judgeOne makes (Call; a test puts in one that fails as it needs). Tests that
// change it must not run in parallel with other judging tests: it is one package variable.
var judgeCall = Call

// judgeOne calls the judge and builds the record; notes are the CLI's notices. An error that ends the check returns no
// record; another one comes back with the record that stores its English text.
func judgeOne(ctx context.Context, it Item, system string, rb *Rubric, o Options) (rec py.Value, notes []string, err error) {
	a, err := judgeCall(ctx, it.Tier, system, it.Body, o.Timeout)
	if endsCheck(err) {
		return py.Value{}, a.Notes, err
	}
	u, sec, ts := a.Usage, a.Seconds, o.Now()
	rec = py.NewObject("run_id", RunID(it.Key, it.Tier, rb.Version, rb.Settings), "key", it.Key, "tool", it.Tool, "project", it.Project, "tier", it.Tier)
	errText, tool := failureText(err, o.Timeout), strings.SplitN(it.Tier, ":", 2)[0]
	var out, usd, model py.Value
	usage := py.NewObject()
	if err != nil {
		sec = 0
	} else {
		if out, _ = Parse(a.Text); !out.Truthy() { // an empty object is stored as the output, but is no answer
			errText = "PARSE_ERROR"
		}
		if u.Fallback && u.Model != "" { // the CLI answered with another model: record that one
			py.SetAll(rec, "tier", tool+":"+u.Model, "requested_tier", it.Tier)
		}
		usage, model = usageValue(u), py.String(u.Model)
		var others []py.Value // models the CLI used besides; priced into "usd"
		for _, e := range u.Extra {
			others = append(others, py.NewObject("model", e.Model, "input", tokens(e.Input), "cache_read", tokens(e.CacheRead), "cache_write", tokens(e.CacheWrite), "output", tokens(e.Output)))
		}
		if len(others) > 0 {
			py.SetAll(usage, "other_models", others)
		}
		if x, ok := config.JudgeUSD(it.Tier, u, stampTime(ts)); ok {
			usd = py.ValueOf(x)
		}
	}
	py.SetAll(rec, "model", model, "rubric_version", rb.Version, "settings", rb.Settings.Value(), "error", orNull(errText),
		"seconds", py.Round(sec, 1), "usd", usd, "usage", usage)
	addJudgment(rec, it, out, rb.Settings)

	// how this judgment was made (not part of the judge input)
	py.SetAll(rec, inputRulesField, inputRules)
	var partial py.Value
	if it.OmittedChars > 0 {
		partial = py.NewObject("omitted_chars", it.OmittedChars, "total_chars", it.TotalChars)
	}
	origin := "direct"
	if it.OriginUncertain {
		origin = "uncertain"
	}
	py.SetAll(rec, "partial", partial, "origin", origin, "rubric_source", rb.Source(), "judge_cli", o.cliVersion(tool), "ts", ts)
	return rec, a.Notes, err
}

// addJudgment checks the judge's answer (out, null when there is none) against the session and stores what stands.
func addJudgment(rec py.Value, it Item, out py.Value, st Settings) {
	var problems, derived, verdict py.Value
	verify, kept, dropped := py.NewObject(), out, 0
	var unsure []py.Value // events that rest on a rule nobody knows to have stood when the session ran
	if out.Truthy() {
		verify = Verify(out, it.Locs)
		kept, dropped = DropUngrounded(out)
		if it.Warning != "" {
			kept, unsure = dropEvents(kept, restsOnFileRule)
		}
		unconfirmed := ConfirmCorrections(out, it.Locs) // before Validate, which looks at the field it adds
		problems, derived, verdict = py.ValueOf(append(Validate(out), unconfirmed...)), py.String(DerivedVerdict(kept, st)), out.Get("verdict")
	}
	py.SetAll(rec, "verify", verify, "dropped_events", dropped, "verdict", verdict, "derived", derived, "schema_problems", problems,
		"instr_warning", orNull(it.Warning), "n_user", it.NUser, "out", kept)
	if len(unsure) > 0 { // kept apart: the reports only say how many
		py.SetAll(rec, LeftOutField, unsure)
	}
}

// endsCheck says whether a judge call's error ends the check and is not recorded: a cancel, a usage limit, a refused
// model or a setup problem. Any other error is an ordinary failure, which is recorded.
func endsCheck(err error) bool {
	var lim *ErrLimit
	var model *ErrModel
	var cfg *ErrConfig
	return errors.Is(err, context.Canceled) || errors.As(err, &lim) || errors.As(err, &model) || errors.As(err, &cfg)
}

// failureText is an ordinary failure of a call as stored, "" for none.
func failureText(err error, timeout time.Duration) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, proc.ErrTimeout):
		return "timeout after " + timeout.String()
	}
	return py.Head(err.Error(), 300)
}

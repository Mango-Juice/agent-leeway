package drift

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// ResultsPath is the local results file: one JSON record per judged session, appended; reruns skip
// sessions already judged with the same tier, rubric file and settings.
func ResultsPath(cache string) string { return filepath.Join(cache, "drift", "results.jsonl") }

// LoadResults reads every record (unreadable lines are skipped). Each one's tier is given by the model that judged
// it (RecordTier), so every reader tells two versions of a model apart; the file is not changed.
func LoadResults(cache string) []py.Value {
	recs := loadJSONL(ResultsPath(cache))
	for _, r := range recs {
		if t := r.Get("tier").S; t != "" {
			r.O.Set("tier", py.String(RecordTier(t, recordedModel(r))))
		}
	}
	return recs
}

// loadJSONL reads one JSON object per line (nil when the file cannot be read; other lines are skipped).
func loadJSONL(path string) []py.Value {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []py.Value
	for _, line := range strings.Split(py.DecodeBytes(b), "\n") {
		if v, err := py.Loads(line); err == nil && v.K == py.Obj {
			out = append(out, v)
		}
	}
	return out
}

// ResultsOf are the records of the given sessions, in file order.
func ResultsOf(records []py.Value, sessions []Selected) []py.Value {
	keys := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		keys[s.Key] = true
	}
	var out []py.Value
	for _, r := range records {
		if keys[r.Get("key").S] {
			out = append(out, r)
		}
	}
	return out
}

// ResultsInOrder are the records of the given sessions in the order of the sessions (InSessionOrder): not the
// order in which judge calls running at once ended.
func ResultsInOrder(records []py.Value, sessions []Selected) []py.Value {
	order := make([]string, 0, len(sessions))
	for _, s := range sessions {
		order = append(order, s.Key)
	}
	return InSessionOrder(ResultsOf(records, sessions), order)
}

// InSessionOrder puts judged records in the order of the sessions they judge (keys: the window's sessions, most
// recent first, as Select gives them; a session not in keys after them, by key). Within one session the records
// keep their file order, which is the order they were judged in (one check judges a session with one tier; a later
// check appends after it), so whoever takes a session's last record still gets its most recent judgment. Within
// one check this is the order judging one session at a time writes, so what a report shows (counts in first-seen
// order, the example quotes, ties between cards) does not depend on which of several judge calls running at once
// ended first. The file is not changed.
func InSessionOrder(recs []py.Value, keys []string) []py.Value {
	pos := make(map[string]int, len(keys))
	for i, k := range keys {
		if _, ok := pos[k]; !ok {
			pos[k] = i
		}
	}
	at := func(r py.Value) int {
		if i, ok := pos[r.Get("key").S]; ok {
			return i
		}
		return len(keys)
	}
	out := append([]py.Value(nil), recs...)
	sort.SliceStable(out, func(a, b int) bool {
		if pa, pb := at(out[a]), at(out[b]); pa != pb {
			return pa < pb
		}
		return out[a].Get("key").S < out[b].Get("key").S // equal for one session: SliceStable keeps the file order
	})
	return out
}

// RunID identifies a judgment: session, tier, rubric version and a hash of the settings
// (json.dumps(settings, sort_keys=True, ensure_ascii=False), as the reference writes it). Spellings of one model
// ("claude:claude-opus-5-5[1m]") share the tier its results are read under.
func RunID(key, tier, rubricVer string, st Settings) string {
	return key + "|" + RecordTier(tier, "") + "|" + rubricVer + "|" + settingsHash(st)
}

// settingsHash is the part of a run id that names the rubric settings S1..S10.
func settingsHash(st Settings) string {
	s := py.DumpsOpt(st.Value(), py.DumpOpts{SortKeys: true})
	h := sha1.Sum([]byte(py.ReplaceSurrogates(s, "?")))
	return hex.EncodeToString(h[:])[:8]
}

// EstimateLines is the estimate shown before judging; todo are the items not judged yet.
func EstimateLines(items []Item, done map[string]bool, rubricVer string, st Settings, budget float64) ([]string, []Item, float64) {
	var todo []Item
	for _, it := range items {
		id := RunID(it.Key, it.Tier, rubricVer, st)
		if !done[id] && !done[anyModelOf(id)] {
			todo = append(todo, it)
		}
	}
	type agg struct {
		n   int
		usd float64
	}
	by := map[string]*agg{}
	var tiers []string
	for _, it := range todo {
		b := by[it.Tier]
		if b == nil {
			b = &agg{}
			by[it.Tier] = b
			tiers = append(tiers, it.Tier)
		}
		b.n++
		b.usd += it.EstUSD
	}
	var lines []string
	if len(items) != len(todo) {
		lines = append(lines, fmtMsg(messages.Drift["resumed"], "n", len(items)-len(todo)))
	}
	total := 0.0
	for _, t := range tiers {
		ref := ""
		if r := config.MeasuredUSDPerSession(RecordTier(t, "")); r != 0 {
			ref = fmtMsg(messages.Drift["est_ref"], "ref", r)
		} else if !strings.HasPrefix(t, "agy:") { // agy judges on its plan: est_total_agy says what its amount means
			ref = messages.Drift["est_no_ref"]
		}
		if _, priced := config.JudgeUSD(t, config.Usage{}); !priced && config.MeasuredUSDPerSession(t) == 0 {
			lines = append(lines, fmtMsg(messages.Drift["est_unpriced"], "tier", t, "n", by[t].n))
			continue
		}
		lines = append(lines, fmtMsg(messages.Drift["est_line"], "tier", t, "n", by[t].n, "usd", by[t].usd, "ref", ref))
		total += by[t].usd
	}
	bud := ""
	if budget > 0 {
		bud = fmtMsg(messages.Drift["est_budget"], "b", budget)
	}
	tot := "est_total"
	if allAgy(todo) {
		tot = "est_total_agy"
	}
	if s := split(todo); s.mixed() && total > 0 {
		lines = append(lines, fmtMsg(messages.Drift["est_total_mixed"], "usd", total, "cli", s.cli(), "a", s.usd, "b", s.agyUSD, "budget", bud))
	} else {
		lines = append(lines, fmtMsg(messages.Drift[tot], "usd", total, "budget", bud))
	}
	return lines, todo, total
}

// DefaultMaxSessions is how many of the most recent sessions a drift run judges unless --max-sessions says
// otherwise (0 = all). A first check-up stays light, and 50 sessions give enough events to see which causes
// dominate. There is no default dollar budget: --budget is an optional limit.
const DefaultMaxSessions = 50

// AgyDefaultMaxSessions is the same for Antigravity CLI sessions: agy judges them on the user's own agy plan, and
// one 5-hour agy window holds about 47 of them, so a default check stays well
// inside one window. In a run of several tools it caps the agy sessions among the DefaultMaxSessions.
const AgyDefaultMaxSessions = 30

// BudgetFit is how many of the items, in judging order (the order Select returns: most recent first, ties by
// session key), fit within the budget by their estimates. The run itself checks the budget again before each
// call with the actual cost of finished calls, so this is a forecast.
func BudgetFit(todo []Item, budget float64) int {
	if budget <= 0 {
		return len(todo)
	}
	sum := 0.0
	for i, it := range todo {
		sum += it.EstUSD
		if sum > budget+1e-9 {
			return i
		}
	}
	return len(todo)
}

// PlanLines is the pre-run summary, sessions first: how many were selected, how many will be judged (one call
// each) and what that means on a subscription and with an API key, then one line per limit that cuts the run.
// total is the number of sessions selected before --max-sessions; maxSessions 0 means no such limit.
func PlanLines(total, pending, maxSessions int, todo []Item, budget float64) []string {
	m := BudgetFit(todo, budget)
	usd := 0.0
	for _, it := range todo[:m] {
		usd += it.EstUSD
	}
	priced := true
	for _, it := range todo[:m] {
		if it.EstUSD <= 0 { // no price row and no measured cost for its model
			priced = false
		}
	}
	key := "plan_line"
	switch {
	case !priced: // no price row for the model: plan-usage wording only, no dollar figure
		key = "plan_line_unpriced"
	case allAgy(todo[:m]): // agy runs on the user's agy plan: the dollars are a list-price conversion only
		key = "plan_line_agy"
	}
	lines := []string{fmtMsg(messages.Drift[key], "n", total, "m", m, "usd", usd)}
	if s := split(todo[:m]); key == "plan_line" && s.mixed() { // agy's part apart: it has no API-key path
		lines[0] = fmtMsg(messages.Drift["plan_line_mixed"], "n", total, "m", m, "k", s.n, "cli", s.cli(), "usd", s.usd, "a", s.agyN, "ausd", s.agyUSD)
	}
	if maxSessions > 0 && pending > maxSessions {
		lines = append(lines, fmtMsg(messages.Drift["cut_max"], "k", maxSessions, "total", pending))
	}
	if m < len(todo) {
		lines = append(lines, fmtMsg(messages.Drift["cut_budget"], "b", budget, "m", m, "todo", len(todo)))
	}
	return lines
}

func fmtMsg(tmpl string, kv ...any) string {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return py.Format(tmpl, m)
}

// Options of a judging run.
type Options struct {
	Concurrency int           // calls in flight at once (default 3)
	Timeout     time.Duration // per call (default 30 min)
	Budget      float64       // 0 = no cap
	Log         func(string)
	// Now stamps records (Unix seconds; default the clock).
	Now func() float64
	// CLIVersions is the preflight-checked version of each judge CLI, recorded with every judgment.
	CLIVersions map[string]string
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
// Stopping rules:
//   - Budget: before a call starts, the actual cost of finished calls plus the estimates of calls in flight
//     plus this call's estimate must stay within the budget; otherwise no new call starts.
//   - Limit: when a provider answers with a usage-limit or rate-limit message, no new call starts; calls in
//     flight finish and are recorded, then the run ends.
//   - Failures: when two sessions next to each other in the judging order have both failed, no new call starts;
//     calls in flight finish and are recorded. (With one call at a time this is "two failures in a row", as in
//     the reference; with several in flight it does not depend on which call happens to finish first.)
//   - Cancel (ctx): every child process tree is ended; calls in flight are not recorded (a rerun judges them).
//   - Timeout: a call that runs longer than Timeout is ended (with its process tree) and recorded as failed.
func JudgeAll(ctx context.Context, cache string, todo []Item, rb *Rubric, o Options) Outcome {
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
	system := BuildSystem(rb.Body, rb.Settings)
	_ = os.MkdirAll(filepath.Dir(ResultsPath(cache)), 0o700)
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	var out Outcome
	inFlight, reserved := 0, 0.0
	state := make([]int8, len(todo)) // 0 pending, 1 ok, 2 failed
	stop := ""
	budgetStop := false
	seenNote := map[string]bool{} // a CLI notice is shown once per run
	logLostSaid := false          // an unwritten agy judge record is said once per run
	takeAgyLogLost()              // an unwritten record left from before this run is not this run's: dropped
	for idx, it := range todo {
		mu.Lock()
		for inFlight >= o.Concurrency && stop == "" && ctx.Err() == nil {
			cond.Wait()
		}
		if stop == "" && ctx.Err() != nil {
			stop = messages.Drift["stop_cancel"]
		}
		if stop == "" && o.Budget > 0 && out.Spent+reserved+it.EstUSD > o.Budget {
			stop = fmtMsg(messages.Drift["stop_budget"], "b", o.Budget)
			budgetStop = true
		}
		if stop != "" {
			mu.Unlock()
			break
		}
		inFlight++
		reserved += it.EstUSD
		mu.Unlock()
		go func(idx int, it Item) {
			notes := &Notes{}
			rec, err := judgeOne(WithNotes(ctx, notes), it, system, rb, o)
			mu.Lock()
			if e := takeAgyLogLost(); e != nil && !logLostSaid { // said once per run
				logLostSaid = true
				o.Log(fmtMsg(messages.Drift["agy_log_unwritten"], "msg", e.Error()))
			}
			for _, n := range notes.List {
				if !seenNote[n] {
					seenNote[n] = true
					o.Log(fmtMsg(messages.Drift["cli_note"], "tool", messages.Tool[it.Tool], "msg", n))
				}
			}
			defer func() {
				inFlight--
				reserved -= it.EstUSD
				cond.Broadcast()
				mu.Unlock()
			}()
			switch st := stopOf(err); st.kind {
			case stopCancel:
				return
			case stopLimit:
				if stop == "" {
					stop = fmtMsg(messages.Drift["stop_limit"], "msg", py.Head(st.limit.Msg, 120))
				}
				return
			case stopModel: // the model itself was refused: stop, never switch models silently
				if stop == "" {
					stop = fmtMsg(messages.Drift["stop_model"], "model", ModelName(st.model.Tier), "msg", py.Head(st.model.Msg, 300))
					out.Refused, out.RefusedTaken = st.model.Tier, !st.model.NotTaken
				}
				return
			case stopConfig:
				if stop == "" {
					stop = fmtMsg(messages.Drift["stop_config"], "msg", py.Head(st.cfg.Shown(), 300))
				}
				return
			}
			saveErr := appendRecord(cache, rec)
			if u, ok := rec.Get("usd").Num(); ok {
				out.Spent += u
			} else {
				out.Spent += it.EstUSD // a failed or timed-out call may still have been billed: count its estimate
			}
			if saveErr != nil { // paid for but not on disk: say so, and judge no more (no more money spent)
				if stop == "" {
					stop = fmtMsg(messages.Drift["stop_unsaved"], "msg", saveErr.Error())
					out.Unsaved = true
				}
				return
			}
			if e := rec.Get("error"); e.Truthy() {
				state[idx] = 2
				shown := e.S // the stored error is English; the screen gets the user's language where there is one
				if err != nil && !errors.Is(err, proc.ErrTimeout) {
					shown = shownText(err)
				}
				o.Log(fmtMsg(messages.Drift["failed"], "tier", it.Tier, "err", py.Head(shown, 300)))
				if ((idx > 0 && state[idx-1] == 2) || (idx+1 < len(state) && state[idx+1] == 2)) && stop == "" {
					stop = fmtMsg(messages.Drift["stop_fail"], "err", py.Head(shown, 300))
				}
				return
			}
			state[idx] = 1
			out.Done++
			usd, _ := rec.Get("usd").Num()
			v := rec.Get("derived").S
			if l, ok := messages.Verdict[v]; ok {
				v = l
			}
			o.Log(fmtMsg(messages.Drift["progress"], "i", out.Done, "n", len(todo), "tool", it.Tool, "project", it.Project, "verdict", v, "usd", usd))
		}(idx, it)
	}
	mu.Lock()
	for inFlight > 0 {
		cond.Wait()
	}
	if ctx.Err() != nil && stop == "" {
		stop = messages.Drift["stop_cancel"]
	}
	out.StoppedReason = stop
	out.Failed = stop != "" && !budgetStop
	mu.Unlock()
	return out
}

// judgeCall is the judge call judgeOne makes (Call; a test puts in one that fails as it needs). Tests that
// change it must not run in parallel with other judging tests: it is one package variable.
var judgeCall = Call

var recMu sync.Mutex

func appendRecord(cache string, rec py.Value) error {
	recMu.Lock()
	defer recMu.Unlock()
	return appendJSONL(ResultsPath(cache), rec)
}

// appendJSONL adds one record as a line (private to the user); the error says why it is not on disk.
func appendJSONL(path string, rec py.Value) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(py.DumpsOpt(rec, py.DumpOpts{}) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// A judge call's error that ends the check (and is not recorded): a cancel, a usage limit, a refused model or a
// setup problem, in the order they are told apart; any other error is an ordinary failure, which is recorded.
const (
	stopNone = iota
	stopCancel
	stopLimit
	stopModel
	stopConfig
)

type callStop struct {
	kind  int
	limit *ErrLimit
	model *ErrModel
	cfg   *ErrConfig
}

func stopOf(err error) callStop {
	var s callStop
	switch {
	case errors.Is(err, context.Canceled):
		s.kind = stopCancel
	case errors.As(err, &s.limit):
		s.kind = stopLimit
	case errors.As(err, &s.model):
		s.kind = stopModel
	case errors.As(err, &s.cfg):
		s.kind = stopConfig
	}
	return s
}

func numV(x float64) py.Value {
	if x == math.Trunc(x) && math.Abs(x) < 1e15 {
		return py.Value{K: py.Int, I: int64(x)}
	}
	return py.Value{K: py.Float, F: x}
}

// judgeOne calls the judge and builds the record (a limit or cancel error returns no record; another error comes
// back with the record that stores its English text).
func judgeOne(ctx context.Context, it Item, system string, rb *Rubric, o Options) (py.Value, error) {
	text, u, sec, err := judgeCall(ctx, it.Tier, system, it.Body, o.Timeout)
	if stopOf(err).kind != stopNone {
		return py.Value{}, err
	}
	var out py.Value
	errText := ""
	haveUsage := false
	if err != nil {
		if errors.Is(err, proc.ErrTimeout) {
			errText = "timeout after " + o.Timeout.String()
		} else {
			errText = py.Head(err.Error(), 300)
		}
		text, sec = "", 0
	} else {
		haveUsage = true
		if v, ok := Parse(text); ok {
			out = v // an empty object is kept as the (empty) output but counts as a parse error, as in the reference
		}
		if !out.Truthy() {
			errText = "PARSE_ERROR"
		}
	}
	rec := &py.Object{}
	set := func(k string, v py.Value) { rec.Set(k, v) }
	str := func(s string) py.Value { return py.String(s) }
	null := py.Value{}
	set("run_id", str(RunID(it.Key, it.Tier, rb.Version, rb.Settings)))
	set("key", str(it.Key))
	set("tool", str(it.Tool))
	set("project", str(it.Project))
	set("tier", str(it.Tier))
	if haveUsage && u.Fallback && u.Model != "" { // the CLI answered with another model: record that one
		prov, _, _ := strings.Cut(it.Tier, ":")
		set("tier", str(prov+":"+u.Model))
		set("requested_tier", str(it.Tier))
	}
	usage, usd, model := null, null, null
	if haveUsage {
		uo := &py.Object{}
		uo.Set("input", numV(u.Input))
		uo.Set("cache_read", numV(u.CacheRead))
		uo.Set("cache_write", numV(u.CacheWrite))
		uo.Set("output", numV(u.Output))
		uo.Set("model", str(u.Model))
		if len(u.Extra) > 0 { // other models the CLI used in the same call; priced into "usd"
			var ex []py.Value
			for _, e := range u.Extra {
				eo := &py.Object{}
				eo.Set("model", str(e.Model))
				eo.Set("input", numV(e.Input))
				eo.Set("cache_read", numV(e.CacheRead))
				eo.Set("cache_write", numV(e.CacheWrite))
				eo.Set("output", numV(e.Output))
				ex = append(ex, py.Value{K: py.Obj, O: eo})
			}
			uo.Set("other_models", py.Value{K: py.Arr, A: ex})
		}
		usage = py.Value{K: py.Obj, O: uo}
		if x, ok := config.JudgeUSD(it.Tier, u); ok {
			usd = py.Value{K: py.Float, F: x}
		}
		model = str(u.Model)
	} else {
		usage = py.Value{K: py.Obj, O: &py.Object{}}
	}
	set("model", model)
	set("rubric_version", str(rb.Version))
	set("settings", rb.Settings.Value())
	if errText != "" {
		set("error", str(errText))
	} else {
		set("error", null)
	}
	set("seconds", py.Value{K: py.Float, F: py.Round(sec, 1)})
	set("usd", usd)
	set("usage", usage)
	verify := py.Value{K: py.Obj, O: &py.Object{}}
	kept, dropped := out, 0
	var unsure []py.Value // events that rest on a rule nobody knows to have stood when the session ran
	derived, problems, verdict := null, null, null
	if out.Truthy() {
		verify = Verify(out, it.Locs)
		kept, dropped = DropUngrounded(out)
		var unconfirmed []string
		if !config.Legacy {
			if it.Warning != "" {
				kept, unsure = dropEvents(kept, restsOnFileRule)
			}
			unconfirmed = ConfirmCorrections(out, it.Locs)
		}
		derived = str(DerivedVerdict(kept, rb.Settings))
		var ps []py.Value
		for _, p := range append(Validate(out), unconfirmed...) {
			ps = append(ps, str(p))
		}
		if ps == nil {
			ps = []py.Value{}
		}
		problems = py.Value{K: py.Arr, A: ps}
		verdict = out.Get("verdict")
	}
	set("verify", verify)
	set("dropped_events", py.Value{K: py.Int, I: int64(dropped)})
	set("verdict", verdict)
	set("derived", derived)
	set("schema_problems", problems)
	if it.Warning != "" {
		set("instr_warning", str(it.Warning))
	} else {
		set("instr_warning", null)
	}
	set("n_user", py.Value{K: py.Int, I: int64(it.NUser)})
	set("out", kept)
	if len(unsure) > 0 { // kept apart: the reports only say how many
		set(LeftOutField, py.Value{K: py.Arr, A: unsure})
	}
	// facts about how this judgment was made (not part of the judge input)
	if !config.Legacy {
		set(inputRulesField, py.Value{K: py.Int, I: inputRules})
	}
	if it.OmittedChars > 0 {
		po := &py.Object{}
		po.Set("omitted_chars", py.Value{K: py.Int, I: int64(it.OmittedChars)})
		po.Set("total_chars", py.Value{K: py.Int, I: int64(it.TotalChars)})
		set("partial", py.Value{K: py.Obj, O: po})
	} else {
		set("partial", null)
	}
	origin := "direct"
	if it.OriginUncertain {
		origin = "uncertain"
	}
	set("origin", str(origin))
	set("rubric_source", str(rb.Source()))
	if v, ok := o.CLIVersions[strings.SplitN(it.Tier, ":", 2)[0]]; ok {
		set("judge_cli", str(v))
	} else {
		set("judge_cli", null)
	}
	set("ts", py.Value{K: py.Float, F: o.Now()})
	return py.Value{K: py.Obj, O: rec}, err // a failed call's error comes back with its record, for the screen (Shown)
}

// DoneIDs are run ids of successful records (resuming skips them).
//
// A session checked under the same rubric and settings by any model of its tool also counts as done (key
// AnyModelID), so a change of judging model never makes the user pay for the same session twice. So does one checked
// under earlier rules that still count (ByEarlierRules). --recheck (DoneIDsExact) counts only the same model and rules.
func DoneIDs(records []py.Value) map[string]bool {
	m := map[string]bool{}
	for id := range DoneIDsExact(records) {
		m[id] = true
		a := anyModelOf(id)
		if a == "" {
			continue
		}
		m[a] = true
		p := strings.Split(id, "|")
		for _, ver := range laterRules(p[2]) {
			m[AnyModelID(p[0], ver, p[3])] = true
		}
	}
	return m
}

// DoneIDsExact counts a session as done only for the same model: the run id of the tier that was asked for, and of
// the model that judged (RecordTier). A short key counts only when the model it stands for judged. A judgment resting
// on an untrue input (GivenUp) gives none.
func DoneIDsExact(records []py.Value) map[string]bool {
	m := map[string]bool{}
	for _, r := range records {
		if r.Get("error").Truthy() || GivenUp(r) {
			continue
		}
		id := r.Get("run_id").S
		p := strings.Split(id, "|")
		if len(p) != 4 {
			m[id] = true
			continue
		}
		tiers := []string{RecordTier(p[1], recordedModel(r))}
		if _, short := config.StoredJudgeModels[p[1]]; !short {
			tiers = append(tiers, p[1])
		}
		for _, t := range tiers {
			m[strings.Join([]string{p[0], t, p[2], p[3]}, "|")] = true
		}
	}
	return m
}

// AnyModelID is the done key of a session under a rubric version and settings hash, whatever model judged it.
func AnyModelID(key, rubricVer, settingsHash string) string {
	return "any|" + key + "|" + rubricVer + "|" + settingsHash
}

func anyModelOf(runID string) string {
	p := strings.Split(runID, "|")
	if len(p) != 4 {
		return ""
	}
	return AnyModelID(p[0], p[2], p[3])
}

// WriteInputs writes, for each session, exactly what its judge would read on stdin, and the system prompt,
// into dir (created private). Nothing is sent. Returns the number of sessions written.
func WriteInputs(dir string, items []Item, rb *Rubric) (int, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	write := func(name, text string) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(py.ReplaceSurrogates(text, "\uFFFD")), 0o600)
	}
	if err := write("system-prompt.md", BuildSystem(rb.Body, rb.Settings)); err != nil {
		return 0, err
	}
	for i, it := range items {
		key := it.Key
		if _, id, ok := strings.Cut(key, ":"); ok {
			key = py.Tail(id, 12)
		}
		name := fmt.Sprintf("%03d-%s-%s.txt", i+1, it.Tool, safeName.ReplaceAllString(key, "_"))
		if err := write(name, Stdin(it.Tier, it.Body)); err != nil {
			return i, err
		}
	}
	return len(items), nil
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// allAgy says whether every item is judged by agy itself (on the user's agy plan, no API key path).
func allAgy(items []Item) bool {
	for _, it := range items {
		if !strings.HasPrefix(it.Tier, "agy:") {
			return false
		}
	}
	return len(items) > 0
}

// judgeSplit is a run's sessions by who pays: the Claude Code and Codex CLIs (plan usage or an API key) and agy
// itself (the agy plan's usage only).
type judgeSplit struct {
	n, agyN       int
	usd, agyUSD   float64
	claude, codex bool
}

func split(items []Item) judgeSplit {
	var s judgeSplit
	for _, it := range items {
		switch {
		case strings.HasPrefix(it.Tier, "agy:"):
			s.agyN++
			s.agyUSD += it.EstUSD
		default:
			s.n++
			s.usd += it.EstUSD
			s.claude = s.claude || strings.HasPrefix(it.Tier, "claude:")
			s.codex = s.codex || strings.HasPrefix(it.Tier, "codex:")
		}
	}
	return s
}

func (s judgeSplit) mixed() bool { return s.n > 0 && s.agyN > 0 }

// cli names the other judges' CLIs: "Claude Code", "Codex" or both.
func (s judgeSplit) cli() string {
	switch {
	case s.claude && s.codex:
		return messages.Drift["cli_both"]
	case s.codex:
		return messages.Tool["codex"]
	}
	return messages.Tool["claude"]
}

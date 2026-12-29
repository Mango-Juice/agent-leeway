package drift

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// AgyJudgeLog is the record of every agy judge run: one JSON line per call with its conversation id and the
// safety checks (no prompt or answer text).
func AgyJudgeLog() string { return AgyJudgeLogIn(agyCache()) }

// AgyJudgeLogIn is the judge record under a given cache folder (every place that reads or writes one names it so).
func AgyJudgeLogIn(cache string) string { return filepath.Join(cache, "drift", "agy-judge.jsonl") }

// AgyCheck is the safety record of one agy judge call (written to AgyJudgeLog).
type AgyCheck struct {
	At             string `json:"at"`
	Conversation   string `json:"conversation_id"`
	Tier           string `json:"tier"`
	VersionBefore  string `json:"agy_version_before"`
	VersionAfter   string `json:"agy_version_after"`
	Permission     string `json:"permission_mode"`
	ToolsExecuted  int    `json:"tools_executed"`
	ToolsBlocked   int    `json:"tools_blocked"`
	HookDenials    int    `json:"hook_denials"`
	Status         string `json:"status"`
	Finished       string `json:"finished_reason,omitempty"`
	CreditText     bool   `json:"credit_or_quota_text"`
	MarkerCaught   bool   `json:"excluded_by_marker"`
	FolderCaught   bool   `json:"excluded_by_folder"`
	IDCaught       bool   `json:"excluded_by_id"`
	TranscriptSeen bool   `json:"transcript_found"`
	// AnsweredModels are the models the saved run's responses name, which must be the one asked for
	AnsweredModels []string `json:"answered_models,omitempty"`
	// Deadline (on a "started" record) is when this call's agy can no longer be running (agyDeadline). Until then a
	// "started" record without an outcome may be a call still going in another Leeway (openAgyRuns).
	Deadline string `json:"deadline,omitempty"`
	// Unlocked (on an --agy-unlock record) names the refusals it releases: their judge runs' ids.
	Unlocked []string `json:"unlocked,omitempty"`
	Outcome  string   `json:"outcome"`
}

func appendAgyLogTo(p string, c AgyCheck) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	return appendLine(p, b)
}

// agyLogLost is the first agy judge record of a call that could not be written (a judge log line, or the deny hook
// log; a refusal says so itself, in its error): judging goes on, and JudgeAll says it once per run (takeAgyLogLost).
var agyLogLost struct {
	sync.Mutex
	err error
}

func noteAgyLogLost(err error) {
	agyLogLost.Lock()
	defer agyLogLost.Unlock()
	agyLogLost.err = cmp.Or(agyLogLost.err, err)
}

// takeAgyLogLost returns the unwritten judge log line's error once, then nil.
func takeAgyLogLost() error {
	agyLogLost.Lock()
	defer agyLogLost.Unlock()
	err := agyLogLost.err
	agyLogLost.err = nil
	return err
}

// agyLogRec is one judge log line and the file it is in.
type agyLogRec struct {
	AgyCheck
	file string
	name string // a record without a conversation id: named by its own line (a hash and which copy of that line in its file)
	// Known limit: the copy is counted in each file alone, so the same line can be a different copy in two logs
}

// agyLogFiles are the judge logs read: this run's cache and the default one.
func agyLogFiles() []string {
	out := []string{AgyJudgeLog()}
	if def := AgyJudgeLogIn(config.CacheDir()); def != out[0] {
		out = append(out, def)
	}
	return out
}

// readAgyLogs reads the judge logs; one that is not there is empty, one that is there but cannot be read is an
// error (an unreadable log refuses, as a refusal in it would be missed).
func readAgyLogs() ([]agyLogRec, error) {
	var out []agyLogRec
	for _, p := range agyLogFiles() {
		b, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		copies := map[string]int{}
		for _, line := range strings.Split(string(b), "\n") {
			var v AgyCheck
			if json.Unmarshal([]byte(line), &v) == nil && (v.Outcome != "" || v.Conversation != "") {
				r := agyLogRec{AgyCheck: v, file: p}
				if v.Conversation == "" {
					line = strings.TrimSpace(line)
					copies[line]++
					sum := sha256.Sum256([]byte(line))
					r.name = fmt.Sprintf("line:%x-%d", sum[:8], copies[line])
				}
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// AgyJudgeIDs are the conversation ids of every agy judge run recorded in the judge logs of the given caches, this
// run's and the default one.
func AgyJudgeIDs(caches ...string) map[string]bool {
	ids := map[string]bool{}
	for _, c := range append(caches, agyCache(), config.CacheDir()) {
		for _, r := range loadJSONL(AgyJudgeLogIn(c)) {
			if id := r.Get("conversation_id").S; id != "" {
				ids[id] = true
			}
		}
	}
	return ids
}

// The judge log rule:
//  1. Only a real run (its own calls, and closing runs a killed Leeway left) and --agy-unlock write the judge log; a
//     dry run only reads it.
//  2. Whether a judge run's tools may have run is decided by one function (agyRunTools) from its saved transcript and,
//     while Leeway still has it, its stream, however the run ended. A live run with no transcript yet stays open; one
//     whose stream already shows a tool step that may have run is refused then, and one whose transcript shows such a
//     step later stops this Leeway's next agy call. A run closed later with neither is closed as cut. The last
//     assumption: agy does not change the transcript once its process tree has ended.
//  3. A refusal (a run whose tools may have run, or that ran in another permission mode) is named by its judge run's
//     conversation id (or, without one, by its own record line) and applies to the agy version it happened on; it is
//     released only by an --agy-unlock record that names it, and --agy-unlock names exactly the refusals shown to the
//     user at that moment.
//  4. A judge log that is there but cannot be read refuses agy judging; the other tools' sessions are still judged.
//
// So no rule compares times: the order of dry runs, real runs and --agy-unlock, a clock change or two records in the
// same second never change the answer.

// AgyBlocked is why agy may not judge now ("" when it may): a refusal on this agy version that no --agy-unlock
// names, or a judge log that cannot be read. A new agy version is checked again from its first call.
func AgyBlocked(version string) string { return agyBlockedAt(version, time.Now()) }

func agyBlockedAt(version string, now time.Time) string {
	recs, err := readAgyLogs()
	if err != nil {
		return py.Fill(messages.Drift["agy_log_unreadable"], "msg", err.Error())
	}
	released := agyReleased(recs)
	for _, f := range agyRefusals(recs, now) {
		if released[f.ID] || (f.Version != "" && version != "" && f.Version != version) {
			continue
		}
		return f.line()
	}
	return ""
}

// refuses says whether a judge run's stop refuses agy judging from now on (AgyBlocked).
func refuses(c AgyCheck) bool {
	return c.ToolsExecuted > 0 || (c.Permission != "" && c.Permission != agyToolPermission)
}

// AgyRefusal is one refusal: the judge run it comes from (its conversation id, or its own record line when it has
// none), when it happened (a cut run: when it could no longer be going), its kind and the agy version.
type AgyRefusal struct {
	ID, At, Kind, Version, Permission string
}

// Kinds of AgyRefusal.
const (
	AgyRefusedTool = "tool" // a tool step may have run
	AgyRefusedCut  = "cut"  // the same, found in a run a killed Leeway left
	AgyRefusedPerm = "perm" // another permission mode than Leeway set
)

func (f AgyRefusal) line() string {
	key := map[string]string{AgyRefusedTool: "agy_blocked_tool", AgyRefusedCut: "agy_blocked_cut", AgyRefusedPerm: "agy_blocked_perm"}[f.Kind]
	return py.Fill(messages.Drift[key], "at", f.At, "perm", f.Permission, "v", f.Version, "id", f.ID)
}

// agyRefusals are the refusals of the judge logs read: each record that refuses (refuses) and each open run past its
// Deadline whose tools may have run (as its closing would say), once per judge run.
func agyRefusals(recs []agyLogRec, now time.Time) []AgyRefusal {
	var out []AgyRefusal
	seen := map[string]bool{}
	add := func(c AgyCheck, name string) {
		f := AgyRefusal{ID: c.Conversation, At: c.At, Version: c.VersionBefore, Permission: c.Permission, Kind: AgyRefusedPerm}
		if f.ID == "" { // no conversation id (agy gave none): the record's own line names it, never its time alone
			f.ID = name
		}
		switch {
		case strings.HasPrefix(c.Outcome, "failed: cut:"):
			f.Kind = AgyRefusedCut
		case c.ToolsExecuted > 0:
			f.Kind = AgyRefusedTool
		}
		if !seen[f.ID] {
			seen[f.ID] = true
			out = append(out, f)
		}
	}
	for _, r := range recs {
		if strings.HasPrefix(r.Outcome, "failed") && refuses(r.AgyCheck) {
			add(r.AgyCheck, r.name)
		}
	}
	for _, o := range openAgyRuns(recs, now) {
		if o.past && o.state == AgyMayHaveRun {
			add(o.closing(), "")
		}
	}
	return out
}

// recordRefusal writes a stop that refuses agy judging (AgyBlocked) to this run's judge log and the default cache's, so
// a later run with either cache refuses agy judging.
func recordRefusal(c AgyCheck) (err error) {
	for _, p := range agyLogFiles() {
		err = cmp.Or(err, appendAgyLogTo(p, c))
	}
	return err
}

// agyReleased are the refusals some --agy-unlock record names.
func agyReleased(recs []agyLogRec) map[string]bool {
	out := map[string]bool{}
	for _, r := range recs {
		if r.Outcome == agyUnlocked {
			for _, id := range r.Unlocked {
				out[id] = true
			}
		}
	}
	return out
}

const agyUnlocked = "unlocked by the user"

// AgyUnlockResult is what --agy-unlock did: the refusals it released (none: nothing was written), the judge logs it
// was recorded in and those it could not write.
type AgyUnlockResult struct {
	Released []AgyRefusal
	Written  []string
	Failed   map[string]error
	// DefaultWritten: the default cache's judge log, which every check reads, has the release
	DefaultWritten bool
}

// AgyUnlock releases the refusals shown at this moment (drift --agy-unlock): every refusal of this run's cache and
// the default one that no unlock names yet, on any agy version. It records their ids in both judge logs and says
// which it could write. With nothing to release it writes nothing.
func AgyUnlock() (AgyUnlockResult, error) {
	now := time.Now()
	recs, err := readAgyLogs()
	if err != nil {
		return AgyUnlockResult{}, err
	}
	released := agyReleased(recs)
	res := AgyUnlockResult{Failed: map[string]error{}}
	c := AgyCheck{At: now.UTC().Format(time.RFC3339), Outcome: agyUnlocked}
	for _, f := range agyRefusals(recs, now) {
		if !released[f.ID] {
			res.Released = append(res.Released, f)
			c.Unlocked = append(c.Unlocked, f.ID)
		}
	}
	if len(res.Released) == 0 {
		return res, nil
	}
	for _, p := range agyLogFiles() {
		if err := appendAgyLogTo(p, c); err != nil {
			res.Failed[p] = err
			continue
		}
		res.Written = append(res.Written, p)
		res.DefaultWritten = res.DefaultWritten || p == AgyJudgeLogIn(config.CacheDir())
	}
	return res, nil
}

// agyDeadlineMargin covers what follows the end of a judge call before its record is written (the transcript wait,
// the version check) and small clock differences.
const agyDeadlineMargin = 2 * time.Minute

// agyDeadline is a call's Deadline, the time after which its agy can no longer be going (agy ends its turn at the
// limit, callAgy gives the process tree the limit plus a minute, and proc waits up to 5 seconds for its pipes).
// Known limit: it is wall-clock time. A clock set forward by more than agyDeadlineMargin, or a computer woken from sleep
// (on macOS the monotonic clock of the time limits stops meanwhile), can make a call another check is still running look
// past it: if its transcript has a call with no result yet, this is a refusal (the safe side); if not, it is closed as
// cut, and a tool step its agy runs after that is not seen if its own Leeway is killed too.
func agyDeadline(t0 time.Time, timeout time.Duration) string {
	return t0.Add(timeout + time.Minute + 5*time.Second + agyDeadlineMargin).UTC().Format(time.RFC3339)
}

// agyDeadlineOf is a "started" record's Deadline; one without it gets the default judge time limit from its start, and
// one whose start cannot be read either gets "" (taken as cut, and cleared by any --agy-unlock).
func agyDeadlineOf(s AgyCheck) string {
	if _, err := time.Parse(time.RFC3339, s.Deadline); err == nil {
		return s.Deadline
	}
	at, err := time.Parse(time.RFC3339, s.At)
	if err != nil {
		return ""
	}
	return agyDeadline(at, DefaultTimeout)
}

// agyOpen is a judge run with a "started" record and nothing after it, read from its saved transcript.
type agyOpen struct {
	s           AgyCheck
	file        string // the judge log its "started" record is in
	deadline    string // its Deadline (RFC 3339; "" when not even its start time can be read)
	past        bool   // the Deadline has passed: the run can no longer be going, it was cut
	state       AgyToolState
	ran, denied int
}

// openAgyRuns are the judge runs of recs whose "started" record has nothing after it (in any of the logs read).
// A run before its Deadline may still be going in another Leeway: only that Leeway records it.
func openAgyRuns(recs []agyLogRec, now time.Time) []agyOpen {
	closed := map[string]bool{}
	for _, r := range recs {
		if r.Outcome != "started" && r.Conversation != "" {
			closed[r.Conversation] = true
		}
	}
	var out []agyOpen
	seen := map[string]bool{}
	for _, r := range recs {
		if r.Outcome != "started" || r.Conversation == "" || closed[r.Conversation] || seen[r.Conversation] {
			continue
		}
		seen[r.Conversation] = true
		o := agyOpen{s: r.AgyCheck, file: r.file, deadline: agyDeadlineOf(r.AgyCheck)}
		d, err := time.Parse(time.RFC3339, o.deadline)
		o.past = err != nil || now.After(d)
		o.state, o.ran, o.denied = agyRunTools(agyRunCopies(r.Conversation), nil)
		out = append(out, o)
	}
	return out
}

// closing is the record that closes a cut run, dated when it could no longer be going (its Deadline): a refusal when
// a tool step may have run, otherwise "cut".
func (o agyOpen) closing() AgyCheck {
	c := AgyCheck{At: o.deadline, Conversation: o.s.Conversation, Tier: o.s.Tier, VersionBefore: o.s.VersionBefore,
		TranscriptSeen: o.state != AgyUnknown, ToolsBlocked: o.denied, ToolsExecuted: o.ran}
	switch o.state {
	case AgyMayHaveRun:
		c.Outcome = fmt.Sprintf("failed: cut: the agy judge run of %s was cut before it was checked, and its transcript has %d tool step(s) not shown as blocked; agy judging is stopped", o.s.At, o.ran)
	case AgyUnknown:
		c.Outcome = "cut: the run was cut before it was checked; agy saved no transcript for it"
	default:
		c.Outcome = "cut: the run was cut before it was checked; its transcript has no tool step that ran"
	}
	return c
}

// CloseCutAgyRuns records the closing of every cut run (a real run only, before it judges): in the log its
// "started" record is in, and a refusal in the default cache's too. The answer of AgyBlocked is the same before and
// after: the record only keeps it once the transcript may be gone.
func CloseCutAgyRuns(now time.Time) error {
	recs, err := readAgyLogs()
	if err != nil {
		return nil // nothing is closed or written: AgyBlocked refuses agy judging with agy_log_unreadable, the other tools go on
	}
	def := AgyJudgeLogIn(config.CacheDir())
	for _, o := range openAgyRuns(recs, now) {
		if !o.past {
			continue
		}
		c := o.closing()
		if err := appendAgyLogTo(o.file, c); err != nil {
			return err
		}
		if c.ToolsExecuted > 0 && def != o.file {
			if err := appendAgyLogTo(def, c); err != nil {
				return err
			}
		}
	}
	return nil
}

// AgyStillGoing is the line for a judge run that may still be going in another Leeway and whose transcript already
// has a tool step not shown as blocked: this check does not judge with agy ("" when there is none).
func AgyStillGoing(now time.Time) string {
	if p := agyPendingTools(now); len(p) > 0 {
		return py.Fill(messages.Drift["agy_pending_tool"], "at", p[0].s.At, "deadline", p[0].deadline)
	}
	return ""
}

// agyPendingTools are the open judge runs before their Deadline whose transcript has a tool step not shown as
// blocked (none when the judge log cannot be read: AgyBlocked says so). Past its Deadline such a run is a refusal.
func agyPendingTools(now time.Time) []agyOpen {
	recs, err := readAgyLogs()
	if err != nil {
		return nil
	}
	var out []agyOpen
	for _, o := range openAgyRuns(recs, now) {
		if !o.past && o.state == AgyMayHaveRun {
			out = append(out, o)
		}
	}
	return out
}

// agyLeftOpen are the judge runs this Leeway ran and left open (agy had saved no transcript when it ended). Their agy has
// ended, so a tool step their transcript shows later is not one of a run still going in another check.
var agyLeftOpen sync.Map // agyLogRun -> true

// agyLogRun is a judge run by its judge log and conversation id.
type agyLogRun struct{ log, conv string }

// agyLeftOpenRan is why this Leeway's next agy call must not start ("" when it may): a run it left open whose
// transcript now has a tool step not shown as blocked. It stops the check and writes nothing: the run stays open, and a
// later check skips agy until its Deadline and then refuses.
func agyLeftOpenRan(now time.Time) string {
	for _, o := range agyPendingTools(now) {
		if _, ours := agyLeftOpen.Load(agyLogRun{o.file, o.s.Conversation}); ours {
			return fmt.Sprintf("the agy judge run %s of this check, left open as agy had saved no transcript when it ended, now has %d tool step(s) in its transcript not shown as blocked; agy judging is stopped (a check after %s refuses it until --agy-unlock)", o.s.Conversation, o.ran, o.deadline)
		}
	}
	return ""
}

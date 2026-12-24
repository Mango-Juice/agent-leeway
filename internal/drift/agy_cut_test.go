package drift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// The init watch finds the conversation id however the stream is split, once, and never fails a write.
func TestAgyInitWatch(t *testing.T) {
	var got []string
	w := &agyInitWatch{onID: func(s string) { got = append(got, s) }}
	stream := "not json\n{\"event\":\"init\",\"conversation_id\":\"c-1\",\"init\":{}}\n{\"event\":\"init\",\"conversation_id\":\"c-2\"}\n"
	for i := 0; i < len(stream); i += 7 {
		chunk := stream[i:min(i+7, len(stream))]
		if n, err := w.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatalf("write: %d %v", n, err)
		}
	}
	if len(got) != 1 || got[0] != "c-1" {
		t.Errorf("ids: %v", got)
	}
}

// A judge call records its conversation id while agy is still running, before the call returns: a Leeway killed
// mid-call (no chance to write anything after) still leaves it.
func TestAgyStartedRecordedEarly(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done-sleep")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _, _ = Call(ctx, "agy:gemini-4-neon-high", Task, "x", time.Minute)
	}()
	seen := testfake.WaitFor(func() bool {
		select {
		case <-done:
			t.Fatal("the call returned before the started record was seen")
		default:
		}
		b, _ := os.ReadFile(AgyJudgeLog())
		return strings.Contains(string(b), `"outcome":"started"`) && strings.Contains(string(b), "7a9e0000-0000-4000-8000-00000000f001")
	})
	if !seen {
		t.Error("no started record while the run was going")
	}
	cancel()
	<-done
	b, _ := os.ReadFile(AgyJudgeLog())
	if !strings.Contains(string(b), `"deadline":"20`) {
		t.Errorf("the started record has no deadline:\n%s", b)
	}
	if n := strings.Count(string(b), `"outcome":"started"`); n != 1 {
		t.Errorf("started records: %d\n%s", n, b)
	}
}

// The judge log rule as a table: each row is a judge log state (records in this run's cache, the default cache, the
// saved transcript) at a time before or after a run's Deadline, and what every check then says: refused, skipped in
// this run (another check may still be going), or nothing; and what a real run records when it closes cut runs (and
// where). The answer is the same before and after that closing, so a dry run (which only reads) and a real run agree.
// A release is an unlock record naming the refusal's judge run; its time does not matter.
func TestAgyJudgeLogTable(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	started := func(id, at, deadline string) AgyCheck {
		return AgyCheck{At: at, Conversation: id, Tier: "agy:gemini-4-neon-medium", VersionBefore: "1.5.19", Deadline: deadline, Outcome: "started"}
	}
	rec := func(id, at, outcome string, tools int) AgyCheck {
		return AgyCheck{At: at, Conversation: id, VersionBefore: "1.5.19", ToolsExecuted: tools, Permission: "request-review", Outcome: outcome}
	}
	unlock := func(at string, ids ...string) AgyCheck { return AgyCheck{At: at, Outcome: agyUnlocked, Unlocked: ids} }
	ran := []string{cutUser, cutCall}
	hook := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: Leeway judge: tools are off"}`}
	perm := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"permission check failed for read_file \"/x\": Permission denied for read_file(/x). Matches user-configured deny rule."}`}
	failed := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"file does not exist"}`}
	echo := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"cannot read /x/permission check failed for y"}`}
	none := []string{cutUser, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","content":"{}"}`}
	two := []string{cutUser, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{}},{"name":"read_file","args":{}}]}`,
		`{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: x"}`, `{"step_index":3,"type":"GENERIC","status":"DONE","content":"ran"}`,
		`{"step_index":4,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: x"}`} // a second denial line does not hide the call that ran
	ranThenDenied := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"DONE","content":"ran"}`,
		`{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: x"}`} // two results in one place: not all blocked
	deniedTwice := []string{cutUser, cutCall, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: x"}`,
		`{"step_index":2,"type":"GENERIC","status":"ERROR","error":"permission check failed for read_file \"/x\""}`}
	past, before := ts(-10*time.Minute), ts(10*time.Minute)
	type place struct {
		def bool // in the default cache's log (else this run's)
		c   AgyCheck
	}
	cut := place{false, started("r", ts(-time.Hour), past)}
	for _, c := range []struct {
		name       string
		logs       []place
		transcript []string // nil: none saved
		version    string
		refused    bool
		skipped    bool
		closing    string // the closing a real run records: "", "cut", "refusal"
		inDefault  bool   // the closing is also (or only) in the default cache's log
	}{
		{"still going, no tool", []place{{false, started("r", ts(-time.Minute), before)}}, none, "1.5.19", false, false, "", false},
		{"still going, a tool that may have run", []place{{false, started("r", ts(-time.Minute), before)}}, ran, "1.5.19", false, true, "", false},
		{"still going, a tool the hook stopped", []place{{false, started("r", ts(-time.Minute), before)}}, hook, "1.5.19", false, false, "", false},
		{"still going, an unlock naming it", []place{{false, started("r", ts(-time.Minute), before)}, {false, unlock(ts(0), "r")}}, ran, "1.5.19", false, true, "", false},
		{"cut, no tool", []place{cut}, none, "1.5.19", false, false, "cut", false},
		{"cut, no transcript", []place{cut}, nil, "1.5.19", false, false, "cut", false},
		{"cut, a tool that may have run", []place{cut}, ran, "1.5.19", true, false, "refusal", true},
		{"cut, a tool that ran and failed", []place{cut}, failed, "1.5.19", true, false, "refusal", true},
		{"cut, a failed tool repeating a denial text", []place{cut}, echo, "1.5.19", true, false, "refusal", true},
		{"cut, two calls, one ran", []place{cut}, two, "1.5.19", true, false, "refusal", true},
		{"cut, one place, a result that ran then a denial", []place{cut}, ranThenDenied, "1.5.19", true, false, "refusal", true},
		{"cut, one place, two denials", []place{cut}, deniedTwice, "1.5.19", false, false, "cut", false},
		{"cut, the hook stopped it", []place{cut}, hook, "1.5.19", false, false, "cut", false},
		{"cut, a denied permission", []place{cut}, perm, "1.5.19", false, false, "cut", false},
		{"cut, an unlock naming it", []place{cut, {false, unlock(ts(-time.Hour), "r")}}, ran, "1.5.19", false, false, "refusal", true},
		{"cut, an unlock naming it in the default cache", []place{cut, {true, unlock(ts(-time.Hour), "r")}}, ran, "1.5.19", false, false, "refusal", true},
		{"cut, a later unlock naming another run", []place{cut, {false, unlock(ts(0), "other")}}, ran, "1.5.19", true, false, "refusal", true},
		{"cut, a later unlock of an earlier build (no names)", []place{cut, {false, unlock(ts(0))}}, ran, "1.5.19", true, false, "refusal", true},
		{"cut, another agy version now", []place{cut}, ran, "1.6.0", false, false, "refusal", true},
		{"cut, agy cannot be asked its version", []place{cut}, ran, "", true, false, "refusal", true},
		{"cut in the default cache", []place{{true, started("r", ts(-time.Hour), past)}}, ran, "1.5.19", true, false, "refusal", true},
		{"no deadline (earlier build), started 5 minutes ago", []place{{false, started("r", ts(-5*time.Minute), "")}}, ran, "1.5.19", false, true, "", false},
		{"no deadline (earlier build), started 40 minutes ago", []place{{false, started("r", ts(-40*time.Minute), "")}}, ran, "1.5.19", true, false, "refusal", true},
		{"no time at all", []place{{false, started("r", "", "")}}, ran, "1.5.19", true, false, "refusal", true},
		{"no time at all, an unlock naming it", []place{{false, started("r", "", "")}, {false, unlock(ts(-time.Hour), "r")}}, ran, "1.5.19", false, false, "refusal", true},
		{"closed by its own Leeway: ok", []place{cut, {false, rec("r", ts(-50*time.Minute), "ok", 0)}}, ran, "1.5.19", false, false, "", false},
		{"closed in the default cache", []place{cut, {true, rec("r", ts(-50*time.Minute), "ok", 0)}}, ran, "1.5.19", false, false, "", false},
		{"closed: tried, all blocked", []place{{false, started("r", ts(-time.Minute), before)}, {false, rec("r", ts(0), "failed: agy tried 1 tool step(s) during judging (all blocked); the call is not counted", 0)}}, ran, "1.5.19", false, false, "", false},
		{"a call that ran a tool", []place{{false, rec("r", ts(-time.Hour), "failed: agy ran 1 tool step(s)", 1)}}, nil, "1.5.19", true, false, "", false},
		{"a call that ran a tool, an unlock naming it", []place{{false, rec("r", ts(-time.Hour), "failed: agy ran 1 tool step(s)", 1)}, {false, unlock(ts(-2*time.Hour), "r")}}, nil, "1.5.19", false, false, "", false},
		{"a call that ran a tool, a later unlock naming another", []place{{false, rec("r", ts(-time.Hour), "failed: agy ran 1 tool step(s)", 1)}, {false, unlock(ts(0), "x")}}, nil, "1.5.19", true, false, "", false},
		{"a call in another permission mode", []place{{false, AgyCheck{At: ts(-time.Hour), Conversation: "r", VersionBefore: "1.5.19", Permission: "always-proceed", Outcome: "failed: mode"}}}, nil, "1.5.19", true, false, "", false},
		{"an earlier build's cut refusal, an unlock naming it", []place{{false, rec("r", ts(-time.Hour), "failed: cut: x", 1)}, {false, unlock(ts(-time.Minute), "r")}}, nil, "1.5.19", false, false, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, _ := fakeAgy(t)
			def := filepath.Join(t.TempDir(), "default-cache")
			t.Setenv("XDG_CACHE_HOME", "")
			t.Setenv("LEEWAY_CACHE", def) // the default cache
			defLog := AgyJudgeLog()
			AgyCache = filepath.Join(t.TempDir(), "this-cache")
			t.Cleanup(func() { AgyCache = "" })
			thisLog := AgyJudgeLog()
			for _, pl := range c.logs {
				p := thisLog
				if pl.def {
					p = defLog
				}
				if err := appendAgyLogTo(p, pl.c); err != nil {
					t.Fatal(err)
				}
			}
			if c.transcript != nil {
				cutSaver(t, home)("r", c.transcript...)
			}
			check := func(when string) {
				if got := agyBlockedAt(c.version, now) != ""; got != c.refused {
					t.Errorf("%s: refused %v, want %v (%q)", when, got, c.refused, agyBlockedAt(c.version, now))
				}
				if got := AgyStillGoing(now) != ""; got != c.skipped {
					t.Errorf("%s: skipped %v, want %v", when, got, c.skipped)
				}
			}
			check("before closing")
			read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
			b4, d4 := read(thisLog), read(defLog)
			if err := CloseCutAgyRuns(now); err != nil {
				t.Fatal(err)
			}
			check("after closing")
			added := strings.TrimPrefix(read(thisLog), b4) + strings.TrimPrefix(read(defLog), d4)
			addedDef := strings.TrimPrefix(read(defLog), d4)
			switch c.closing {
			case "":
				if added != "" {
					t.Errorf("recorded %s", added)
				}
			case "cut":
				if !strings.Contains(added, `"outcome":"cut: `) || strings.Contains(added, "failed: cut") {
					t.Errorf("closing: %s", added)
				}
			case "refusal":
				if !strings.Contains(added, "failed: cut: ") {
					t.Errorf("closing: %s", added)
				}
			}
			if c.closing != "" && strings.Contains(addedDef, `"conversation_id":"r"`) != c.inDefault {
				t.Errorf("closing in the default cache %v, want %v: %s", addedDef != "", c.inDefault, addedDef)
			}
			t1, d1 := read(thisLog), read(defLog)
			if err := CloseCutAgyRuns(now); err != nil || read(thisLog) != t1 || read(defLog) != d1 {
				t.Errorf("a second closing recorded something: %v", err)
			}
		})
	}
}

// --agy-unlock names exactly the refusals shown at that moment (of this cache and the default one, any agy version),
// records them in both logs, and releases only those: a refusal that comes after is not released, a run still going
// is not a refusal, and with nothing to release nothing is written.
func TestAgyUnlockByName(t *testing.T) {
	home, _ := fakeAgy(t)
	now := time.Now().UTC().Truncate(time.Second)
	def := filepath.Join(t.TempDir(), "default-cache")
	t.Setenv("LEEWAY_CACHE", def)
	defLog := AgyJudgeLog()
	AgyCache = filepath.Join(t.TempDir(), "this-cache")
	t.Cleanup(func() { AgyCache = "" })
	thisLog := AgyJudgeLog()
	if res, err := AgyUnlock(); err != nil || len(res.Released) != 0 {
		t.Fatalf("nothing to release: %+v %v", res, err)
	}
	if _, err := os.Stat(thisLog); err == nil {
		t.Error("an unlock with nothing to release wrote the judge log")
	}
	save := cutSaver(t, home)
	save("cut1", cutUser, cutCall)
	save("live", cutUser, cutCall)
	_ = appendAgyLogTo(thisLog, AgyCheck{At: now.Add(-time.Hour).Format(time.RFC3339), Conversation: "cut1", VersionBefore: "1.5.19", Deadline: now.Add(-10 * time.Minute).Format(time.RFC3339), Outcome: "started"})
	_ = appendAgyLogTo(defLog, AgyCheck{At: now.Add(-time.Hour).Format(time.RFC3339), Conversation: "ran1", VersionBefore: "1.5.18", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"})
	_ = appendAgyLogTo(thisLog, AgyCheck{At: now.Add(-time.Minute).Format(time.RFC3339), Conversation: "live", VersionBefore: "1.5.19", Deadline: now.Add(time.Hour).Format(time.RFC3339), Outcome: "started"})
	res, err := AgyUnlock()
	if err != nil || len(res.Released) != 2 || len(res.Written) != 2 || len(res.Failed) != 0 {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	got := map[string]string{}
	for _, f := range res.Released {
		got[f.ID] = f.Kind + " " + f.Version
	}
	if got["cut1"] != "cut 1.5.19" || got["ran1"] != "tool 1.5.18" || got["live"] != "" {
		t.Errorf("released: %v", got)
	}
	if why := agyBlockedAt("1.5.19", now); why != "" {
		t.Errorf("still refused: %s", why)
	}
	// a refusal that comes after the unlock (even one dated earlier) is not released by it
	_ = appendAgyLogTo(defLog, AgyCheck{At: now.Add(-2 * time.Hour).Format(time.RFC3339), Conversation: "ran2", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"})
	if why := agyBlockedAt("1.5.19", now); !strings.Contains(why, "ran2") {
		t.Errorf("a new refusal is not shown: %q", why)
	}
	// the run that was still going, once past its deadline, is a refusal of its own
	if why := agyBlockedAt("1.5.19", now.Add(2*time.Hour)); !strings.Contains(why, "ran2") && !strings.Contains(why, "live") {
		t.Errorf("past its deadline: %q", why)
	}
	// an unlock that cannot be written everywhere says where it was written
	if err := os.Chmod(filepath.Dir(defLog), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(defLog), 0o700) })
	_ = os.Chmod(defLog, 0o400)
	t.Cleanup(func() { os.Chmod(defLog, 0o600) })
	res, err = AgyUnlock()
	if err != nil || len(res.Released) != 1 || len(res.Written) != 1 || res.Written[0] != thisLog || res.Failed[defLog] == nil {
		t.Errorf("partial unlock: %+v %v", res, err)
	}
}

// A judge log that is there but cannot be read refuses agy judging (it may hold a refusal); a line left half
// written stays its own line when the next record is appended.
func TestAgyJudgeLogUnreadableAndHalfLines(t *testing.T) {
	fakeAgy(t)
	log := AgyJudgeLog()
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	if err := os.WriteFile(log, []byte(`{"at":"2026-11-29T01:00:00Z","conversation_id":"r1","outcome":"ok"}`+"\n"+`{"at":"2026-11-29T01:0`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendAgyLogTo(log, AgyCheck{At: "2026-11-29T02:00:00Z", Conversation: "r2", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"}); err != nil {
		t.Fatal(err)
	}
	if why := AgyBlocked("1.5.19"); !strings.Contains(why, "r2") {
		t.Errorf("the refusal after a half line was lost: %q", why)
	}
	if err := os.Chmod(log, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(log, 0o600) })
	if _, err := os.ReadFile(log); err == nil {
		t.Skip("this user can read a mode 0 file")
	}
	if why := AgyBlocked("1.5.19"); !strings.Contains(why, "cannot be read") {
		t.Errorf("an unreadable judge log does not refuse: %q", why)
	}
	if err := CloseCutAgyRuns(time.Now()); err != nil { // nothing is closed: AgyBlocked says why, the other tools go on
		t.Errorf("closing with an unreadable judge log: %v", err)
	}
	if _, err := AgyUnlock(); err == nil {
		t.Error("unlock with an unreadable judge log said nothing")
	}
}

// A call's Deadline is past every way its agy can still run: agy's own limit (the judge time limit, in whole
// seconds rounded up), Leeway's process tree limit a minute after it, the 5 seconds proc waits for pipes, and the
// record written after (the version check up to 30 seconds, the transcript wait), with room to spare.
func TestAgyDeadline(t *testing.T) {
	t0 := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	for _, timeout := range []time.Duration{time.Millisecond, 999 * time.Millisecond, time.Second, 1500 * time.Millisecond, 30 * time.Second, DefaultTimeout} {
		d, err := time.Parse(time.RFC3339, agyDeadline(t0, timeout))
		agyLimit := time.Duration(agyTimeoutSeconds(timeout)) * time.Second
		if err != nil || agyLimit < timeout || agyLimit < time.Second {
			t.Fatalf("%v: %v, agy limit %v", timeout, err, agyLimit)
		}
		if after := t0.Add(timeout + time.Minute + 5*time.Second + 30*time.Second + 3*time.Second); !d.After(after) || !d.After(t0.Add(agyLimit+time.Minute)) {
			t.Errorf("%v: deadline %v is not after %v", timeout, d, after)
		}
	}
	if a := AgyArgs("m", 400*time.Millisecond); !strings.Contains(strings.Join(a, " "), "--print-timeout 1s") {
		t.Errorf("a time limit under a second is not rounded up: %v", a)
	}
	// a record without a Deadline (an earlier development build) gets the default limit from its start
	s := AgyCheck{At: t0.Format(time.RFC3339)}
	if got, want := agyDeadlineOf(s), agyDeadline(t0, DefaultTimeout); got != want {
		t.Errorf("no deadline: %s, want %s", got, want)
	}
}

const cutUser = `{"step_index":0,"type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nYou diagnose an AI coding/writing agent session.\n</USER_REQUEST>"}`
const cutCall = `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}`

func cutSaver(t *testing.T, home string) func(id string, lines ...string) {
	brain := filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	return func(id string, lines ...string) {
		d := filepath.Join(brain, id, ".system_generated", "logs")
		_ = os.MkdirAll(d, 0o700)
		if err := os.WriteFile(filepath.Join(d, "transcript_full.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func cutRec(id, outcome, at, deadline string) string {
	b, _ := json.Marshal(AgyCheck{At: at, Conversation: id, Tier: "agy:gemini-4-neon-medium", VersionBefore: "1.5.19", Deadline: deadline, Outcome: outcome})
	return string(b)
}

func writeCutLog(t *testing.T, recs ...string) {
	log := AgyJudgeLog()
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	if err := os.WriteFile(log, []byte(strings.Join(recs, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A model agy does not know: ErrModel marked as not taken (the check stops and the user chooses), not a plain
// failure counted per session.
func TestAgyModelNotTaken(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY", "bad-model")
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-minimal", Task, "x", time.Minute)
	if me, ok := IsErrModel(err); !ok || !me.NotTaken || me.Tier != "agy:gemini-4-neon-minimal" || !strings.Contains(me.Msg, "invalid model selection") {
		t.Fatalf("err: %#v", err)
	}
}

// deadlineCtx ends with context.DeadlineExceeded, as a context whose time limit ran out does.
type deadlineCtx struct{ context.Context }

func (c deadlineCtx) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

// limitAfterStart is a context whose time limit runs out once the judge run has started (runStarted), however
// slowly it got there, instead of after a fixed time.
func limitAfterStart(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		defer cancel()
		<-runStarted(t)
	}()
	return deadlineCtx{ctx}
}

// limitAfterFile is a context whose time limit runs out once the file exists (a fake's mark that it reached a
// step), however long that takes; after a minute it runs out anyway and the test fails on what it sees.
func limitAfterFile(t *testing.T, path string) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		defer cancel()
		testfake.WaitFor(func() bool { _, err := os.Stat(path); return err == nil })
	}()
	return deadlineCtx{ctx}
}

// runStarted is closed once the fake agy run is where these tests end it: Leeway recorded it as started, and the
// fake saved its transcript (unless the test told it to save none). It waits for those two facts, not for a time,
// so a slow runner or a race build gets the same run; after a minute it gives up and the test fails on what it sees.
func runStarted(t *testing.T) <-chan struct{} {
	done := make(chan struct{})
	none := os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") != ""
	go func() {
		defer close(done)
		testfake.WaitFor(func() bool {
			b, _ := os.ReadFile(AgyJudgeLog())
			for _, line := range strings.Split(string(b), "\n") {
				var c AgyCheck
				if json.Unmarshal([]byte(line), &c) != nil || c.Outcome != "started" || c.Conversation == "" {
					continue
				}
				if none {
					return true
				}
				p := filepath.Join(config.AgyStandardDir(), c.Conversation, ".system_generated", "logs", "transcript_full.jsonl")
				if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
					return true
				}
			}
			return false
		})
	}()
	return done
}

// On the live path too, one judge run with the same transcript gets the same answer however it ended (one function,
// agyRunTools, decides): completed, cancelled (Ctrl-C, SIGTERM), its context's time limit, or killed (SIGKILL: a
// "started" record a later run closes after the Deadline). A call with no result in the transcript may have run, even when the stream said it was
// stopped; a call whose result says it was stopped is only a try.
func TestAgySameTranscriptSameAnswer(t *testing.T) {
	for _, denied := range []bool{false, true} {
		for _, end := range []string{"completed", "print-timeout", "cancelled", "context time limit", "killed"} {
			t.Run(fmt.Sprintf("denied %v, %s", denied, end), func(t *testing.T) {
				fakeAgy(t)
				t.Setenv("LEEWAY_FAKE_AGY", "tool-partial-wait")
				t.Setenv("LEEWAY_FAKE_AGY_KEEP", "1")
				t.Setenv("LEEWAY_FAKE_AGY_DENIED", map[bool]string{true: "1"}[denied])
				t.Setenv("LEEWAY_FAKE_AGY_WAIT", map[bool]string{true: "0s", false: "30s"}[end == "completed" || end == "print-timeout"])
				if end == "print-timeout" {
					t.Setenv("LEEWAY_FAKE_AGY_END", "print-timeout")
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if end == "context time limit" {
					ctx = limitAfterStart(t)
				}
				if end == "cancelled" {
					started := runStarted(t)
					go func() {
						<-started
						cancel()
					}()
				}
				later := time.Now().Add(3 * time.Hour) // past any deadline
				if end == "killed" {
					home, _ := os.UserHomeDir()
					lines := []string{cutUser, cutCall}
					if denied {
						lines = append(lines, `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: Leeway judge: tools are off"}`)
					}
					cutSaver(t, home)("7a9e0000-0000-4000-8000-00000000f001", lines...)
					writeCutLog(t, cutRec("7a9e0000-0000-4000-8000-00000000f001", "started", time.Now().UTC().Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))
				} else if _, _, _, err := Call(ctx, "agy:gemini-4-neon-high", Task, "x", time.Minute); err == nil {
					t.Fatal("the call succeeded")
				}
				refused := agyBlockedAt("1.5.19", later) != ""
				if refused == denied {
					t.Errorf("refused %v: %q\n%s", refused, agyBlockedAt("1.5.19", later), func() string { b, _ := os.ReadFile(AgyJudgeLog()); return string(b) }())
				}
			})
		}
	}
}

// A live run with no transcript yet (AgyUnknown) is not closed from its stream, however it ended (completed, at agy's
// --print-timeout with status SUCCESS, or at Leeway's time limit): it stays open, and once it can no longer be going
// the run that closes it reads the transcript then, with the same function: a call with no result there is a
// refusal, no transcript at all is a "cut" closing.
func TestAgyLiveRunWithoutTranscriptStaysOpen(t *testing.T) {
	for _, end := range []string{"completed", "print-timeout", "context time limit"} {
		for _, saved := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, transcript saved later %v", end, saved), func(t *testing.T) {
				home, _ := fakeAgy(t)
				t.Setenv("LEEWAY_FAKE_AGY", "tool-partial-wait")
				t.Setenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT", "1")
				t.Setenv("LEEWAY_FAKE_AGY_WAIT", map[bool]string{true: "30s", false: "0s"}[end == "context time limit"])
				if end == "print-timeout" {
					t.Setenv("LEEWAY_FAKE_AGY_END", "print-timeout")
				}
				ctx := context.Background()
				if end == "context time limit" {
					ctx = limitAfterStart(t)
				}
				_, _, _, err := Call(ctx, "agy:gemini-4-neon-high", Task, "x", time.Minute)
				if err == nil {
					t.Fatal("the call succeeded")
				}
				if end == "print-timeout" && !strings.Contains(err.Error(), "print_timeout") { // the fake ended as agy does there
					t.Errorf("not agy's --print-timeout end: %v", err)
				}
				b, _ := os.ReadFile(AgyJudgeLog())
				if strings.Count(string(b), "\n") != 1 || !strings.Contains(string(b), `"outcome":"started"`) {
					t.Fatalf("the run was closed from its stream:\n%s", b)
				}
				if saved {
					cutSaver(t, home)("7a9e0000-0000-4000-8000-00000000f001", cutUser, cutCall)
				}
				later := time.Now().Add(3 * time.Hour)
				why := agyBlockedAt("1.5.19", later)
				if refused := why != ""; refused != saved {
					t.Errorf("refused %v, want %v", refused, saved)
				}
				// the check that ran it was not ended here: the line does not say Leeway was
				if saved && (!strings.Contains(why, "was not checked when it ended") || strings.Contains(why, "Leeway itself was ended")) {
					t.Errorf("the cut refusal: %q", why)
				}
				if err := CloseCutAgyRuns(later); err != nil {
					t.Fatal(err)
				}
				b, _ = os.ReadFile(AgyJudgeLog())
				if want := map[bool]string{true: "failed: cut: ", false: "agy saved no transcript"}[saved]; !strings.Contains(string(b), want) {
					t.Errorf("closing:\n%s", b)
				}
			})
		}
	}
}

// A run this Leeway left open (no transcript when agy ended, here at agy's --print-timeout) whose transcript then
// shows a call with no result stops this Leeway's next agy call before agy starts, though it is not past its
// Deadline yet; nothing is written, so a later check skips agy until then and refuses after. A transcript with only
// blocked calls or none yet goes on, and so does an open run of another check (that check records it; at the start
// of a check AgyStillGoing leaves agy out).
func TestAgyLeftOpenRunStopsTheNextCall(t *testing.T) {
	const first, next = "7a9e0000-0000-4000-8000-00000000f001", "7a9e0000-0000-4000-8000-00000000f002"
	denied := `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: Leeway judge: tools are off"}`
	for _, c := range []struct {
		name       string
		ours       bool
		transcript []string
		stop       bool
	}{
		{"a call with no result", true, []string{cutUser, cutCall}, true},
		{"only a blocked call", true, []string{cutUser, cutCall, denied}, false},
		{"no transcript yet", true, nil, false},
		{"another check's run with a call with no result", false, []string{cutUser, cutCall}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, _ := fakeAgy(t)
			if c.ours {
				t.Setenv("LEEWAY_FAKE_AGY", "tool-partial-wait")
				t.Setenv("LEEWAY_FAKE_AGY_END", "print-timeout")
				t.Setenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT", "1")
				t.Setenv("LEEWAY_FAKE_AGY_WAIT", "0s")
				var ec *ErrConfig
				if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute); err == nil || errors.As(err, &ec) {
					t.Fatalf("first call: %v", err)
				}
			} else {
				writeCutLog(t, cutRec(first, "started", time.Now().UTC().Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))
			}
			if c.transcript != nil {
				cutSaver(t, home)(first, c.transcript...)
			}
			if why := AgyBlocked("1.5.19"); why != "" {
				t.Fatalf("refused before its Deadline: %q", why)
			}
			if pending := AgyStillGoing(time.Now()) != ""; pending != strings.HasSuffix(c.name, "no result") {
				t.Errorf("AgyStillGoing %v", pending)
			}
			before, _ := os.ReadFile(AgyJudgeLog())
			for _, k := range []string{"LEEWAY_FAKE_AGY", "LEEWAY_FAKE_AGY_END", "LEEWAY_FAKE_AGY_NOTRANSCRIPT", "LEEWAY_FAKE_AGY_WAIT"} {
				t.Setenv(k, "")
			}
			t.Setenv("LEEWAY_FAKE_AGY_CONV", next)
			_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute)
			after, _ := os.ReadFile(AgyJudgeLog())
			var ec *ErrConfig
			if stopped := errors.As(err, &ec); stopped != c.stop || (!c.stop && err != nil) {
				t.Fatalf("next call: %v", err)
			}
			if c.stop && (strings.Contains(string(after), next) || string(after) != string(before)) {
				t.Errorf("agy ran or something was written:\n%s", after)
			}
			if c.stop && agyBlockedAt("1.5.19", time.Now().Add(3*time.Hour)) == "" {
				t.Error("not refused after its Deadline")
			}
		})
	}
}

// The stream's tool steps follow the transcript's rule: a step is blocked only when every end state it has says agy
// stopped it; another end state, or none (left ACTIVE when the run ended), may have run.
func TestAgyStreamToolSteps(t *testing.T) {
	step := func(i int, state, msg string) string {
		e := ""
		if msg != "" {
			e = `,"tool_info":{"error":{"type":"TOOL_ERROR","message":"` + msg + `"}}`
		}
		return fmt.Sprintf(`{"event":"step_update","step_update":{"step_index":%d,"state":"%s","step_type":"tool","tool_name":"run_command"%s}}`, i, state, e)
	}
	hook := "tool call denied by pre-tool hook: Leeway judge: tools are off"
	perm := "permission check failed for read_file \\\"/x\\\": Permission denied"
	noIndex := func(state, msg string) string { return strings.Replace(step(0, state, msg), `"step_index":0,`, "", 1) }
	for _, c := range []struct {
		name         string
		lines        []string
		ran, blocked int
	}{
		{"no tool step", nil, 0, 0},
		{"ACTIVE only", []string{step(1, "ACTIVE", "")}, 1, 0},
		{"ACTIVE, then DONE", []string{step(1, "ACTIVE", ""), step(1, "DONE", "")}, 1, 0},
		{"ACTIVE, then the hook", []string{step(1, "ACTIVE", ""), step(1, "ERROR", hook)}, 0, 1},
		{"a denied permission", []string{step(1, "ERROR", perm)}, 0, 1},
		{"the hook, then DONE in the same place", []string{step(1, "ERROR", hook), step(1, "DONE", "")}, 1, 0},
		{"the hook twice in the same place", []string{step(1, "ERROR", hook), step(1, "ERROR", hook)}, 0, 1},
		{"a failed tool", []string{step(1, "ERROR", "file does not exist")}, 1, 0},
		{"two places, one left ACTIVE", []string{step(1, "ERROR", hook), step(2, "ACTIVE", "")}, 1, 1},
		// a line without a step_index is a step of its own, as a transcript call without one
		{"no index: the hook, and another tool left ACTIVE", []string{noIndex("ERROR", hook), noIndex("ACTIVE", "")}, 1, 1},
		{"no index: the hook alone", []string{noIndex("ERROR", hook)}, 0, 1},
		// agy 1.5.20's own lines (2026-11-29, a test agent with tools in Leeway's judge folder): ACTIVE, then the
		// result in the same place, with the conversation id and the tool's arguments
		{"agy 1.5.20 at the deny hook", []string{
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/etc/hosts"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ERROR","step_type":"tool","tool_name":"read_file","duration_seconds":0.215764,"tool_info":{"name":"read_file","parameters":{"Path":"/etc/hosts"},"error":{"type":"TOOL_ERROR","message":"` + hook + `"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"DONE"}}`}, 0, 1},
	} {
		r := parseAgyStream([]byte(strings.Join(c.lines, "\n")))
		if r.toolsDone != c.ran || r.toolsBlocked != c.blocked {
			t.Errorf("%s: ran %d blocked %d, want %d %d", c.name, r.toolsDone, r.toolsBlocked, c.ran, c.blocked)
		}
	}
}

// A live run whose stream has a tool step left ACTIVE (agy 1.5.20 at its --print-timeout or SIGTERM mid-tool) is
// refused on the spot, with or without a transcript: Leeway has the stream then, and a later run would not.
func TestAgyLiveActiveStepRefuses(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(fmt.Sprintf("transcript %v", saved), func(t *testing.T) {
			fakeAgy(t)
			t.Setenv("LEEWAY_FAKE_AGY", "tool-partial-wait")
			t.Setenv("LEEWAY_FAKE_AGY_ACTIVE", "1")
			t.Setenv("LEEWAY_FAKE_AGY_END", "print-timeout")
			t.Setenv("LEEWAY_FAKE_AGY_WAIT", "0s")
			t.Setenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT", map[bool]string{false: "1"}[saved])
			var ec *ErrConfig
			if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute); !errors.As(err, &ec) {
				t.Fatalf("not stopped: %v", err)
			}
			if cs := agyChecks(t); len(cs) != 1 || cs[0].ToolsExecuted != 1 || agyBlockedAt("1.5.19", time.Now()) == "" {
				t.Errorf("not refused at once: %+v", cs)
			}
		})
	}
}

// A refusal without a conversation id is named by its own record line, so two in the same second are two names: an
// unlock that showed the first does not release one written after it, even an identical line.
func TestAgyRefusalWithoutIDNamedByLine(t *testing.T) {
	fakeAgy(t)
	log := AgyJudgeLog()
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	ran := AgyCheck{At: "2026-11-29T02:00:00Z", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"}
	if err := appendAgyLogTo(log, ran); err != nil {
		t.Fatal(err)
	}
	res, err := AgyUnlock()
	if err != nil || len(res.Released) != 1 || !strings.HasPrefix(res.Released[0].ID, "line:") {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	if why := AgyBlocked("1.5.19"); why != "" {
		t.Fatalf("not released: %q", why)
	}
	for i, c := range []AgyCheck{ran, {At: ran.At, VersionBefore: "1.5.19", Permission: "strict", Outcome: "failed: mode"}} {
		if err := appendAgyLogTo(log, c); err != nil {
			t.Fatal(err)
		}
		if why := AgyBlocked("1.5.19"); why == "" {
			t.Errorf("refusal %d in the same second was taken as released", i+1)
		}
		if res, _ := AgyUnlock(); len(res.Released) != 1 {
			t.Errorf("unlock %d: %+v", i+1, res)
		}
	}
	// the same refusal written to both judge logs (as recordRefusal does) is one refusal
	old := AgyCache
	AgyCache = t.TempDir()
	t.Cleanup(func() { AgyCache = old })
	def := filepath.Join(config.CacheDir(), "drift", "agy-judge.jsonl")
	if def == AgyJudgeLog() {
		t.Fatal("one judge log")
	}
	ran.At = "2026-11-29T03:00:00Z"
	if err := recordRefusal(ran); err != nil {
		t.Fatal(err)
	}
	if res, _ := AgyUnlock(); len(res.Released) != 1 {
		t.Errorf("one refusal in both logs: %+v", res)
	}
}

package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// The judge log rule as a table: each row is a judge log state (records in this run's cache, the default cache, the
// saved transcript) at a time before or after a run's Deadline, and what every check then says: refused, skipped in
// this run (another check may still be going), or nothing; and what a real run records when it closes cut runs. The
// answer is the same before and after that closing, so a dry run (which only reads) and a real run agree. A release is
// an unlock record naming the refusal's judge run; its time does not matter.
func TestAgyJudgeLogTable(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	started := func(at, deadline string) AgyCheck {
		return AgyCheck{At: at, Conversation: "r", Tier: "agy:gemini-4-neon-medium", VersionBefore: "1.5.19", Deadline: deadline, Outcome: "started"}
	}
	ended := func(at, outcome string, tools int) AgyCheck {
		return AgyCheck{At: at, Conversation: "r", VersionBefore: "1.5.19", ToolsExecuted: tools, Permission: "request-review", Outcome: outcome}
	}
	unlock := func(at string, ids ...string) AgyCheck { return AgyCheck{At: at, Outcome: agyUnlocked, Unlocked: ids} }
	result := func(step int, status, errText string) string {
		return fmt.Sprintf(`{"step_index":%d,"type":"GENERIC","status":%q,"error":%q}`, step, status, errText)
	}
	const hookText = "tool call denied by pre-tool hook: x"
	ran := []string{savedUser, savedCall}
	hook := []string{savedUser, savedCall, savedDenied}
	perm := []string{savedUser, savedCall, result(2, "ERROR", `permission check failed for read_file "/x": Permission denied for read_file(/x). Matches user-configured deny rule.`)}
	failed := []string{savedUser, savedCall, result(2, "ERROR", "file does not exist")}
	echo := []string{savedUser, savedCall, result(2, "ERROR", "cannot read /x/permission check failed for y")}
	none := []string{savedUser, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","content":"{}"}`}
	two := []string{savedUser, `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{}},{"name":"read_file","args":{}}]}`,
		result(2, "ERROR", hookText), result(3, "DONE", ""), result(4, "ERROR", hookText)} // a second denial line does not hide the call that ran
	ranThenDenied := []string{savedUser, savedCall, result(2, "DONE", ""), result(2, "ERROR", hookText)} // two results in one place: not all blocked
	deniedTwice := []string{savedUser, savedCall, result(2, "ERROR", hookText), result(2, "ERROR", `permission check failed for read_file "/x"`)}

	type recs []AgyCheck
	const blocked, skipped, cut, refusal = "refused", "skipped", "cut: ", "failed: cut: "
	const agy = "1.5.19"
	live, over := started(ts(-time.Minute), ts(10*time.Minute)), started(ts(-time.Hour), ts(-10*time.Minute))
	toolRan := ended(ts(-time.Hour), "failed: agy ran 1 tool step(s)", 1)
	for _, c := range []struct {
		name       string
		this, def  recs     // the two judge logs
		transcript []string // nil: none saved
		version    string
		says       string // refused, skipped or nothing
		closing    string // the start of the outcome a real run records
	}{
		{"still going, no tool", recs{live}, nil, none, agy, "", ""},
		{"still going, a tool that may have run", recs{live}, nil, ran, agy, skipped, ""},
		{"still going, a tool the hook stopped", recs{live}, nil, hook, agy, "", ""},
		{"still going, an unlock naming it", recs{live, unlock(ts(0), "r")}, nil, ran, agy, skipped, ""},
		{"cut, no tool", recs{over}, nil, none, agy, "", cut},
		{"cut, no transcript", recs{over}, nil, nil, agy, "", cut},
		{"cut, a tool that may have run", recs{over}, nil, ran, agy, blocked, refusal},
		{"cut, a tool that ran and failed", recs{over}, nil, failed, agy, blocked, refusal},
		{"cut, a failed tool repeating a denial text", recs{over}, nil, echo, agy, blocked, refusal},
		{"cut, two calls, one ran", recs{over}, nil, two, agy, blocked, refusal},
		{"cut, one place, a result that ran then a denial", recs{over}, nil, ranThenDenied, agy, blocked, refusal},
		{"cut, one place, two denials", recs{over}, nil, deniedTwice, agy, "", cut},
		{"cut, the hook stopped it", recs{over}, nil, hook, agy, "", cut},
		{"cut, a denied permission", recs{over}, nil, perm, agy, "", cut},
		{"cut, an unlock naming it", recs{over, unlock(ts(-time.Hour), "r")}, nil, ran, agy, "", refusal},
		{"cut, an unlock naming it in the default cache", recs{over}, recs{unlock(ts(-time.Hour), "r")}, ran, agy, "", refusal},
		{"cut, a later unlock naming another run", recs{over, unlock(ts(0), "other")}, nil, ran, agy, blocked, refusal},
		{"cut, a later unlock of an earlier build (no names)", recs{over, unlock(ts(0))}, nil, ran, agy, blocked, refusal},
		{"cut, another agy version now", recs{over}, nil, ran, "1.6.0", "", refusal},
		{"cut, agy cannot be asked its version", recs{over}, nil, ran, "", blocked, refusal},
		{"cut in the default cache", nil, recs{over}, ran, agy, blocked, refusal},
		{"no deadline (earlier build), started 5 minutes ago", recs{started(ts(-5*time.Minute), "")}, nil, ran, agy, skipped, ""},
		{"no deadline (earlier build), started 40 minutes ago", recs{started(ts(-40*time.Minute), "")}, nil, ran, agy, blocked, refusal},
		{"no time at all", recs{started("", "")}, nil, ran, agy, blocked, refusal},
		{"no time at all, an unlock naming it", recs{started("", ""), unlock(ts(-time.Hour), "r")}, nil, ran, agy, "", refusal},
		{"closed by its own Leeway: ok", recs{over, ended(ts(-50*time.Minute), "ok", 0)}, nil, ran, agy, "", ""},
		{"closed in the default cache", recs{over}, recs{ended(ts(-50*time.Minute), "ok", 0)}, ran, agy, "", ""},
		{"closed: tried, all blocked", recs{live, ended(ts(0), "failed: agy tried 1 tool step(s) during judging (all blocked); the call is not counted", 0)}, nil, ran, agy, "", ""},
		{"a call that ran a tool", recs{toolRan}, nil, nil, agy, blocked, ""},
		{"a call that ran a tool, an unlock naming it", recs{toolRan, unlock(ts(-2*time.Hour), "r")}, nil, nil, agy, "", ""},
		{"a call that ran a tool, a later unlock naming another", recs{toolRan, unlock(ts(0), "x")}, nil, nil, agy, blocked, ""},
		{"a call in another permission mode", recs{{At: ts(-time.Hour), Conversation: "r", VersionBefore: agy, Permission: "always-proceed", Outcome: "failed: mode"}}, nil, nil, agy, blocked, ""},
		{"an earlier build's cut refusal, an unlock naming it", recs{ended(ts(-time.Hour), "failed: cut: x", 1), unlock(ts(-time.Minute), "r")}, nil, nil, agy, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeAgy(t, "")
			this, def := twoAgyCaches(t)
			logAgy(t, this, c.this...)
			logAgy(t, def, c.def...)
			if c.transcript != nil {
				saveRun(t, config.AgyStandardDir(), "r", c.transcript...)
			}
			check := func(when string) {
				if why := agyBlockedAt(c.version, now); (why != "") != (c.says == blocked) {
					t.Errorf("%s: refused %q, want %q", when, why, c.says)
				}
				if why := AgyStillGoing(now); (why != "") != (c.says == skipped) {
					t.Errorf("%s: skipped %q, want %q", when, why, c.says)
				}
			}
			closeCut := func() (thisAdded, defAdded string) {
				before, defBefore := readText(this), readText(def)
				if err := CloseCutAgyRuns(now); err != nil {
					t.Fatal(err)
				}
				return strings.TrimPrefix(readText(this), before), strings.TrimPrefix(readText(def), defBefore)
			}
			check("before closing")
			thisAdded, defAdded := closeCut()
			check("after closing")
			if added := thisAdded + defAdded; (added == "") != (c.closing == "") || !strings.Contains(added, c.closing) || c.closing == cut && !strings.Contains(added, `"outcome":"cut: `) {
				t.Errorf("closing %q: %s", c.closing, added)
			}
			if (defAdded != "") != (c.closing == refusal) { // a refusal holds for every cache
				t.Errorf("in the default cache: %s", defAdded)
			}
			if a, b := closeCut(); a+b != "" {
				t.Errorf("a second closing recorded %s", a+b)
			}
		})
	}
}

// --agy-unlock names exactly the refusals shown at that moment (of this cache and the default one, any agy version),
// records them in both logs, and releases only those: a refusal that comes after is not released, a run still going
// is not a refusal, and with nothing to release nothing is written.
func TestAgyUnlockByName(t *testing.T) {
	fakeAgy(t, "")
	now := time.Now().UTC().Truncate(time.Second)
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	this, def := twoAgyCaches(t)
	if res, err := AgyUnlock(); err != nil || len(res.Released) != 0 || readText(this) != "" {
		t.Fatalf("nothing to release: %+v %v, written %q", res, err, readText(this))
	}
	saveRun(t, config.AgyStandardDir(), "cut1", savedUser, savedCall)
	saveRun(t, config.AgyStandardDir(), "live", savedUser, savedCall)
	logAgy(t, this, AgyCheck{At: ts(-time.Hour), Conversation: "cut1", VersionBefore: "1.5.19", Deadline: ts(-10 * time.Minute), Outcome: "started"},
		AgyCheck{At: ts(-time.Minute), Conversation: "live", VersionBefore: "1.5.19", Deadline: ts(time.Hour), Outcome: "started"})
	logAgy(t, def, AgyCheck{At: ts(-time.Hour), Conversation: "ran1", VersionBefore: "1.5.18", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"})
	res, err := AgyUnlock()
	if err != nil || len(res.Released) != 2 || len(res.Written) != 2 || len(res.Failed) != 0 {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	got := map[string]string{}
	for _, f := range res.Released {
		got[f.ID] = f.Kind + " " + f.Version
	}
	if got["cut1"] != "cut 1.5.19" || got["ran1"] != "tool 1.5.18" {
		t.Errorf("released: %v", got)
	}
	if why := agyBlockedAt("1.5.19", now); why != "" {
		t.Errorf("still refused: %s", why)
	}
	// the run that was still going, once past its deadline, is a refusal of its own
	if why := agyBlockedAt("1.5.19", now.Add(2*time.Hour)); !strings.Contains(why, "live") {
		t.Errorf("past its deadline: %q", why)
	}
	// a refusal that comes after the unlock (even one dated earlier) is not released by it
	logAgy(t, def, AgyCheck{At: ts(-2 * time.Hour), Conversation: "ran2", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"})
	if why := agyBlockedAt("1.5.19", now); !strings.Contains(why, "ran2") {
		t.Errorf("a new refusal is not shown: %q", why)
	}
	// an unlock that cannot be written everywhere says where it was written
	readOnly(t, def)
	if res, err = AgyUnlock(); err != nil || len(res.Released) != 1 || len(res.Written) != 1 || res.Written[0] != this || res.Failed[def] == nil {
		t.Errorf("partial unlock: %+v %v", res, err)
	}
}

// A refusal without a conversation id is named by its own record line, so two in the same second are two names: an
// unlock that showed the first does not release one written after it, even an identical line.
func TestAgyRefusalWithoutIDNamedByLine(t *testing.T) {
	fakeAgy(t, "")
	ran := AgyCheck{At: "2026-11-29T02:00:00Z", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"}
	mode := AgyCheck{At: ran.At, VersionBefore: "1.5.19", Permission: "strict", Outcome: "failed: mode"}
	for i, c := range []AgyCheck{ran, ran, mode} {
		logAgy(t, AgyJudgeLog(), c)
		if AgyBlocked("1.5.19") == "" {
			t.Errorf("refusal %d in the same second was taken as released", i)
		}
		if res, err := AgyUnlock(); err != nil || len(res.Released) != 1 || !strings.HasPrefix(res.Released[0].ID, "line:") {
			t.Errorf("unlock %d: %+v %v", i, res, err)
		}
		if why := AgyBlocked("1.5.19"); why != "" {
			t.Errorf("refusal %d not released: %q", i, why)
		}
	}
	// the same refusal written to both judge logs is one refusal
	twoAgyCaches(t)
	ran.At = "2026-11-29T03:00:00Z"
	if err := recordRefusal(ran); err != nil {
		t.Fatal(err)
	}
	if res, _ := AgyUnlock(); len(res.Released) != 1 {
		t.Errorf("one refusal in both logs: %+v", res)
	}
}

// After a judge run ran a tool, agy judging is refused on that agy version, also in a later run and with the default
// cache (after one with --cache), until the user allows it again; another agy version is checked afresh.
func TestAgyBlockedAfterToolRan(t *testing.T) {
	fakeAgy(t, "tool-done")
	twoAgyCaches(t)
	if err := askAgy(t.Context()); err == nil {
		t.Fatal("tool ran: no error")
	}
	AgyCache = "" // a later run with the default cache
	t.Setenv("LEEWAY_FAKE_AGY", "")
	err := askAgy(t.Context())
	if errKind(err) != "config" || !strings.Contains(err.Error(), "agy judging is refused: a tool may have run") || !strings.Contains(err.Error(), "--agy-unlock") {
		t.Fatalf("next call: %v", err)
	}
	if why := AgyBlocked("1.5.20"); why != "" {
		t.Errorf("another agy version still refused: %s", why)
	}
	if res, err := AgyUnlock(); err != nil || len(res.Released) != 1 {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	if err := askAgy(t.Context()); err != nil {
		t.Errorf("after --agy-unlock: %v", err)
	}
}

// A stop that cannot be put on record says so, as it would not refuse the next run.
func TestAgyRefusalNotRecorded(t *testing.T) {
	fakeAgy(t, "tool-done")
	readOnly(t, AgyJudgeLog())
	if err := askAgy(t.Context()); errKind(err) != "config" || !strings.Contains(err.Error(), "could not be recorded") {
		t.Errorf("refusal not recorded: %v", err)
	}
}

// A judge log that is there but cannot be read (here a folder in its place) refuses agy judging before any call, as it
// may hold a refusal; nothing is closed, and the unlock says why.
func TestAgyJudgeLogUnreadable(t *testing.T) {
	fakeAgy(t, "")
	if err := os.MkdirAll(AgyJudgeLog(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := askAgy(t.Context()); errKind(err) != "config" || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("call: %v", err)
	}
	if err := CloseCutAgyRuns(time.Now()); err != nil { // AgyBlocked says why, the other tools go on
		t.Errorf("closing: %v", err)
	}
	if _, err := AgyUnlock(); err == nil {
		t.Error("the unlock said nothing")
	}
}

// A line left half written stays its own line when the next record is appended.
func TestAgyJudgeLogHalfLine(t *testing.T) {
	fakeAgy(t, "")
	writeText(t, AgyJudgeLog(), `{"at":"2026-11-29T01:00:00Z","conversation_id":"r1","outcome":"ok"}`+"\n"+`{"at":"2026-11-29T01:0`)
	logAgy(t, AgyJudgeLog(), AgyCheck{At: "2026-11-29T02:00:00Z", Conversation: "r2", VersionBefore: "1.5.19", ToolsExecuted: 1, Outcome: "failed: agy ran 1 tool step(s)"})
	if why := AgyBlocked("1.5.19"); !strings.Contains(why, "r2") {
		t.Errorf("the refusal after a half line was lost: %q", why)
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
	if a := AgyArgs("a", "m", 400*time.Millisecond); !strings.Contains(strings.Join(a, " "), "--print-timeout 1s") {
		t.Errorf("a time limit under a second is not rounded up: %v", a)
	}
}

// An agy judge record that cannot be written (the run's judge log, its closing line only, or the deny hook's log) is
// not lost without a word: the call goes on, and the error is kept once for the check to say.
func TestAgyLogLostIsKept(t *testing.T) {
	for what, shut := range map[string]func(*testing.T){
		"judge log":    func(t *testing.T) { readOnly(t, AgyJudgeLog()) },
		"closing line": func(t *testing.T) { t.Setenv("LEEWAY_FAKE_AGY_LOCK_LOG", AgyJudgeLog()) },
		"hook log":     func(t *testing.T) { readOnly(t, AgyHookLog(AgyJudgeDir())) },
	} {
		t.Run(what, func(t *testing.T) {
			readOnly(t, filepath.Join(t.TempDir(), "probe")) // skips where a read-only file is writable
			fakeAgy(t, "")
			if _, _, err := prepareAgyDir(); err != nil {
				t.Fatal(err)
			}
			shut(t)
			err := askAgy(t.Context())
			if errKind(err) == "plain" {
				t.Errorf("call: %v", err)
			}
			if what == "closing line" && !strings.Contains(readText(AgyJudgeLog()), `"outcome":"started"`) {
				t.Error("no started line")
			}
			if e := takeAgyLogLost(); e == nil || what == "hook log" && !strings.Contains(e.Error(), "deny hook log") {
				t.Errorf("not kept: %v", e)
			}
			if takeAgyLogLost() != nil {
				t.Error("kept twice")
			}
		})
	}
}

// JudgeAll says an unwritten agy judge record once per run, however many agy calls hit it (a read-only deny hook
// log: each call still judges).
func TestJudgeAllSaysAgyLogLostOnce(t *testing.T) {
	fakeAgy(t, "")
	if _, _, err := prepareAgyDir(); err != nil {
		t.Fatal(err)
	}
	readOnly(t, AgyHookLog(AgyJudgeDir()))
	items, rb := fixtureItems(t)
	items = items[:3]
	for i := range items {
		items[i].Tier = "agy:gemini-4-neon-high"
	}
	var lines []string
	JudgeAll(t.Context(), t.TempDir(), items, rb, Options{Concurrency: 1, Log: func(s string) { lines = append(lines, s) }})
	all := strings.Join(lines, "\n")
	if n := strings.Count(all, "agy judge record could not be written"); n != 1 || len(lines) < 3 {
		t.Fatalf("%d lines say it:\n%s", n, all)
	}
}

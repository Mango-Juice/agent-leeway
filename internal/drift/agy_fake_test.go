package drift

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// What the agy tests share: the fake agy (testfake's agy-cli mode), its judge logs and its saved runs.

// fakeRun is the conversation id the fake agy gives its run.
const fakeRun = "7a9e0000-0000-4000-8000-00000000f001"

// The lines of a saved run: the judge's message, a tool call, and that call's result when the deny hook stopped it.
const (
	savedUser   = `{"step_index":0,"type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nYou diagnose an AI coding/writing agent session.\n</USER_REQUEST>"}`
	savedCall   = `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}`
	savedDenied = `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: Leeway judge: tools are off"}`
)

// fakeAgy puts the fake agy on PATH, with a temporary home (where it saves its runs) and cache. behave is
// LEEWAY_FAKE_AGY ("" = an ordinary run) and env more of its variables, without the LEEWAY_FAKE_AGY_ before the name.
func fakeAgy(t *testing.T, behave string, env ...string) (home, argv string) {
	t.Helper()
	argv = fakeCLI(t, "agy-cli", "agy")
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LEEWAY_FAKE_AGY", behave)
	for _, k := range []string{"VFILE", "MODEL", "CONV", "END", "NOTRANSCRIPT", "WAIT", "ACTIVE", "DENIED", "KEEP"} {
		t.Setenv("LEEWAY_FAKE_AGY_"+k, "")
	}
	for i := 0; i < len(env); i += 2 {
		t.Setenv("LEEWAY_FAKE_AGY_"+env[i], env[i+1])
	}
	takeAgyLogLost() // one of an earlier test
	return home, argv
}

// askAgy makes one judge call of the fake agy.
func askAgy(ctx context.Context) error {
	_, err := Call(ctx, "agy:gemini-4-neon-high", Task, "x", time.Minute)
	return err
}

// errKind names what a judge call's error means for the check.
func errKind(err error) string {
	var limit *ErrLimit
	var model *ErrModel
	var cfg *ErrConfig
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &limit):
		return "limit"
	case errors.As(err, &model):
		return "model"
	case errors.As(err, &cfg):
		return "config"
	}
	return "plain"
}

// twoAgyCaches gives this run a cache of its own next to the default one, and returns both judge logs.
func twoAgyCaches(t *testing.T) (this, def string) {
	def = AgyJudgeLog()
	AgyCache = filepath.Join(t.TempDir(), "this-cache")
	t.Cleanup(func() { AgyCache = "" })
	return AgyJudgeLog(), def
}

func logAgy(t *testing.T, log string, recs ...AgyCheck) {
	t.Helper()
	for _, c := range recs {
		if err := appendAgyLogTo(log, c); err != nil {
			t.Fatal(err)
		}
	}
}

// closedAgyRuns are this run's judge log records but the "started" ones.
func closedAgyRuns() []AgyCheck {
	var out []AgyCheck
	for _, l := range strings.Split(strings.TrimSpace(readText(AgyJudgeLog())), "\n") {
		var c AgyCheck
		if json.Unmarshal([]byte(l), &c) == nil && c.Outcome != "started" {
			out = append(out, c)
		}
	}
	return out
}

func agyTranscript(brain, conv string) string {
	return filepath.Join(brain, conv, ".system_generated", "logs", "transcript_full.jsonl")
}

// saveRun writes a judge run's transcript as agy does, in one of agy's folders.
func saveRun(t *testing.T, brain, conv string, lines ...string) string {
	t.Helper()
	p := agyTranscript(brain, conv)
	writeText(t, p, strings.Join(lines, "\n")+"\n")
	return p
}

// deadlineCtx ends with context.DeadlineExceeded, as a context whose time limit ran out does.
type deadlineCtx struct{ context.Context }

func (c deadlineCtx) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

// endOnceStarted is a context that ends once the fake agy run is where these tests end it: Leeway recorded it as
// started, and the fake saved its transcript (unless the test told it to save none). It waits for those two facts, not
// for a time, so a slow runner or a race build gets the same run; after a minute it ends anyway and the test fails on
// what it sees.
func endOnceStarted(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(t.Context())
	unsaved := os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") != ""
	go func() {
		defer cancel()
		testfake.WaitFor(func() bool {
			return strings.Contains(readText(AgyJudgeLog()), `"outcome":"started"`) &&
				(unsaved || readText(agyTranscript(config.AgyStandardDir(), fakeRun)) != "")
		})
	}()
	return ctx
}

// readOnly makes p an existing read-only file, or skips when such a file is still writable (running as root).
func readOnly(t *testing.T, p string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a read-only file mode is not kept on Windows")
	}
	writeText(t, p, readText(p))
	if err := os.Chmod(p, 0o400); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0); err == nil {
		f.Close()
		t.Skip("a read-only file is writable here")
	}
}

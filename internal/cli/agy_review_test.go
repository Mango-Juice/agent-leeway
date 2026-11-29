package cli

// agy log reading and CLI paths, as tests.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	driftpkg "github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// agyAt writes one priced agy conversation at a time (its transcript dated then).
func agyAt(t *testing.T, brain string, n int, at time.Time) {
	t.Helper()
	d := filepath.Join(brain, fmt.Sprintf("7a9e0000-0000-4000-8000-%012d", 900+n), ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	line := func(m map[string]any) []byte { b, _ := json.Marshal(m); return append(b, '\n') }
	ts := at.Format(time.RFC3339)
	body := append(line(map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE", "created_at": ts, "content": "<USER_REQUEST>\nfix the bug\n</USER_REQUEST>"}),
		line(map[string]any{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": ts, "model": "gemini-4-neon-high",
			"input_tokens": 2000000, "cache_read_tokens": 0, "output_tokens": 10000, "content": "done"})...)
	p := filepath.Join(d, "transcript_full.jsonl")
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(p, at, at)
}

// Through the real log reading: a saved record whose window lies before what the report reads (here it ended
// 29 days before this window, inside the 60 days a record may be used) gets no agy part at all, so it is no
// baseline once agy logs exist: no cost comparison, never one with agy's spend left out. A record whose window was
// read takes agy's real spend in it.
func TestAgyOldRecordWindowRead(t *testing.T) {
	cmpEnv(t, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 40, 42, 44) // Claude Code logs from 44 days back: a record is needed
	brain := filepath.Join(t.TempDir(), "brain")
	t.Setenv("LEEWAY_AGY_DIR", brain)
	since := cmpNow.AddDate(0, 0, -30)
	o := &driftOpts{}
	src := snapSources(&o.logOpts)
	a := func(total, leak float64, n int) report.Agg {
		return report.Agg{Total: total, Leak: leak, Sessions: n, Habits: map[string]float64{}}
	}
	for _, c := range []struct {
		age      int
		compared bool
		name     string
	}{{29, false, "record from before what was read"}, {0, true, "record of the previous window"}} {
		cache := filepath.Join(t.TempDir(), "cache")
		t.Setenv("LEEWAY_CACHE", cache)
		end := since.AddDate(0, 0, -c.age)
		_ = os.RemoveAll(brain)
		agyAt(t, brain, 1, end.AddDate(0, 0, -30).Add(12*time.Hour)) // inside the record's window
		agyAt(t, brain, 2, cmpNow.AddDate(0, 0, -2))                 // and one in this window
		saveSnapshots(cache, src, end.AddDate(0, 0, -30), end, 720, map[string]report.Agg{"claude": a(200, 20, 20)}, map[string]bool{"claude": true})
		cmp := runCompare(t, 30, nil)
		switch {
		case !c.compared && (cmp.Cost != nil || cmp.CostWhy != "cmp_why_cost_agy"):
			t.Errorf("%s: compared anyway: %+v", c.name, cmp)
		case c.compared && (cmp.Cost == nil || cmp.Cost.NPrv != 21):
			t.Errorf("%s: want the record plus agy's conversation in it (21 sessions): %+v %+v", c.name, cmp, cmp.Cost)
		}
	}
}

// Read the way the report reads them (agy logs back to the oldest window a record may cover), the same record from
// before the window compares again, with the agy spend of the record's own window added (record 20 sessions, agy 1).
// A record whose window the agy logs do not reach (they start later) still gives no comparison.
func TestAgyOldRecordComparedWhenRead(t *testing.T) {
	cmpEnv(t, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 40, 42, 44)
	brain := filepath.Join(t.TempDir(), "brain")
	t.Setenv("LEEWAY_AGY_DIR", brain)
	since := cmpNow.AddDate(0, 0, -30)
	o := &driftOpts{}
	o.agyFrom = cmpNow.AddDate(0, 0, -report.CmpMaxAgeDays).Add(-30 * 24 * time.Hour).Add(-24 * time.Hour) // as cmdReport sets it
	src := snapSources(&o.logOpts)
	a := func(total, leak float64, n int) report.Agg {
		return report.Agg{Total: total, Leak: leak, Sessions: n, Habits: map[string]float64{}}
	}
	for _, c := range []struct {
		name     string
		firstAgy int // days before the record's start of the oldest agy conversation (negative: after it)
		compared bool
	}{{"agy used in the record's window", -1, true}, {"agy logs start after the record's start", -5, false}} {
		t.Setenv("LEEWAY_CACHE", filepath.Join(t.TempDir(), "cache"))
		cache := os.Getenv("LEEWAY_CACHE")
		end := since.AddDate(0, 0, -29)
		start := end.AddDate(0, 0, -30)
		_ = os.RemoveAll(brain)
		if c.compared {
			agyAt(t, brain, 1, start.Add(12*time.Hour))
		} else {
			agyAt(t, brain, 1, start.AddDate(0, 0, -c.firstAgy))
		}
		agyAt(t, brain, 2, cmpNow.AddDate(0, 0, -2))
		saveSnapshots(cache, src, start, end, 720, map[string]report.Agg{"claude": a(200, 20, 20)}, map[string]bool{"claude": true})
		cmp := runCompareWith(t, o, 30, nil)
		switch {
		case c.compared && (cmp.Cost == nil || cmp.Cost.NPrv != 21):
			t.Errorf("%s: want the record plus agy's conversation in its window (21 sessions): %+v %+v", c.name, cmp, cmp.Cost)
		case !c.compared && (cmp.Cost != nil || cmp.CostWhy != "cmp_why_cost_agy"):
			t.Errorf("%s: compared anyway: %+v", c.name, cmp)
		}
	}
}

// In the plan, and --agy-unlock: after a judge run ran a tool, the dry run says agy judging is refused (the
// sessions are not planned); --agy-unlock allows it again.
func TestAgyBlockedPlan(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyFake(t)
	agyOptIn(t)
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done")
	if _, _, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc == 0 {
		t.Fatal("a tool ran: the check did not fail")
	}
	t.Setenv("LEEWAY_FAKE_AGY", "")
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache)
	if rc != 2 || !strings.Contains(errs, "agy judging is refused: a tool may have run") || strings.Contains(errs, "judged by agy itself") {
		t.Fatalf("plan after a tool ran: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--agy-unlock", "--cache", cache); rc != 2 || !strings.Contains(errs, "not used with --dry-run") {
		t.Fatalf("--agy-unlock with --dry-run: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 {
		t.Fatalf("refused --agy-unlock --dry-run released anyway: rc %d %s", rc, errs)
	}
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--agy-unlock", "--cache", cache)
	if rc != 0 || !strings.Contains(errs, "releases these 1 refusal") || !strings.Contains(errs, "agy judging is allowed again") || strings.Contains(errs, "In-depth check") || out != "" {
		t.Fatalf("--agy-unlock judged too: rc %d %s %s", rc, out, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") || !strings.Contains(errs, "judged by agy itself") {
		t.Errorf("after unlocking: rc %d %s", rc, errs)
	}
	// a release that cannot be recorded is not said to be done
	broken := filepath.Join(t.TempDir(), "broken")
	_ = os.MkdirAll(filepath.Join(broken, "drift", "agy-judge.jsonl"), 0o700)
	if _, errs, rc = run(t, "drift", "--agy-unlock", "--cache", broken); rc != 1 || strings.Contains(errs, "allowed again") {
		t.Errorf("unrecorded release: rc %d %s", rc, errs)
	}
}

// In drift: agy answered with another model: the check stops (rc 4) and says to choose the model; no other model
// is tried on its own.
func TestAgyOtherModelStops(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyFake(t)
	agyOptIn(t)
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "gemini-3-flash")
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", filepath.Join(t.TempDir(), "c"))
	if rc != 4 || !strings.Contains(errs, "agy answered with another model than the one asked for") || !strings.Contains(errs, "--model agy=agy:<model>") {
		t.Fatalf("rc %d\n%s\n%s", rc, out, errs)
	}
}

// A model agy does not take (not one it knows): the check stops (rc 4) and says so, not "answered with another
// model"; nothing is judged with another model on its own.
func TestAgyModelNotTakenStops(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyFake(t)
	t.Setenv("LEEWAY_FAKE_AGY", "bad-model")
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", filepath.Join(t.TempDir(), "c"), "--model", "agy=agy:gemini-4-neon-minimal")
	if rc != 4 || !strings.Contains(errs, "agy did not take the model Gemini 4 Neon Minimal") || strings.Contains(errs, "answered with another model") ||
		!strings.Contains(errs, "--model agy=agy:<model>") {
		t.Fatalf("rc %d\n%s\n%s", rc, out, errs)
	}
}

// --model agy= names no model: agy's own default model is not used unnamed.
func TestAgyNoModelNamed(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run", "--model", "agy=agy:")
	if rc != 2 || !strings.Contains(errs, "names no model") {
		t.Fatalf("rc %d %s", rc, errs)
	}
}

// An agy model without its thinking effort is refused in the plan, with the name to use; the case of a name does
// not matter.
func TestAgyModelNeedsEffort(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run", "--model", "agy=agy:gemini-4-neon")
	if rc != 2 || !strings.Contains(errs, "has no thinking effort in its name") || !strings.Contains(errs, "--model agy=agy:gemini-4-neon-medium") {
		t.Fatalf("rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--model", "agy=agy:Gemini-4-Neon-HIGH"); rc != 0 {
		t.Errorf("effort in capitals: rc %d %s", rc, errs)
	}
}

// The judge log rule through real command orders (fake agy, one cache): only a real run and --agy-unlock write the
// judge log; --agy-unlock shows and names the refusals it releases, and only those; the order of dry runs, unlocks
// and real runs never brings back a refusal the user released nor releases one never shown.
func TestDriftAgyJudgeLogOrders(t *testing.T) {
	const conv = "7a9e0000-0000-4000-8000-00000000c071"
	setup := func(t *testing.T) (cache, log string, start func(id string, at, deadline time.Time, logPath string)) {
		fixtureEnv(t)
		t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
		home := agyFake(t)
		agyOptIn(t)
		cache = filepath.Join(t.TempDir(), "c")
		log = filepath.Join(cache, "drift", "agy-judge.jsonl")
		start = func(id string, at, deadline time.Time, p string) {
			d := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
			_ = os.MkdirAll(d, 0o700)
			_ = os.WriteFile(filepath.Join(d, "transcript_full.jsonl"), []byte(`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}`+"\n"), 0o600)
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			b, _ := json.Marshal(map[string]string{"at": at.UTC().Format(time.RFC3339), "conversation_id": id, "tier": "agy:gemini-4-neon-medium",
				"agy_version_before": "1.5.19", "deadline": deadline.UTC().Format(time.RFC3339), "outcome": "started"})
			f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			f.Write(append(b, '\n'))
			f.Close()
		}
		return
	}
	drift := func(t *testing.T, args ...string) (string, int) {
		t.Helper()
		driftpkg.ResetPreflight()
		_, errs, rc := run(t, append([]string{"drift"}, args...)...)
		return errs, rc
	}
	const refused, skipped = "agy judging is refused", "agy judging is skipped in this run"
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	cut := func(start func(string, time.Time, time.Time, string), id, log string) {
		start(id, time.Now().Add(-time.Hour), time.Now().Add(-10*time.Minute), log)
	}

	t.Run("dry run, unlock, run", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		before := read(log)
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, refused) || !strings.Contains(errs, conv) || read(log) != before {
			t.Fatalf("dry run: rc %d, log changed %v\n%s", rc, read(log) != before, errs)
		}
		if errs, rc := drift(t, "--agy-unlock", "--cache", cache); rc != 0 || !strings.Contains(errs, "releases these 1 refusal") || !strings.Contains(errs, conv) {
			t.Fatalf("unlock: rc %d %s", rc, errs)
		}
		if errs, rc := drift(t, "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("run after the unlock: rc %d\n%s", rc, errs)
		}
		if !strings.Contains(read(log), "failed: cut: ") {
			t.Errorf("the real run did not record the closing:\n%s", read(log))
		}
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Errorf("dry run after: rc %d %s", rc, errs)
		}
	})
	t.Run("run, unlock, run", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		if errs, rc := drift(t, "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc != 2 || !strings.Contains(errs, refused) {
			t.Fatalf("run: rc %d %s", rc, errs)
		}
		drift(t, "--agy-unlock", "--cache", cache)
		if errs, rc := drift(t, "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("run after the unlock: rc %d %s", rc, errs)
		}
	})
	t.Run("refused, another agy version, back, unlock", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		t.Setenv("LEEWAY_FAKE_AGY_VERSION", "1.5.20")
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("another version: rc %d %s", rc, errs)
		}
		t.Setenv("LEEWAY_FAKE_AGY_VERSION", "1.5.19")
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, refused) {
			t.Fatalf("back on the version: rc %d %s", rc, errs)
		}
		if errs, _ := drift(t, "--agy-unlock", "--cache", cache); !strings.Contains(errs, "agy 1.5.19") {
			t.Errorf("the list does not name the version: %s", errs)
		}
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("after the unlock: rc %d %s", rc, errs)
		}
	})
	t.Run("nothing to release, then a new cut run, then unlock", func(t *testing.T) {
		cache, log, start := setup(t)
		if errs, rc := drift(t, "--agy-unlock", "--cache", cache); rc != 0 || !strings.Contains(errs, "Nothing to release") || read(log) != "" {
			t.Fatalf("nothing to release: rc %d %s\n%s", rc, errs, read(log))
		}
		cut(start, conv, log)
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, refused) {
			t.Fatalf("a refusal after an empty unlock: rc %d %s", rc, errs)
		}
		drift(t, "--agy-unlock", "--cache", cache)
		cut(start, "7a9e0000-0000-4000-8000-00000000c072", log) // a second cut run, after that unlock: never shown, not released
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, "c072") {
			t.Fatalf("a refusal never shown was released: rc %d %s", rc, errs)
		}
	})
	t.Run("two refusals: one unlock shows and releases both", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		cut(start, "7a9e0000-0000-4000-8000-00000000c073", log)
		errs, _ := drift(t, "--agy-unlock", "--cache", cache)
		if !strings.Contains(errs, "releases these 2 refusal") || !strings.Contains(errs, conv) || !strings.Contains(errs, "c073") {
			t.Fatalf("unlock list: %s", errs)
		}
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("after: rc %d %s", rc, errs)
		}
	})
	t.Run("still going: skipped, nothing recorded, unlock has nothing to release", func(t *testing.T) {
		cache, log, start := setup(t)
		dl := time.Now().Add(time.Hour)
		start(conv, time.Now().Add(-time.Minute), dl, log)
		before := read(log)
		for _, args := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
			errs, rc := drift(t, append([]string{"--tool", "agy", "--cache", cache}, args...)...)
			if rc != 2 || !strings.Contains(errs, skipped) || !strings.Contains(errs, dl.UTC().Format(time.RFC3339)) || read(log) != before {
				t.Fatalf("%v: rc %d\n%s", args, rc, errs)
			}
		}
		if errs, _ := drift(t, "--agy-unlock", "--cache", cache); !strings.Contains(errs, "Nothing to release") || read(log) != before {
			t.Fatalf("unlock of a run still going: %s", errs)
		}
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, skipped) {
			t.Fatalf("after an unlock: rc %d %s", rc, errs)
		}
	})
	t.Run("cut in the default cache, run with another", func(t *testing.T) {
		cache, _, start := setup(t)
		defLog := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")
		cut(start, conv, defLog)
		if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 || !strings.Contains(errs, refused) {
			t.Fatalf("rc %d %s", rc, errs)
		}
		drift(t, "--tool", "agy", "--yes", "--no-grouping", "--cache", cache)
		if !strings.Contains(read(defLog), "failed: cut: ") {
			t.Errorf("the closing is not in the default cache's log:\n%s", read(defLog))
		}
		drift(t, "--agy-unlock", "--cache", cache) // an unlock from another cache releases it too
		if errs, rc := drift(t, "--tool", "agy", "--dry-run"); rc != 0 || strings.Contains(errs, "refused") {
			t.Fatalf("default cache after an unlock elsewhere: rc %d %s", rc, errs)
		}
	})
	t.Run("an unlock the default cache cannot take", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		def := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift")
		_ = os.MkdirAll(def, 0o700)
		_ = os.WriteFile(filepath.Join(def, "agy-judge.jsonl"), nil, 0o400)
		t.Cleanup(func() { os.Chmod(filepath.Join(def, "agy-judge.jsonl"), 0o600) })
		errs, rc := drift(t, "--agy-unlock", "--cache", cache)
		if rc != 1 || !strings.Contains(errs, "could not be written") || !strings.Contains(errs, "recorded only in") {
			t.Fatalf("partial unlock: rc %d %s", rc, errs)
		}
	})
	t.Run("an unlock this cache cannot take", func(t *testing.T) {
		cache, log, start := setup(t)
		cut(start, conv, log)
		_ = os.Chmod(log, 0o400)
		t.Cleanup(func() { os.Chmod(log, 0o600) })
		errs, rc := drift(t, "--agy-unlock", "--cache", cache)
		if rc != 1 || !strings.Contains(errs, "could not be written") || !strings.Contains(errs, "the release holds for every check") {
			t.Fatalf("partial unlock: rc %d %s", rc, errs)
		}
		for _, c := range []string{cache, ""} { // released for this cache's checks and the default cache's
			args := []string{"--tool", "agy", "--dry-run"}
			if c != "" {
				args = append(args, "--cache", c)
			}
			if errs, rc := drift(t, args...); rc != 0 || strings.Contains(errs, refused) {
				t.Errorf("after the unlock (cache %q): rc %d %s", c, rc, errs)
			}
		}
		if errs, _ := drift(t, "--agy-unlock", "--cache", cache); !strings.Contains(errs, "no agy judging refusal is left unreleased") {
			t.Errorf("second unlock: %s", errs)
		}
	})
	t.Run("time limit 0 or below", func(t *testing.T) {
		cache, _, _ := setup(t)
		for _, v := range []string{"0", "0s", "-1s"} {
			if errs, rc := drift(t, "--tool", "agy", "--dry-run", "--timeout", v, "--cache", cache); rc != 2 || !strings.Contains(errs, "--timeout must be longer than 0") {
				t.Errorf("--timeout %s: rc %d %s", v, rc, errs)
			}
		}
	})
}

// A judge log that cannot be read leaves agy out of the check, in a dry run and a real run alike, with the same line
// and how to fix it; the other tools' sessions are still judged (a Codex one here). Only a record that cannot be written stops the
// check.
func TestDriftAgyJudgeLogUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for agy")
	}
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyOptIn(t)
	exe, _ := os.Executable()
	bin := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(bin, 0o755)
	// agy and codex are the fakes of their protocols, and nothing else is on PATH: with no claude, the Claude Code
	// sessions are left out, so the Codex and agy sessions are judged whatever their order
	calls := filepath.Join(t.TempDir(), "agy-calls") // one line per judge call of the fake agy (not --version, --help)
	for _, c := range []string{"agy", "codex"} {
		count := ""
		if c == "agy" {
			count = "case \"$*\" in *--output-format*) echo x >> " + calls + ";; esac\n"
		}
		_ = os.WriteFile(filepath.Join(bin, c), []byte("#!/bin/sh\n"+count+"LEEWAY_FAKE_MODE="+c+"-cli exec "+exe+" \"$@\"\n"), 0o755)
	}
	agyCalls := func() int { b, _ := os.ReadFile(calls); return strings.Count(string(b), "x") }
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_TEXT", `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`)
	log := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	_ = os.WriteFile(log, []byte(`{"at":"2026-11-29T01:00:00Z","conversation_id":"r1","outcome":"ok"}`+"\n"), 0o600)
	_ = os.Chmod(log, 0)
	t.Cleanup(func() { os.Chmod(log, 0o600) })
	if _, err := os.ReadFile(log); err == nil {
		t.Skip("this user can read a mode 0 file")
	}
	const line = "a judge log cannot be read"
	// every session is picked (--max-sessions 0), the agy one included
	for _, args := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
		driftpkg.ResetPreflight()
		out, errs, rc := run(t, append([]string{"drift", "--since", "400d", "--max-sessions", "0"}, args...)...)
		if rc != 0 || !strings.Contains(errs, line) || !strings.Contains(errs, "Fix its permissions or move it away") || strings.Contains(errs, "could not be recorded") {
			t.Errorf("%v: rc %d\n%s", args, rc, errs)
		}
		if args[0] == "--yes" && !strings.Contains(errs, " codex proyecto: As intended") {
			t.Errorf("the other tools were not judged:\n%s\n%s", out, errs)
		}
		if n := agyCalls(); n != 0 {
			t.Errorf("%v: agy judged %d time(s)", args, n)
		}
	}
	// the same check with the judge log readable judges the agy session: the count above can see one
	_ = os.Chmod(log, 0o600)
	driftpkg.ResetPreflight()
	if _, errs, rc := run(t, "drift", "--since", "400d", "--max-sessions", "0", "--yes", "--no-grouping"); rc != 0 || agyCalls() != 1 || !strings.Contains(errs, " agy trail-planner: As intended") {
		t.Errorf("agy did not judge with a readable judge log (%d calls):\n%s", agyCalls(), errs)
	}
}

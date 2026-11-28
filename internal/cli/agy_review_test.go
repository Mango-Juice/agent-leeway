package cli

// Findings of the independent review (M3 and the agy CLI paths), as tests.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// M3, through the real log reading: a saved record whose window lies before what the report reads (here it ended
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

// R2 in the plan, and --agy-unlock: after a judge run ran a tool, the dry run says agy judging is refused (the
// sessions are not planned); --agy-unlock allows it again.
func TestAgyBlockedPlan(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyFake(t)
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done")
	if _, _, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc == 0 {
		t.Fatal("a tool ran: the check did not fail")
	}
	t.Setenv("LEEWAY_FAKE_AGY", "")
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache)
	if rc != 2 || !strings.Contains(errs, "agy judging is refused: a tool ran") || strings.Contains(errs, "judged by agy itself") {
		t.Fatalf("plan after a tool ran: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--agy-unlock", "--cache", cache); rc != 2 || !strings.Contains(errs, "not used with --dry-run") {
		t.Fatalf("--agy-unlock with --dry-run: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 {
		t.Fatalf("refused --agy-unlock --dry-run released anyway: rc %d %s", rc, errs)
	}
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--agy-unlock", "--cache", cache)
	if rc != 0 || !strings.Contains(errs, "agy judging is allowed again") || strings.Contains(errs, "In-depth check") || out != "" {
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

// R1 in drift: agy answered with another model: the check stops (rc 4) and says to choose the model; no other model
// is tried on its own.
func TestAgyOtherModelStops(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyFake(t)
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "gemini-3-flash")
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", filepath.Join(t.TempDir(), "c"))
	if rc != 4 || !strings.Contains(errs, "agy answered with another model than the one asked for") || !strings.Contains(errs, "--model agy=agy:<model>") {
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

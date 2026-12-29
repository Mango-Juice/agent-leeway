package drift

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

func runWith(t *testing.T, mode string, items []Item, rb *Rubric, o Options) (Outcome, []py.Value) {
	t.Helper()
	useFake(t, mode)
	cache := t.TempDir()
	res := JudgeAll(context.Background(), cache, items, rb, o)
	return res, LoadResults(cache)
}

func TestConcurrentRunJudgesEverySessionOnce(t *testing.T) {
	items, rb := fixtureItems(t)
	res, recs := runWith(t, "ok", items, rb, Options{Concurrency: 3})
	if len(recs) != len(items) || res.StoppedReason != "" {
		t.Fatalf("%d records for %d items, stopped %q", len(recs), len(items), res.StoppedReason)
	}
	seen := map[string]int{}
	for _, r := range recs {
		seen[r.Get("key").S]++
	}
	for _, it := range items {
		if seen[it.Key] != 1 {
			t.Errorf("%s judged %d times", it.Key, seen[it.Key])
		}
	}
}

func TestLimitStopsNewCalls(t *testing.T) {
	items, rb := fixtureItems(t)
	res, recs := runWith(t, "limit", items, rb, Options{Concurrency: 3})
	if !strings.Contains(res.StoppedReason, "usage-limit") || len(recs) != 0 || res.Done != 0 {
		t.Fatalf("stopped %q, %d records", res.StoppedReason, len(recs))
	}
}

func TestTwoFailuresInARowStop(t *testing.T) {
	items, rb := fixtureItems(t)
	res, recs := runWith(t, "fail", items, rb, Options{Concurrency: 1})
	if !strings.Contains(res.StoppedReason, "two judge calls failed") || len(recs) != 2 {
		t.Fatalf("stopped %q, %d records", res.StoppedReason, len(recs))
	}
	// with 3 in flight the calls already running finish and are recorded, then the run stops
	res, recs = runWith(t, "fail", items, rb, Options{Concurrency: 3})
	// Failures may finish on non-adjacent sessions first (e.g. 0, 2, 4), each freeing a slot for the next session.
	// With 3 in flight, at most 3 such failures can be recorded before every remaining finish is adjacent to one of
	// them; the stop then lets the (at most 3) calls in flight finish and be recorded: at most 2 x 3 = 6 records.
	// (CI on linux/arm64 hit 6 once; the earlier bound of 5 was wrong, not the rule.)
	if !strings.Contains(res.StoppedReason, "two judge calls failed") || len(recs) < 2 || len(recs) > 2*3 {
		t.Fatalf("concurrent: stopped %q, %d records", res.StoppedReason, len(recs))
	}
}

func TestBudgetCheckedBeforeEachCall(t *testing.T) {
	items, rb := fixtureItems(t)
	for i := range items {
		items[i].EstUSD = 0.05
	}
	// budget 0.12 with 3 in flight: 2 calls fit (0.10 reserved), the third would exceed it and never starts
	res, recs := runWith(t, "ok", items, rb, Options{Concurrency: 3, Budget: 0.12})
	if !strings.Contains(res.StoppedReason, "budget") || len(recs) != 2 {
		t.Fatalf("stopped %q, %d records", res.StoppedReason, len(recs))
	}
}

func TestTimeoutEndsTheProcessTree(t *testing.T) {
	items, rb := fixtureItems(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("LEEWAY_FAKE_PID", pidFile)
	t0 := time.Now()
	res, recs := runWith(t, "grandchild", items[:1], rb, Options{Concurrency: 1, Timeout: 2 * time.Second})
	if time.Since(t0) > 20*time.Second {
		t.Fatalf("run took %s: a grandchild holding the pipes hung it", time.Since(t0))
	}
	if len(recs) != 1 || !strings.Contains(recs[0].Get("error").S, "timeout") || res.Done != 0 {
		t.Fatalf("records %d, error %q", len(recs), recs[0].Get("error").S)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(string(b))
	if !gone(pid) {
		t.Errorf("grandchild %d still running after the timeout", pid)
	}
}

func TestCancelEndsCallsWithoutRecording(t *testing.T) {
	items, rb := fixtureItems(t)
	useFake(t, "sleep")
	cache := t.TempDir()
	argv := filepath.Join(t.TempDir(), "argv") // each fake judge notes its start here
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { // cancelled while calls are running: once the first one has started, however long that takes
		defer cancel()
		testfake.WaitFor(func() bool { b, _ := os.ReadFile(argv); return len(b) > 0 })
	}()
	res := JudgeAll(ctx, cache, items, rb, Options{Concurrency: 3})
	if !strings.Contains(res.StoppedReason, "cancelled") || len(LoadResults(cache)) != 0 {
		t.Fatalf("stopped %q, %d records", res.StoppedReason, len(LoadResults(cache)))
	}
}

// gone waits until the process has ended (and was reaped, for an orphan), for up to a minute: an ended tree can
// take a moment to leave the process table, so the test waits for that, not for a fixed time.
func gone(pid int) bool {
	return testfake.WaitFor(func() bool { return !alive(pid) })
}

// A judgment that cannot be written to results.jsonl (here a folder stands in its place) is paid for but not on
// disk: the check says so, stops before the next call, and does not end as a success.
func TestUnsavedJudgmentStops(t *testing.T) {
	items, rb := fixtureItems(t)
	useFake(t, "ok")
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	cache := t.TempDir()
	if err := os.MkdirAll(ResultsPath(cache), 0o700); err != nil {
		t.Fatal(err)
	}
	res := JudgeAll(context.Background(), cache, items, rb, Options{Concurrency: 1})
	b, _ := os.ReadFile(argv)
	calls := strings.Count(string(b), "\n")
	if !res.Failed || !strings.Contains(res.StoppedReason, "could not be saved") || calls != 1 || res.Done != 0 || len(items) < 2 {
		t.Fatalf("failed %v, stopped %q, %d calls, %d done (of %d)", res.Failed, res.StoppedReason, calls, res.Done, len(items))
	}
}

// A line left half written, as by a full disk, loses only itself: the next record stands on a line of its own.
func TestRecordAfterACutLine(t *testing.T) {
	for name, path := range map[string]string{"results": ResultsPath(t.TempDir()), "groupings": GroupsPath(t.TempDir())} {
		writeText(t, path, `{"key":"a"}`+"\n"+`{"key":"b","er`)
		for _, key := range []string{"c", "d"} {
			if err := appendJSONL(path, py.NewObject("key", key)); err != nil {
				t.Fatal(err)
			}
		}
		keys := ""
		for _, r := range loadJSONL(path) {
			keys += r.Get("key").S
		}
		if keys != "acd" || strings.Contains(readText(path), "\n\n") {
			t.Errorf("%s: read %q of\n%s", name, keys, readText(path))
		}
	}
}

// A judge tier given by full model id is priced, so --budget stops the run; a tier with no price row is
// estimated as unknown (and the CLI refuses --budget for it, see internal/cli).
func TestBudgetAppliesToFullModelIDs(t *testing.T) {
	tb := fixtureTables(t)
	rb := loadRubric(t, "")
	sel := sessionsFrom(tb, fxSince)
	tiers := map[string]string{"claude": "claude:claude-opus-5-5", "codex": "codex:gpt-6.2-astra"}
	items := Prepare(NewRenderer(tb), sel, rb, tiers, false)
	for _, it := range items {
		if it.EstUSD <= 0 {
			t.Fatalf("%s estimated at %v", it.Tier, it.EstUSD)
		}
	}
	res, recs := runWith(t, "ok", items, rb, Options{Concurrency: 1, Budget: 0.01})
	if !strings.Contains(res.StoppedReason, "budget") || len(recs) != 0 {
		t.Fatalf("budget not enforced: stopped %q, %d judged", res.StoppedReason, len(recs))
	}
	if _, ok := config.JudgeUSD("codex:gpt-6.2-astra-high", config.Usage{}); ok {
		t.Error("an unlisted model must not get a price silently")
	}
	lines, _, _ := EstimateLines([]Item{{Key: "k", Tier: "codex:gpt-6.2-astra-high"}}, nil, rb.Version, rb.Settings, 0)
	if !strings.Contains(strings.Join(lines, "\n"), "price unknown") {
		t.Errorf("estimate for an unpriced tier: %q", lines)
	}
}

// A failed call without usage counts at its estimate against the budget.
func TestFailedCallsCountAgainstBudget(t *testing.T) {
	items, rb := fixtureItems(t)
	for i := range items {
		items[i].EstUSD = 0.05
	}
	res, recs := runWith(t, "fail", items[:1], rb, Options{Concurrency: 1})
	if len(recs) != 1 || res.Spent != 0.05 {
		t.Fatalf("spent %v after a failed call with no usage", res.Spent)
	}
}

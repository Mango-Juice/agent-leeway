package drift

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

func stripVolatile(r py.Value) py.Value {
	o := &py.Object{}
	for i, k := range r.O.Keys {
		if k != "ts" && k != "seconds" {
			o.Set(k, r.O.Vals[i])
		}
	}
	return py.Value{K: py.Obj, O: o}
}

func sameValue(path string, a, b py.Value, out *[]string) {
	fa, okA := a.Num()
	fb, okB := b.Num()
	if okA && okB && a.K != py.Bool && b.K != py.Bool {
		if d := fa - fb; d > 1e-9 || d < -1e-9 {
			*out = append(*out, fmt.Sprintf("%s: stored %v, here %v", path, fa, fb))
		}
		return
	}
	if a.K != b.K {
		*out = append(*out, fmt.Sprintf("%s: stored %s, here %s", path, py.Repr(a), py.Repr(b)))
		return
	}
	switch a.K {
	case py.Obj:
		for i, k := range a.O.Keys {
			bv, ok := b.O.Get(k)
			if !ok {
				*out = append(*out, path+"."+k+": missing here")
				continue
			}
			sameValue(path+"."+k, a.O.Vals[i], bv, out)
		}
		for _, k := range b.O.Keys {
			if !a.Has(k) {
				*out = append(*out, path+"."+k+": not in the stored one")
			}
		}
	case py.Arr:
		if len(a.A) != len(b.A) {
			*out = append(*out, fmt.Sprintf("%s: %d items stored, %d here", path, len(a.A), len(b.A)))
			return
		}
		for i := range a.A {
			sameValue(fmt.Sprintf("%s[%d]", path, i), a.A[i], b.A[i], out)
		}
	default:
		if py.Repr(a) != py.Repr(b) {
			*out = append(*out, fmt.Sprintf("%s: stored %s, here %s", path, py.Repr(a), py.Repr(b)))
		}
	}
}

// Replaying the stored judge answers gives the stored records (verdicts, events, defects, citations, schema problems),
// progress log, summary and estimate.
func TestReplayGolden(t *testing.T) {
	useFake(t, "ok")
	items, rb := fixtureItems(t)
	cache := t.TempDir()
	var log strings.Builder
	res := JudgeAll(context.Background(), cache, items, rb, Options{Concurrency: 1, Log: func(s string) { fmt.Fprintln(&log, s) }})
	fmt.Fprintf(&log, "%d done, $%.6f spent\n", res.Done, res.Spent)
	records := LoadResults(cache)
	sum, _ := json.Marshal(Summarize(records))
	estimate, _, _ := EstimateLines(items, nil, rb.Version, rb.Settings, 5)
	for name, got := range map[string]string{"drift_log.txt": log.String(), "drift_summary.json": string(sum) + "\n",
		"drift_estimate.txt": strings.Join(estimate, "\n") + "\n"} {
		if want := testfake.Golden(t, name, got); got != want {
			t.Errorf("%s:\nstored:\n%s\nhere:\n%s", name, want, got)
		}
	}
	var lines strings.Builder
	for _, r := range records {
		fmt.Fprintln(&lines, py.Dumps(stripVolatile(r)))
	}
	want := strings.Split(strings.TrimSpace(testfake.Golden(t, "drift_results.jsonl", lines.String())), "\n")
	if len(records) != len(want) {
		t.Fatalf("%d records, stored %d", len(records), len(want))
	}
	var diffs []string
	for i, w := range want {
		sameValue("record["+records[i].Get("key").S+"]", jsonValue(t, w), stripVolatile(records[i]), &diffs)
	}
	for _, d := range diffs {
		t.Error(d)
	}
	// resuming: a second run finds nothing to do
	again, todo, _ := EstimateLines(items, DoneIDs(records), rb.Version, rb.Settings, 0)
	if len(todo) != 2 || !strings.Contains(again[0], "9 sessions already checked") { // the two parse errors are judged again
		t.Errorf("resume: %d to do, %q", len(todo), again)
	}
}

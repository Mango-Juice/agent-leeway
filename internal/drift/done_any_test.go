package drift

import (
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// With DoneIDs, a session checked by any model counts as checked whatever tier is asked about: IsDoneAnyModel
// answers what IsDone answered for a placeholder tier, and so does an error record (not checked) or another rubric.
func TestIsDoneAnyModel(t *testing.T) {
	st := Settings{"S1": {Name: "x", Value: "3"}}
	rec := func(key, tier, ver string, failed bool) py.Value {
		o := &py.Object{}
		o.Set("run_id", py.String(RunID(key, tier, ver, st)))
		if failed {
			o.Set("error", py.String("timeout"))
		}
		return py.Value{K: py.Obj, O: o}
	}
	done := DoneIDs([]py.Value{rec("agy:a", "claude:opus", "v1", false), rec("agy:b", "agy:gemini-4-neon-medium", "v1", false),
		rec("agy:c", "claude:opus", "v1", true), rec("agy:d", "claude:opus", "v0", false)})
	for _, key := range []string{"agy:a", "agy:b", "agy:c", "agy:d", "agy:e"} {
		want := map[string]bool{"agy:a": true, "agy:b": true}[key]
		if got := IsDoneAnyModel(done, key, "v1", st); got != want || got != IsDone(done, key, "agy:", "v1", st) {
			t.Errorf("%s: %v, want %v", key, got, want)
		}
	}
}

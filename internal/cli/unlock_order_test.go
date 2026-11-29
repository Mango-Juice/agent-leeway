package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// The judge logs a release could not be written to are listed by path, and the released refusals by time, then
// id: the same lines on every run, whatever order a map or the judge log holds them in.
func TestUnlockListsInOrder(t *testing.T) {
	failed := map[string]error{}
	var want []string
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("/cache%02d/drift/agy-judge.jsonl", i)
		failed[p] = errors.New("read-only")
		want = append(want, p)
	}
	for run := 0; run < 20; run++ {
		var b strings.Builder
		sayUnwritten(&b, failed)
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
			for _, p := range want {
				if strings.Contains(l, p) {
					got = append(got, p)
				}
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("run %d: %v", run+1, got)
		}
	}
	rs := []drift.AgyRefusal{{ID: "c", At: "2026-11-30T02:00:00Z"}, {ID: "b", At: "2026-11-30T01:00:00Z"}, {ID: "a", At: "2026-11-30T02:00:00Z"}}
	var ids []string
	for _, r := range releasedInOrder(rs) {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "b,a,c" || rs[0].ID != "c" {
		t.Errorf("released in order: %v (input changed: %v)", ids, rs[0].ID != "c")
	}
}

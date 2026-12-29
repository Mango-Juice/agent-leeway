package drift

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

func firstDiff(a, b string) string {
	ra, rb := []rune(a), []rune(b)
	for i := 0; i < len(ra) && i < len(rb); i++ {
		if ra[i] != rb[i] {
			lo := max(0, i-60)
			return "stored: " + string(ra[lo:min(len(ra), i+60)]) + "\nhere:   " + string(rb[lo:min(len(rb), i+60)])
		}
	}
	return "lengths differ"
}

func selectedJSON(sel []Selected) py.Value {
	var a []py.Value
	for _, s := range sel {
		o := &py.Object{}
		o.Set("key", py.String(s.Key))
		o.Set("tool", py.String(s.Tool))
		o.Set("project", py.String(s.Project))
		o.Set("last", py.Value{K: py.Int, I: s.Last})
		a = append(a, py.Value{K: py.Obj, O: o})
	}
	return py.Value{K: py.Arr, A: a}
}

// The sessions chosen, what they are estimated to cost, and the judge's input and locations of each are the stored ones.
func TestTranscriptsGolden(t *testing.T) {
	tb := fixtureTables(t)
	for name, automatic := range map[string]bool{"drift_select_direct.json": false, "drift_select_all.json": true} {
		got := py.DumpsOpt(selectedJSON(Select(tb, fxSince, fxNow, nil, "", automatic, 0)), py.DumpOpts{Indent: 1}) + "\n"
		if want := testfake.Golden(t, name, got); got != want {
			t.Errorf("%s: %s", name, firstDiff(want, got))
		}
	}
	items, _ := fixtureItems(t)
	var plan strings.Builder
	for _, it := range items {
		fmt.Fprintf(&plan, "%s %s: %d requests, $%.6f\n", it.Key, it.Tier, it.NUser, it.EstUSD)
		name := "transcripts/" + safeName.ReplaceAllString(it.Key, "_")
		if want := testfake.Golden(t, name+".txt", it.Body); it.Body != want {
			t.Errorf("%s transcript differs:\n%s", it.Key, firstDiff(want, it.Body))
		}
		b, _ := json.MarshalIndent(it.Locs, "", " ")
		locs := string(b) + "\n"
		if want := testfake.Golden(t, name+".locs.json", locs); locs != want {
			t.Errorf("%s locations differ:\n%s", it.Key, firstDiff(want, locs))
		}
	}
	if want := testfake.Golden(t, "drift_items.txt", plan.String()); plan.String() != want {
		t.Errorf("items differ: %s", firstDiff(want, plan.String()))
	}
}

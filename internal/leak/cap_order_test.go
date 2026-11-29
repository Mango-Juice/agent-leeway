package leak

import (
	"fmt"
	"math"
	"sort"
	"testing"
)

// The amount the cap takes off is the same float on every run: it is summed in session order, not in Go's random
// map order (float addition gives different last bits in different orders).
func TestCapToSpendSameSum(t *testing.T) {
	var ev []Event
	for i := 0; i < 300; i++ {
		usd := math.Pow(10, float64(i%11)-6) * (1 + float64(i)/7) // from a millionth of a dollar to thousands
		ev = append(ev, Event{Key: fmt.Sprintf("claude:s%03d", i), USD: usd})
	}
	// no spend recorded for any session: every session is capped to 0 and its whole sum is taken off
	keys := make([]string, 0, len(ev))
	sum := map[string]float64{}
	for _, e := range ev {
		if _, ok := sum[e.Key]; !ok {
			keys = append(keys, e.Key)
		}
		sum[e.Key] += e.USD
	}
	sort.Strings(keys)
	want := 0.0
	for _, k := range keys {
		want += sum[k]
	}
	for i := 0; i < 30; i++ {
		_, off := capToSpend(append([]Event(nil), ev...), nil) // it scales the events it is given
		if off != want {
			t.Fatalf("run %d: %.20g, want %.20g", i+1, off, want)
		}
	}
}

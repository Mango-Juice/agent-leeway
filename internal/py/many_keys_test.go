package py

import (
	"fmt"
	"strings"
	"testing"
)

// An object with many keys parses to the same keys, order and values as one key at a time with Set: a repeated
// key keeps its first position and takes the last value, before and after the parser starts its index.
func TestManyKeysSameAsSet(t *testing.T) {
	t.Parallel()
	var parts []string
	want := &Object{}
	add := func(k string, n int) {
		parts = append(parts, fmt.Sprintf("%q: %d", k, n))
		want.Set(k, Value{K: Int, I: int64(n)})
	}
	for i := 0; i < 3000; i++ {
		add(fmt.Sprintf("k%d", i), i)
		if i == 5 || i == 2000 {
			add("k3", -i) // repeated before the index starts (key 3, at 5) and after it (at 2000)
		}
	}
	add("k15", 15000) // the last key before the index, repeated at the end
	add("k2999", -1)
	for _, own := range []bool{false, true} {
		src := "{" + strings.Join(parts, ", ") + "}"
		got, err := Loads(src)
		if own {
			got, err = LoadsOwned(src)
		}
		if err != nil {
			t.Fatal(err)
		}
		if Dumps(got) != Dumps(Value{K: Obj, O: want}) {
			t.Fatalf("owned %v: not the same object", own)
		}
	}
}

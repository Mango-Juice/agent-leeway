package py

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

func TestLoadsPython(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "{", `{"a":`, "[1,]", `{"a":1,}`, "\xef\xbb\xbf{}", `"a` + "\x01" + `"`, `"x`, "01", "1.", "tru", `{"a" 1}`} {
		_, err := Loads(s)
		if _, owned := LoadsOwned(s); err == nil || owned == nil {
			t.Errorf("Loads(%q) should fail like json.loads", s)
		}
	}
	for in, want := range map[string]string{" [1, 2.5, -0, 1e2] \n": "[1, 2.5, 0, 100.0]", `{"a":1,"a":2,"b":3}`: "{'a': 2, 'b': 3}",
		`NaN`: "nan", `"😀"`: "'😀'", `[true,false,null]`: "[True, False, None]"} {
		v, err := Loads(in)
		if err != nil {
			t.Fatalf("Loads(%q): %v", in, err)
		}
		if got := Repr(v); got != want {
			t.Errorf("repr(json.loads(%q)) = %s, Python %s", in, got, want)
		}
	}
	// a lone surrogate survives a round trip and counts as one code point
	v, _ := Loads(`"a\udc80b"`)
	if Len(v.S) != 3 || Dumps(v) != `"a\udc80b"` {
		t.Errorf("lone surrogate: len %d dumps %s", Len(v.S), Dumps(v))
	}
}

// LoadsOwned gives the same value as Loads, and its strings are copies: none points into the parsed text.
func TestLoadsOwned(t *testing.T) {
	t.Parallel()
	s := `{"a":"plain","b":"esc\"aped","c":[1,2.5,"x",{"d":null,"e":true}],"big":123456789012345678901234567890,"ü":"ü"}`
	a, errA := Loads(s)
	b, errB := LoadsOwned(s)
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("differ: %v %v", errA, errB)
	}
	lo := uintptr(unsafe.Pointer(unsafe.StringData(s)))
	hi := lo + uintptr(len(s))
	var walk func(v Value)
	walk = func(v Value) {
		check := func(x string) {
			if len(x) > 0 {
				if p := uintptr(unsafe.Pointer(unsafe.StringData(x))); p >= lo && p < hi {
					t.Errorf("%q shares memory with the input", x)
				}
			}
		}
		check(v.S)
		for _, x := range v.A {
			walk(x)
		}
		if v.O != nil {
			for i, k := range v.O.Keys {
				check(k)
				walk(v.O.Vals[i])
			}
		}
	}
	walk(b)
}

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
	for i := range 3000 {
		add(fmt.Sprintf("k%d", i), i)
		if i == 5 || i == 2000 {
			add("k3", -i) // repeated before the index starts (key 3, at 5) and after it (at 2000)
		}
	}
	add("k15", 15000) // the last key before the index, repeated at the end
	add("k2999", -1)
	for name, loads := range map[string]func(string) (Value, error){"Loads": Loads, "LoadsOwned": LoadsOwned} {
		if got, err := loads("{" + strings.Join(parts, ", ") + "}"); err != nil || Dumps(got) != Dumps(Value{K: Obj, O: want}) {
			t.Errorf("%s: %v, or not the same object", name, err)
		}
	}
}

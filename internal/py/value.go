package py

import (
	"slices"
	"strconv"
)

// Kind of a JSON value, following Python's json module types (int and float are distinct).
type Kind uint8

const (
	Null Kind = iota
	Bool
	Int
	Float
	Str
	Arr
	Obj
)

// Value is a decoded JSON value. Objects keep key order (Python dicts do); a repeated key keeps its first
// position and takes the last value, as json.loads does.
type Value struct {
	K   Kind
	B   bool
	I   int64  // Int that fits in int64
	Big string // Int that does not fit (decimal digits)
	F   float64
	S   string
	A   []Value
	O   *Object
}

// Object is an ordered JSON object.
type Object struct {
	Keys []string
	Vals []Value
	at   map[string]int // the keys' places, kept by Set past manyKeys
}

// manyKeys is where Set starts to index an object's keys: an object with thousands of them (an odd log line) would
// otherwise take time in the square of their number.
const manyKeys = 16

func (o *Object) index(key string) int {
	if o.at == nil {
		return slices.Index(o.Keys, key)
	}
	if i, ok := o.at[key]; ok {
		return i
	}
	return -1
}

// Get returns the value for key (Null and false when absent).
func (o *Object) Get(key string) (Value, bool) {
	if i := o.index(key); i >= 0 {
		return o.Vals[i], true
	}
	return Value{}, false
}

// Set adds or replaces a key (keeping its first position).
func (o *Object) Set(key string, v Value) {
	if i := o.index(key); i >= 0 {
		o.Vals[i] = v
		return
	}
	o.Keys, o.Vals = append(o.Keys, key), append(o.Vals, v)
	switch n := len(o.Keys); {
	case o.at != nil:
		o.at[key] = n - 1
	case n > manyKeys:
		o.at = make(map[string]int, 2*n)
		for i, k := range o.Keys {
			o.at[k] = i
		}
	}
}

// Get returns v[key] when v is an object, else Null ("o.get(key)" on a dict).
func (v Value) Get(key string) Value {
	if v.K != Obj {
		return Value{}
	}
	x, _ := v.O.Get(key)
	return x
}

// Has reports whether v is an object holding key.
func (v Value) Has(key string) bool {
	if v.K != Obj {
		return false
	}
	_, ok := v.O.Get(key)
	return ok
}

// IsNull says whether v is JSON null.
func (v Value) IsNull() bool { return v.K == Null }

// Truthy is Python's bool(v).
func (v Value) Truthy() bool {
	switch v.K {
	case Null:
		return false
	case Bool:
		return v.B
	case Int:
		return v.I != 0 || v.Big != ""
	case Float:
		return v.F != 0
	case Str:
		return v.S != ""
	case Arr:
		return len(v.A) > 0
	case Obj:
		return v.O != nil && len(v.O.Keys) > 0
	}
	return false
}

// Or is Python's "a or b".
func (v Value) Or(b Value) Value {
	if v.Truthy() {
		return v
	}
	return b
}

// StrOr returns the string if v is a string, else def.
func (v Value) StrOr(def string) string {
	if v.K == Str {
		return v.S
	}
	return def
}

// Num returns v as a float64 for numeric kinds (bools count as 0/1 like Python).
func (v Value) Num() (float64, bool) {
	switch v.K {
	case Int:
		if v.Big != "" {
			f, _ := strconv.ParseFloat(v.Big, 64)
			return f, true
		}
		return float64(v.I), true
	case Float:
		return v.F, true
	case Bool:
		if v.B {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// NumEq0 reports whether v == 0 in Python (0, 0.0, False).
func (v Value) NumEq0() bool {
	f, ok := v.Num()
	return ok && f == 0 && v.Big == ""
}

// String builds a string Value.
func String(s string) Value { return Value{K: Str, S: s} }

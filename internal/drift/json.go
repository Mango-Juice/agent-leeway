package drift

import (
	"math"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// orNull is a text, null for none.
func orNull(s string) py.Value {
	if s == "" {
		return py.Value{}
	}
	return py.String(s)
}

// listOf are the items of an array, none for any other value.
func listOf(v py.Value) []py.Value {
	if v.K != py.Arr {
		return nil
	}
	return v.A
}

func eventsOf(out py.Value) []py.Value { return listOf(out.Get("events")) }

// withField is a shallow copy of an object with one field set.
func withField(v py.Value, k string, x any) py.Value {
	if v.K != py.Obj {
		return v
	}
	o := py.NewObject()
	o.O.Keys, o.O.Vals = append(o.O.Keys, v.O.Keys...), append(o.O.Vals, v.O.Vals...)
	py.SetAll(o, k, x)
	return o
}

func num(v py.Value) float64 { f, _ := v.Num(); return f }

// tokens is a token count, an integer when it is whole.
func tokens(x float64) py.Value {
	if x == math.Trunc(x) && math.Abs(x) < 1e15 {
		return py.ValueOf(int64(x))
	}
	return py.ValueOf(x)
}

// usageValue is a call's usage as stored.
func usageValue(u config.Usage) py.Value {
	return py.NewObject("input", tokens(u.Input), "cache_read", tokens(u.CacheRead), "cache_write", tokens(u.CacheWrite), "output", tokens(u.Output), "model", u.Model)
}

package py

// NewObject is a JSON object of alternating keys and values, in the order given.
func NewObject(kv ...any) Value {
	v := Value{K: Obj, O: &Object{}}
	SetAll(v, kv...)
	return v
}

// SetAll adds alternating keys and values to an object; a key it has keeps its place.
func SetAll(v Value, kv ...any) {
	for i := 0; i < len(kv); i += 2 {
		v.O.Set(kv[i].(string), ValueOf(kv[i+1]))
	}
}

// ValueOf is the JSON value of a Go one; a nil slice is [].
func ValueOf(x any) Value {
	switch x := x.(type) {
	case Value:
		return x
	case string:
		return String(x)
	case bool:
		return Value{K: Bool, B: x}
	case int:
		return Value{K: Int, I: int64(x)}
	case int64:
		return Value{K: Int, I: x}
	case float64:
		return Value{K: Float, F: x}
	case []Value:
		if x == nil {
			x = []Value{}
		}
		return Value{K: Arr, A: x}
	case []string:
		vs := make([]Value, len(x))
		for i, s := range x {
			vs[i] = String(s)
		}
		return Value{K: Arr, A: vs}
	}
	panic("py: no JSON value for this type")
}

// Fill fills a message template with alternating names and values.
func Fill(tmpl string, kv ...any) string { return Format(tmpl, Args(kv...)) }

// Args are alternating names and values as Format takes them.
func Args(kv ...any) map[string]any {
	m := make(map[string]any, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

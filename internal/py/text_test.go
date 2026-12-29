package py

import (
	"os"
	"testing"
)

// load reads what Python gave for each input.
func load(t *testing.T) Value {
	t.Helper()
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := Loads(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func goVal(v Value) any {
	switch v.K {
	case Int:
		return v.I
	case Float:
		return v.F
	case Str:
		return v.S
	}
	return v
}

func TestFormatVectors(t *testing.T) {
	t.Parallel()
	V := load(t)
	for _, c := range V.Get("fmt").A {
		got := FormatValue(goVal(c.A[0]), c.A[1].S)
		if got != c.A[2].S {
			t.Errorf("format(%s, %q) = %q, Python %q", Repr(c.A[0]), c.A[1].S, got, c.A[2].S)
		}
	}
	for _, c := range V.Get("str").A {
		if got := FormatValue(c.A[0].S, c.A[1].S); got != c.A[2].S {
			t.Errorf("format(%q, %q) = %q, Python %q", c.A[0].S, c.A[1].S, got, c.A[2].S)
		}
	}
	for _, c := range V.Get("round").A {
		n, _ := c.A[1].Num()
		want, _ := c.A[2].Num()
		f, _ := c.A[0].Num()
		if got := Round(f, int(n)); got != want {
			t.Errorf("round(%v, %v) = %v, Python %v", f, n, got, want)
		}
	}
}

func TestDumpsReprVectors(t *testing.T) {
	t.Parallel()
	V := load(t)
	for _, c := range V.Get("dumps").A {
		v := c.A[0]
		checks := []struct{ name, got, want string }{
			{"dumps", Dumps(v), c.A[1].S},
			{"dumps sort_keys", DumpsOpt(v, DumpOpts{EnsureASCII: true, SortKeys: true}), c.A[2].S},
			{"dumps ensure_ascii=False", DumpsOpt(v, DumpOpts{}), c.A[3].S},
			{"str", PyStr(v), c.A[4].S},
			{"repr", Repr(v), c.A[5].S},
		}
		for _, k := range checks {
			if k.got != k.want {
				t.Errorf("%s: got %q, Python %q", k.name, k.got, k.want)
			}
		}
	}
	for _, c := range V.Get("lens").A {
		if s, err := Loads(c.A[0].S); err != nil || int64(Len(s.S)) != c.A[1].I {
			t.Errorf("len(%s) = %d (%v), Python %d", c.A[0].S, Len(s.S), err, c.A[1].I)
		}
	}
}

func TestDecodeBytesLikePython(t *testing.T) {
	t.Parallel()
	// b'\xe3\x81 x \xff \xed\xa0\x80'.decode('utf-8', 'replace') == '� x � ���'
	const want = "� x � ���"
	if got := DecodeBytes([]byte("\xe3\x81 x \xff \xed\xa0\x80")); got != want {
		t.Errorf("DecodeBytes = %q, want %q", got, want)
	}
}

func TestTextHelpers(t *testing.T) {
	t.Parallel()
	if Strip("　 a b\x1c\n") != "a b" || Len("가나") != 2 || Head("가나다", 2) != "가나" || Tail("가나다", 1) != "다" {
		t.Error("strip/len/head/tail")
	}
	if got := Fields(" a b\tc "); len(got) != 3 {
		t.Errorf("Fields = %q", got)
	}
	if v, ok := ParseInt("-١٢"); v != -12 || !ok { // Arabic-Indic digits, as int() reads them
		t.Errorf("ParseInt = %d", v)
	}
}

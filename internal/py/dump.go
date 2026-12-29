package py

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// DumpOpts mirrors the json.dumps arguments the outputs need.
type DumpOpts struct {
	EnsureASCII bool // default True in Python
	SortKeys    bool
	Indent      int  // 0 = no indent (single line)
	repr        bool // Python's repr() instead of JSON
}

// Dumps is json.dumps(v) with Python's defaults (ensure_ascii=True, separators (', ', ': ')).
func Dumps(v Value) string { return DumpsOpt(v, DumpOpts{EnsureASCII: true}) }

// DumpsOpt is json.dumps with options.
func DumpsOpt(v Value, o DumpOpts) string { return string(o.dump(nil, v, 0)) }

// PyStr is Python's str(v) for a decoded JSON value.
func PyStr(v Value) string {
	if v.K == Str {
		return v.S
	}
	return Repr(v)
}

// Repr is Python's repr(v) for a decoded JSON value (None, True, 1.5, 'text', [..], {..}).
func Repr(v Value) string { return DumpsOpt(v, DumpOpts{repr: true}) }

func (o DumpOpts) word(b []byte, json, python string) []byte {
	if o.repr {
		return append(b, python...)
	}
	return append(b, json...)
}

func (o DumpOpts) quote(b []byte, s string) []byte {
	if o.repr {
		return reprStr(b, s)
	}
	return quoteJSON(b, s, o.EnsureASCII)
}

func (o DumpOpts) dump(b []byte, v Value, level int) []byte {
	switch v.K {
	case Null:
		return o.word(b, "null", "None")
	case Bool:
		if v.B {
			return o.word(b, "true", "True")
		}
		return o.word(b, "false", "False")
	case Int:
		if v.Big != "" {
			return append(b, v.Big...)
		}
		return strconv.AppendInt(b, v.I, 10)
	case Float:
		return append(b, FloatRepr(v.F, !o.repr)...)
	case Str:
		return o.quote(b, v.S)
	case Arr:
		b = append(b, '[')
		for i, x := range v.A {
			b = o.dump(o.separate(b, i, level+1), x, level+1)
		}
		if len(v.A) > 0 {
			b = o.newline(b, level)
		}
		return append(b, ']')
	}
	order := make([]int, len(v.O.Keys))
	for i := range order {
		order[i] = i
	}
	if o.SortKeys {
		slices.SortFunc(order, func(i, j int) int { return strings.Compare(v.O.Keys[i], v.O.Keys[j]) })
	}
	b = append(b, '{')
	for n, i := range order {
		b = o.quote(o.separate(b, n, level+1), v.O.Keys[i])
		b = o.dump(append(b, ": "...), v.O.Vals[i], level+1)
	}
	if len(order) > 0 {
		b = o.newline(b, level)
	}
	return append(b, '}')
}

// separate writes what stands before the i-th item of a list or object.
func (o DumpOpts) separate(b []byte, i, level int) []byte {
	if i > 0 {
		b = append(b, ',')
		if o.Indent == 0 {
			b = append(b, ' ')
		}
	}
	return o.newline(b, level)
}

func (o DumpOpts) newline(b []byte, level int) []byte {
	if o.Indent == 0 {
		return b
	}
	return append(append(b, '\n'), strings.Repeat(" ", level*o.Indent)...)
}

const hexDigits = "0123456789abcdef"

// quoteJSON appends s as a JSON string literal the way Python's json encoder writes it.
func quoteJSON(b []byte, s string, ensureASCII bool) []byte {
	b = append(b, '"')
	for i := 0; i < len(s); {
		if c := s[i]; c >= 0x20 && c < 0x7f && c != '"' && c != '\\' { // most of any text
			b = append(b, c)
			i++
			continue
		}
		r, sz := DecodeRune(s[i:])
		switch k := strings.IndexByte("\"\\\n\r\t\b\f", s[i]); {
		case k >= 0:
			b = append(b, '\\', `"\nrtbf`[k])
		case r < 0x20 || utf16.IsSurrogate(r) || ensureASCII && r >= 0x7f:
			b = appendU(b, r)
		default:
			b = append(b, s[i:i+sz]...)
		}
		i += sz
	}
	return append(b, '"')
}

// appendU appends the \uXXXX escape of a code point, a surrogate pair above U+FFFF.
func appendU(b []byte, r rune) []byte {
	if r >= 0x10000 {
		high, low := utf16.EncodeRune(r)
		return appendU(appendU(b, high), low)
	}
	return append(b, '\\', 'u', hexDigits[r>>12&0xF], hexDigits[r>>8&0xF], hexDigits[r>>4&0xF], hexDigits[r&0xF])
}

// FloatRepr is Python's repr(float). json=true gives json.dumps spelling of non-finite values
// (NaN, Infinity, -Infinity); otherwise Python's repr (nan, inf, -inf).
func FloatRepr(f float64, json bool) string {
	a := math.Abs(f)
	switch {
	case math.IsNaN(f) && json:
		return "NaN"
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 0):
		s := "inf"
		if json {
			s = "Infinity"
		}
		if f < 0 {
			s = "-" + s
		}
		return s
	case a != 0 && a < 1e-4 || a >= 1e16:
		return strconv.FormatFloat(f, 'e', -1, 64)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// reprStr appends Python's repr(str).
func reprStr(b []byte, s string) []byte {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	b = append(b, q)
	for i := 0; i < len(s); {
		r, sz := DecodeRune(s[i:])
		switch {
		case r == rune(q) || r == '\\':
			b = append(b, '\\', byte(r))
		case r == '\n':
			b = append(b, `\n`...)
		case r == '\r':
			b = append(b, `\r`...)
		case r == '\t':
			b = append(b, `\t`...)
		case unicode.IsPrint(r): // approximates str.isprintable(); false for a surrogate
			b = append(b, s[i:i+sz]...)
		case r < 0x100:
			b = fmt.Appendf(b, `\x%02x`, r)
		case r < 0x10000:
			b = fmt.Appendf(b, `\u%04x`, r)
		default:
			b = fmt.Appendf(b, `\U%08x`, r)
		}
		i += sz
	}
	return append(b, q)
}

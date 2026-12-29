package py

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

var errSyntax = errors.New("json: syntax error")

// MaxDepth approximates Python's recursion limit for nested containers.
const MaxDepth = 900

// Loads parses one JSON document the way Python's json.loads(str) does (strict: control characters inside
// strings are errors; NaN, Infinity and -Infinity are accepted; surrounding whitespace is allowed).
func Loads(s string) (Value, error) { return (&parser{s: s}).document() }

// LoadsOwned is Loads whose strings do not share memory with s: a value kept from a large document (an id, a
// path) does not keep the whole document alive.
func LoadsOwned(s string) (Value, error) { return (&parser{s: s, own: true}).document() }

type parser struct {
	s   string
	i   int
	own bool // strings are copies, not slices of s (see LoadsOwned)
}

func (p *parser) document() (Value, error) {
	v, err := p.value(0)
	if err != nil {
		return Value{}, err
	}
	p.ws()
	if p.i != len(p.s) {
		return Value{}, errSyntax
	}
	return v, nil
}

// peek is the next byte, 0 at the end.
func (p *parser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *parser) ws() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

// value reads the next value, and the whitespace before it.
func (p *parser) value(depth int) (Value, error) {
	p.ws()
	if depth > MaxDepth {
		return Value{}, errSyntax
	}
	switch c := p.peek(); {
	case c == '{':
		return p.items(Value{K: Obj, O: &Object{}}, '}', depth)
	case c == '[':
		return p.items(Value{K: Arr, A: []Value{}}, ']', depth)
	case c == '"':
		s, err := p.str()
		return Value{K: Str, S: s}, err
	case c == 't':
		return p.lit("true", Value{K: Bool, B: true})
	case c == 'f':
		return p.lit("false", Value{K: Bool})
	case c == 'n':
		return p.lit("null", Value{})
	case c == 'N':
		return p.lit("NaN", Value{K: Float, F: math.NaN()})
	case c == 'I':
		return p.lit("Infinity", Value{K: Float, F: math.Inf(1)})
	case c == '-' && strings.HasPrefix(p.s[p.i:], "-Infinity"):
		return p.lit("-Infinity", Value{K: Float, F: math.Inf(-1)})
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return Value{}, errSyntax
}

// items reads the members of an object or array into v, up to its closing bracket.
func (p *parser) items(v Value, end byte, depth int) (Value, error) {
	p.i++
	p.ws()
	if p.peek() == end {
		p.i++
		return v, nil
	}
	for {
		key := ""
		if v.K == Obj {
			p.ws()
			if p.peek() != '"' {
				return Value{}, errSyntax
			}
			k, err := p.str()
			if err != nil {
				return Value{}, err
			}
			p.ws()
			if p.peek() != ':' {
				return Value{}, errSyntax
			}
			p.i++
			key = k
		}
		x, err := p.value(depth + 1)
		if err != nil {
			return Value{}, err
		}
		if v.K == Obj {
			v.O.Set(key, x)
		} else {
			v.A = append(v.A, x)
		}
		p.ws()
		c := p.peek()
		if c != ',' && c != end {
			return Value{}, errSyntax
		}
		p.i++
		if c == end {
			return v, nil
		}
	}
}

func (p *parser) lit(word string, v Value) (Value, error) {
	if strings.HasPrefix(p.s[p.i:], word) {
		p.i += len(word)
		return v, nil
	}
	return Value{}, errSyntax
}

// digits skips a run of digits and says whether there was any.
func (p *parser) digits() bool {
	st := p.i
	for c := p.peek(); c >= '0' && c <= '9'; c = p.peek() {
		p.i++
	}
	return p.i > st
}

func (p *parser) number() (Value, error) {
	st := p.i
	if p.peek() == '-' {
		p.i++
	}
	if p.peek() == '0' {
		p.i++
	} else if !p.digits() {
		return Value{}, errSyntax
	}
	end := p.i
	isFloat := false
	if p.peek() == '.' {
		p.i++
		if p.digits() {
			end, isFloat = p.i, true
		}
	}
	p.i = end
	if c := p.peek(); c == 'e' || c == 'E' {
		p.i++
		if c := p.peek(); c == '+' || c == '-' {
			p.i++
		}
		if p.digits() {
			end, isFloat = p.i, true
		}
	}
	p.i = end
	lit := p.s[st:end]
	if isFloat {
		f, _ := strconv.ParseFloat(lit, 64) // out of range: infinity, as in Python
		return Value{K: Float, F: f}, nil
	}
	n, err := strconv.ParseInt(lit, 10, 64)
	if err != nil {
		return Value{K: Int, Big: strings.Clone(lit)}, nil
	}
	return Value{K: Int, I: n}, nil
}

func (p *parser) hex4(at int) (rune, bool) {
	if at+4 > len(p.s) {
		return 0, false
	}
	r, err := strconv.ParseUint(p.s[at:at+4], 16, 16)
	return rune(r), err == nil
}

func (p *parser) str() (string, error) {
	p.i++ // opening quote
	start := p.i
	var before []byte // the text up to start, once there was an escape
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == '"':
			s := p.s[start:p.i]
			p.i++
			if before != nil {
				return string(append(before, s...)), nil
			}
			if p.own {
				s = strings.Clone(s)
			}
			return s, nil
		case c == '\\':
			before = append(before, p.s[start:p.i]...)
			r, ok := p.escape()
			if !ok {
				return "", errSyntax
			}
			before = appendRune(before, r)
			start = p.i
		case c < 0x20:
			return "", errSyntax
		default:
			p.i++
		}
	}
	return "", errSyntax
}

// escape reads one escape, or the two of a surrogate pair.
func (p *parser) escape() (rune, bool) {
	if p.i+1 >= len(p.s) {
		return 0, false
	}
	c := p.s[p.i+1]
	p.i += 2
	if c != 'u' {
		k := strings.IndexByte(`"\/bfnrt`, c)
		if k < 0 {
			return 0, false
		}
		return rune("\"\\/\b\f\n\r\t"[k]), true
	}
	r, ok := p.hex4(p.i)
	p.i += 4
	if utf16.IsSurrogate(r) && strings.HasPrefix(p.s[p.i:], `\u`) {
		low, _ := p.hex4(p.i + 2)
		if pair := utf16.DecodeRune(r, low); pair != unicode.ReplacementChar {
			p.i += 6
			return pair, true
		}
	}
	return r, ok
}

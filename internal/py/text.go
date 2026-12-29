// Package py reproduces the few Python string, number and JSON behaviors the report depends on, so the Go
// implementation gives the same numbers and text as the Python reference implementation (not in this
// repository).
//
// Strings are Go strings holding UTF-8. JSON "\ud800"-style escapes that are not part of a surrogate pair
// cannot be UTF-8; they are kept as 3-byte WTF-8 sequences (ED A0..BF xx) so that lengths, hashes and
// re-serialization match Python, where such a string holds a lone surrogate code point.
// All lengths and slices here count code points, as Python's len() does, never bytes.
package py

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	xunicode "golang.org/x/text/encoding/unicode"
)

// DecodeRune decodes one code point, accepting WTF-8 lone surrogates. Invalid bytes decode as
// (utf8.RuneError, 1); input from log files is sanitized with DecodeBytes first, so that does not occur.
func DecodeRune(s string) (rune, int) {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF && s[2] >= 0x80 && s[2] <= 0xBF {
		return rune(0xD000) | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}

// appendRune appends r as UTF-8, or as WTF-8 when r is a surrogate.
func appendRune(b []byte, r rune) []byte {
	if utf16.IsSurrogate(r) {
		return append(b, 0xED, byte(0x80|(r>>6)&0x3F), byte(0x80|r&0x3F))
	}
	return utf8.AppendRune(b, r)
}

// startsRune says a byte begins a code point, in UTF-8 and WTF-8 alike.
func startsRune(c byte) bool { return c&0xC0 != 0x80 }

// Len is Python's len(str): the number of code points.
func Len(s string) int {
	n := 0
	for i := range len(s) {
		if startsRune(s[i]) {
			n++
		}
	}
	return n
}

// Head is s[:n] in Python (code points), n >= 0.
func Head(s string, n int) string {
	for i := range len(s) {
		if startsRune(s[i]) {
			if n == 0 {
				return s[:i]
			}
			n--
		}
	}
	return s
}

// Tail is s[-n:] in Python (code points), n > 0.
func Tail(s string, n int) string {
	i := len(s)
	for i > 0 && n > 0 {
		i--
		if startsRune(s[i]) {
			n--
		}
	}
	return s[i:]
}

// isSpace is Python's str.isspace() for one code point (also what re's \s matches).
func isSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1C && r <= 0x1F)
}

// Strip is Python's str.strip() with no argument.
func Strip(s string) string { return strings.TrimFunc(s, isSpace) }

// LStrip is Python's str.lstrip() with no argument.
func LStrip(s string) string { return strings.TrimLeftFunc(s, isSpace) }

// Fields is Python's str.split() with no argument.
func Fields(s string) []string { return strings.FieldsFunc(s, isSpace) }

// CollapseSpace is s stripped, with one space for each run of whitespace in it.
func CollapseSpace(s string) string { return strings.Join(Fields(s), " ") }

// ParseInt is Python's int() for a string of an optional sign and Unicode decimal digits; ok is false when the value
// does not fit.
func ParseInt(s string) (v int64, ok bool) {
	ascii := strings.Map(func(r rune) rune {
		if r == '-' {
			return r
		}
		return '0' + digitValue(r)
	}, s)
	v, err := strconv.ParseInt(ascii, 10, 64)
	return v, err == nil
}

// digitValue is the value of a Unicode decimal digit: each script's ten stand together, in order.
func digitValue(r rune) rune {
	k := rune(0)
	for unicode.Is(unicode.Nd, r-k-1) {
		k++
	}
	return k % 10
}

// DecodeBytes decodes UTF-8 as Python's bytes.decode('utf-8', 'replace') does: each maximal invalid
// subsequence becomes one U+FFFD.
func DecodeBytes(b []byte) string {
	if !utf8.Valid(b) {
		b, _ = xunicode.UTF8.NewDecoder().Bytes(b)
	}
	return string(b)
}

// ReplaceSurrogates turns WTF-8 lone surrogates into replacement text, for output to terminals and files
// (Python would fail or escape there; we print U+FFFD) or "?" for hashing (Python's encode('utf-8', 'replace')).
func ReplaceSurrogates(s, with string) string {
	if strings.IndexByte(s, 0xED) < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, sz := DecodeRune(s[i:])
		if utf16.IsSurrogate(r) {
			b.WriteString(with)
		} else {
			b.WriteString(s[i : i+sz])
		}
		i += sz
	}
	return b.String()
}

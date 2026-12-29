package py

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var fieldRE = regexp.MustCompile(`\{\{|\}\}|\{[^}]*\}`)

// Format is Python's str.format(**args) for the message templates: "{name}", "{name:spec}" (see FormatValue), and
// the escapes "{{" and "}}".
func Format(tmpl string, args map[string]any) string {
	return fieldRE.ReplaceAllStringFunc(tmpl, func(field string) string {
		if field == "{{" || field == "}}" {
			return field[:1]
		}
		name, spec, _ := strings.Cut(field[1:len(field)-1], ":")
		v, ok := args[name]
		if !ok {
			panic("format: missing argument " + name + " for " + tmpl)
		}
		return FormatValue(v, spec)
	})
}

// specRE is the part of the format-spec language the templates use: [>][+][width][,][.precision][d|f|%].
var specRE = regexp.MustCompile(`^(>?)(\+?)(\d*)(,?)(?:\.(\d+))?([df%]?)$`)

// FormatValue is format(v, spec) for an int, int64, float64, string or Value.
func FormatValue(v any, spec string) string {
	m := specRE.FindStringSubmatch(spec)
	if m == nil {
		panic("format: unsupported spec " + spec)
	}
	var s string
	right := m[1] != ""
	switch x := v.(type) {
	case Value:
		switch {
		case x.K == Int && x.Big == "":
			return FormatValue(x.I, spec)
		case x.K == Float:
			return FormatValue(x.F, spec)
		case x.K == Str:
			return FormatValue(x.S, spec)
		}
		s = PyStr(x)
	case string:
		s = x
		if m[5] != "" {
			n, _ := strconv.Atoi(m[5])
			s = Head(s, n)
		}
	case int:
		return FormatValue(int64(x), spec)
	case int64:
		if m[6] == "f" || m[6] == "%" {
			return FormatValue(float64(x), spec)
		}
		s, right = signGroup(strconv.FormatInt(x, 10), m[2], m[4]), true
	case float64:
		s, right = signGroup(fixed(x, m[5], m[6]), m[2], m[4]), true
	default:
		panic("format: unsupported value for " + spec)
	}
	width, _ := strconv.Atoi(m[3])
	fill := strings.Repeat(" ", max(width-Len(s), 0))
	if right {
		return fill + s
	}
	return s + fill
}

func fixed(x float64, prec, typ string) string {
	percent := ""
	if typ == "%" {
		x, percent = x*100, "%"
	}
	if typ == "" || math.IsNaN(x) || math.IsInf(x, 0) {
		return FloatRepr(x, false) + percent
	}
	n, err := strconv.Atoi(prec)
	if err != nil {
		n = 6
	}
	return strconv.FormatFloat(x, 'f', n, 64) + percent
}

// signGroup adds a "+" (when plus is set) and thousands separators (when sep is set) to a number's text.
func signGroup(num, plus, sep string) string {
	sign, digits := plus, num
	if num[0] == '-' {
		sign, digits = "-", num[1:]
	}
	whole := strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' })
	if whole < 0 {
		whole = len(digits)
	}
	for i := whole - 3; i > 0 && sep != ""; i -= 3 {
		digits = digits[:i] + sep + digits[i:]
	}
	return sign + digits
}

// Round is Python's round(x, n) for floats (correctly rounded, ties to even on the exact binary value).
func Round(x float64, n int) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return f
}

// RoundNumpy is numpy.round(x, n) (what pandas DataFrame.round uses): rint(x * 10**n) / 10**n,
// which can differ from Python's round() in the last digit.
func RoundNumpy(x float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.RoundToEven(x*p) / p
}

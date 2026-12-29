package agysetup

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind is what Judge makes of a file in rules/.
type Kind int

// Verdict kinds.
const (
	Unknown Kind = iota // not judged: anything but the two shapes below
	Loaded              // the simplest frontmatter, with a trigger agy knows
	Dropped             // agy drops it: (a) or (b) below
)

// triggers are the values agy accepts, exactly (Antigravity docs: Rules, "Required: always_on | model_decision |
// glob | manual").
var triggers = map[string]bool{"always_on": true, "model_decision": true, "glob": true, "manual": true}

// Verdict is one rules/ file's frontmatter.
type Verdict struct {
	Kind    Kind
	Trigger string // Loaded: the trigger
	BodyAt  int    // Loaded: where the body starts, after the closing "---" line
}

// Judge says Dropped in two cases only, and Loaded in one; everything else is Unknown. Dropped:
//
//	(a) No frontmatter: the first line with text starts with a letter, a digit or "#" (a title or prose), in a
//	    file with no byte order mark. The docs' own case: a rule that "omits frontmatter".
//	(b) The simplest frontmatter, and no trigger or a trigger agy does not know: the file's first line is exactly
//	    "---", a later line is exactly "---", and every line between is one "key: value" pair, with no blank line,
//	    comment, quote, continuation or repeated key; the key of ASCII letters, "_" and "-", the value a word or
//	    plain sentence without # : [ { | > & * ! % @ ` ' " \ or a tab, not starting with - ? ] } ,. Either no key is
//	    "trigger", or its value is not always_on, model_decision, glob or manual (the docs' "unrecognized trigger
//	    value"). The narrowest reading of the docs: a YAML reader reads such a block one way only.
//
// The same simplest frontmatter with a known trigger is Loaded.
func Judge(b []byte) Verdict {
	if !utf8.Valid(b) { // a byte order mark needs no check: U+FEFF is neither "---" nor a letter, digit or "#"
		return Verdict{}
	}
	s := string(b)
	if s == "---" || strings.HasPrefix(s, "---\n") {
		return simplest(s)
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(s)) // of the first line with text
	if r == '#' || unicode.IsLetter(r) || r < utf8.RuneSelf && unicode.IsDigit(r) {
		return Verdict{Kind: Dropped} // (a)
	}
	return Verdict{}
}

// simplest is (b): s starts with "---\n".
func simplest(s string) Verdict {
	seen := map[string]bool{}
	trigger := "" // no trigger key: "", not a value agy knows
	at := len("---\n")
	for l := range strings.Lines(s[min(at, len(s)):]) {
		at += len(l)
		l = strings.TrimSuffix(l, "\n")
		if l == "---" {
			if !triggers[trigger] {
				return Verdict{Kind: Dropped}
			}
			return Verdict{Kind: Loaded, Trigger: trigger, BodyAt: at}
		}
		k, v, ok := pair(l)
		if !ok || seen[k] {
			return Verdict{}
		}
		seen[k] = true
		if k == "trigger" {
			trigger = v
		}
	}
	return Verdict{} // not closed
}

// pair is one "key: value" line of the simplest shape, the value with its trailing spaces taken off.
func pair(l string) (k, v string, ok bool) {
	k, v, _ = strings.Cut(l, ": ")
	if k == "" || k[0] == '-' {
		return "", "", false
	}
	for _, r := range k {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-') {
			return "", "", false
		}
	}
	v = strings.Trim(v, " ")
	if v == "" || strings.ContainsAny(v, "#:[{|>&*!%@`'\"\\\t\r") || strings.ContainsAny(v[:1], "-?]},") {
		return "", "", false
	}
	for _, r := range v {
		if !unicode.IsPrint(r) {
			return "", "", false
		}
	}
	return k, v, true
}

package agysetup

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func fm(lines ...string) string { return "---\n" + strings.Join(lines, "\n") + "\n---\nbody\n" }

// formats are files in rules/ and what the report makes of each.
var formats = []struct {
	name, text string
	want       Kind
}{
	// said: agy drops it
	{"(a) a title, no frontmatter", "# Rule\nUse zod.\n", Dropped},
	{"(a) prose, no frontmatter", "Use zod for validation.\n", Dropped},
	{"(a) Korean prose, no frontmatter", "검증에는 zod를 쓴다.\n", Dropped},
	{"(a) blank lines, then a title", "\n\n# Rule\n", Dropped},
	{"(a) a list number", "1. Use zod.\n", Dropped},
	{"(b) no trigger key", fm("description: d"), Dropped},
	{"(b) trigger in capitals is another key", fm("Trigger: always_on"), Dropped},
	{"(b) camelCase alwaysOn", fm("trigger: alwaysOn"), Dropped},
	{"(b) camelCase modelDecision", fm("trigger: modelDecision", "description: d"), Dropped},
	{"(b) Always_On", fm("trigger: Always_On"), Dropped},
	{"(b) always-on", fm("trigger: always-on"), Dropped},
	{"(b) a sentence", fm("trigger: always on"), Dropped},
	{"(b) no body", "---\ntrigger: alwaysOn\n---", Dropped},
	// not said
	{"always_on", fm("trigger: always_on"), Loaded},
	{"model_decision", fm("trigger: model_decision", "description: Use when writing SQL migrations"), Loaded},
	{"glob", fm("trigger: glob", "globs: src/x.go"), Loaded},
	{"manual", fm("trigger: manual"), Loaded},
	{"trailing spaces after the value", fm("trigger: always_on  "), Loaded},
	// any shape not fully understood: not judged
	{"BOM", "\ufeff" + fm("trigger: always_on"), Unknown},
	{"BOM, no frontmatter", "\ufeff# Rule\n", Unknown},
	{"CRLF", "---\r\ntrigger: always_on\r\n---\r\nbody\r\n", Unknown},
	{"CRLF, bad trigger", "---\r\ntrigger: alwaysOn\r\n---\r\nbody\r\n", Unknown},
	{"blank lines before ---", "\n\n" + fm("trigger: alwaysOn"), Unknown},
	{"spaces before ---", "  ---\ntrigger: alwaysOn\n---\n", Unknown},
	{"--- with a trailing tab", "---\t\ntrigger: alwaysOn\n---\n", Unknown},
	{"closing --- with a tab", "---\ntrigger: alwaysOn\n---\t\nbody\n", Unknown},
	{"closing ...", "---\ntrigger: alwaysOn\n...\nbody\n", Unknown},
	{"not closed", "---\ntrigger: alwaysOn\nbody\n", Unknown},
	{"only ---", "---\n", Unknown},
	{"blank line in the frontmatter", fm("trigger: alwaysOn", "", "description: d"), Unknown},
	{"comment line", fm("# c", "trigger: alwaysOn"), Unknown},
	{"comment after the value", fm("trigger: always # on"), Unknown},
	{"empty trigger", fm("trigger:", "description: d"), Unknown},
	{"empty trigger, blank line, indented value", "---\ntrigger:\n\n  always_on\n---\nb\n", Unknown},
	{"empty trigger, comment line, indented value", "---\ntrigger:\n# c\n  always_on\n---\nb\n", Unknown},
	{"value on an indented line", fm("trigger: always", "  _on"), Unknown},
	{"no space after the colon", fm("trigger:alwaysOn"), Unknown},
	{"tab after the colon", fm("trigger:\talwaysOn"), Unknown},
	{"space before the colon", fm("trigger : alwaysOn"), Unknown},
	{"quoted key", fm(`"trigger": always_on`), Unknown},
	{"escaped key", fm(`"\x74rigger": manual`), Unknown},
	{"double quoted value", fm(`trigger: "alwaysOn"`), Unknown},
	{"single quoted value", fm(`trigger: 'alwaysOn'`), Unknown},
	{"empty quotes", fm(`trigger: ""`), Unknown},
	{"quote inside", fm(`trigger: always"_on`), Unknown},
	{"list", fm("trigger: [always_on]"), Unknown},
	{"map", fm("trigger: {a: b}"), Unknown},
	{"block", fm("trigger: |", "  always_on"), Unknown},
	{"anchor", fm("trigger: &t always_on"), Unknown},
	{"alias", fm("trigger: *t"), Unknown},
	{"tag", fm("trigger: !!str always_on"), Unknown},
	{"twice", fm("trigger: always_on", "trigger: manual"), Unknown},
	{"other key twice", fm("trigger: alwaysOn", "description: a", "description: b"), Unknown},
	{"value starting with -", fm("trigger: alwaysOn", "description: - x"), Unknown},
	{"value starting with ]", fm("trigger: alwaysOn", "description: ]x"), Unknown},
	{"value starting with ?", fm("trigger: alwaysOn", "description: ? x"), Unknown},
	{"value starting with ,", fm("trigger: alwaysOn", "description: ,x"), Unknown},
	{"colon in a value", fm("trigger: alwaysOn", "description: a: b"), Unknown},
	{"unquoted star", fm("trigger: glob", "globs: *.go"), Unknown},
	{"merge key", fm("<<: x"), Unknown},
	{"key starting with -", fm("-x: y", "trigger: alwaysOn"), Unknown},
	{"key with a digit", fm("trigger2: x"), Unknown},
	{"non-breaking space", fm("trigger:\u00a0alwaysOn"), Unknown},
	{"zero-width space before the key", fm("\u200btrigger: alwaysOn"), Unknown},
	{"fullwidth colon", fm("trigger： alwaysOn"), Unknown},
	{"TOML", "+++\ntrigger = \"always_on\"\n+++\n", Unknown},
	{"four dashes", "----\ntrigger: alwaysOn\n----\n", Unknown},
	{"JSON", "{\"trigger\": \"always_on\"}\n", Unknown},
	{"HTML comment first", "<!-- c -->\n" + fm("trigger: always_on"), Unknown},
	{"YAML directive", "%YAML 1.2\n---\ntrigger: always_on\n---\n", Unknown},
	{"zero-width space first", "\u200b# Rule\n", Unknown},
	{"not UTF-8", "\xff# Rule\n", Unknown},
	{"blank only", "\n  \n", Unknown},
}

func TestJudge(t *testing.T) {
	t.Parallel()
	for _, c := range formats {
		if got := Judge([]byte(c.text)).Kind; got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// oracle is the two said cases written again apart from Judge, from the package comment's words: a property test
// checks that Judge never says Dropped (or Loaded) outside them.
var (
	simplestRe = regexp.MustCompile("^---\n((?:[A-Za-z_][A-Za-z_-]*: +[^\\s#:\\[\\]{}|>&*!%@`'\"\\\\,?-][^\n#:\\[{|>&*!%@`'\"\\\\\t\r]*\n)*)---(?:\n|$)")
	pairRe     = regexp.MustCompile(`^([A-Za-z_-]+): +(.*?) *$`)
)

func oracle(b []byte) (dropped, loaded bool) {
	s := string(b)
	if !utf8.ValidString(s) || strings.HasPrefix(s, "\ufeff") {
		return false, false
	}
	if m := simplestRe.FindStringSubmatch(s); m != nil {
		keys, trig := map[string]bool{}, ""
		for _, l := range strings.Split(strings.TrimSuffix(m[1], "\n"), "\n") {
			if l == "" {
				continue
			}
			if strings.ContainsFunc(l, func(r rune) bool { return !unicode.IsPrint(r) }) {
				return false, false
			}
			p := pairRe.FindStringSubmatch(l)
			if p == nil || keys[p[1]] {
				return false, false
			}
			keys[p[1]] = true
			if p[1] == "trigger" {
				trig = p[2]
			}
		}
		ok := trig == "always_on" || trig == "model_decision" || trig == "glob" || trig == "manual"
		return !ok, ok
	}
	if s == "---" || strings.HasPrefix(s, "---\n") {
		return false, false
	}
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			r, _ := utf8.DecodeRuneInString(t)
			return r == '#' || unicode.IsLetter(r) || r < utf8.RuneSelf && unicode.IsDigit(r), false
		}
	}
	return false, false
}

// Whatever the bytes, Judge says Dropped only in case (a) or (b), and Loaded only for the simplest shape with a known
// trigger. Random files are made from pieces that sit near the edges of those shapes (a fixed seed: the same files on
// every run).
func TestJudgeOnlyInTheSaidCases(t *testing.T) {
	t.Parallel()
	pieces := []string{"---", "\n", "\r", "\t", " ", "  ", "trigger", "Trigger", ": ", ":", "always_on", "alwaysOn", "glob",
		"manual", "model_decision", "description", "globs", "#", "\"", "'", "[", "]", "{", "-", "?", ",", "|", "&", "*", "\\",
		"\ufeff", "\u00a0", "\u200b", "a", "Use zod", "가", "1", "...", "+++", "%", "@[x](y.md)", "\xff", "<<"}
	rng := rand.New(rand.NewSource(1))
	for range 200000 {
		var b strings.Builder
		if rng.Intn(2) == 0 {
			b.WriteString("---\n")
		}
		for n := rng.Intn(14); n > 0; n-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		v := Judge([]byte(b.String()))
		if dropped, loaded := oracle([]byte(b.String())); v.Kind == Dropped && !dropped || v.Kind == Loaded && !loaded {
			t.Fatalf("judged %d outside the said cases: %q", v.Kind, b.String())
		}
	}
	for _, c := range formats {
		if d, l := oracle([]byte(c.text)); d != (c.want == Dropped) || l != (c.want == Loaded) {
			t.Errorf("the oracle disagrees on %q", c.name)
		}
	}
}

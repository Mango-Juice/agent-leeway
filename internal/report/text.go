package report

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"golang.org/x/text/width"
)

type Text struct {
	Lang string
	T    map[string]string
}

func NewText(lang string) Text {
	t, ok := messages.ReportText[lang]
	if !ok {
		lang, t = "en", messages.ReportText["en"]
	}
	return Text{lang, t}
}

// filter are the items that pass, in a new slice (nil when none does).
func filter[T any](xs []T, pass func(T) bool) []T {
	var out []T
	for _, x := range xs {
		if pass(x) {
			out = append(out, x)
		}
	}
	return out
}

func said(lines ...string) []string {
	return filter(lines, func(l string) bool { return l != "" })
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (x Text) Tr(key string, kv ...any) string {
	return Number(x.Lang, py.Fill(x.T[key], kv...))
}

var (
	oneNoun   = regexp.MustCompile(`\b1 ((?:Claude Code|Codex|Antigravity CLI) )?(session|time|thing|rule|problem|request|day|theme|screenshot|image|skill|line)s\b`)
	maybeMany = regexp.MustCompile(`\b(\d+) ((?:[A-Za-z]+ ){0,2})([a-z]+)\(s\)`)
	oneWere   = regexp.MustCompile(`\b1 (?:different )?(thing|rule)s?( you had said)? were\b`)
)

// Number fixes English nouns after a count: "1 sessions" and "1 session(s)" become "1 session", "3 session(s)" becomes
// "3 sessions".
func Number(lang, s string) string {
	if lang != "en" {
		return s
	}
	s = maybeMany.ReplaceAllStringFunc(s, func(m string) string {
		p := maybeMany.FindStringSubmatch(m)
		if p[1] == "1" {
			return p[1] + " " + p[2] + p[3]
		}
		return p[1] + " " + p[2] + p[3] + "s"
	})
	s = oneNoun.ReplaceAllString(s, "1 $1$2")
	return oneWere.ReplaceAllString(s, "1 $1$2 was")
}

func Money(v float64) string {
	neg := v < 0
	c := int64(math.Round(math.Abs(v) * 100))
	s := fmt.Sprintf("%d", c/100)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("$%s.%02d", b.String(), c%100)
	if neg {
		out = "-" + out
	}
	return out
}

// Pct has one decimal below 9.5%, none above.
func Pct(x float64) string {
	if x >= 0.095 {
		return fmt.Sprintf("%.0f%%", x*100)
	}
	return fmt.Sprintf("%.1f%%", x*100)
}

func fmt1(x float64) string { return fmt.Sprintf("%.1f", x) }

func Thousands(n int) string {
	s := Money(float64(n))
	return strings.TrimSuffix(strings.TrimPrefix(s, "$"), ".00")
}

// Size is the plain size line of a leak card.
func (x Text) Size(m *Model, f *Finding) string {
	if f.Count > 0 {
		return x.Tr("leak_size", "n", Thousands(f.Count), "usd", Money(f.USD), "total", Money(m.TotalUSD), "pct", Pct(f.Share))
	}
	return x.Tr("leak_size_auto", "usd", Money(f.USD), "total", Money(m.TotalUSD), "pct", Pct(f.Share))
}

func (x Text) Level(l string) string { return x.T["sure_"+l] }

func (x Text) Notes(f *Finding) []string {
	var out []string
	for _, n := range f.Notes {
		out = append(out, x.T[n])
	}
	return out
}

func (x Text) Tool(t string) string { return x.T["tool_"+t] }

func (x Text) Action(a ToolAdvice) string { return advice.Pick(a.A.Action, x.Lang) }

// How is the exact commands or settings shown after the sentence, joined.
func (x Text) How(a ToolAdvice, quote func(string) string) string {
	var parts []string
	for _, h := range a.A.How {
		parts = append(parts, quote(h))
	}
	return strings.Join(parts, ", ")
}

func plain(s string) string { return s }

// Do is the plain Do line: the sentence, then "→ <command>" when there is one.
func (x Text) Do(a ToolAdvice, quote func(string) string) string {
	s := x.Action(a)
	if h := x.How(a, quote); h != "" {
		s += " → " + h
	}
	return s
}

func (x Text) Basis(b string) string { return x.T["basis_"+b] }

// judge is the name of a judging model, with a note when it is not tested, or not with the rules it judged by.
func (x Text) judge(v JudgeVerdicts) string {
	j := drift.ModelName(v.Tier)
	switch {
	case v.Tool == "agy": // the model, not the agy CLI version: that one has its own warning in the plan
		if !drift.AgyValidated(v.Tier) {
			return j + x.T["not_validated_agy"]
		}
	case !drift.Checked(v.Tier):
		return j + x.T["not_validated"]
	}
	if len(v.NotWith) > 0 {
		j += x.Tr("not_validated_by", "v", strings.Join(v.NotWith, ", "))
	}
	return j
}

// JudgedBy is "Claude Code · judged by Claude Opus 5.6, Claude Opus 5.5": a tool with all its judges.
func (x Text) JudgedBy(vs []JudgeVerdicts) string {
	var js []string
	for _, v := range vs {
		js = append(js, x.judge(v))
	}
	return x.Tr("judged_by", "tool", x.Tool(vs[0].Tool), "judge", strings.Join(js, ", "))
}

// byTool splits the judges' results into one part per tool; Model.Verdicts has a tool's judges next to each other.
func byTool(vs []JudgeVerdicts) (out [][]JudgeVerdicts) {
	for i, v := range vs {
		if i == 0 || v.Tool != vs[i-1].Tool {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], v)
	}
	return out
}

// stale is the old-data warnings (price table, advice catalogue).
func (x Text) stale(m *Model) []string {
	var w []string
	if m.PricesStale {
		w = append(w, x.Tr("stale", "what", x.T["w_prices"], "d", m.PricesRead, "n", m.PricesDays))
	}
	if m.AdviceStale {
		w = append(w, x.Tr("stale", "what", x.T["w_advice"], "d", m.AdviceOldest, "n", m.AdviceDays))
	}
	return w
}

// Warnings go under the header facts and in the terminal summary: old data and a rubric that is not the bundled one.
func (x Text) Warnings(m *Model) []string {
	w := x.stale(m)
	if len(m.Custom) > 0 {
		w = append(w, x.Tr("w_custom", "v", strings.Join(m.Custom, ", "), "b", m.Validated))
	}
	if m.Rules.Copy != "" {
		w = append(w, x.Tr("w_old_rubric", "v", m.Rules.Copy))
	}
	if m.LeakR != nil && m.LeakR.Agy {
		w = append(w, x.T["w_agy"])
	}
	return w
}

// Rule is the plain label of a rule code (the code itself when it has none).
func (x Text) Rule(r string) string { return cmp.Or(x.T["rule_"+r], r) }

func (x Text) SizeWord(s string) string { return cmp.Or(x.T["size_"+s], s) }

// Width counts East Asian wide and full-width characters as 2 columns.
func Width(s string) int {
	n := 0
	for _, r := range s {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			n += 2
		default:
			n++
		}
	}
	return n
}

// Wrap breaks s at spaces so that no line is wider than w columns (a single long word stays whole); every line
// starts with indent.
func Wrap(s string, w int, indent string) []string {
	var out []string
	line := ""
	for _, word := range strings.Split(s, " ") {
		cand := word
		if line != "" {
			cand = line + " " + word // keeps runs of spaces (column alignment)
		}
		if line != "" && word != "" && Width(indent+cand) > w {
			out = append(out, indent+line)
			line = word
		} else {
			line = cand
		}
	}
	if line != "" {
		out = append(out, indent+line)
	}
	return out
}

package report

import (
	"sort"
	"strings"
	"unicode"
)

// mq neutralizes text for Markdown: one line, no raw HTML, no links or images (a remote image would make a
// viewer contact a third party), no code spans, no table breaks.
func mq(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer("<", "&lt;", ">", "&gt;", "![", "!\\[", "](", "]\\(", "`", "'", "|", "\\|").Replace(s)
}

// mdName is a file or project name as Markdown text in a heading or a paragraph: the signs Markdown reads (table
// bars, emphasis, strikethrough, links, code, entities) are escaped and a tag sign is an entity, so the name reads
// as it is. Control and direction marks are already marked (plainName).
func mdName(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "`", "\\`", "\\", "\\\\", "|", "\\|", "*", "\\*", "_", "\\_",
		"~", "\\~", "[", "\\[", "]", "\\]").Replace(s)
}

// plainName is a file or project name with each run of control characters or direction marks (a line break, a
// tab, a right-to-left override that would show a name reversed) shown as one U+FFFD, for every output: the name
// keeps its place for them, so it cannot read as another file's.
func plainName(s string) string {
	var b strings.Builder
	marked := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			if !marked {
				b.WriteRune('\uFFFD')
			}
			marked = true
			continue
		}
		marked = false
		b.WriteRune(r)
	}
	return b.String()
}

func code(s string) string { return "`" + strings.ReplaceAll(s, "`", "'") + "`" }

func link(title, url string) string {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		return "[" + mq(title) + "](" + url + ")"
	}
	return mq(title) + " (" + mq(url) + ")"
}

// sessionsWorstFirst orders sessions with events by verdict, then by number of events.
func sessionsWorstFirst(m *Model) []*Record {
	order := map[string]int{}
	for i, v := range Verdicts {
		order[v] = i
	}
	var rs []*Record
	for _, r := range m.Records {
		if r.Split() == SplitFound {
			rs = append(rs, r)
		}
	}
	sort.SliceStable(rs, func(a, b int) bool {
		oa, ok := order[rs[a].Verdict]
		if !ok {
			oa = 9
		}
		ob, ok := order[rs[b].Verdict]
		if !ok {
			ob = 9
		}
		if oa != ob {
			return oa < ob
		}
		return len(rs[a].Events) > len(rs[b].Events)
	})
	return rs
}

func countVerdict(m *Model, v string) int {
	n := 0
	for _, j := range m.Verdicts {
		n += j.Counts[v]
	}
	return n
}

func joinPre(xs []string, sep string) string {
	if len(xs) == 0 {
		return ""
	}
	return sep + strings.Join(xs, sep)
}

func pickLabel(m map[string]string, lang string) string {
	if s := m[lang]; s != "" {
		return s
	}
	return m["en"]
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

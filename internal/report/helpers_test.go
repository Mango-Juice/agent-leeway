package report

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The period of the test reports, when a test gives none.
var (
	windowStart = time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	windowEnd   = time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
)

// testRubric is the rubric version of the test records: judged with the input in use, as a check now writes it.
const testRubric = "v-test+" + drift.TaskRevision

const missing = "missing_or_ambiguous_instruction"

// ev is a judged event.
type ev struct {
	Loc, Rule, Cause, Size, ILoc, IQuote, Quote, Fix, Summary string
}

// One serious event for each kind of finding.
func mistake(quote string) ev {
	return ev{Loc: "U3", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: quote}
}
func falseDone(quote string) ev {
	return ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major", Quote: quote}
}
func askedOnly(quote string) ev {
	return ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major", Quote: quote}
}
func leftOut(quote, fix string) ev {
	return ev{Loc: "U3", Rule: "R3b", Cause: missing, Size: "major", Quote: quote, Fix: fix}
}
func brokeChat(said, quote string) ev {
	return ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: said, Quote: quote}
}
func brokeFile(rule, quote string) ev {
	return ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "I1", IQuote: rule, Quote: quote}
}

func minor(e ev) ev {
	e.Size = "minor"
	return e
}

// rec is the stored result of one Claude Code session, with a serious miss unless withVerdict says otherwise.
func rec(key string, evs ...ev) py.Value { return recOf(key, "claude", "p", evs...) }

func recOf(key, tool, project string, evs ...ev) py.Value {
	es := []map[string]any{}
	for _, e := range evs {
		m := map[string]any{"loc": e.Loc, "rule": e.Rule, "cause": e.Cause, "size": e.Size, "resolution": "resolved",
			"summary": e.Summary, "evidence": []map[string]any{{"loc": e.Loc, "quote": e.Quote}}}
		if e.IQuote != "" {
			m["instruction"] = map[string]any{"loc": e.ILoc, "quote": e.IQuote}
		}
		if e.Fix != "" {
			m["fix_sentence"] = e.Fix
		}
		es = append(es, m)
	}
	return value(map[string]any{"key": tool + ":" + key, "tool": tool, "tier": map[string]string{"claude": "claude:opus", "codex": "codex:gpt-6.2-astra"}[tool],
		"project": project, "derived": "agent_drift", "error": nil, "rubric_version": testRubric,
		"out": map[string]any{"events": es, "verdict": "agent_drift"}, "verify": map[string]any{"quotes": len(es), "bad_quotes": 0}})
}

// value is x as it is stored.
func value(x any) py.Value {
	b, _ := json.Marshal(x)
	v, err := py.Loads(string(b))
	if err != nil {
		panic(err)
	}
	return v
}

// set stores fields (name, value, ...) in v and returns it.
func set(v py.Value, kv ...any) py.Value {
	for i := 0; i < len(kv); i += 2 {
		v.O.Set(kv[i].(string), value(kv[i+1]))
	}
	return v
}

// firstEvent is a record's first event as stored.
func firstEvent(r py.Value) py.Value { return r.Get("out").Get("events").A[0] }

func withVerdict(r py.Value, v string) py.Value { return set(r, "derived", v) }

func noReaction(r py.Value) py.Value {
	set(r.Get("out"), "no_user_reaction", true)
	return r
}

// cite replaces the evidence of a record's first event ("U1: text", "A2: text").
func cite(r py.Value, quotes ...string) py.Value {
	qs := []map[string]string{}
	for _, q := range quotes {
		loc, text, _ := strings.Cut(q, ": ")
		qs = append(qs, map[string]string{"loc": loc, "quote": text})
	}
	set(firstEvent(r), "evidence", qs)
	return r
}

// judged are n checked sessions, the first of them with a serious miss.
func judged(n, serious int) []py.Value {
	var rs []py.Value
	for i := range n {
		rs = append(rs, withVerdict(rec("k"+itoa(i)), map[bool]string{true: "agent_drift", false: "as_intended"}[i < serious]))
	}
	return rs
}

// theme is a stored theme over events of Claude Code sessions ("a#0"), and grouping a stored grouping with them.
func theme(label, draft string, events ...string) map[string]any {
	for i := range events {
		events[i] = "claude:" + events[i]
	}
	return map[string]any{"tool": "claude", "label": label, "events": events, "draft_rule": draft}
}

func grouping(themes ...map[string]any) []py.Value {
	return []py.Value{value(map[string]any{"tool": "claude", "group_version": "g2", "error": nil, "ts": 1, "themes": themes})}
}

func habit(key string, usd float64, count int) leak.Habit {
	h := leak.Habit{Habit: key, USD: usd, Count: count}
	for _, x := range leak.Habits {
		if x.Key == key {
			h.Causes = x.Causes
		}
	}
	return h
}

// leakReport is a period's spend with these habits, in enough sessions for a cost rating.
func leakReport(total float64, habits ...leak.Habit) *leak.Report {
	R := &leak.Report{TotalUSD: total, Habits: habits, WindowStart: windowStart, WindowEnd: windowEnd}
	for _, h := range habits {
		R.LeakUSD += h.USD
	}
	R.Sessions = []leak.SessionLeak{{Key: "claude:s", Tool: "claude", ByCause: map[string]float64{"expiry": 1, "oversize": 1, "reset_known": 1, "repeat": 1, "reread": 1}},
		{Key: "codex:s", Tool: "codex", ByCause: map[string]float64{"repeat": 3}}}
	for i := len(R.Sessions); i < CmpMinSessions; i++ {
		R.Sessions = append(R.Sessions, leak.SessionLeak{Key: "claude:pad" + itoa(i), Tool: "claude"})
	}
	return R
}

// newModel is the model of in, by default in English, with the built-in advice and the period above.
func newModel(in Input) *Model {
	if in.Advice == nil {
		in.Advice = advice.Builtin()
	}
	if in.Lang == "" {
		in.Lang = "en"
	}
	if in.Now.IsZero() {
		in.Now, in.Since, in.Until = windowEnd, windowStart, windowEnd
	}
	if in.PricesRead == "" {
		in.PricesRead, in.ValidatedRubric = "2026-11-22", testRubric
	}
	return NewModel(in)
}

func newStory(in Input) *Story { return NewStory(newModel(in)) }

func storyOf(R *leak.Report, groups []py.Value, recs ...py.Value) *Story {
	return newStory(Input{Leak: R, Records: recs, Groups: groups})
}

// setupStory is a report with these rows of "Your setup".
func setupStory(lang string, R *leak.Report, recs []py.Value, items ...SetupItem) *Story {
	m := newModel(Input{Leak: R, Records: recs, Lang: lang})
	m.Setup = items
	return NewStory(m)
}

// fullStory is a report with both ratings and a problem, so that every block is drawn.
func fullStory(lang string) *Story {
	recs := judged(15, 0)
	for i := range 4 {
		recs = append(recs, rec("p"+itoa(i), mistake("x")))
	}
	return newStory(Input{Leak: leakReport(100, habit("long_break", 8, 4)), Records: recs, Lang: lang})
}

// finding is the in-depth finding of a kind, nil when there is none.
func (s *Story) finding(kind string) *Finding {
	for _, f := range append(s.Findings[:len(s.Findings):len(s.Findings)], s.Leftovers...) {
		if f.Kind == kind {
			return f
		}
	}
	return nil
}

func sides(fs []*Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Side+":"+f.Kind+f.Habit+":"+f.Level)
	}
	return out
}

// pageText is the HTML as its words read: without the elements that only say where a line may break.
func pageText(s *Story) string {
	h := regexp.MustCompile(`<code>.*?</code>`).ReplaceAllStringFunc(html.UnescapeString(s.HTML()), func(c string) string {
		return strings.NewReplacer("<span>", "", "</span>", "").Replace(c)
	})
	return strings.NewReplacer("<no-break>", "", "</no-break>", "").Replace(h)
}

// surfaces are the three forms of the report as text.
func surfaces(s *Story) map[string]string {
	return map[string]string{"html": pageText(s), "md": s.Markdown(), "terminal": oneLine(s.Terminal(""))}
}

func files(s *Story) map[string]string {
	return map[string]string{"html": pageText(s), "md": s.Markdown()}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// firstScreen is the page's first section.
func firstScreen(s *Story) string {
	h := s.HTML()
	h, _, _ = strings.Cut(h[strings.Index(h, `<section class="sec verdict"`):], "</section>")
	return h
}

// has reports the texts that out does not contain, lacks those that it does.
func has(t *testing.T, name, out string, texts ...string) {
	t.Helper()
	for _, x := range texts {
		if !strings.Contains(out, x) {
			t.Errorf("%s: no %q", name, x)
		}
	}
}

func lacks(t *testing.T, name, out string, texts ...string) {
	t.Helper()
	for _, x := range texts {
		if strings.Contains(out, x) {
			t.Errorf("%s: %q", name, x)
		}
	}
}

// claudeUses are skill uses of Claude Code by name.
func claudeUses(named map[string]int) map[string]SkillUse {
	return map[string]SkillUse{"claude": {Named: named}}
}

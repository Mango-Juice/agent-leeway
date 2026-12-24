package report

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// cite replaces the evidence of a record's first event ("U1: text", "A2: text").
func cite(t *testing.T, r py.Value, quotes ...string) py.Value {
	t.Helper()
	var qs []map[string]string
	for _, q := range quotes {
		loc, text, _ := strings.Cut(q, ": ")
		qs = append(qs, map[string]string{"loc": loc, "quote": text})
	}
	b, _ := json.Marshal(qs)
	v, err := py.Loads(string(b))
	if err != nil {
		t.Fatal(err)
	}
	r.Get("out").Get("events").A[0].O.Set("evidence", v)
	return r
}

// The person's quote is taken wherever it stands in the list, and its speaker is kept.
func TestQuotePrefersThePerson(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		quotes []string
		want   string
		by     Speaker
	}{
		{[]string{"A2: all tests pass", "U3: they do not", "U4: again"}, "they do not", ByUser},
		{[]string{"U3: they do not", "A2: all tests pass"}, "they do not", ByUser},
		{[]string{"A2: all tests pass", "A4: done"}, "all tests pass", ByAgent},
		{[]string{"I1: run the tests", "A4: done"}, "run the tests", ByFile},
		{[]string{"W1: hm"}, "hm", ByUnknown},
		{nil, "", ByUnknown},
	} {
		r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major"}), c.quotes...)
		e := model(t, nil, r).Records[0].Events[0]
		if e.Quote != c.want || e.QuoteBy != c.by {
			t.Errorf("%v: %q by %d", c.quotes, e.Quote, e.QuoteBy)
		}
	}
}

var (
	tagRe = regexp.MustCompile(`<[^>]+>`)
	meRe  = regexp.MustCompile(`<div class="t6 me">.*?</div>`)
)

// An agent's reply is labelled as one on every surface, never as the person's words, and is not offered as a draft.
func TestAgentReplyIsLabelled(t *testing.T) {
	t.Parallel()
	const reply = "every migration test passes now"
	for _, lang := range []string{"en", "ko"} {
		done := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major", Summary: "said it was done"}), "A2: "+reply)
		// an "instruction" cited from an agent turn, in two sessions: not something the person repeated
		var chat []py.Value
		for _, k := range []string{"b", "c"} {
			chat = append(chat, cite(t, rec(t, k, "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "A1", IQuote: reply}), "A2: "+reply))
		}
		for name, recs := range map[string][]py.Value{"done": {done}, "chat": chat} {
			s := NewStory(NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang}))
			label := s.T("agent_reply")
			th := s.Thing(s.Top[0])
			if th == nil || th.By != ByAgent || th.Mode != "example" {
				t.Fatalf("%s %s: %+v", lang, name, th)
			}
			if d := s.Draft(s.Top[0], th); d != nil {
				t.Errorf("%s %s: draft from the agent's words: %+v", lang, name, d)
			}
			h := s.HTML()
			for _, m := range meRe.FindAllString(h, -1) {
				if strings.Contains(m, reply) {
					t.Errorf("%s %s: shown in the person's bubble: %s", lang, name, m)
				}
			}
			for out, text := range map[string]string{"html": visible(h), "md": s.Markdown(), "term": s.Terminal("", "")} {
				bs := before(text, reply)
				if len(bs) == 0 {
					t.Errorf("%s %s %s: the reply is not shown", lang, name, out)
				}
				for _, b := range bs {
					if !strings.HasSuffix(b, label) {
						t.Errorf("%s %s %s: not labelled: …%s", lang, name, out, b[max(0, len(b)-60):])
					}
				}
			}
		}
	}
}

// visible is a page's text on one line.
func visible(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(h, " "))), " ")
}

// before is the text in front of each place words are shown, without the quote mark and colon.
func before(text, words string) []string {
	parts := strings.Split(text, words)
	var out []string
	for _, p := range parts[:len(parts)-1] {
		out = append(out, strings.TrimRight(p, " “:"))
	}
	return out
}

// A rule cited as the evidence is a rule on every surface, not the person's words.
func TestRuleQuoteIsLabelled(t *testing.T) {
	t.Parallel()
	const rule = "always run every migration test"
	for _, lang := range []string{"en", "ko"} {
		r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major"}), "I1: "+rule)
		s := NewStory(NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: lang}))
		for name, text := range map[string]string{"html": visible(s.HTML()), "md": s.Markdown(), "term": s.Terminal("", "")} {
			for _, b := range before(text, rule) {
				if !strings.HasSuffix(b, s.T("rule_in", "file", "CLAUDE.md")) {
					t.Errorf("%s %s: not labelled as a rule: …%s", lang, name, b[max(0, len(b)-60):])
				}
			}
		}
		if strings.Contains(s.HTML(), `class="t6 me"`) {
			t.Errorf("%s: a rule in the person's bubble", lang)
		}
	}
}

// An event without evidence shows no empty quote and no label for one.
func TestNoEvidenceNoQuote(t *testing.T) {
	t.Parallel()
	s := storyOf(t, nil, nil, cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major", Summary: "said it was done"})))
	for name, out := range map[string]string{"html": s.HTML(), "md": s.Markdown()} {
		if strings.Contains(out, "“”") || strings.Contains(out, s.T("quote_unsure")) || strings.Contains(out, "<blockquote>") {
			t.Errorf("%s shows an empty quote", name)
		}
	}
}

// The stored citation check says how many quotes were not found, not which: in such a record nothing is called the
// person's or their file's words, and a rule stays a rule.
func TestUnconfirmedQuotes(t *testing.T) {
	t.Parallel()
	r := rec(t, "a", "claude", "p",
		ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "I1", IQuote: "Never edit generated files", Quote: "you edited it"},
		ev{Loc: "U5", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "keep the table as it is", Quote: "I said keep the table"})
	r.Get("verify").O.Set("bad_quotes", py.Value{K: py.Int, I: 1})
	s := storyOf(t, nil, nil, r)
	if len(s.Findings) != 2 || s.Findings[0].Kind != "BROKE_FILE" || s.Findings[1].Kind != "BROKE_CHAT" {
		t.Fatalf("findings: %v", sides(s.Findings))
	}
	for name, out := range map[string]string{"html": s.HTML(), "md": s.Markdown(), "term": s.Terminal("", "")} {
		if !strings.Contains(out, s.T("quote_unsure")) {
			t.Errorf("%s does not say so", name)
		}
		for _, l := range []string{s.T("you_before"), s.T("you_after"), s.T("th_lab.BROKE_CHAT"), s.T("rule_in", "file", "CLAUDE.md"), `"t6 me"`} {
			if strings.Contains(out, l+"<") || strings.Contains(out, l+":") || strings.HasPrefix(l, `"`) && strings.Contains(out, l) {
				t.Errorf("%s: %q in a record with a quote that was not found", name, l)
			}
		}
	}
}

// A person's quote beats an agent's reply as the example, whatever the scores.
func TestExamplePrefersThePerson(t *testing.T) {
	t.Parallel()
	a := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major"}), "A2: everything is finished and checked")
	b := cite(t, rec(t, "b", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "minor"}), "U3: it is not finished")
	for _, recs := range [][]py.Value{{a, b}, {b, a}} {
		s := storyOf(t, nil, nil, recs...)
		if th := s.Thing(s.Findings[0]); th.By != ByUser || th.Quote != "it is not finished" {
			t.Errorf("example: %+v", th)
		}
	}
}

// "In your words" under a theme holds only the person's words: not the sentence the judge suggests, not a rule of an
// instruction file, not an agent's reply; with none of theirs the block is left out.
func TestThemeQuotesAreThePersons(t *testing.T) {
	t.Parallel()
	g, err := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "Prices in euros", "events": ["claude:a#0", "claude:b#0"], "draft_rule": null}]}`)
	if err != nil {
		t.Fatal(err)
	}
	prompt := ev{Loc: "U3", Rule: "R3b", Cause: "missing_or_ambiguous_instruction", Size: "major", Fix: "Say which currency."}
	rule := ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "I1", IQuote: "Never edit generated files"}
	for name, e := range map[string]ev{"prompt": prompt, "file": rule} {
		two := func(q string) *Story {
			return storyOf(t, nil, []py.Value{g}, cite(t, rec(t, "a", "claude", "p", e), q), cite(t, rec(t, "b", "claude", "p", e), "A2: I used dollars"))
		}
		s := two("U3: I meant prices in euros")
		if th := s.Thing(s.Top[0]); th.Mode != "theme" || len(th.Quotes) != 1 || th.Quotes[0] != "I meant prices in euros" {
			t.Fatalf("%s: %+v", name, th)
		}
		for out, text := range map[string]string{"html": s.HTML(), "md": s.Markdown()} {
			if !strings.Contains(text, s.T("th_words")) {
				t.Errorf("%s %s: no quote block", name, out)
			}
		}
		s = two("A4: done with prices in euros")
		if th := s.Thing(s.Top[0]); th.Mode != "theme" || len(th.Quotes) != 0 {
			t.Fatalf("%s: %+v", name, th)
		}
		for out, text := range map[string]string{"html": s.HTML(), "md": s.Markdown()} {
			if strings.Contains(text, s.T("th_words")) {
				t.Errorf("%s %s: a quote block with no words of the person", name, out)
			}
		}
	}
}

// A model with no price row is named in the notes of both files; without one nothing is said.
func TestAssumedPricesInNotes(t *testing.T) {
	t.Parallel()
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 3})
	if s := storyOf(t, R, nil); strings.Contains(s.HTML()+s.Markdown(), "Priced by assumption") {
		t.Error("a note with every model priced")
	}
	R.Info.Assumed = []leak.Assumed{{Tool: "claude", Model: "claude-new_model-9", Responses: 12, TokenShare: 0.034}, {Tool: "codex", Model: "gpt-new", Responses: 1, TokenShare: 0.2}}
	s := storyOf(t, R, nil)
	for name, want := range map[string]string{s.HTML(): "claude-new_model-9 priced like claude-", s.Markdown(): `claude-new\_model-9 priced like claude-`} {
		if !strings.Contains(name, want) || !strings.Contains(name, "(3.4% of tokens); gpt-new priced like gpt-") {
			t.Errorf("no note with %q", want)
		}
	}
}

// The number of things the person had said is given only when every quote is theirs: neither the agent's words nor a
// count that leaves them, or an event without a quote, out is stated.
func TestNoCountWithAgentQuotes(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		for _, loc := range []string{"U1", "A1", ""} { // "": no quote given
			var recs []py.Value
			for i, q := range []string{"use the blue theme", "never touch billing", "write tests first"} {
				l := loc
				if i == 0 {
					l = "U1"
				}
				if l == "" {
					l, q = "U1", ""
				}
				recs = append(recs, rec(t, string(rune('a'+i)), "claude", "p", ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: l, IQuote: q}))
			}
			s := NewStory(NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang}))
			f := s.Top[0]
			_, got := s.ThingText(f, s.Thing(f))
			if want := s.SizeLine(f); got != want { // and no "For example:" with nothing after it
				t.Errorf("%s %s: %q, want %q", lang, loc, got, want)
			}
		}
	}
}

// Without the judge's line, a request that left something out is still introduced as that, whoever is quoted.
func TestPromptKeepsItsSentence(t *testing.T) {
	t.Parallel()
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R3b", Cause: "missing_or_ambiguous_instruction", Size: "major"}), "A1: which currency?")
	s := NewStory(NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: "en"}))
	f := s.Top[0]
	if _, got := s.ThingText(f, s.Thing(f)); got != "In 1 of 1 session the request left out something you wanted." {
		t.Errorf("%q", got)
	}
}

// What a request left out is the judge's sentence: every output says what it is.
func TestJudgesLineIsLabelled(t *testing.T) {
	t.Parallel()
	const line = "Say which currency to use."
	for _, lang := range []string{"en", "ko"} {
		var recs []py.Value
		for _, k := range []string{"a", "b"} { // one session, then the same line in two
			recs = append(recs, rec(t, k, "claude", "p", ev{Loc: "U3", Rule: "R3b", Cause: "missing_or_ambiguous_instruction", Size: "major", Quote: "add prices", Fix: line}))
			s := NewStory(NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang}))
			lead := "" // one session: the label says already that it is an example
			if len(recs) == 2 {
				lead = s.T("rep_short", "gs", 2) + " "
			}
			if want := lead + s.T("th_lab.PROMPT") + ": " + line; !strings.Contains(s.Markdown(), s.T("th_lab.PROMPT")+": "+line) || !strings.Contains(strings.Join(strings.Fields(s.Terminal("", "")), " "), want) {
				t.Errorf("%s: %d sessions: the judge's line has no label", lang, len(recs))
			}
		}
	}
}

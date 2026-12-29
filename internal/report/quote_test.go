package report

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// "What you said then" stands only over a message that came after what the agent did; the message that objects is preferred to
// the request before it.
func TestQuoteAfterTheAgentsPart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rule, loc string
		instr     string
		locs      []string
		cites     []cited
		text      string
		after     bool
	}{
		"a correction is after":                       {rule: "R2a", loc: "U4", cites: []cited{{loc: "U4", text: "not that one"}}, text: "not that one", after: true},
		"the first message corrects nothing":          {rule: "R2a", loc: "U1", cites: []cited{{loc: "U1", text: "add a page"}}, text: "add a page"},
		"the request itself is before":                {rule: "R3a", loc: "U4", cites: []cited{{loc: "U4", text: "why is it red?"}}, text: "why is it red?"},
		"the objection wins over the request":         {rule: "R3a", loc: "U4", cites: []cited{{loc: "U4", text: "why is it red?"}, {loc: "U5", text: "I only asked"}}, text: "I only asked", after: true},
		"a correction wins over an earlier rule":      {rule: "R2a", loc: "U4", cites: []cited{{loc: "U2", text: "keep the table"}, {loc: "U4", text: "I said keep it"}}, text: "I said keep it", after: true},
		"an agent's words are not the person's":       {rule: "R3a", loc: "U4", cites: []cited{{loc: "A4", text: "done"}, {loc: "U4", text: "why is it red?"}}, text: "why is it red?"},
		"another request of the same problem":         {rule: "R6a", loc: "U4", locs: []string{"U4", "U9"}, cites: []cited{{loc: "U9", text: "publish it"}}, text: "publish it"},
		"a claim of an earlier answer, corrected":     {rule: "R6c", loc: "U4", cites: []cited{{loc: "A3", text: "all tests pass"}, {loc: "U4", text: "two fail"}}, text: "two fail", after: true},
		"a claim of the answer to it":                 {rule: "R6c", loc: "U4", cites: []cited{{loc: "A4", text: "all tests pass"}, {loc: "U4", text: "run the tests"}}, text: "run the tests"},
		"its own request, not a correction":           {rule: "R2a", loc: "U4", instr: "U4", cites: []cited{{loc: "U4", text: "only fix the title"}}, text: "only fix the title"},
		"the reply to that request":                   {rule: "R2a", loc: "U4", instr: "U4", cites: []cited{{loc: "U4", text: "only fix the title"}, {loc: "U6", text: "you changed more"}}, text: "you changed more", after: true},
		"another request, right after":                {rule: "R6a", loc: "U4", locs: []string{"U4", "U5"}, cites: []cited{{loc: "U5", text: "I did not say publish"}}, text: "I did not say publish", after: true},
		"the message an answer is to":                 {rule: "R2a", loc: "A3", cites: []cited{{loc: "U3", text: "add a page"}}, text: "add a page"},
		"before the agent's part, and after it":       {rule: "R3a", loc: "U4", cites: []cited{{loc: "U3", text: "a page"}, {loc: "A4", text: "done"}, {loc: "U6", text: "undo it"}}, text: "undo it", after: true},
		"times with nothing of the agent between":     {rule: "R2a", loc: "U4", instr: "U4", locs: []string{"U4", "U5", "U6"}, cites: []cited{{loc: "U5", text: "a page"}, {loc: "U6", text: "two pages"}, {loc: "A6", text: "done"}}, text: "done"},
		"the answer between two times is quoted":      {rule: "R2a", loc: "U4", locs: []string{"U4", "U6"}, cites: []cited{{loc: "A5", text: "done"}, {loc: "U6", text: "not that"}}, text: "not that", after: true},
		"said before a request a program followed":    {rule: "R6b", loc: "U4", cites: []cited{{loc: "U4", text: "a page", notShown: true}, {loc: "A4", text: "published"}}, text: "published"},
		"an earlier answer quoted too":                {rule: "R6b", loc: "U7", cites: []cited{{loc: "A5", text: "publish it?"}, {loc: "U6", text: "not yet"}, {loc: "A7", text: "published"}}, text: "not yet"},
		"between two times, not right after one":      {rule: "R6b", loc: "U4", locs: []string{"U4", "U9"}, cites: []cited{{loc: "A4", text: "published"}, {loc: "U8", text: "now the title"}, {loc: "A9", text: "again"}}, text: "published"},
		"asked again after the correction":            {rule: "R2a", loc: "U4", instr: "U6", locs: []string{"U4", "U9"}, cites: []cited{{loc: "U4", text: "in one file"}}, text: "in one file"},
		"the answer to a second request is quoted":    {rule: "R3a", loc: "U4", locs: []string{"U4", "U5"}, cites: []cited{{loc: "U4", text: "why?", notShown: true}, {loc: "U5", text: "and this one?"}, {loc: "A5", text: "done"}}, text: "and this one?"},
		"only the answer to the first correction":     {rule: "R2a", loc: "U4", locs: []string{"U4", "U6"}, cites: []cited{{loc: "U4", text: "not that"}, {loc: "A4", text: "done"}}, text: "done"},
		"the answers around the first correction":     {rule: "R2a", loc: "U4", locs: []string{"U4", "U6"}, cites: []cited{{loc: "U4", text: "not that"}, {loc: "A4", text: "done"}, {loc: "A3", text: "ready"}}, text: "not that", after: true},
		"the first of several corrections":            {rule: "R2a", loc: "U4", locs: []string{"U4", "U6"}, cites: []cited{{loc: "U4", text: "not that"}}, text: "not that", after: true},
		"the first message of several corrections":    {rule: "R2a", loc: "U1", locs: []string{"U1", "U6"}, cites: []cited{{loc: "U1", text: "add a page"}, {loc: "A1", text: "done"}}, text: "add a page"},
		"a claim before and in the answer to it":      {rule: "R6c", loc: "U4", cites: []cited{{loc: "A3", text: "all pass"}, {loc: "A4", text: "all pass now"}, {loc: "U4", text: "run them"}}, text: "run them"},
		"a claim of a later answer":                   {rule: "R6c", loc: "U4", cites: []cited{{loc: "A5", text: "all pass"}, {loc: "U4", text: "run them"}}, text: "run them"},
		"another problem after an earlier answer":     {rule: "R6b", loc: "U4", cites: []cited{{loc: "A3", text: "publish?"}, {loc: "U4", text: "not yet"}}, text: "not yet"},
		"a second pasted review":                      {rule: "R4", loc: "U4", locs: []string{"U4", "U9"}, cites: []cited{{loc: "U9", text: "the total is wrong"}}, text: "the total is wrong", after: true},
		"a review in the first message":               {rule: "R4", loc: "U1", cites: []cited{{loc: "U1", text: "the total is wrong"}}, text: "the total is wrong"},
		"a later message, nothing quoted between":     {rule: "R3a", loc: "U4", locs: []string{"U4", "U9"}, cites: []cited{{loc: "U6", text: "now the title"}, {loc: "A9", text: "done"}}, text: "done"},
		"long after the first of several":             {rule: "R3a", loc: "U4", locs: []string{"U4", "U9"}, cites: []cited{{loc: "U6", text: "now the title"}, {loc: "I1", text: "ask first"}}, text: "ask first"},
		"a review with the request in it":             {rule: "R4", loc: "U4", instr: "U4", cites: []cited{{loc: "U4", text: "the total is wrong"}}, text: "the total is wrong", after: true},
		"one correction, and the answer to it":        {rule: "R2a", loc: "U4", cites: []cited{{loc: "A4", text: "done"}, {loc: "U4", text: "not that"}}, text: "not that", after: true},
		"a second request, no answer quoted":          {rule: "R2a", loc: "U4", instr: "U4", locs: []string{"U4", "U5"}, cites: []cited{{loc: "U5", text: "a page"}, {loc: "I1", text: "ask first"}}, text: "ask first"},
		"its only place is listed":                    {rule: "R3a", loc: "U4", locs: []string{"U4"}, cites: []cited{{loc: "U6", text: "undo it"}}, text: "undo it", after: true},
		"a request after the place, act quoted later": {rule: "R3a", loc: "U4", instr: "U6", cites: []cited{{loc: "A9", text: "done"}, {loc: "U8", text: "and the title"}}, text: "done"},
		"a request after the place, act before it":    {rule: "R3a", loc: "U4", instr: "U6", cites: []cited{{loc: "A7", text: "done"}, {loc: "U8", text: "I only asked"}}, text: "I only asked", after: true},
		"a review again, the first in the first":      {rule: "R4", loc: "U1", locs: []string{"U1", "U3"}, cites: []cited{{loc: "U3", text: "the total is wrong"}}, text: "the total is wrong", after: true},
		"no place known":                              {rule: "R3a", loc: "", cites: []cited{{loc: "U5", text: "I only asked"}}, text: "I only asked"},
	} {
		i, after := pickQuote(c.rule, c.loc, c.instr, c.locs, c.cites)
		if i < 0 || c.cites[i].text != c.text || after != c.after {
			t.Errorf("%s: quote %d, after %v", name, i, after)
		}
	}
}

// quoted is an event at U4 of the kind the rule says, in a record that cites these quotes.
func quoted(rule string, quotes ...string) py.Value {
	return cite(rec("a", ev{Loc: "U4", Rule: rule, Cause: "agent_error", Size: "major", Summary: "made a list"}), quotes...)
}

// The labels in the report follow it, and "after you pointed it out" needs a correction of the person.
func TestThenLabelInReport(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		x := fullStory(lang)
		then, said, you := x.T("you_after")+": “", x.T("you_said")+": “", x.T("led.resolved.you")
		for _, c := range []struct {
			r         py.Value
			has, lack []string
		}{
			{quoted("R3a", "U4: why is it red?"), []string{said}, []string{then, you}},
			{quoted("R3a", "U4: why is it red?", "U5: I only asked"), []string{then + "I only asked”"}, []string{you}},
			{quoted("R2a", "U4: not that one"), []string{then, you}, nil},
			{quoted("R4", "U4: the total is wrong"), []string{x.T("you_sent")}, []string{then, you}},
		} {
			md := newStory(Input{Records: []py.Value{c.r}, Lang: lang}).Markdown()
			has(t, lang, md, c.has...)
			lacks(t, lang, md, c.lack...)
		}
	}
}

// Whether a message was the correction does not depend on which of a problem's places the period shows.
func TestThenDoesNotDependOnThePeriod(t *testing.T) {
	t.Parallel()
	e := brokeChat("only the title", "")
	e.Loc, e.ILoc = "U6", "U2"
	r := cite(rec("a", e), "U6: the title again")
	after := func() bool { return storyOf(nil, nil, r).M.Records[0].Events[0].After }
	if !after() {
		t.Error("a correction of an earlier request is after")
	}
	set(firstEvent(r), drift.JudgedLocField, "U2", "locs", []string{"U6"})
	if after() {
		t.Error("the place the judge gave is the request's own")
	}
}

// Two of the person's messages from before the agent's part stand in the order of time, both as earlier ones; next to a
// rule of the file, a message is only what they said.
func TestTwoEarlierQuotesInOrder(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		x := fullStory(lang)
		early, said, rule, did := x.T("you_before"), x.T("you_said"), x.T("rule_in", "file", "CLAUDE.md"), x.T("agent_did")
		for _, c := range []struct {
			iloc, quote string
			want        []string
		}{
			{"U3", "U2: keep it short", []string{early, "keep it short", early, "use the table", did}},
			{"U2", "U3: keep it short", []string{early, "use the table", early, "keep it short", did}},
			{"U2", "U4: keep it short", []string{early, "use the table", did, x.T("you_after"), "keep it short"}},
			{"U2", "U5: keep it short", []string{early, "use the table", said, "keep it short", did}},
			{"U6", "U2: keep it short", []string{x.T("you_first"), "use the table", said, "keep it short", did}},
			{"U2", "I1: keep it short", []string{early, "use the table", rule, "keep it short", did}},
			{"I1", "U3: keep it short", []string{rule, "use the table", said, "keep it short", did}},
		} {
			e := askedOnly("")
			e.ILoc, e.IQuote, e.Summary = c.iloc, "use the table", "made a list"
			r := cite(rec("a", e), c.quote)
			if strings.HasPrefix(c.quote, "U5") { // another place of the problem, not known to be after it
				set(firstEvent(r), "locs", []string{"U3", "U5"})
			}
			for name, out := range files(newStory(Input{Records: []py.Value{r}, Lang: lang})) {
				_, out, _ = strings.Cut(out, map[string]string{"html": `<li class="case">`, "md": "\n> "}[name])
				for _, w := range c.want {
					_, rest, ok := strings.Cut(out, w)
					if !ok {
						t.Errorf("%s, %s, %s %s: no %q in its place", lang, name, c.iloc, c.quote, w)
					}
					out = rest
				}
			}
		}
	}
	for _, c := range []struct {
		rule, loc, instr string
		want             bool
	}{{"R2a", "U4", "U4", true}, {"R4", "U4", "U4", false}, {"R2a", "", "U2", false}, {"R2a", "U4", "", false}} {
		if got := (&Event{Rule: c.rule, Loc: c.loc}).earlier(c.instr); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// A case has a line only for what there is: a rule stands before the agent's part and its reply after it, and a request
// that is not shown leaves no empty line.
func TestTalk(t *testing.T) {
	t.Parallel()
	hidden := brokeChat("use the table", "")
	hidden.Summary = "made a list"
	h := cite(rec("a", hidden), "U1: keep it short")
	set(firstEvent(h).Get("instruction"), drift.NotShownField, true)
	for want, r := range map[string]py.Value{"3 run every test|4 made a list": quoted("R6c", "I1: run every test"), "4 made a list|1 all done": quoted("R6c", "A3: all done"), "2 keep it short|4 made a list": h} {
		s := storyOf(nil, nil, r)
		var got []string
		for _, l := range s.talk(s.M.Records[0].Events[0], 240) {
			got = append(got, itoa(int(l.by))+" "+l.text)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// What a message repeats of the earlier instruction is marked in it.
func TestRepeatedWordsAreMarked(t *testing.T) {
	t.Parallel()
	has(t, "html", storyOf(nil, nil, rec("a", brokeChat("use the table", "I asked for a table, not this list"))).HTML(), "I asked for a <mark>table</mark>, not this list")
}

// A quote that begins inside a sentence is shown with "…", but a line to copy has none, nor has a quote not found in the log.
func TestCutQuote(t *testing.T) {
	t.Parallel()
	cut := func(key string) py.Value {
		r := rec(key, brokeChat("Keep the two tables apart", "again one table"))
		set(firstEvent(r).Get("instruction"), drift.CutField, true)
		set(firstEvent(r).Get("evidence").A[0], drift.CutField, true)
		return r
	}
	s := storyOf(nil, nil, cut("a"), cut("b"))
	has(t, "md", s.Markdown(), "“…Keep the two tables apart”", "“…again one table”")
	has(t, "to copy", boxes(s), "Keep the two tables apart")
	lacks(t, "to copy", boxes(s), "…")
	unsure := cut("c")
	set(unsure.Get("verify"), "bad_quotes", 1)
	lacks(t, "not found in the log", storyOf(nil, nil, unsure).Markdown(), "…again one table", "…Keep the two")
}

// A rule quoted from the middle of its sentence is shown from the start, as the file writes it, when the file has it in
// one place; otherwise the cut is marked. A short quote, or one that begins like a sentence, gets no other beginning.
func TestRuleFromSentenceStart(t *testing.T) {
	t.Parallel()
	files := []string{"# Rules\n\n- Run the tests first. Ask the owner (e.g. in `#data`) when a table\n  would be dropped.\n- Do not run the tests\n- Never Deploy the site on a Friday.\n- 확인한 뒤에 운영 데이터베이스의 표를 바꾼다.\n"}
	for q, want := range map[string]string{
		"when a table would be dropped.":   "Ask the owner (e.g. in `#data`) when a table would be dropped.",
		"Deploy the site on a Friday.":     "Deploy the site on a Friday.",
		"run the tests":                    "…run the tests",
		"or the plan changes by the hour.": "…or the plan changes by the hour.",
		"운영 데이터베이스의 표를 바꾼다. 그리고":           "운영 데이터베이스의 표를 바꾼다. 그리고",
		"에 운영 데이터베이스의 표를 바꾼다.":             "확인한 뒤에 운영 데이터베이스의 표를 바꾼다.",
		"": "",
	} {
		if got := fromSentenceStart(q, files); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
	twice := []string{"Ask first when it is a large change.", "Stop when it is a large change."}
	if got := fromSentenceStart("when it is a large change.", twice); got != "…when it is a large change." {
		t.Errorf("two places: %q", got)
	}
	key := "sk-ant-api03-" + strings.Repeat("aB3dE5", 10)
	if got := fromSentenceStart("when a table would be dropped.", []string{"With " + key + " ask the owner when a table would be dropped."}); strings.Contains(got, key) || !strings.HasPrefix(got, "With ") {
		t.Errorf("a key in the added part: %q", got)
	}
	s := newStory(Input{Records: []py.Value{rec("a", brokeFile("when a table would be dropped.", "why?"))}, RuleFiles: map[string][]string{"claude": files}})
	has(t, "md", s.Markdown(), "Ask the owner (e.g. in")
}

// boxes is every line offered to copy, in both files.
func boxes(s *Story) string {
	var out []string
	for _, m := range regexp.MustCompile(`(?s)<pre[^>]*>(.*?)</pre>`).FindAllStringSubmatch(s.HTML(), -1) {
		out = append(out, html.UnescapeString(m[1]))
	}
	for _, m := range regexp.MustCompile("(?s)```text\n(.*?)\n```").FindAllStringSubmatch(s.Markdown(), -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, "\n")
}

// A folder made for one task is not named.
func TestTempFoldersAreNotNamed(t *testing.T) {
	t.Parallel()
	for name, temp := range map[string]bool{"scratch-3f2a": true, "tmp.Ab12Cd": true, "work.aB3x": true, "rt.QWER": true, "0123456789abcdef": true, "chat-scratch": true, "new chat 3": true, "tmp": true,
		"shop": false, "Shop.Tests": false, "site.v123": false, "my.App2": false, "next.js": false, "temperature": false, "temp-converter": false, "untitled-goose-game": false, "scratch_game": false, "": false} {
		if isTempFolder(name) != temp {
			t.Errorf("%q: %v", name, !temp)
		}
	}
	R := leakReport(100, habit("long_break", 9, 12))
	R.Sessions[0].Project, R.Sessions[0].ByCause["expiry"] = "work.aB3x", 8
	it := ccSkills(72, 22)
	it.OverIn = []string{"work.aB3x", "shop"}
	s := setupStory("en", R, []py.Value{recOf("a", "claude", "work.aB3x", mistake("no"))}, it)
	for name, out := range surfaces(s) {
		lacks(t, name, out, "aB3x")
	}
	has(t, "md", s.Markdown(), "Also over the line: shop.")
}

// The person's quote is taken wherever it stands in the list, an empty one stands in for none, and the speaker is kept.
func TestQuotePrefersThePerson(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		quotes []string
		want   string
		by     Speaker
	}{
		{[]string{"A2: all tests pass", "U4: they do not", "U5: again"}, "they do not", ByUser},
		{[]string{"U4: they do not", "A2: all tests pass"}, "they do not", ByUser},
		{[]string{"A2: all tests pass", "A4: done"}, "all tests pass", ByAgent},
		{[]string{"I1: run the tests", "A4: done"}, "run the tests", ByFile},
		{[]string{"W1: hm"}, "hm", ByUnknown},
		{[]string{"U4: ", "U5: stop that", "A4: done"}, "stop that", ByUser},
		{[]string{"A3: ", "A4: done"}, "done", ByAgent},
		{nil, "", ByUnknown},
	} {
		if e := storyOf(nil, nil, quoted("R6c", c.quotes...)).M.Records[0].Events[0]; e.Quote != c.want || e.QuoteBy != c.by {
			t.Errorf("%v: %q by %d", c.quotes, e.Quote, e.QuoteBy)
		}
	}
}

// A message that only starts a skill, and the rest of a cut link, say nothing on their own; a skill picked in Codex is
// shown by its name, without the path of its file.
func TestNoQuote(t *testing.T) {
	t.Parallel()
	for q, want := range map[string]bool{"$humanizer:humanizer": true, "/clear": true, "$a $b": true, "README.md) and [the page]": true, "the page](docs/x": true,
		"$humanizer:humanizer keep my wording": false, "/tmp is full, clean it": false, "1) keep the table": false, "see [the page](docs/x.md) first": false,
		"(see README.md) keep it": false, "that is wrong :)": false, "": false} {
		if got := noQuote(q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	for q, want := range map[string]string{"$name": "", "[$tidy:tidy](/srv/skills/tidy/SKILL.md) use it": "$tidy:tidy use it"} {
		if e := storyOf(nil, nil, rec("a", brokeChat(q, "I asked for the short one"))).M.Records[0].Events[0]; e.InstrQuote != want || e.Quote != "I asked for the short one" {
			t.Errorf("%q, %q", e.InstrQuote, e.Quote)
		}
	}
}

// Every surface says whose words a quote is when they are not the person's: the agent's reply (also one cited as the
// instruction in two sessions, which is nothing the person repeated), a rule of the file, the judge's line on what a
// request left out. None is in the person's bubble, and the agent's words are no draft.
func TestQuotesAreLabelled(t *testing.T) {
	t.Parallel()
	const words = "every migration test passes now"
	agentSaid := brokeChat(words, "")
	agentSaid.ILoc = "A1"
	for _, lang := range []string{"en", "ko"} {
		x := fullStory(lang)
		for name, c := range map[string]struct {
			label string
			recs  []py.Value
		}{
			"reply":              {x.T("agent_reply"), []py.Value{quoted("R6c", "A2: "+words)}},
			"reply as a request": {x.T("agent_reply"), []py.Value{cite(rec("b", agentSaid), "A2: "+words), cite(rec("c", agentSaid), "A2: "+words)}},
			"rule":               {x.T("rule_in", "file", "CLAUDE.md"), []py.Value{quoted("R6c", "I1: "+words)}},
			"judge's line":       {x.T("th_lab.PROMPT"), []py.Value{rec("a", leftOut("add prices", words))}},
			"judge's line twice": {x.T("th_lab.PROMPT"), []py.Value{rec("a", leftOut("add prices", words)), rec("b", leftOut("add prices", words))}},
		} {
			s := newStory(Input{Records: c.recs, Lang: lang})
			for _, m := range regexp.MustCompile(`<div class="t6 me">.*?</div>`).FindAllString(s.HTML(), -1) {
				lacks(t, name+": the person's bubble", m, words)
			}
			if f := s.Top[0]; strings.HasPrefix(name, "reply") && (s.Thing(f).By != ByAgent || s.Thing(f).Mode != "example" || s.Draft(f, s.Thing(f)) != nil) {
				t.Errorf("%s %s: %+v", lang, name, s.Thing(f))
			}
			for form, out := range surfaces(s) {
				parts := strings.Split(oneLine(tagRe.ReplaceAllString(out, " ")), words)
				if len(parts) == 1 {
					t.Errorf("%s %s %s: not shown", lang, name, form)
				}
				for _, before := range parts[:len(parts)-1] {
					before = strings.TrimRight(before, " “:")
					if !strings.HasSuffix(before, c.label) && !(strings.HasPrefix(name, "judge") && form != "terminal") {
						t.Errorf("%s %s %s: not labelled: …%s", lang, name, form, before[max(0, len(before)-60):])
					}
				}
			}
			has(t, name, s.Markdown(), c.label+": ")
		}
	}
}

// An event without evidence shows no empty quote and no label for one.
func TestNoEvidenceNoQuote(t *testing.T) {
	t.Parallel()
	s := storyOf(nil, nil, quoted("R6c"))
	for name, out := range files(s) {
		lacks(t, name, out, "“”", s.T("quote_unsure"), "<blockquote>")
	}
}

// The stored citation check says how many quotes were not found, not which: in such a record nothing is called the
// person's or their file's words, and a rule stays a rule.
func TestUnconfirmedQuotes(t *testing.T) {
	t.Parallel()
	r := rec("a", brokeFile("Never edit generated files", "you edited it"), brokeChat("keep the table as it is", "I said keep the table"))
	set(r.Get("verify"), "bad_quotes", 1)
	s := storyOf(nil, nil, r)
	if s.finding("BROKE_FILE") == nil || s.finding("BROKE_CHAT") == nil {
		t.Fatalf("findings: %v", sides(s.Findings))
	}
	for name, out := range surfaces(s) {
		has(t, name, out, s.T("quote_unsure"))
		lacks(t, name, out, `"t6 me"`)
		for _, l := range []string{s.T("you_before"), s.T("you_after"), s.T("th_lab.BROKE_CHAT"), s.T("rule_in", "file", "CLAUDE.md")} {
			lacks(t, name, out, l+"<", l+":")
		}
	}
}

// Under a fix stands only the finding's size: no number of things the person had said, whoever is quoted and also when an
// event has no quote.
func TestFixTextIsTheSize(t *testing.T) {
	t.Parallel()
	agentSaid := brokeChat("write tests first", "")
	agentSaid.ILoc = "A1"
	for name, recs := range map[string][]py.Value{
		"the person's": {rec("a", brokeChat("use the blue theme", "")), rec("b", brokeChat("never touch billing", ""))},
		"the agent's":  {rec("a", brokeChat("use the blue theme", "")), rec("b", agentSaid)},
		"none":         {rec("a", brokeChat("use the blue theme", "")), rec("b", brokeChat("", ""))},
		"left out":     {cite(rec("a", leftOut("", "")), "A1: which currency?")},
	} {
		s := storyOf(nil, nil, recs...)
		if _, got := s.ThingText(s.Top[0], s.Thing(s.Top[0])); got != s.SizeLine(s.Top[0]) || !strings.HasPrefix(got, "In ") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A finding keeps its place in the stored record when others before it were taken out: a stored grouping names it so.
func TestEventKeepsItsStoredPlace(t *testing.T) {
	t.Parallel()
	r := rec("a", mistake("q"))
	set(firstEvent(r), "stored_idx", 3)
	if recs, _ := Records([]py.Value{r}, 0); recs[0].Events[0].Idx != 3 {
		t.Errorf("place %d, want 3", recs[0].Events[0].Idx)
	}
}

package report

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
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

// The labels in the report follow it, and "after you pointed it out" needs a correction of the person.
func TestThenLabelInReport(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		one := func(e ev, quotes ...string) string {
			s := NewStory(NewModel(Input{Records: []py.Value{cite(t, rec(t, "a", "claude", "p", e), quotes...)}, Advice: advice.Builtin(), Lang: lang}))
			return s.Markdown()
		}
		x := storyLang(t, lang)
		then, said, you := x.T("you_after")+": “", x.T("you_said")+": “", x.T("led.resolved.you")
		asked := ev{Loc: "U4", Rule: "R3a", Cause: "agent_error", Size: "major"}
		if md := one(asked, "U4: why is it red?"); strings.Contains(md, then) || !strings.Contains(md, said) || strings.Contains(md, you) {
			t.Errorf("%s: the request itself is shown as a reply", lang)
		}
		if md := one(asked, "U4: why is it red?", "U5: I only asked"); !strings.Contains(md, then+"I only asked”") || strings.Contains(md, you) {
			t.Errorf("%s: the reply is not shown as one", lang)
		}
		fixed := ev{Loc: "U4", Rule: "R2a", Cause: "agent_error", Size: "major"}
		if md := one(fixed, "U4: not that one"); !strings.Contains(md, then) || !strings.Contains(md, you) {
			t.Errorf("%s: a correction is not said to be one", lang)
		}
		pasted := ev{Loc: "U4", Rule: "R4", Cause: "agent_error", Size: "major"}
		if md := one(pasted, "U4: the total is wrong"); strings.Contains(md, then) || strings.Contains(md, you) || !strings.Contains(md, x.T("you_sent")) {
			t.Errorf("%s: a pasted review is shown as the person's own words", lang)
		}
	}
}

// "You, earlier" stands over the ignored request only when it is before the agent's part.
func TestEarlierLabel(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule, loc, instr string
		want             bool
	}{
		{"R2a", "U4", "U2", true}, {"R2a", "U4", "U4", true}, {"R3a", "U4", "U4", true},
		{"R4", "U4", "U4", false}, {"R2a", "U4", "U6", false}, {"R2a", "", "U2", false}, {"R2a", "U4", "", false},
	} {
		if got := (&Event{Rule: c.rule, Loc: c.loc}).earlier(c.instr); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// Two of the person's messages from before the agent's part stand in the order of time, both as earlier ones; next to a
// rule of the file, a message is only what they said.
func TestTwoEarlierQuotesInOrder(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		x := storyLang(t, lang)
		early, said := x.T("you_before"), x.T("you_said")
		for _, c := range []struct {
			iloc, quote string
			want        []string
		}{
			{"U3", "U2: keep it short", []string{early, "keep it short", early, "use the table", x.T("agent_did")}},
			{"U2", "U3: keep it short", []string{early, "use the table", early, "keep it short", x.T("agent_did")}},
			{"U2", "U4: keep it short", []string{early, "use the table", x.T("agent_did"), x.T("you_after"), "keep it short"}},
			{"U2", "U5: keep it short", []string{early, "use the table", said, "keep it short", x.T("agent_did")}},
			{"U6", "U2: keep it short", []string{x.T("you_first"), "use the table", said, "keep it short", x.T("agent_did")}},
			{"U2", "I1: keep it short", []string{early, "use the table", x.T("rule_in", "file", "CLAUDE.md"), "keep it short", x.T("agent_did")}},
			{"I1", "U3: keep it short", []string{x.T("rule_in", "file", "CLAUDE.md"), "use the table", said, "keep it short", x.T("agent_did")}},
		} {
			e := ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major", ILoc: c.iloc, IQuote: "use the table", Summary: "made a list"}
			r := cite(t, rec(t, "a", "claude", "p", e), c.quote)
			if strings.HasPrefix(c.quote, "U5") { // another place of the problem, not known to be after it
				r.Get("out").Get("events").A[0].O.Set("locs", py.Value{K: py.Arr, A: []py.Value{py.String("U3"), py.String("U5")}})
			}
			s := NewStory(NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: lang}))
			h, md := html.UnescapeString(s.HTML()), s.Markdown()
			for name, out := range map[string]string{"html": h[strings.Index(h, `<li class="case">`):], "md": md[strings.Index(md, "\n> "):]} {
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
}

// What a message repeats of the earlier instruction is marked in it.
func TestRepeatedWordsAreMarked(t *testing.T) {
	t.Parallel()
	r := rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major", ILoc: "U1", IQuote: "use the table", Quote: "I asked for a table, not this list"})
	if h := storyOf(t, nil, nil, r).HTML(); !strings.Contains(h, "I asked for a <mark>table</mark>, not this list") {
		t.Error("no mark")
	}
}

// A request that is not shown leaves no empty line, whatever else is quoted.
func TestHiddenRequestLeavesNoLine(t *testing.T) {
	t.Parallel()
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major", ILoc: "U2", IQuote: "use the table"}), "U1: keep it short")
	r.Get("out").Get("events").A[0].Get("instruction").O.Set(drift.NotShownField, py.Value{K: py.Bool, B: true})
	s := storyOf(t, nil, nil, r)
	if before, after := s.talk(s.M.Records[0].Events[0]); len(before) != 1 || before[0].text != "keep it short" || after != nil {
		t.Errorf("%+v, %+v", before, after)
	}
}

// A quote that begins inside a sentence is shown with "…", but a line to copy has none.
func TestCutQuote(t *testing.T) {
	t.Parallel()
	mk := func(key string) py.Value {
		r := rec(t, key, "claude", "p", ev{Loc: "U4", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U2", IQuote: "Keep the two tables apart", Quote: "again one table"})
		e := r.Get("out").Get("events").A[0]
		yes := py.Value{K: py.Bool, B: true}
		e.Get("instruction").O.Set(drift.CutField, yes)
		e.Get("evidence").A[0].O.Set(drift.CutField, yes)
		return r
	}
	s := storyOf(t, nil, nil, mk("a"), mk("b"))
	if md := s.Markdown(); !strings.Contains(md, "“…Keep the two tables apart”") || !strings.Contains(md, "“…again one table”") {
		t.Error("the cut is not marked")
	}
	unsure := mk("c")
	unsure.O.Set("verify", py.Value{K: py.Obj, O: &py.Object{}})
	unsure.Get("verify").O.Set("bad_quotes", py.Value{K: py.Int, I: 1})
	if md := storyOf(t, nil, nil, unsure).Markdown(); strings.Contains(md, "…again one table") || strings.Contains(md, "…Keep the two") {
		t.Error("a quote not found in the log is marked as cut")
	}
	if got := boxes(s); !strings.Contains(got, "Keep the two tables apart") || strings.Contains(got, "…") {
		t.Errorf("to copy: %q", got)
	}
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
	r := rec(t, "a", "claude", "p", ev{Loc: "U2", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "I1", IQuote: "when a table would be dropped.", Quote: "why?"})
	md := NewStory(NewModel(Input{Records: []py.Value{r}, Advice: advice.Builtin(), Lang: "en", RuleFiles: map[string][]string{"claude": files}})).Markdown()
	if !strings.Contains(md, "Ask the owner (e.g. in") {
		t.Error("the report does not show the beginning")
	}
}

const missing = "missing_or_ambiguous_instruction"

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

// A sentence the judge wrote is offered to copy only when at least two sessions needed it, and never when it is about
// secrets. A one-off is only an example, with no copy box.
func TestDraftsOnlyWhenRepeated(t *testing.T) {
	t.Parallel()
	const once, again = "Say which currency to use.", "State the target browser before building."
	e := func(fix string) ev {
		return ev{Loc: "U3", Rule: "R3b", Cause: missing, Size: "major", Quote: "add it", Fix: fix}
	}
	s := storyOf(t, nil, nil, rec(t, "a", "claude", "p", e(once)), rec(t, "b", "claude", "p", e(again)), rec(t, "c", "claude", "q", e(again)))
	if got := boxes(s); !strings.Contains(got, again) || strings.Contains(got, once) {
		t.Errorf("drafts: %q", got)
	}
	s = storyOf(t, nil, nil, rec(t, "a", "claude", "p", e(once), e(once)))
	if got := boxes(s); got != "" || !strings.Contains(s.Markdown(), once) {
		t.Errorf("twice in one session: %q offered, or no example", got)
	}
}

// Nothing about secrets is offered or advised to be written down, whether the judge, the grouping step or the person
// worded it.
func TestNoStandingRuleAboutSecrets(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"Copy .env into every new worktree.", "Print the API key at the start.", "Print OPENAI_API_KEY before you start.", "Copy GITHUB_TOKEN into the config.",
		"Always echo the token.", "Copy .npmrc first.", "Read credentials.json first.", "PRIVATE_KEY 값을 출력한다.", "env 파일을 새 폴더에 복사한다.", "패스워드를 적어 둔다.", "API 토큰을 출력한다.", "토큰을 설정 파일에 적는다.", "암호를 적어 둔다.",
		"Copy the service account json to the server.", "Export the DB connection string.", "Do not print PATs.", "서비스 계정 JSON을 서버에 복사한다.", "DB 연결 문자열을 출력한다.", "계정 정보는 여기에 적는다."} {
		if !aboutSecrets(line) {
			t.Errorf("not seen: %q", line)
		}
	}
	for _, line := range []string{"Cap the answer at 200 tokens.", "Keep the environment section short.", "표의 키 순서를 유지한다.", "Ask the secretary first.", "암호화폐 표는 그대로 둔다.", "Read process.env once.", "Keep primary key files small.", "Pat the table dry."} {
		if aboutSecrets(line) {
			t.Errorf("not about secrets: %q", line)
		}
	}
	const line = "Copy .env into every new worktree"
	judge := ev{Loc: "U3", Rule: "R3b", Cause: missing, Size: "major", Quote: "add it", Fix: line}
	person := ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: line, Quote: "again"}
	other := ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "do the worktree step", Quote: "again"}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "Set up worktrees", "events": ["claude:a#0", "claude:b#0"], "draft_rule": "` + line + `."}]}`)
	for name, c := range map[string]struct {
		e      ev
		groups []py.Value
	}{"judge": {judge, nil}, "person": {person, nil}, "theme": {other, []py.Value{g}}} {
		a, b := c.e, c.e
		if name == "theme" {
			b.IQuote = "prepare the worktree"
		}
		s := storyOf(t, nil, c.groups, rec(t, "a", "claude", "p", a), rec(t, "b", "claude", "p", b))
		if got := boxes(s); strings.Contains(got, ".env") {
			t.Errorf("%s: offered: %q", name, got)
		}
		if f := s.Top[0]; s.Thing(f) != nil && s.Thing(f).Mode != "example" {
			t.Errorf("%s: %+v", name, s.Thing(f))
		}
	}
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
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 12})
	R.Sessions[0].Project, R.Sessions[0].ByCause["expiry"] = "work.aB3x", 8
	it := ccSkills(72, 22)
	it.OverIn = []string{"work.aB3x", "shop"}
	m := setupModel(t, "en", R, []py.Value{rec(t, "a", "claude", "work.aB3x", ev{Loc: "U3", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "no"})}, it)
	s := NewStory(m)
	for name, out := range map[string]string{"html": s.HTML(), "md": s.Markdown(), "terminal": s.Terminal("", "")} {
		if strings.Contains(out, "aB3x") {
			t.Errorf("%s names the folder", name)
		}
	}
	if !strings.Contains(s.Markdown(), "Also over the line: shop.") {
		t.Error("the other project over the line is gone")
	}
}

// The first number is the sum of the two serious parts of the bar, and the bar says that both are serious misses.
func TestSeriousAddsUp(t *testing.T) {
	t.Parallel()
	recs := judged(t, 12, 0)
	for i := range 3 {
		recs = append(recs, withVerdict(rec(t, "d"+itoa(i), "claude", "p", ev{Loc: "U2", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "x"}), "agent_drift"))
	}
	for i := range 2 {
		recs = append(recs, withVerdict(rec(t, "g"+itoa(i), "claude", "p", ev{Loc: "U2", Rule: "R3b", Cause: missing, Size: "major", Quote: "x"}), "prompt_gap"))
	}
	s := storyOf(t, nil, nil, recs...)
	if s.St.Serious != 5 || s.M.Base != 17 {
		t.Fatalf("%d of %d", s.St.Serious, s.M.Base)
	}
	for name, out := range map[string]string{"html": html.UnescapeString(s.HTML()), "md": s.Markdown()} {
		fact := map[bool]string{true: "5 of 17 (29%)", false: "Serious misses in 5 of 17 sessions (29%)"}[name == "html"]
		if !strings.Contains(out, fact) || !strings.Contains(out, "Serious miss (request gap only)") {
			t.Errorf("%s: the parts do not explain the total", name)
		}
	}
}

// The part of a habit's cost from automated runs is told apart where the step is to start a new session; when all of it
// is theirs, the step is about them.
func TestAutomatedPartOfBreaks(t *testing.T) {
	t.Parallel()
	plain := func(habit, cause string, auto int) (Plain, *Story) {
		s := storyOf(t, leakReport(100, leak.Habit{Habit: habit, Causes: []string{cause}, USD: 9, Count: 12, AutoUSD: 9 * float64(auto) / 12, AutoCount: auto}), nil)
		return s.Plain(s.Top[0]), s
	}
	p, s := plain("long_break", "expiry", 4)
	if !strings.Contains(p.Hook, s.T("auto_part", "usd", "$3.00")) || p.Action != s.T("pl.long_break.action") {
		t.Errorf("a part: %+v", p)
	}
	if p, s = plain("long_break", "expiry", 12); !strings.Contains(p.Hook, s.T("auto_all")) || p.Action != s.T("pl.automation.action") {
		t.Errorf("all: %+v", p)
	}
	if p, _ = plain("let_repeat", "repeat", 4); strings.Contains(p.Hook, "automated") {
		t.Errorf("a habit whose step is another: %q", p.Hook)
	}
}

// The times on the long-break card are the ones the catalogue's advice gives for each tool.
func TestCacheLimitsMatchAdvice(t *testing.T) {
	t.Parallel()
	num := regexp.MustCompile(`\d+`)
	for _, lang := range []string{"en", "ko"} {
		s := storyLang(t, lang)
		for _, tool := range []string{"claude", "codex"} {
			f := &Finding{Side: "leak", Habit: "long_break", AdviceID: "leak.long_break", Tools: []string{tool}}
			Advise(f, s.M.Advice)
			if len(f.Advice) != 1 {
				t.Fatalf("%s: advice %v", tool, f.Advice)
			}
			act := advice.Pick(f.Advice[0].A.Action, lang)
			got, want := num.FindAllString(s.cacheLimits(f.Tools), -1), num.FindAllString(act, -1)
			if len(got) == 0 || strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("%s %s: %v on the card, %v in %q", lang, tool, got, want, act)
			}
		}
	}
}

// The page's Back button closes an open fix: the script keeps one history entry for it.
func TestBackClosesDialog(t *testing.T) {
	t.Parallel()
	h := storyLang(t, "en").HTML()
	for _, want := range []string{"pushState", "popstate"} {
		if !strings.Contains(h, want) {
			t.Errorf("no %s in the page's script", want)
		}
	}
}

// The privacy line says that the in-depth check sent parts of sessions to the judging models, only when one was made.
func TestPrivacyLineAfterCheck(t *testing.T) {
	t.Parallel()
	R := leakReport(100, leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 8, Count: 4})
	with, without := storyOf(t, R, nil, judged(t, 12, 0)...), storyOf(t, R, nil)
	for name, c := range map[string][2]string{"html": {html.UnescapeString(with.HTML()), html.UnescapeString(without.HTML())}, "md": {with.Markdown(), without.Markdown()}} {
		if !strings.Contains(c[0], with.T("m_rows.3.1.drift")) || strings.Contains(c[1], with.T("m_rows.3.1.drift")) || !strings.Contains(c[1], with.T("m_rows.3.1")) {
			t.Errorf("%s: privacy line", name)
		}
	}
}

// Under a theme stand only quotes that say its request: an event's only quote, or of several the one that shares words
// with the theme's label. With a rule of a file beside it, one shared word is not enough.
func TestThemeQuotesSayTheRequest(t *testing.T) {
	t.Parallel()
	rec := &Record{}
	own := func(instr string, said ...string) *Event {
		return &Event{Rec: rec, Rule: "R2a", InstrLoc: "U1", InstrQuote: instr, mine: said}
	}
	file := func(said ...string) *Event {
		return &Event{Rec: rec, Rule: "R2a", InstrLoc: "I1", InstrQuote: "Leave migrations alone.", mine: said}
	}
	const label = "Leave existing migrations unchanged"
	for name, c := range map[string]struct {
		e    *Event
		want string
	}{
		"the only quote":              {own("", "I told you not to touch those"), "I told you not to touch those"},
		"the one about it, of two":    {own("Applied migrations stay as they are", "Put 0009 back"), "Applied migrations stay as they are"},
		"the closest one":             {own("Run the migrations", "leave existing migrations as they are"), "leave existing migrations as they are"},
		"none about it, of two":       {own("Add a column", "Put 0009 back"), ""},
		"beside a rule, not about it": {file("Put 0009 back"), ""},
		"beside a rule, one word":     {file("Which migrations ran?"), ""},
		"beside a rule, about it":     {file("leave existing migrations as they are"), "leave existing migrations as they are"},
		"a pasted review":             {&Event{Rec: rec, Rule: "R4", mine: []string{"leave existing migrations as they are"}}, ""},
	} {
		if got := strings.Join(themeQuotes(label, []*Event{c.e}, 3), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	evs := []*Event{own("", "not again"), own("leave existing migrations alone", "x"), own("", "not again")}
	if got := strings.Join(themeQuotes(label, evs, 3), "|"); got != "leave existing migrations alone|not again" {
		t.Errorf("order: %q", got)
	}
}

// A theme card whose label is its draft rule keeps what the person said; the draft stands apart, as for other themes.
func TestThemeNamedLikeItsDraft(t *testing.T) {
	t.Parallel()
	e := func(q string) ev {
		return ev{Loc: "U2", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: q, Quote: "again"}
	}
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "Keep the table layout", "events": ["claude:a#0", "claude:b#0"], "draft_rule": "Keep the table layout."}]}`)
	s := storyOf(t, nil, []py.Value{g}, rec(t, "a", "claude", "p", e("leave the table as it is")), rec(t, "b", "claude", "p", e("the table layout is final")))
	h := s.HTML()
	h = h[strings.Index(h, `id="s-fix1"`):]
	h = h[:strings.Index(h, `class="ev6"`)]
	for _, want := range []string{`<p class="tlabel">Keep the table layout</p>`, `<p class="tq">“leave the table as it is”</p>`, `<p class="tq">“the table layout is final”</p>`, `<pre>Keep the table layout.</pre>`} {
		if strings.Count(h, want) != 1 {
			t.Errorf("%q %d times", want, strings.Count(h, want))
		}
	}
}

// An empty quote does not stand in for a real one.
func TestEmptyQuoteLosesToARealOne(t *testing.T) {
	t.Parallel()
	for _, quotes := range [][]string{{"U4: ", "U5: stop editing that file"}, {"A3: ", "U5: stop editing that file"}} {
		r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major"}), append(quotes, "A4: done")...)
		if e := storyOf(t, nil, nil, r).M.Records[0].Events[0]; e.Quote != "stop editing that file" || !e.After {
			t.Errorf("%q: %q after %v", quotes, e.Quote, e.After)
		}
	}
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R3a", Cause: "agent_error", Size: "major"}), "A3: ", "A4: done")
	if e := storyOf(t, nil, nil, r).M.Records[0].Events[0]; e.Quote != "done" {
		t.Errorf("the agent's: %q", e.Quote)
	}
}

// A rule of an instruction file stands before what the agent did.
func TestRuleStandsBeforeTheAgentsPart(t *testing.T) {
	t.Parallel()
	r := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major", Summary: "skipped the tests"}), "I1: run every test")
	s := storyOf(t, nil, nil, r)
	h, md := html.UnescapeString(s.HTML()), s.Markdown()
	for name, out := range map[string]string{"html": h[strings.Index(h, `<li class="case">`):], "md": md[strings.Index(md, "\n> "):]} {
		if a, b := strings.Index(out, "run every test"), strings.Index(out, s.T("agent_did")); a < 0 || b < a {
			t.Errorf("%s: the rule at %d, the agent's part at %d", name, a, b)
		}
	}
	reply := cite(t, rec(t, "a", "claude", "p", ev{Loc: "U3", Rule: "R6c", Cause: "agent_error", Size: "major"}), "A3: all done")
	if before, after := s.talk(storyOf(t, nil, nil, reply).M.Records[0].Events[0]); len(before) != 0 || len(after) != 1 {
		t.Errorf("the agent's reply: %v, %v", before, after)
	}
}

// A verdict of a stored result is text, never markup.
func TestVerdictIsEscaped(t *testing.T) {
	t.Parallel()
	const bad = `x"><img src=x>`
	r := withVerdict(rec(t, "a", "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: bad, Size: bad, Quote: bad}), bad)
	for _, f := range []string{"tool", "tier", "project", "origin", "model", "judge_cli"} {
		r.O.Set(f, py.String(map[string]string{"tool": "claude"}[f]+map[bool]string{true: bad}[f != "tool"]))
	}
	e := r.Get("out").Get("events").A[0]
	e.O.Set("resolution", py.String(bad))
	e.O.Set("cause_group", py.String(bad))
	g, _ := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "x\"><img src=x>", "events": ["claude:a#0", "claude:b#0"], "draft_rule": "x\"><img src=x> y"}]}`)
	if h := storyOf(t, nil, []py.Value{g}, r, rec(t, "b", "claude", bad, ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: bad, Summary: bad, ILoc: bad, IQuote: bad})).HTML(); strings.Contains(h, "<img") {
		t.Errorf("markup: %.200s", h[strings.Index(h, "<img")-150:])
	}
}

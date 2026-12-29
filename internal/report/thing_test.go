package report

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// "Went against what you said" splits by where the instruction lived. A rule already in a file, said in two sessions in
// other case and punctuation, never gets "write it down" or a draft; a request said once is only an example.
func TestSplitAndFileAdvice(t *testing.T) {
	t.Parallel()
	s := storyOf(nil, nil,
		rec("a", brokeFile("Never edit generated files", "you edited the generated file again")),
		rec("b", brokeFile("never edit generated files!", "the generated file was edited")),
		rec("c", brokeChat("keep the table as it is", "I said keep the table")))
	file, chat := s.finding("BROKE_FILE"), s.finding("BROKE_CHAT")
	if file.Sessions != 2 || chat.Sessions != 1 || file.AdviceID != "drift.BROKE_SAID.file" || chat.AdviceID != "drift.BROKE_SAID.chat" {
		t.Fatalf("split: %+v / %+v", file, chat)
	}
	if th := s.Thing(file); th.Mode != "repeat" || th.GS != 2 || s.Draft(file, th) != nil || s.Plain(file).Action != s.T("pl.BROKE_FILE.action") {
		t.Errorf("a rule in a file: %+v, %q", th, s.Plain(file).Action)
	}
	if p := s.Plain(chat); p.Action != s.T("pl.BROKE_CHAT_EX.action") {
		t.Errorf("an unrepeated chat request should say restate it in a new session: %q", p.Action)
	}
}

// One session repeating a request twice is not repetition; the example follows the score; a quote that is a link
// is never chosen; a person's quote beats an agent's reply whatever the scores.
func TestExample(t *testing.T) {
	t.Parallel()
	at := func(loc string, e ev) ev { e.Loc = loc; return e }
	s := storyOf(nil, nil, rec("a", at("U2", minor(brokeChat("use the staging database", "staging, please"))),
		at("U5", brokeChat("use the staging database", "I told you to use staging")), at("U7", brokeChat("https://example.com/spec", "read the spec link"))))
	if th := s.Thing(s.Findings[0]); th.Mode != "example" || th.Quote != "use the staging database" || th.E.Loc != "U5" {
		t.Errorf("example: %+v", th)
	}
	a, b := cite(rec("a", falseDone("")), "A2: everything is finished and checked"), cite(rec("b", minor(falseDone(""))), "U3: it is not finished")
	for _, recs := range [][]py.Value{{a, b}, {b, a}} {
		s := storyOf(nil, nil, recs...)
		if th := s.Thing(s.Findings[0]); th.By != ByUser || th.Quote != "it is not finished" {
			t.Errorf("example: %+v", th)
		}
	}
}

// The judge's words for what a request left out carry a label and no quotation marks; from two sessions on, how many
// sessions had it stands before the label.
func TestJudgesLineIsLabelled(t *testing.T) {
	t.Parallel()
	const line = "Say which currency to use."
	missing := ev{Loc: "U3", Rule: "R3b", Cause: "missing_or_ambiguous_instruction", Size: "major", Quote: "add prices", Fix: line}
	recs := []py.Value{rec("a", missing), rec("b", missing)}
	for n, lead := range map[int]string{1: "", 2: "In at least 2 sessions: "} {
		s := storyOf(nil, nil, recs[:n]...)
		labelled := s.T("th_lab.PROMPT") + ": " + line
		has(t, "md", s.Markdown(), labelled)
		has(t, "terminal", oneLine(s.Terminal("")), s.T("first_fix")+": 1. "+s.Plain(s.Top[0]).Action+" "+lead+labelled)
	}
}

// A stored grouping (theme) that spans two of a finding's sessions names the thing, with its draft rule and the person's
// stored words; a theme of events not in the report is ignored. "This rule" stands only over a rule that is shown.
func TestThemesFromGrouping(t *testing.T) {
	t.Parallel()
	recs := []py.Value{rec("a", brokeChat("수치는 출처에서만 가져와", "숫자를 지어내지 마")), rec("b", brokeChat("출처 없는 수치는 쓰지 마", "출처 없는 숫자가 또 있네"))}
	s := storyOf(nil, grouping(theme("수치는 출처에서만", "수치는 원문에 있는 것만 쓸 것.", "a#0", "b#0"), theme("gone", "", "a#0", "zzz#0")), recs...)
	chat := s.finding("BROKE_CHAT")
	th := s.Thing(chat)
	if len(s.M.Themes) != 1 || th.Mode != "theme" || th.GS != 2 || strings.Join(th.Quotes, "|") != "수치는 출처에서만 가져와|출처 없는 수치는 쓰지 마" {
		t.Fatalf("%d themes, %+v", len(s.M.Themes), th)
	}
	if d := s.Draft(chat, th); d == nil || d.Line != "수치는 원문에 있는 것만 쓸 것." || s.Plain(chat).Action != s.T("pl.BROKE_CHAT_TH.action", "file1", "CLAUDE.md") {
		t.Errorf("draft %+v under %q", d, s.Plain(chat).Action)
	}
	if act, label := s.FirstAction(); label != "수치는 출처에서만" || strings.Contains(act, label) {
		t.Errorf("first screen in theme mode: %q / %q", act, label)
	}
	has(t, "terminal", oneLine(s.Terminal("")), "The same request, in at least 2 sessions: 수치는 출처에서만")
	lacks(t, "terminal", s.Terminal(""), "“수치는 출처에서만”")
	has(t, "html", s.HTML(), `class="bq theme"`, s.T("th_by", "tool", "Claude Code", "draft", s.T("th_by_draft")))

	s = storyOf(nil, grouping(theme("수치는 출처에서만", "", "a#0", "b#0")), recs...)
	if f := s.finding("BROKE_CHAT"); s.Thing(f).Mode != "theme" || s.Plain(f).Action != s.T("pl.BROKE_CHAT.action", "file", "CLAUDE.md") {
		t.Errorf("no draft: %q", s.Plain(f).Action)
	}
	s = storyOf(nil, nil, recs...)
	if th := s.Thing(s.finding("BROKE_CHAT")); th.Mode != "example" {
		t.Errorf("without grouping: %+v", th)
	}
}

// Of a stored theme only the events of the report and of its own tool count, in two or more sessions; a rule of a file
// among them marks it. Between themes of one finding the one with more sessions is shown, then with more events, then by
// label, in whatever order they were stored.
func TestThemeValidation(t *testing.T) {
	t.Parallel()
	recs := []py.Value{rec("a", brokeChat("keep it", "kept?"), brokeChat("ask", "asked?")), rec("b", brokeFile("keep it always", "again"), brokeChat("ask me", "again")), recOf("c", "codex", "p", brokeChat("keep", "x"))}
	byID := map[string]*Event{}
	for _, r := range storyOf(nil, nil, recs...).M.Records {
		for _, e := range r.Events {
			byID[r.Key+"#"+itoa(e.Idx)] = e
		}
	}
	valid := func(ids ...string) *Theme {
		return ValidTheme(value(map[string]any{"tool": "claude", "label": "L", "events": ids}), byID)
	}
	if x := valid("claude:a#0", "claude:b#0", "claude:a#9"); x == nil || len(x.Events) != 2 || !x.InFile || x.Sessions != 2 {
		t.Errorf("unknown id dropped, mixed chat and file gives in_file: %+v", x)
	}
	if valid("claude:a#0", "codex:c#0") != nil || valid("claude:a#0", "claude:a#0") != nil {
		t.Error("a theme of one session, or with another tool's")
	}
	same := []py.Value{rec("a", brokeChat("x one", "x"), brokeChat("y one", "y")), rec("b", brokeChat("x two", "x"), brokeChat("y two", "y"))}
	zeta, alpha := theme("Zeta", "", "a#0", "b#0"), theme("Alpha", "", "a#1", "b#1")
	for _, g := range [][]py.Value{grouping(zeta, alpha), grouping(alpha, zeta)} {
		s := storyOf(nil, g, same...)
		if th := s.Thing(s.Top[0]); th.Mode != "theme" || th.Theme.Label != "Alpha" {
			t.Errorf("tie: %+v", th)
		}
	}
}

// A larger finding whose theme is small is ranked above a smaller finding whose theme is larger, and every surface says so
// in the right order: the finding's size first, then the theme inside it.
func TestThemedFixShowsFindingSize(t *testing.T) {
	t.Parallel()
	// "broke what I already said" in 6 of 10 sessions (a1-a6), "request left something out" in 4 (b1-b4)
	recs := []py.Value{rec("a1", brokeChat("keep the table", "x"), brokeChat("keep the table as it is", "x"))}
	for i, q := range []string{"do not touch the table", "ask before deleting files", "ask me before you delete", "use tabs", "write in Korean"} {
		recs = append(recs, rec("a"+itoa(i+2), brokeChat(q, "again: "+q)))
	}
	for i := range 4 {
		recs = append(recs, rec("b"+itoa(i+1), minor(leftOut("the tests must pass too, "+itoa(i), "Say it"))))
	}
	groups := grouping(theme("Keep existing tables", "Do not change existing tables.", "a1#0", "a1#1", "a2#0"), theme("Ask before deleting", "Ask before deleting files.", "a3#0", "a4#0"),
		theme("Tests must pass", "Run the tests before saying done.", "b1#0", "b2#0", "b3#0"))
	for lang, want := range map[string][]string{
		"en": {"In 6 of 10 sessions it ignored what you had said.", "The same request, in at least 2 sessions:", "Keep existing tables",
			"In 4 of 10 sessions the request left out something you wanted (all small).", "The same request, in at least 3 sessions:", "Tests must pass"},
		"ko": {"세션 10개 중 6개에서 에이전트가 내 말을 어겼습니다.", "같은 요청이 나온 세션이 적어도 2개:", "Keep existing tables",
			"세션 10개 중 4개에서 요청에 빠진 내용이 있었습니다(모두 작은 것).", "같은 요청이 나온 세션이 적어도 3개:", "Tests must pass"},
	} {
		s := newStory(Input{Records: recs, Lang: lang, Groups: groups})
		if a := s.Thing(s.Top[0]); s.Top[0].Kind != "BROKE_CHAT" || s.Top[1].Kind != "PROMPT" || a.Theme.Label != want[2] || a.GS != 2 || a.GE != 3 || s.Thing(s.Top[1]).GS != 3 {
			t.Fatalf("%s: %v, %+v", lang, sides(s.Top), a)
		}
		inOrder := func(surface, text string, parts ...string) {
			t.Helper()
			for _, p := range parts {
				_, rest, ok := strings.Cut(text, p)
				if !ok {
					t.Errorf("%s %s: %q missing or out of order", lang, surface, p)
				}
				text = rest
			}
		}
		out := surfaces(s)
		inOrder("first screen", firstScreen(s), `<div class="panel7">`, "<strong>"+want[2]+"</strong>")
		inOrder("fixes", out["html"], `id="s-fix1"`, `<p class="big">6 / 10</p>`, want[0], `<p class="tin">`+want[1], want[2], `id="s-fix2"`, `<p class="big">4 / 10</p>`, want[3], `<p class="tin">`+want[4], want[5])
		inOrder("terminal", out["terminal"], want[0], want[1]+" "+want[2])
		inOrder("markdown", out["md"], "**"+want[0]+"**", want[1], want[2], "**"+want[3]+"**", want[4], want[5])
	}
}

// A request said in chat whose rule a file already has gets the step for a rule in a file, in the title and in the
// tool's own text, and is not called a broken rule.
func TestChatRuleInAFileGetsTheFileStep(t *testing.T) {
	t.Parallel()
	th := theme("Keep tables", "", "a#0", "b#0")
	th[drift.InFileField] = true
	s := storyOf(nil, grouping(th), rec("a", brokeChat("keep the table", "I said keep it")), rec("b", brokeChat("keep it", "I said keep it")))
	f := s.finding("BROKE_CHAT")
	if f.AdviceID != "drift.BROKE_SAID.file" || s.Plain(f).Action != s.T("pl.BROKE_FILE.action") {
		t.Errorf("%s, %q", f.AdviceID, s.Plain(f).Action)
	}
	if got := s.WithinLine(f, s.Thing(f)); got != "The same request, in at least 2 sessions:" {
		t.Errorf("%q", got)
	}
}

// A theme with a member outside the period that cites a rule of a file offers no draft of that rule, unless the member was
// judged again after the grouping: then it says nothing about the theme.
func TestThemeOfAFileRuleOutsideThePeriod(t *testing.T) {
	t.Parallel()
	const rule = "Keep the table layout."
	shown := []py.Value{rec("a", brokeChat("keep the table layout", "again")), rec("b", brokeChat("keep the table layout", "again"))}
	for name, c := range map[string]struct {
		outside ev
		judged  int
		offered bool
	}{"chat": {brokeChat("keep it", "again"), 0, true}, "file": {brokeFile("keep it", "again"), 0, false}, "file, judged again": {brokeFile("keep it", "again"), 2, true}} {
		gs := drift.MarkFileRules(grouping(theme("Keep tables", rule, "a#0", "b#0", "c#0")), append([]py.Value{set(rec("c", c.outside), "ts", c.judged)}, shown...))
		if got := boxes(storyOf(nil, gs, shown...)); strings.Contains(got, rule) != c.offered {
			t.Errorf("%s: offered %q", name, got)
		}
	}
}

// The sentence over a theme counts its own sessions, rated or not; the one over the finding only the rated ones.
func TestUnratedSessionsInFixText(t *testing.T) {
	t.Parallel()
	fix := func(rated int, groups []py.Value) (*Story, *Finding) {
		recs := judged(10, 10)
		for i := range 5 {
			r := rec("m"+itoa(i), minor(leftOut("q"+itoa(i), "Say: q"+itoa(i))))
			if i >= rated {
				r = noReaction(r)
			}
			recs = append(recs, r)
		}
		s := storyOf(nil, groups, recs...)
		return s, s.finding("PROMPT")
	}
	s, f := fix(2, nil)
	if _, got := s.ThingText(f, s.Thing(f)); got != "In 2 of 12 sessions the request left out something you wanted (all small)." {
		t.Errorf("example: %q", got)
	}
	for rated, want := range map[int]string{2: "The same request, in at least 3 sessions (some not rated):", 0: "The same request, in at least 3 sessions:"} {
		if s, f = fix(rated, grouping(theme("Tests must pass", "Run the tests.", "m0#0", "m1#0", "m2#0"))); s.WithinLine(f, s.Thing(f)) != want {
			t.Errorf("%d rated: %q", rated, s.WithinLine(f, s.Thing(f)))
		}
	}
}

// A sentence the judge wrote is offered to copy only when at least two sessions needed it. A one-off is only an example,
// with no copy box.
func TestDraftsOnlyWhenRepeated(t *testing.T) {
	t.Parallel()
	const once, again = "Say which currency to use.", "State the target browser before building."
	got := boxes(storyOf(nil, nil, rec("a", leftOut("add it", once)), rec("b", leftOut("add it", again)), rec("c", leftOut("add it", again))))
	has(t, "drafts", got, again)
	lacks(t, "drafts", got, once)
	s := storyOf(nil, nil, rec("a", leftOut("add it", once), leftOut("add it", once)))
	has(t, "example", s.Markdown(), once)
	if got := boxes(s); got != "" {
		t.Errorf("twice in one session: %q offered", got)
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
	for name, c := range map[string]struct {
		a, b   ev
		groups []py.Value
	}{"judge": {leftOut("add it", line), leftOut("add it", line), nil}, "person": {brokeChat(line, "again"), brokeChat(line, "again"), nil},
		"theme": {brokeChat("do the worktree step", "again"), brokeChat("prepare the worktree", "again"), grouping(theme("Set up worktrees", line+".", "a#0", "b#0"))}} {
		s := storyOf(nil, c.groups, rec("a", c.a), rec("b", c.b))
		lacks(t, name, boxes(s), ".env")
		if th := s.Thing(s.Top[0]); th != nil && th.Mode != "example" {
			t.Errorf("%s: %+v", name, th)
		}
	}
}

// Under a theme stand only quotes that say its request: an event's only quote, or of several the one that shares words
// with the theme's label. With a rule of a file beside it, one shared word is not enough.
func TestThemeQuotesSayTheRequest(t *testing.T) {
	t.Parallel()
	own := func(instr string, said ...string) *Event {
		return &Event{Rec: &Record{}, Rule: "R2a", InstrLoc: "U1", InstrQuote: instr, mine: said}
	}
	file := func(said string) *Event {
		return &Event{Rec: &Record{}, Rule: "R2a", InstrLoc: "I1", InstrQuote: "Leave migrations alone.", mine: []string{said}}
	}
	const label, about = "Leave existing migrations unchanged", "leave existing migrations as they are"
	for name, c := range map[string]struct {
		evs  []*Event
		want string
	}{
		"the only quote":               {[]*Event{own("", "I told you not to touch those")}, "I told you not to touch those"},
		"the one about it, of two":     {[]*Event{own("Applied migrations stay as they are", "Put 0009 back")}, "Applied migrations stay as they are"},
		"the closest one":              {[]*Event{own("Run the migrations", about)}, about},
		"none about it, of two":        {[]*Event{own("Add a column", "Put 0009 back")}, ""},
		"beside a rule, not about it":  {[]*Event{file("Put 0009 back")}, ""},
		"beside a rule, one word":      {[]*Event{file("Which migrations ran?")}, ""},
		"beside a rule, about it":      {[]*Event{file(about)}, about},
		"a pasted review":              {[]*Event{{Rec: &Record{}, Rule: "R4", mine: []string{about}}}, ""},
		"the closest first, each once": {[]*Event{own("", "not again"), own(about, "x"), own("", "not again")}, about + "|not again"},
	} {
		if got := strings.Join(themeQuotes(label, c.evs, 3), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A theme card whose label is its draft rule keeps what the person said; the draft stands apart, as for other themes.
func TestThemeNamedLikeItsDraft(t *testing.T) {
	t.Parallel()
	s := storyOf(nil, grouping(theme("Keep the table layout", "Keep the table layout.", "a#0", "b#0")), rec("a", brokeChat("leave the table as it is", "again")), rec("b", brokeChat("the table layout is final", "again")))
	_, h, _ := strings.Cut(s.HTML(), `id="s-fix1"`)
	h, _, _ = strings.Cut(h, `class="ev6"`)
	for _, want := range []string{`<p class="tlabel">Keep the table layout</p>`, `<p class="tq">“leave the table as it is”</p>`, `<p class="tq">“the table layout is final”</p>`, `<pre>Keep the table layout.</pre>`} {
		if n := strings.Count(h, want); n != 1 {
			t.Errorf("%q %d times", want, n)
		}
	}
}

// "In your words" under a theme holds only the person's words: not the sentence the judge suggests, not a rule of an
// instruction file, not an agent's reply; with none of theirs the block is left out.
func TestThemeQuotesAreThePersons(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]ev{"prompt": leftOut("", "Say which currency."), "file": brokeFile("Never edit generated files", "")} {
		for quote, want := range map[string]string{"U3: I meant prices in euros": "I meant prices in euros", "A4: done with prices in euros": ""} {
			s := storyOf(nil, grouping(theme("Prices in euros", "", "a#0", "b#0")), cite(rec("a", e), quote), cite(rec("b", e), "A2: I used dollars"))
			if th := s.Thing(s.Top[0]); th.Mode != "theme" || strings.Join(th.Quotes, "|") != want {
				t.Fatalf("%s: %+v", name, th)
			}
			for form, out := range files(s) {
				if strings.Contains(out, s.T("th_words")) != (want != "") {
					t.Errorf("%s %s, %q: the quote block", name, form, quote)
				}
			}
		}
	}
}

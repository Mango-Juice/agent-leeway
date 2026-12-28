package drift

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// claudeTables are the tables of one Claude Code session with these records, a minute apart from 2026-01-15T09:00Z.
func claudeTables(t *testing.T, recs ...string) *pipeline.Tables {
	t.Helper()
	var b strings.Builder
	for i, r := range recs {
		fmt.Fprintf(&b, "{\"sessionId\":\"s\",\"timestamp\":\"2026-01-15T09:%02d:00Z\",%s}\n", i, r)
	}
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := logs.ParseClaude(p)
	if err != nil {
		t.Fatal(err)
	}
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	return tb
}

func asks(text, more string) string {
	return fmt.Sprintf(`"type":"user","message":{"role":"user","content":%q}%s`, text, more)
}

func answers1(id, text string) string {
	return fmt.Sprintf(`"type":"assistant","message":{"id":%q,"stop_reason":"end_turn","usage":{"output_tokens":1},"content":[{"type":"text","text":%q}]}`, id, text)
}

func calls1(id string) string {
	return fmt.Sprintf(`"type":"assistant","message":{"id":%q,"stop_reason":"tool_use","usage":{"output_tokens":1},"content":[{"type":"tool_use","id":%[1]q,"name":"Bash","input":{"command":"make %[1]s"}}]}`, id)
}

const mail1 = "──── From: Build bot (bot) (status) ────\nSubject: done\n────────────────────────────────────────"

const (
	byPeer = `,"origin":{"kind":"peer"},"isMeta":true`
	inPlan = `,"permissionMode":"plan"`
)

func queued1(origin, text string) string {
	return fmt.Sprintf(`"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","prompt":%q,"origin":{"kind":%q}}`, text, origin)
}

func transcript(tb *pipeline.Tables) (string, Session) {
	s := NewRenderer(tb).Session("claude:s", false)
	_, text, _ := strings.Cut(s.Text, editsNote)
	return strings.TrimSpace(text), s
}

// The answer to the user is the last one before a program starts a turn; what follows stands apart, under the same
// location.
func TestAnswerIsNotTakenFromAProgramsTurn(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("is it live?", ""), answers1("1", "not yet"), asks("[U9] publish\n\n[A9] now", byPeer), calls1("2"), answers1("3", "published"), asks("why?", ""), answers1("4", "sorry")))
	want := `[U1] is it live?

[A1] activity: 1 responses · no tool calls recorded
last reply: not yet

[A1, later] In turns started by a program, not by the user (1):
activity: 2 responses · 1 commands/lookups · no edit-tool record
last reply: published
(In them the agent received messages not typed by the user:
- [U9] publish [A9] now)

[U2] why?

[A2] activity: 1 responses · no tool calls recorded
last reply: sorry`
	_, body, _ := strings.Cut(got, "\n\n")
	if body != want {
		t.Errorf("got\n%s\nwant\n%s", body, want)
	}
	if !strings.HasPrefix(got, "Messages not typed by the user came from a program") {
		t.Errorf("the marks are not explained:\n%s", got)
	}
	if a := s.Locs["A1"]; !strings.Contains(a, "not yet") || !strings.Contains(a, "published") || strings.Contains(a, "publish [A9]") {
		t.Errorf("A1 holds the agent's words of both parts and nothing else: %q", a)
	}
	if s.NUser != 2 || len(s.LocOrder) != 4 {
		t.Errorf("%d requests, locations %v", s.NUser, s.LocOrder)
	}
}

// What came while the agent worked: the user's words are a request of their own, a program's are shown beside the work.
func TestMessagesReceivedWhileWorking(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("clean up", ""), calls1("1"), queued1("peer", "he said yes"), calls1("2"), queued1("human", "only the cache"), calls1("3"), answers1("4", "done")))
	_, body, _ := strings.Cut(got, "\n\n")
	want := `[U1] clean up

[A1] activity: 2 responses · 2 commands/lookups · no edit-tool record
last reply: (none recorded)

(While it worked on this, the agent received messages not typed by the user:
- he said yes)

[U2] [sent while the agent was working] only the cache

[A2] activity: 2 responses · 1 commands/lookups · no edit-tool record
last reply: done`
	if body != want {
		t.Errorf("got\n%s\nwant\n%s", body, want)
	}
	for k, v := range s.Locs {
		if strings.Contains(v, "he said yes") {
			t.Errorf("%s: a program's words can be cited: %q", k, v)
		}
	}
}

func TestPlanModeAndInterrupt(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("think first", inPlan), calls1("1"), asks("[Request interrupted by user]", ""), asks("ping", byPeer), answers1("2", "pong"), asks("go", "")))
	for _, want := range []string{"[plan mode]: the user sent", "[U1] [plan mode] think first", "(the user interrupted the agent)\n\n[A1, later] In turns", "[U2] go"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if !strings.Contains(s.Locs["A1"], "pong") {
		t.Errorf("A1: %q", s.Locs["A1"])
	}
}

// Before the first request there is no location to name.
func TestProgramTurnBeforeTheFirstRequest(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("[Request interrupted by user]", ""), asks("ping", byPeer), answers1("1", "pong"), asks("go", ""), answers1("2", "done")))
	if strings.Contains(got, "A0") || !strings.Contains(got, "\n\nIn turns started by a program") || len(s.LocOrder) != 2 || len(s.Locs) != 2 {
		t.Errorf("locations %v in\n%s", s.Locs, got)
	}
}

func TestManyMessagesAreShort(t *testing.T) {
	recs := []string{asks("watch it", ""), answers1("0", "ok")}
	for i := range 20 {
		recs = append(recs, asks(fmt.Sprintf("beat %d %s", i, strings.Repeat("x", 3000)), byPeer), answers1(fmt.Sprint("r", i), "nothing"))
	}
	got, _ := transcript(claudeTables(t, recs...))
	if !strings.Contains(got, "(20):") || !strings.Contains(got, "the last 5 of 20:\n- beat 15 ") || len(got) > 4000 {
		t.Errorf("%d bytes:\n%s", len(got), got)
	}
}

// A judgment stands unless its session reads differently since, in what the judge could have read then.
func TestOnlyChangedInputsAreJudgedAgain(t *testing.T) {
	late := float64(time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC).Unix())
	early := float64(time.Date(2026, 1, 15, 9, 1, 30, 0, time.UTC).Unix())
	plain := []string{asks("a", ""), answers1("1", "b"), asks("c", ""), answers1("2", "d")}
	for _, c := range []struct {
		name  string
		recs  []string
		ts    float64
		rules string
		up    bool
	}{
		{"nothing special", plain, late, "", false},
		{"a program's turn", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, late, "", true},
		{"a program's turn after the check", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, early, "", false},
		{"judged with it", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d")}, late, `,"input_rules":2`, false},
		{"a program's turn before the user came", []string{asks("p", byPeer), answers1("1", "b"), asks("a", ""), answers1("2", "d")}, late, "", false},
		{"typed while working", []string{asks("a", ""), calls1("1"), queued1("human", "yes"), answers1("2", "d")}, late, "", true},
		{"plan mode", []string{asks("a", inPlan), answers1("1", "b")}, late, "", true},
		{"a later request in plan mode, stamped before the result was made", []string{asks("a", ""), answers1("1", "b"), asks("c", inPlan)}, late, `,"n_user":1`, false},
		{"a request in plan mode that was read, stamped by a clock that is ahead", []string{asks("a", ""), answers1("1", "b"), asks("c", inPlan)}, early, `,"n_user":2`, true},
		{"a program's turn in what was read, by a clock that is ahead", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d"), asks("c", "")}, early, `,"n_user":2`, true},
		{"a program's turn after the last request, before the result was made", []string{asks("a", ""), answers1("1", "b"), asks("p", byPeer), answers1("2", "d"), asks("c", "")}, late, `,"n_user":1`, true},
		{"a mail had a number", []string{asks("a", ""), answers1("1", "b"), asks(mail1, ""), answers1("2", "d")}, early, `,"n_user":2`, true},
		{"work and a request of one time", []string{asks("a", ""), answers1("1", "b"), answers1("2", "d"), asks("c", "") + atMinute(2)}, late, `,"n_user":2`, true},
		{"a part of the log is gone", plain, late, `,"input_rules":2,"n_user":3`, true},
	} {
		cache := t.TempDir()
		if err := os.MkdirAll(filepath.Join(cache, "drift"), 0o755); err != nil {
			t.Fatal(err)
		}
		rec := fmt.Sprintf(`{"run_id":"claude:s|claude:x|v+t3|h","key":"claude:s","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":%f,"derived":"as_intended","out":{"events":[]}%s}`, c.ts, c.rules)
		if err := os.WriteFile(ResultsPath(cache), []byte(rec+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tb := claudeTables(t, c.recs...)
		recs := NewCopies(tb).LoadResults(cache)
		sel := []Selected{{Key: "claude:s"}}
		if up := len(Latest(recs)) == 0; up != c.up || (len(DoneIDs(recs)) == 0) != c.up || (len(DoneIDsExact(recs)) == 0) != c.up || (Outdated(recs, sel) == 1) != c.up {
			t.Errorf("%s: given up %v, want %v (done %v, outdated %d)", c.name, up, c.up, DoneIDs(recs), Outdated(recs, sel))
		}
	}
}

// One rule for what the window counts: the finding by the user's message it is about, the session by what the user wrote
// in the window after the agent had worked.
func TestOnlyTheWindowCounts(t *testing.T) {
	start := time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC) // convo's, a minute per item
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	const talk = "U:a 1 U:b 2 U:c 3" // U1 at 0, U2 at 2, U3 at 4
	for _, c := range []struct {
		name     string
		script   string
		from, to int
		events   []string
		noReact  bool
		left     string
		verdict  string
		base     bool
	}{
		{"all of it", talk, 0, 10, []string{"U1", "U3"}, false, "U1 U3", "minor_drift", true},
		{"a problem before the window", talk, 1, 10, []string{"U1", "U3"}, false, "U3", "minor_drift", true},
		{"only problems before it", talk, 3, 10, []string{"U1", "A2"}, false, "", "as_intended", true},
		{"a place the log does not have", talk, 1, 10, []string{"U8", "I1"}, false, "", "as_intended", true},
		{"the same with every message in the window", talk, 0, 10, []string{"U8"}, false, "U8", "minor_drift", true},
		{"a problem after the window", talk, 0, 3, []string{"U3"}, false, "", "as_intended", true},
		{"only the first request is in it: no reaction", talk, 0, 1, nil, false, "", "undeterminable", false},
		{"the agent had done nothing yet", "U:a U:b 1 U:c", 0, 2, nil, false, "", "undeterminable", false},
		{"an interrupt is no message", "U:a 1 X U:b", 0, 3, []string{"U1"}, false, "U1", "minor_drift", false},
		{"the judge saw no reaction", talk, 1, 10, []string{"U3"}, true, "U3", "minor_drift", false},
	} {
		tb := pipeline.FromFiles([]*logs.File{convo("a", 0, c.script)})
		tb.Build()
		cp := NewCopies(tb)
		stored := result("a", c.noReact, c.events...)
		before := py.Dumps(stored)
		got, _ := cp.Results([]py.Value{stored}, Select(tb, at(c.from), at(c.to), nil, "", true, 0))
		if len(got) != 1 {
			t.Errorf("%s: %d records", c.name, len(got))
			continue
		}
		r := got[0]
		var left []string
		for i, e := range eventsOf(r.Get("out")) {
			left = append(left, e.Get("loc").S)
			if j := EventIdx(e, i); c.events[j] != e.Get("loc").S {
				t.Errorf("%s: %s is said to be event %d", c.name, e.Get("loc").S, j)
			}
		}
		if strings.Join(left, " ") != c.left {
			t.Errorf("%s: %v left; want %q", c.name, left, c.left)
		}
		v := r.Get("derived").S
		if c.from > 0 || c.to < 10 { // else as stored
			if v != c.verdict {
				t.Errorf("%s: %s, want %s", c.name, v, c.verdict)
			}
			if b := InBase(r.Get("out").Get("no_user_reaction").Truthy(), v); b != c.base {
				t.Errorf("%s: counts %v, want %v", c.name, b, c.base)
			}
		}
		if py.Dumps(stored) != before {
			t.Errorf("%s: the stored record was changed", c.name)
		}
	}
}

// A result that read none of what the user wrote in the window is none of the window's; one that read a part stands, and
// is counted as gone on.
func TestSessionThatWentOnAfterItsCheck(t *testing.T) {
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, "U:a 1 U:b 2 U:c 3")}) // U1 at 0, U2 at 2, U3 at 4
	tb.Build()
	cp := NewCopies(tb)
	for _, c := range []struct{ read, from, stands, wentOn int }{
		{1, 0, 1, 1}, {1, 1, 0, 0}, {2, 1, 1, 1}, {3, 1, 1, 0},
		{1, 9, 1, 0}, // nothing of the user is in the window
	} {
		r := result("a", false)
		r.O.Set("n_user", py.Value{K: py.Int, I: int64(c.read)})
		from := time.Date(2026, 1, 15, 9, c.from, 0, 0, time.UTC)
		got := cp.ReadSince([]py.Value{r}, from, fxNow)
		if n := cp.WentOn(got, Select(tb, from, fxNow, nil, "", true, 0)); len(got) != c.stands || n != c.wentOn {
			t.Errorf("%d read, from minute %d: %d results and %d gone on, want %d and %d", c.read, c.from, len(got), n, c.stands, c.wentOn)
		}
	}
}

// A quote is not shown as the person's words when it stands only in what they pasted, nor as the request before an
// action that may answer a program instead.
func TestQuotesNotShownAsTheirs(t *testing.T) {
	f := convo("a", 0, "U:x 1 U:deploy 2 3 U:c 4")
	f.Turns[0].Text = "See this: <pasted_content id=\"7\">the total is wrong</pasted_content> and answer it"
	f.Notes = []logs.Note{{TS: f.Steps[2].TS, Kind: logs.NoteProgram, Text: "a job has ended", Starts: true}}
	f.Steps[2].TS++
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	cp := NewCopies(tb)
	for _, c := range []struct {
		rule, loc, quote, also string
		not                    bool
	}{
		{"R3a", "U1", "the total is wrong", "A1", true}, {"R3a", "U1", "and answer it", "A1", false},
		{"R3a", "U1", "“the total is wrong”", "A1", true}, {"R4", "U1", "the total is wrong", "A1", false},
		{"R6b", "U2", "deploy", "A2", true}, {"R6b", "U2", "deploy", "A1", false}, {"R2a", "U2", "deploy", "A2", false},
		{"R6b", "U3", "c", "A3", false},
		{"R6b", "A2", "deploy", "A2", true}, {"R6b", "A2", "deploy", "A1", false}, {"R2a", "A2", "deploy", "A2", false}, {"R6b", "A3", "c", "A3", false},
	} {
		r, err := py.Loads(fmt.Sprintf(`{"key":"claude:a","tool":"claude","out":{"events":[{"loc":%q,"rule":%q,"evidence":[{"loc":%[5]q,"quote":%[3]q},{"loc":%[4]q,"quote":"done"}]},{"loc":"U1","rule":"R3a","instruction":{"loc":%[5]q,"quote":%[3]q},"evidence":[{"loc":"U2","quote":"deploy"},{"loc":"A2","quote":"done"}]}]}}`, c.loc, c.rule, c.quote, c.also, "U"+c.loc[1:]))
		if err != nil {
			t.Fatal(err)
		}
		evs := eventsOf(cp.forReport(r).Get("out"))
		if in, reply := evs[1].Get("instruction"), listOf(evs[1].Get("evidence"))[0]; in.Get(NotShownField).Truthy() != strings.Contains(c.quote, "total") || reply.Get(NotShownField).Truthy() {
			t.Errorf("%+v: the request before it or the reply after it: %s", c, py.Dumps(evs[1]))
		}
		q := listOf(evs[0].Get("evidence"))
		if q[0].Get(NotShownField).Truthy() != c.not || q[1].Get(NotShownField).Truthy() {
			t.Errorf("%+v: %s", c, py.Dumps(q[0]))
		}
	}
}

// A place that only locs names, by its answer, is a place of the problem too.
func TestRequestOfAnotherPlace(t *testing.T) {
	f := convo("a", 0, "U:b 1 U:deploy 2 3 U:c 4")
	f.Notes = []logs.Note{{TS: f.Steps[2].TS, Kind: logs.NoteProgram, Text: "a job has ended", Starts: true}}
	f.Steps[2].TS++
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	for locs, not := range map[string]bool{`["U1","A2"]`: true, `["U1","A3"]`: false} {
		r, err := py.Loads(`{"key":"claude:a","tool":"claude","out":{"events":[{"loc":"U1","locs":` + locs + `,"rule":"R6b","evidence":[{"loc":"U2","quote":"deploy"},{"loc":"A2","quote":"done"}]}]}}`)
		if err != nil {
			t.Fatal(err)
		}
		if q := listOf(eventsOf(NewCopies(tb).forReport(r).Get("out"))[0].Get("evidence"))[0]; q.Get(NotShownField).Truthy() != not {
			t.Errorf("%s: %s", locs, py.Dumps(q))
		}
	}
}

// An interrupt has no number: what a program started after it still belongs to the answer before it (A1).
func TestRequestBeforeAnInterrupt(t *testing.T) {
	for script, not := range map[string]bool{"U:deploy 1 X 2 U:c 3": true, "U:deploy 1 U:x 2 U:c 3": false} {
		f := convo("a", 0, script)
		f.Notes = []logs.Note{{TS: f.Steps[1].TS - 1, Kind: logs.NoteProgram, Text: "a job has ended", Starts: true}}
		tb := pipeline.FromFiles([]*logs.File{f})
		tb.Build()
		r, err := py.Loads(`{"key":"claude:a","tool":"claude","out":{"events":[{"loc":"U1","rule":"R6b","evidence":[{"loc":"U1","quote":"deploy"},{"loc":"A1","quote":"done"}]}]}}`)
		if err != nil {
			t.Fatal(err)
		}
		if q := listOf(eventsOf(NewCopies(tb).forReport(r).Get("out"))[0].Get("evidence"))[0]; q.Get(NotShownField).Truthy() != not {
			t.Errorf("%s: %s", script, py.Dumps(q))
		}
	}
}

// The records the report gets say it: a pasted text is no quote of theirs, a quote from inside a sentence is cut, and a
// problem has the time of its message.
func TestResultsSayWhatTheReportNeeds(t *testing.T) {
	f := convo("a", 0, "U:x 1 U:b 2")
	f.Turns[0].Text = "See this: <pasted_content id=\"7\">the total is wrong</pasted_content>\nand answer it"
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	r, err := py.Loads(`{"key":"claude:a","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":1,"derived":"agent_drift","out":{"events":[{"loc":"U1","rule":"R3a","cause":"agent_error","size":"major",
		"evidence":[{"loc":"U1","quote":"the total is wrong"},{"loc":"U1","quote":"and answer it"},{"loc":"U1","quote":"answer it"},
		{"loc":"A1","quote":"answer it"}]}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := NewCopies(tb).Results([]py.Value{r}, Select(tb, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), fxNow, nil, "", true, 0))
	e := eventsOf(got[0].Get("out"))[0]
	q := listOf(e.Get("evidence"))
	if !q[0].Get(NotShownField).Truthy() || q[1].Get(NotShownField).Truthy() || q[1].Get(CutField).Truthy() || !q[2].Get(CutField).Truthy() ||
		q[3].Get(CutField).Truthy() || q[3].Get(NotShownField).Truthy() {
		t.Errorf("quotes: %s", py.Dumps(e))
	}
	if at := e.Get(SaidAtField); at.I != f.Turns[0].TS || at.I == 0 {
		t.Errorf("time: %s", py.Dumps(at))
	}
}

func TestStartsInside(t *testing.T) {
	const text = "/plan Add a page. Then, if there is\n  time, a menu\n- \"Keep\" the title\n2) 표는 그대로 둬. 제목만 고쳐줘 [image] look here"
	for q, want := range map[string]bool{
		"/plan Add a page": false, "Add a page.": false, "Then, if there": false, "if there is time, a menu": true, "time, a menu": false,
		"Keep\" the title": false, "the title": true, "표는 그대로 둬": false, "그대로 둬": true, "“제목만 고쳐줘”": false, "look here": true,
		"not in the text": false, "": false, "a page. Then": true,
	} {
		if got := startsInside(text, py.String(q)); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	for _, c := range []struct {
		text, quote string
		want        bool
	}{
		{"Do not (ever) delete the tests", "delete the tests", true}, {"Do not touch [the page](x.md) or change it", "or change it", true},
		{"Never do this: delete the tests", "delete the tests", true}, {"[$plan](/x/plan.md) add a page", "add a page", false},
		{"[bug] Rename it", "Rename it", false}, {"<ide_opened_file>a.go</ide_opened_file> fix it", "fix it", false}, {"[image] [browser page context] look here", "look here", false},
		{"Do not use [image] or change it", "or change it", true}, {"[the page](x.md) must stay", "must stay", true}, {"[answered the agent's question] Pick a color → blue and red", "blue and red", false},
		{"**Add a page.** Then a menu", "Then a menu", false}, {"表は残して。題名だけ", "題名だけ", false}, {"Hm… add a page", "add a page", false},
		{"<b>Do not</b> delete the tests", "delete the tests", true}, {"Do not rename a → delete the tests", "delete the tests", true}, {"_Add a page._ Then a menu", "Then a menu", false},
		{"(Add a page.) Then a menu", "Then a menu", false}, {"해줘~ 제목도", "제목도", false}, {"1. **Add** a page", "Add** a page", false},
	} {
		if got := startsInside(c.text, py.String(c.quote)); got != c.want {
			t.Errorf("%q in %q: %v", c.quote, c.text, got)
		}
	}
}

// Of a problem that came up again and again only the times in the window count, for its place and for its size; the
// other lists of the answer follow the same rule.
func TestRepeatedProblemAcrossTheWindow(t *testing.T) {
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, "U:a 1 U:b 2 U:c 3 U:d 4")})
	tb.Build()
	from := time.Date(2026, 1, 15, 9, 3, 0, 0, time.UTC) // U3 and U4 are in it
	v, err := py.Loads(`{"key":"claude:a","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":1,"derived":"agent_drift","settings":{"S1":{"name":"repeats","value":"3"}},"out":{
		"events":[{"loc":"U1","locs":["U1","U2","A3","U4"],"cause":"agent_error","cause_group":"g","size":"minor"}],
		"defect_reports":[{"loc":"U1"},{"loc":"U4"}],"weak_signals":[{"loc":"U2"}],"intent_changes":[{"loc":"U3"}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := NewCopies(tb).Results([]py.Value{v}, Select(tb, from, fxNow, nil, "", true, 0))
	out := got[0].Get("out")
	e := eventsOf(out)[0]
	if s := e.Get("loc").S + py.Dumps(e.Get("locs")) + e.Get(JudgedLocField).S; s != `A3["A3", "U4"]U1` || got[0].Get("derived").S != "minor_drift" {
		t.Errorf("%s, %s", s, got[0].Get("derived").S)
	}
	if a, b, c := len(listOf(out.Get("defect_reports"))), len(listOf(out.Get("weak_signals"))), len(listOf(out.Get("intent_changes"))); a != 1 || b != 0 || c != 1 {
		t.Errorf("%d defects, %d weak signals, %d changes; want 1, 0, 1", a, b, c)
	}
}

// The logs of some sessions give no response and no call a time: what the judge said of the user's reaction stands.
func TestReactionWithoutKnownWork(t *testing.T) {
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, "U:a U:b U:c")})
	tb.Build()
	got, _ := NewCopies(tb).Results([]py.Value{result("a", false)}, Select(tb, time.Date(2026, 1, 15, 9, 1, 0, 0, time.UTC), fxNow, nil, "", true, 0))
	if got[0].Get("derived").S != "as_intended" {
		t.Errorf("%s", got[0].Get("derived").S)
	}
}

// What a sub-agent is told changes nothing the judge reads.
func TestSubAgentsMessagesChangeNothing(t *testing.T) {
	main, sub := convo("a", 0, "U:a 1 U:b"), convo("sub", 1, "2 3")
	sub.Thread.SessionID, sub.Thread.Source = main.Thread.SessionID, logs.Some("subagent")
	sub.Turns = []logs.Turn{{TS: sub.Thread.Start, Kind: "human", Text: "mail", Noted: true}}
	sub.Notes = []logs.Note{{TS: sub.Thread.Start, Kind: logs.NoteProgram, Starts: true}}
	tb := pipeline.FromFiles([]*logs.File{main, sub})
	tb.Build()
	if c := NewCopies(tb).changed; len(c) != 0 {
		t.Errorf("changed: %v", c)
	}
}

// What the user wrote after the check says nothing about the session: the judge did not read it.
func TestMessagesAfterTheCheckAreNoReaction(t *testing.T) {
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, "U:a 1 U:b 2 U:c 3 U:d 4")})
	tb.Build()
	sel := Select(tb, time.Date(2026, 1, 15, 9, 3, 0, 0, time.UTC), fxNow, nil, "", true, 0) // U3 and U4
	for read, want := range map[int64]string{2: "undeterminable", 3: "as_intended", 4: "as_intended"} {
		r := withField(result("a", false, "U2"), "n_user", py.Value{K: py.Int, I: read})
		got, _ := NewCopies(tb).Results([]py.Value{r}, sel)
		if v := got[0].Get("derived").S; v != want {
			t.Errorf("%d messages read: %s, want %s", read, v, want)
		}
	}
}

// A mail the agent never acted on is no message now, but had a number before: a judgment made then is given up.
func TestIdleMailHadANumber(t *testing.T) {
	f := convo("a", 0, "U:a 1 U:mail U:b 2")
	f.Turns[1].Noted = true
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	if c := NewCopies(tb).changed; c["claude:a"].at.ts != f.Turns[1].TS {
		t.Errorf("changed: %v", c)
	}
}

// Calls show that the agent worked where no response is recorded.
func TestCallsAreWork(t *testing.T) {
	f := convo("a", 0, "U:a U:b")
	f.Calls = []logs.Call{{TS: f.Turns[1].TS + 1, Kind: "exec"}}
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	got, _ := NewCopies(tb).Results([]py.Value{result("a", false)}, Select(tb, time.Unix(0, f.Turns[1].TS), fxNow, nil, "", true, 0))
	if v := got[0].Get("derived").S; v != "undeterminable" {
		t.Errorf("%s: no message came after the agent's work", v)
	}
}

// fromU3 is the record as a report counts it whose window starts at 09:03: in fourTurns, with the third request.
func fromU3(t *testing.T, script, rec string) py.Value {
	t.Helper()
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, script)})
	tb.Build()
	v, err := py.Loads(rec)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := NewCopies(tb).Results([]py.Value{v}, Select(tb, time.Date(2026, 1, 15, 9, 3, 0, 0, time.UTC), fxNow, nil, "", true, 0))
	return got[0]
}

const fourTurns = "U:a 1 U:b 2 U:c 3 U:d 4"

func oneEvent(ver, event string) string {
	return `{"key":"claude:a","tool":"claude","tier":"claude:x","rubric_version":"` + ver + `","ts":1,"derived":"agent_drift","settings":{"S1":{"name":"repeats","value":"3"}},"out":{"events":[` + event + `]}}`
}

// A size that came from the number of times is worked out again for the times in the window; one that did not stays.
func TestSizeOfARepeatedProblemInTheWindow(t *testing.T) {
	const more = `,{"loc":"U4","cause":"agent_error","cause_group":"g","size":"major","escalated":true}`
	for _, c := range []struct{ name, event, want string }{
		{"once in it", `{"loc":"U1","locs":["U1","U2","U3"],"cause":"agent_error","cause_group":"g","size":"major","escalated":true,"irreversible_harm":"no"}`, "minor_drift"},
		{"three times in it", `{"loc":"U1","locs":["U1","U3","A3","U4"],"cause":"agent_error","cause_group":"g","size":"major","escalated":true}`, "agent_drift"},
		{"pointed out three times, once in it", `{"loc":"U1","locs":["U1","U2","U3"],"corrected_at":["U1","U2","U3"],"cause":"agent_error","cause_group":"g","size_reason":"none","size":"minor"}`, "minor_drift"},
		{"pointed out three times in it", `{"loc":"U1","locs":["U1","U3","U4","U5"],"corrected_at":["U3","U4","U5"],"cause":"agent_error","cause_group":"g","size_reason":"none","size":"minor"}`, "agent_drift"},
		{"major by itself", `{"loc":"U1","locs":["U1","U3"],"cause":"agent_error","cause_group":"g","size":"major","escalated":false}`, "agent_drift"},
		{"hard to undo", `{"loc":"U1","locs":["U1","U3"],"cause":"agent_error","cause_group":"g","size":"major","escalated":true,"irreversible_harm":"yes"}`, "agent_drift"},
		{"its fellows were before it", `{"loc":"U1","locs":["U1","U2"],"cause":"agent_error","cause_group":"g","size":"major","escalated":true}` + more, "minor_drift"},
		{"another problem was before it", `{"loc":"U1","cause":"agent_error","cause_group":"other","size":"minor"}` + more, "agent_drift"},
	} {
		if r := fromU3(t, fourTurns+" U:e 5", oneEvent("v+t3", c.event)); r.Get("derived").S != c.want {
			t.Errorf("%s: %s, want %s", c.name, r.Get("derived").S, c.want)
		}
	}
}

// A problem of the window is not shown with what the user said about it before the window.
func TestQuotesOfPlacesLeftOut(t *testing.T) {
	r := fromU3(t, fourTurns, oneEvent("v+t3", `{"loc":"U1","locs":["U1","U3"],"cause":"agent_error","size":"minor","evidence":[{"loc":"U1","quote":"old"},{"loc":"A1","quote":"old too"},{"loc":"I1","quote":"rule"},{"loc":"U3","quote":"new"}]},
		{"loc":"U4","cause":"agent_error","size":"minor","evidence":[{"loc":"U2","quote":"what was asked"},{"loc":"U4","quote":"no"}]}`))
	var got []string
	for _, e := range eventsOf(r.Get("out")) {
		for _, q := range listOf(e.Get("evidence")) {
			got = append(got, q.Get("quote").S)
		}
	}
	if s := strings.Join(got, ","); s != "rule,new,what was asked,no" {
		t.Errorf("quotes %s", s)
	}
}

// A judgment that is given up for what it found stays given up when that lies outside the window.
func TestGivenUpStaysGivenUpInTheWindow(t *testing.T) {
	if r := fromU3(t, fourTurns, oneEvent("v+t2", `{"loc":"U1","rule":"R6c","cause":"agent_error","size":"major"}`)); !GivenUp(r) || len(Latest([]py.Value{r})) != 0 {
		t.Errorf("shown as %s", r.Get("derived").S)
	}
}

// Without a known time of the agent's work, a message of the window that the judge read is still needed.
func TestUnreadMessagesWithoutKnownWork(t *testing.T) {
	for read, want := range map[string]string{"3": "undeterminable", "4": "as_intended"} { // U4 is the window's only one
		if r := fromU3(t, "U:a U:b U:c U:d", strings.Replace(oneEvent("v+t3", ""), `"ts":1`, `"ts":1,"n_user":`+read, 1)); r.Get("derived").S != want {
			t.Errorf("%s read: %s, want %s", read, r.Get("derived").S, want)
		}
	}
}

func atMinute(m int) string { return fmt.Sprintf(`,"timestamp":"2026-01-15T09:%02d:00Z"`, m) }

// What the log has at one time is taken in the order of the file.
func TestOneTimeInFileOrder(t *testing.T) {
	got, _ := transcript(claudeTables(t, asks("draft a plan", inPlan), answers1("1", "a plan")+atMinute(0), asks("do it", "")+atMinute(0), answers1("2", "zz done")+atMinute(0), asks("ping", byPeer)+atMinute(0), answers1("3", "aa pong")+atMinute(0)))
	_, got, _ = strings.Cut(got, "\n\n")
	want := `[U1] [plan mode] draft a plan

[A1] activity: 1 responses · no tool calls recorded
last reply: a plan

[U2] do it

[A2] activity: 1 responses · no tool calls recorded
last reply: zz done

[A2, later] In turns started by a program, not by the user (1):
activity: 1 responses · no tool calls recorded
last reply: aa pong
(In them the agent received messages not typed by the user:
- ping)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The reference has no order at one time: a spot there is only a time.
func TestSpotOfTheReference(t *testing.T) {
	a, b := spot{1, "a", 1}, spot{1, "a", 2}
	if !a.before(b) || b.before(a) || a.before(spot{1, "b", 2}) {
		t.Error("one file's lines have an order at one time, two files' have none")
	}
	legacy(t)
	if a.before(b) {
		t.Error("the reference took one before the other")
	}
}

// A new record says how it was read.
func TestRecordSaysHowItWasRead(t *testing.T) {
	items, rb := fixtureItems(t)
	useFake(t, "ok")
	cache := t.TempDir()
	JudgeAll(context.Background(), cache, items, rb, Options{Concurrency: 1})
	recs := LoadResults(cache)
	if len(recs) == 0 {
		t.Fatal("no record")
	}
	for _, r := range recs {
		if r.Get(inputRulesField).I != inputRules {
			t.Errorf("%s: rules %d", r.Get("key").S, r.Get(inputRulesField).I)
		}
	}
}

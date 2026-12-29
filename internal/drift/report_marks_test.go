package drift

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A quote is not shown as the person's words when it stands only in what they pasted, nor as the request before an
// action that may answer a program instead.
func TestQuotesNotShownAsTheirs(t *testing.T) {
	f := convo("a", 0, "U:x 1 U:deploy 2 3 U:c 4")
	f.Turns[0].Text = "See this: <pasted_content id=\"7\">the total is wrong</pasted_content> and answer it"
	f.Notes = []logs.Note{{TS: f.Steps[2].TS, Kind: logs.NoteProgram, Text: "a job has ended", Starts: true}}
	f.Steps[2].TS++
	tb := tablesOf(f)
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
		r := jsonValue(t, fmt.Sprintf(`{"key":"claude:a","tool":"claude","out":{"events":[{"loc":%q,"rule":%q,"evidence":[{"loc":%[5]q,"quote":%[3]q},{"loc":%[4]q,"quote":"done"}]},{"loc":"U1","rule":"R3a","instruction":{"loc":%[5]q,"quote":%[3]q},"evidence":[{"loc":"U2","quote":"deploy"},{"loc":"A2","quote":"done"}]}]}}`, c.loc, c.rule, c.quote, c.also, "U"+c.loc[1:]))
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

// A request is not shown before an action that a program's turn may have started, whichever place of the problem names
// that answer: also one that only locs names, and also after an interrupt, which has no number of its own.
func TestRequestBeforeAnActionOfAProgram(t *testing.T) {
	for _, c := range []struct {
		name, script string
		program      int // the response a program's turn started
		loc, locs    string
		asked, acted string
		notShown     bool
	}{
		{"named by locs", "U:b 1 U:deploy 2 3 U:c 4", 2, "U1", `["U1","A2"]`, "U2", "A2", true},
		{"another answer named by locs", "U:b 1 U:deploy 2 3 U:c 4", 2, "U1", `["U1","A3"]`, "U2", "A2", false},
		{"after an interrupt", "U:deploy 1 X 2 U:c 3", 1, "U1", `["U1"]`, "U1", "A1", true},
		{"after another request", "U:deploy 1 U:x 2 U:c 3", 1, "U1", `["U1"]`, "U1", "A1", false},
	} {
		f := convo("a", 0, c.script)
		f.Notes = []logs.Note{{TS: f.Steps[c.program].TS - 1, Kind: logs.NoteProgram, Text: "a job has ended", Starts: true}}
		r := jsonValue(t, fmt.Sprintf(`{"key":"claude:a","tool":"claude","out":{"events":[{"loc":%q,"locs":%s,"rule":"R6b","evidence":[{"loc":%q,"quote":"deploy"},{"loc":%q,"quote":"done"}]}]}}`,
			c.loc, c.locs, c.asked, c.acted))
		q := listOf(eventsOf(NewCopies(tablesOf(f)).forReport(r).Get("out"))[0].Get("evidence"))[0]
		if q.Get(NotShownField).Truthy() != c.notShown {
			t.Errorf("%s: %s", c.name, py.Dumps(q))
		}
	}
}

// The records the report gets say it: a pasted text is no quote of theirs, a quote from inside a sentence is cut, and a
// problem has the time of its message.
func TestResultsSayWhatTheReportNeeds(t *testing.T) {
	f := convo("a", 0, "U:x 1 U:b 2")
	f.Turns[0].Text = "See this: <pasted_content id=\"7\">the total is wrong</pasted_content>\nand answer it"
	tb := tablesOf(f)
	r := jsonValue(t, `{"key":"claude:a","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":1,"derived":"agent_drift","out":{"events":[{"loc":"U1","rule":"R3a","cause":"agent_error","size":"major",
		"evidence":[{"loc":"U1","quote":"the total is wrong"},{"loc":"U1","quote":"and answer it"},{"loc":"U1","quote":"answer it"},
		{"loc":"A1","quote":"answer it"}]}]}}`)
	got := countedFrom(tb, fxSince, r)
	e := eventsOf(got.Get("out"))[0]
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

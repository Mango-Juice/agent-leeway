package drift

import (
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// One rule for what the window counts: the finding by the user's message it is about, the session by what the user wrote
// in the window after the agent had worked.
func TestOnlyTheWindowCounts(t *testing.T) {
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
		tb := tablesOf(convo("a", 0, c.script))
		cp := NewCopies(tb)
		stored := result("a", c.noReact, c.events...)
		before := py.Dumps(stored)
		got, _ := cp.Results([]py.Value{stored}, Select(tb, atNine(c.from), atNine(c.to), nil, "", true, 0))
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
		from := atNine(c.from)
		got := cp.ReadSince([]py.Value{r}, from, fxNow)
		if n := cp.WentOn(got, sessionsFrom(tb, from)); len(got) != c.stands || n != c.wentOn {
			t.Errorf("%d read, from minute %d: %d results and %d gone on, want %d and %d", c.read, c.from, len(got), n, c.stands, c.wentOn)
		}
	}
}

// Of a problem that came up again and again only the times in the window count, for its place and for its size; the
// other lists of the answer follow the same rule.
func TestRepeatedProblemAcrossTheWindow(t *testing.T) {
	tb := tablesOf(convo("a", 0, "U:a 1 U:b 2 U:c 3 U:d 4"))
	from := atNine(3) // U3 and U4 are in it
	v := jsonValue(t, `{"key":"claude:a","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":1,"derived":"agent_drift","settings":{"S1":{"name":"repeats","value":"3"}},"out":{
		"events":[{"loc":"U1","locs":["U1","U2","A3","U4"],"cause":"agent_error","cause_group":"g","size":"minor"}],
		"defect_reports":[{"loc":"U1"},{"loc":"U4"}],"weak_signals":[{"loc":"U2"}],"intent_changes":[{"loc":"U3"}]}}`)
	got := countedFrom(tb, from, v)
	out := got.Get("out")
	e := eventsOf(out)[0]
	if s := e.Get("loc").S + py.Dumps(e.Get("locs")) + e.Get(JudgedLocField).S; s != `A3["A3", "U4"]U1` || got.Get("derived").S != "minor_drift" {
		t.Errorf("%s, %s", s, got.Get("derived").S)
	}
	if a, b, c := len(listOf(out.Get("defect_reports"))), len(listOf(out.Get("weak_signals"))), len(listOf(out.Get("intent_changes"))); a != 1 || b != 0 || c != 1 {
		t.Errorf("%d defects, %d weak signals, %d changes; want 1, 0, 1", a, b, c)
	}
}

// The logs of some sessions give no response and no call a time: what the judge said of the user's reaction stands.
func TestReactionWithoutKnownWork(t *testing.T) {
	got := countedFrom(tablesOf(convo("a", 0, "U:a U:b U:c")), atNine(1), result("a", false))
	if got.Get("derived").S != "as_intended" {
		t.Errorf("%s", got.Get("derived").S)
	}
}

// What the user wrote after the check says nothing about the session: the judge did not read it.
func TestMessagesAfterTheCheckAreNoReaction(t *testing.T) {
	tb := tablesOf(convo("a", 0, "U:a 1 U:b 2 U:c 3 U:d 4"))
	for read, want := range map[int64]string{2: "undeterminable", 3: "as_intended", 4: "as_intended"} { // the window has U3 and U4
		r := withField(result("a", false, "U2"), "n_user", py.Value{K: py.Int, I: read})
		if v := countedFrom(tb, atNine(3), r).Get("derived").S; v != want {
			t.Errorf("%d messages read: %s, want %s", read, v, want)
		}
	}
}

// Calls show that the agent worked where no response is recorded.
func TestCallsAreWork(t *testing.T) {
	f := convo("a", 0, "U:a U:b")
	f.Calls = []logs.Call{{TS: f.Turns[1].TS + 1, Kind: "exec"}}
	got := countedFrom(tablesOf(f), time.Unix(0, f.Turns[1].TS), result("a", false))
	if v := got.Get("derived").S; v != "undeterminable" {
		t.Errorf("%s: no message came after the agent's work", v)
	}
}

// fromU3 is the record as a report counts it whose window starts at 09:03: in fourTurns, with the third request.
func fromU3(t *testing.T, script, rec string) py.Value {
	t.Helper()
	return countedFrom(tablesOf(convo("a", 0, script)), atNine(3), jsonValue(t, rec))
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

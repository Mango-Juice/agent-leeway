package drift

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// convo is one Claude Code session from a short script: "U:text" a request, "X" an interrupt, any other word the
// message id of a response ("?" for none). Every item comes a minute after the one before, from start minutes on.
func convo(id string, start int, script string) *logs.File {
	f := &logs.File{Thread: logs.Thread{Tool: "claude", ThreadID: id, SessionID: logs.Some(id), Source: logs.Some("user"), Entrypoint: logs.Some("cli")}}
	at := func(i int) int64 {
		return time.Date(2026, 1, 15, 9, start+i, 0, 0, time.UTC).UnixNano()
	}
	items := strings.Fields(script)
	for i, x := range items {
		switch text, isTurn := strings.CutPrefix(x, "U:"); {
		case isTurn:
			f.Turns = append(f.Turns, logs.Turn{TS: at(i), Kind: "human", Text: text})
		case x == "X":
			f.Turns = append(f.Turns, logs.Turn{TS: at(i), Kind: "interrupt"})
		default:
			f.Steps = append(f.Steps, logs.Step{Seq: len(f.Steps), TS: at(i), Uncached: 10, MsgID: strings.Trim(x, "?")})
		}
	}
	f.Thread.Start, f.Thread.End = at(0), at(len(items)-1)
	return f
}

func copiesOf(files ...*logs.File) (*Copies, []Selected) {
	tb := pipeline.FromFiles(files)
	tb.Build()
	return NewCopies(tb), Select(tb, fxSince, fxNow, nil, "", true, 0)
}

func ids(sel []Selected) string {
	var out []string
	for _, s := range sel {
		out = append(out, strings.TrimPrefix(s.Key, "claude:"))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// Only a session with nothing of its own is left out, and never both of a pair.
func TestSessionsThatOnlyRepeatAnother(t *testing.T) {
	const orig = "U:a 1 U:b 2 U:c 3"
	for _, c := range []struct{ name, a, b, judged, want string }{
		{"stopped right after the copy", orig, "U:a 1 U:b 2", "", "a"},
		{"all turns contained, a response of its own", orig, "U:a 1 U:b 2b", "", "a b"},
		{"one more response after the last common turn", orig, "U:a 1 U:b 2 9", "", "a b"},
		{"a turn of its own", orig, "U:a 1 U:b 2 U:z 9", "", "a b"},
		{"an interrupt of its own", orig, "U:a 1 X", "", "a b"},
		{"no answer after the copied turns", orig, "U:a 1 U:b", "", "a"},
		{"equal", orig, orig, "", "a"},
		{"a response without an id", orig, "U:a 1 U:b ?", "", "a b"},
		{"the same words in another conversation", orig, "U:a 7 U:b 8", "", "a b"},
		{"the copy was judged, the other not yet", orig, "U:a 1 U:b 2", "b", "a b"},
		{"both judged", orig, "U:a 1 U:b 2", "a b", "a"},
		{"the other was judged", orig, "U:a 1 U:b 2", "a", "a"},
		{"the other was judged before it had the copied turns", orig, "U:a 1 U:b 2", "a:1 b", "a b"},
		{"the other was judged when it had them", orig, "U:a 1 U:b 2", "a:2 b", "a"},
		{"equal, one of them judged", orig, orig, "b", "b"},
		{"equal, one judged further", orig, orig, "a:1 b", "b"},
		{"equal, both judged", orig, orig, "a b", "a"},
	} {
		for _, swap := range []bool{false, true} { // the order of the files does not matter
			fs := []*logs.File{convo("a", 0, c.a), convo("b", 0, c.b)}
			if swap {
				slices.Reverse(fs)
			}
			cp, sel := copiesOf(fs...)
			read := func(k string) int { // "b": all of b, "b:1": its first turn
				for _, j := range strings.Fields(c.judged) {
					id, n, some := strings.Cut(j, ":")
					if id != strings.TrimPrefix(k, "claude:") {
						continue
					}
					if some {
						return int(n[0] - '0')
					}
					return 99
				}
				return 0
			}
			if got := ids(cp.Sessions(sel, read)); got != c.want {
				t.Errorf("%s: %s, want %s", c.name, got, c.want)
			}
		}
	}
	// the calling conversation is out of the selection first: its copy is then the one to judge
	cp, sel := copiesOf(convo("a", 0, orig), convo("b", 0, "U:a 1 U:b 2"))
	sel, _ = WithoutCaller(sel, map[string]bool{"claude:a": true})
	if got := ids(cp.Sessions(sel, func(string) int { return 0 })); got != "b" {
		t.Errorf("with the original as the caller: %q, want b", got)
	}
	// a chain of copies leaves one
	cp, sel = copiesOf(convo("a", 0, "U:a 1"), convo("b", 0, "U:a 1 U:b 2"), convo("c", 0, orig))
	if got := ids(cp.Sessions(sel, func(string) int { return 0 })); got != "c" {
		t.Errorf("a chain: %q, want c", got)
	}
}

// result is a stored result of a session with one event per item: "loc[,loc...]", minor and of one cause group.
func result(key string, noReaction bool, events ...string) py.Value {
	var evs []string
	for _, e := range events {
		locs := strings.Split(e, ",")
		var ev []string
		for _, l := range locs[1:] {
			ev = append(ev, fmt.Sprintf(`{"loc":%q,"quote":"q"}`, l))
		}
		evs = append(evs, fmt.Sprintf(`{"loc":%q,"locs":[%[1]q],"rule":"R2a","cause":"agent_error","cause_group":"g","size":"minor","summary":%q,"evidence":[%s]}`, locs[0], e, strings.Join(ev, ",")))
	}
	v, err := py.Loads(fmt.Sprintf(`{"key":"claude:%s","tool":"claude","tier":"claude:x","rubric_version":"v+t3","ts":1,"derived":"agent_drift","settings":{"S1":{"name":"repeats","value":"3"}},"out":{"no_user_reaction":%v,"events":[%s]}}`,
		key, noReaction, strings.Join(evs, ",")))
	if err != nil {
		panic(err)
	}
	return v
}

// A finding that lies wholly in the shared part counts in the earlier session only, before sizes and the verdict
// are worked out, and the places a stored grouping names stay.
func TestSharedFindingsCountOnce(t *testing.T) {
	a := convo("a", 0, "U:a 1 X U:b 2 U:c 3")
	b := convo("b", 0, "U:a 1 X U:b 2 2b U:z 9") // the same up to response 2, then another way
	cp, sel := copiesOf(a, b)
	owner := result("a", false, "U1")
	for _, c := range []struct {
		name     string
		records  []py.Value
		want     string // b's findings left
		verdict  string
		unplaced int
	}{
		{"shared request and answer", []py.Value{owner, result("b", false, "U1", "A1,U1", "U2")}, "", "as_intended", 0},
		{"no reaction and nothing left", []py.Value{owner, result("b", true, "U1", "A1", "U2")}, "", "undeterminable", 0},
		{"below the size threshold without the shared ones", []py.Value{owner, result("b", false, "U1", "U2", "U3")}, "U3", "minor_drift", 0},
		{"its own answer to the last shared request", []py.Value{owner, result("b", false, "A2")}, "A2", "agent_drift", 0},
		{"a quote from its own part", []py.Value{owner, result("b", false, "U1,U3")}, "U1,U3", "agent_drift", 0},
		{"a quote from the instructions", []py.Value{owner, result("b", false, "U1,I1")}, "", "as_intended", 0},
		{"the original has no result", []py.Value{result("b", false, "U1")}, "U1", "agent_drift", 0},
		{"a place the log does not have", []py.Value{owner, result("b", false, "U9", "U1")}, "U9", "minor_drift", 1},
		{"no place at all", []py.Value{owner, result("b", false, "I1")}, "I1", "agent_drift", 1},
	} {
		before := py.Dumps(c.records[len(c.records)-1])
		got, unplaced := cp.Results(c.records, sel)
		var left []string
		verdict := ""
		for _, r := range got {
			if r.Get("key").S == "claude:a" && len(eventsOf(r.Get("out"))) != 1 {
				t.Errorf("%s: the original lost its finding", c.name)
			}
			if r.Get("key").S == "claude:b" {
				verdict = r.Get("derived").S
				for _, e := range eventsOf(r.Get("out")) {
					left = append(left, e.Get("summary").S)
				}
			}
		}
		if s := strings.Join(left, " "); s != c.want || verdict != c.verdict || unplaced != c.unplaced {
			t.Errorf("%s: %q %s, %d unplaced; want %q %s, %d", c.name, s, verdict, unplaced, c.want, c.verdict, c.unplaced)
		}
		if py.Dumps(c.records[len(c.records)-1]) != before {
			t.Errorf("%s: the stored record was changed", c.name)
		}
	}
	// unplaced counts what is shown: not a result that a newer one replaced, nor a finding outside the window
	newer := result("b", false, "U3")
	newer.O.Set("ts", py.Value{K: py.Int, I: 2})
	if _, n := cp.Results([]py.Value{owner, result("b", false, "U9", "I1"), newer}, sel); n != 0 {
		t.Errorf("a replaced result: %d unplaced, want 0", n)
	}
	late := slices.Clone(sel)
	for i := range late {
		late[i].From = b.Turns[1].TS // without the first request
	}
	if got, n := cp.Results([]py.Value{owner, result("b", false, "U9", "U3,U9", "U3")}, late); n != 1 {
		t.Errorf("one of two in the window: %d unplaced, want 1: %s", n, py.Dumps(got[1]))
	}
	// what the owner's result has not read counts in the copy, unless the owner has a finding there too
	with := func(r py.Value, field, v string) py.Value {
		x, _ := py.Loads(v)
		r.O.Set(field, x)
		return r
	}
	for name, c := range map[string]struct {
		owner py.Value
		want  int
	}{
		"read both":                         {with(result("a", false), "n_user", "2"), 0},
		"judged when it had one request":    {with(result("a", false), "n_user", "1"), 1},
		"the same, and it names the second": {with(result("a", false, "U2"), "n_user", "1"), 0},
		"its middle was left out":           {with(with(result("a", false), "n_user", "3"), "partial", `{"omitted_chars":9}`), 1},
	} {
		got, _ := cp.Results([]py.Value{c.owner, result("b", false, "U1", "U2")}, sel)
		if n := len(eventsOf(got[1].Get("out"))); n != c.want {
			t.Errorf("%s: %d findings left in the copy, want %d", name, n, c.want)
		}
	}
	// an older check by another rubric or other settings, which found nothing, does not take back what a newer one found
	for name, c := range map[string]struct {
		run  string
		ts   string
		want int
	}{
		"earlier rubric":        {"claude:a|claude:x|u+t3|h", "0", 1},
		"earlier rubric, newer": {"claude:a|claude:x|u+t3|h", "2", 0},
		"other settings":        {"claude:a|claude:x|v+t3|g", "0", 1},
		"the same, by another":  {"claude:a|claude:y|v+t2|h", "0", 0},
	} {
		o := with(with(result("a", false), "ts", c.ts), "run_id", `"`+c.run+`"`)
		got, _ := cp.Results([]py.Value{o, with(result("b", false, "U1"), "run_id", `"claude:b|claude:x|v+t3|h"`)}, sel)
		if n := len(eventsOf(got[1].Get("out"))); n != c.want {
			t.Errorf("%s: %d findings left in the copy, want %d", name, n, c.want)
		}
	}
	// the other lists lose what is shared too, and a place among the other locations counts
	lists := result("b", false, "U1", "U3")
	for _, l := range []string{"defect_reports", "weak_signals", "intent_changes"} {
		x, _ := py.Loads(`[{"loc":"U2"},{"loc":"U3"},{"loc":"U2","locs":["U2","U3"]}]`)
		lists.Get("out").O.Set(l, x)
	}
	strict := with(result("b", false, "U1", "U3", "A3"), "settings", `{"S1":{"name":"repeats","value":"2"}}`) // two of a group are a big one here
	all, _ := cp.Results([]py.Value{owner, lists}, sel)
	for _, l := range []string{"defect_reports", "weak_signals", "intent_changes"} {
		if n := len(listOf(all[1].Get("out").Get(l))); n != 2 {
			t.Errorf("%s: %d left, want the copy's own 2", l, n)
		}
	}
	if all, _ = cp.Results([]py.Value{owner, strict}, sel); all[1].Get("derived").S != "agent_drift" {
		t.Errorf("the record's own size threshold was not used: %s", all[1].Get("derived").S)
	}
	got, _ := cp.Results([]py.Value{owner, result("b", false, "U1", "U3")}, sel)
	evs := GroupInput(got, "claude")
	if len(evs) != 2 || evs[1].Key != "claude:b" || evs[1].Idx != 1 {
		t.Errorf("the grouping's members: %+v, want b's second stored event as #1", evs)
	}
}

// The problems a record keeps apart are cut by the same rules: one of a shared part counts once, one from before the window
// not at all.
func TestLeftOutProblemsAreCountedAsTheOthers(t *testing.T) {
	a := convo("a", 0, "U:a 1 X U:b 2 U:c 3")
	b := convo("b", 0, "U:a 1 X U:b 2 2b U:z 9") // the same up to response 2, then another way
	tb := pipeline.FromFiles([]*logs.File{a, b})
	tb.Build()
	stored := func(key string, places ...string) py.Value {
		r := result(key, false)
		r.O.Set(LeftOutField, result(key, false, places...).Get("out").Get("events"))
		return r
	}
	for from, want := range map[int]string{0: "a:U1 a:U3 b:U3", 5: "a:U3 b:U3"} { // U3 is at 6 minutes in both
		recs := []py.Value{stored("a", "U1", "U3"), stored("b", "U1", "U3")}
		before := py.Dumps(recs[1])
		got, _ := NewCopies(tb).Results(recs, Select(tb, time.Date(2026, 1, 15, 9, from, 0, 0, time.UTC), fxNow, nil, "", true, 0))
		var left []string
		for _, r := range got {
			for _, e := range listOf(r.Get(LeftOutField)) {
				left = append(left, strings.TrimPrefix(r.Get("key").S, "claude:")+":"+e.Get("loc").S)
			}
			if len(eventsOf(r.Get("out"))) != 0 || r.Get("derived").S == "" {
				t.Errorf("from minute %d: they changed the result: %s", from, py.Dumps(r))
			}
		}
		if s := strings.Join(left, " "); s != want {
			t.Errorf("from minute %d: %s, want %s", from, s, want)
		}
		if py.Dumps(recs[1]) != before {
			t.Error("the stored record was changed")
		}
	}
}

// Two sessions are copies only when every turn agrees in kind too and every response is there, sub-agents' included.
func TestWhatMakesACopy(t *testing.T) {
	a, b := convo("a", 0, "U:a 1 U:b 2"), convo("b", 0, "U:a 1")
	sub := convo("agent-b", 0, "U:x 7")
	sub.Thread.SessionID, sub.Thread.Source = logs.Some("b"), logs.Some("subagent")
	none := func(string) int { return 0 }
	cp, sel := copiesOf(a, b, sub)
	if got := ids(cp.Sessions(sel, none)); got != "a" {
		t.Errorf("only a sub-agent's response of its own: %q, want the one that has the conversation", got)
	}
	if cp, sel = copiesOf(a, convo("b", 0, "U:a 7")); ids(cp.Sessions(sel, none)) != "a b" {
		t.Error("another answer to the person was taken for the same")
	}
	b = convo("b", 0, "U:a 1 U:b 2")
	b.Turns[1].Kind = "slash"
	if cp, sel = copiesOf(a, b); ids(cp.Sessions(sel, none)) != "a b" {
		t.Error("a turn of another kind was taken for the same")
	}
	// an answer without an id is nobody's copy, so the finding on it stays
	cp, sel = copiesOf(convo("a", 0, "U:a ? U:b 2"), convo("b", 0, "U:a ? U:c 3"))
	got, _ := cp.Results([]py.Value{result("a", false, "A1"), result("b", false, "A1", "U1")}, sel)
	if evs := eventsOf(got[1].Get("out")); len(evs) != 1 || evs[0].Get("loc").S != "A1" {
		t.Errorf("a finding on an answer without an id: %d left", len(evs))
	}
	config.Legacy = true
	defer func() { config.Legacy = false }()
	if cp := NewCopies(pipeline.FromFiles([]*logs.File{a, a})); len(cp.by) != 0 {
		t.Error("the reference counts every file")
	}
}

// The judge reads a copy whole: what the agent did in the shared part is described as in the original.
func TestCopyIsJudgedWithItsContext(t *testing.T) {
	tb := pipeline.FromFiles([]*logs.File{convo("a", 0, "U:a 1 1b U:b 2"), convo("b", 0, "U:a 1 1b U:z 9")})
	tb.Build()
	R := NewRenderer(tb)
	a, b := R.Session("claude:a", false), R.Session("claude:b", false)
	if a.Locs["A1"] != b.Locs["A1"] || !strings.Contains(b.Locs["A1"], "2 responses") {
		t.Errorf("shared answer:\n%s\n%s", a.Locs["A1"], b.Locs["A1"])
	}
}

// Of three that share a request, a finding two of them have is never lost from all: one that lost it to an earlier
// owner does not take it from the third.
func TestSharedFindingOfThreeForks(t *testing.T) {
	cp, sel := copiesOf(convo("a", 0, "U:a 1 U:x 2"), convo("b", 0, "U:a 1 U:y 3"), convo("c", 0, "U:a 1 U:z 4"))
	made := func(r py.Value, ver string, ts int64) py.Value {
		r.O.Set("run_id", py.String(r.Get("key").S+"|claude:x|"+ver+"|h"))
		r.O.Set("ts", py.Value{K: py.Int, I: ts})
		return r
	}
	for _, x := range []struct {
		a, b int64
		ver  string // of the newest, c
		want string
	}{{0, 1, "v+t3", "c"}, {1, 0, "v+t3", "c"}, {0, 1, "u+t3", ""}} { // the last: one rubric, and the owner found nothing
		got, _ := cp.Results([]py.Value{made(result("c", false, "U1"), x.ver, 2), made(result("b", false, "U1"), "u+t3", x.b),
			made(result("a", false), "u+t3", x.a)}, sel)
		var with []string
		for _, r := range got {
			if len(eventsOf(r.Get("out"))) > 0 {
				with = append(with, strings.TrimPrefix(r.Get("key").S, "claude:"))
			}
		}
		if len(got) != 3 || got[0].Get("key").S != "claude:c" || strings.Join(with, " ") != x.want {
			t.Errorf("%+v: %d records, the finding is in %q", x, len(got), with)
		}
	}
	// an owner that lost one finding at a spot and keeps another there still stands for that one
	cp, sel = copiesOf(convo("a", 0, "U:a 1 U:x 9"), convo("b", 0, "U:a 1 U:b 2 U:y 8"), convo("c", 0, "U:a 1 U:b 2 U:z 7"))
	got, _ := cp.Results([]py.Value{made(result("a", false, "U1"), "v+t3", 0), made(result("b", false, "U1", "U2,U1"), "v+t3", 1),
		made(result("c", false, "U1", "U2,U1"), "v+t3", 2)}, sel)
	for i, want := range []int{1, 1, 0} {
		if n := len(eventsOf(got[i].Get("out"))); n != want {
			t.Errorf("%s: %d findings, want %d", got[i].Get("key").S, n, want)
		}
	}
}

// The drift summary counts a session outside the base as the report does: undeterminable, whatever was found.
func TestSummaryCountsTheBase(t *testing.T) {
	var recs []py.Value
	for _, x := range []string{"true", "false"} {
		r, err := py.Loads(`{"key":"claude:` + x + `","tool":"claude","tier":"claude:opus","derived":"agent_drift","out":{"no_user_reaction":` + x + `,"events":[]}}`)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	v := Summarize(recs, 60).Get("verdicts")
	if v.Get("agent_drift").I != 1 || v.Get("undeterminable").I != 1 {
		t.Errorf("%s", py.PyStr(v))
	}
}

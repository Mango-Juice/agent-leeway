package drift

import (
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// inputRules numbers how a session is made into the judge's input. Raise it, and not TaskRevision, for a change that only
// some sessions show and that Copies can tell from the logs (changed): only their judgments are given up. inputChanges
// must then find the new change and keep the number each change came with, or the records made with 2 are given up for
// what they read right; groupedGivenUp asks the number too. A record without the number was made before 2.
// 2: what a program put into the conversation stands apart from what the user typed, a message typed while the agent
// worked is the user's, plan mode is marked (logs.Note), and what a file has at one time stands in the file's order (spot).
const inputRules = 2

const (
	inputRulesField = "input_rules"
	// changedField marks a record in memory whose session reads differently since, or has lost a part of its log: the
	// stored file is not changed
	changedField = "input_changed"
)

// GivenUp says whether a stored judgment no longer stands, because the judge read something untrue, or something
// the log does not have any more: it is not shown, and the next check judges its session again. Every reader of results
// asks it.
func GivenUp(r py.Value) bool { return MisledByNoEdits(r) || r.Get(changedField).Truthy() }

// LoadResults reads every stored record and marks those made from an input that reads differently now (GivenUp).
func (c *Copies) LoadResults(cache string) []py.Value {
	recs := LoadResults(cache)
	for _, r := range recs {
		if c.readsDifferently(r) {
			py.SetAll(r, changedField, true)
		}
	}
	return recs
}

func (c *Copies) readsDifferently(r py.Value) bool {
	key, read := r.Get("key").S, r.Get("n_user")
	if turns := c.turns[key]; len(turns) > 0 && read.K == py.Int && read.I > 0 && turnAt(turns, int(read.I)) < 0 {
		return true // a part of the log is gone: the numbers in the record name other messages, or none
	}
	first, ok := c.changed[key]
	v := r.Get(inputRulesField)
	return ok && (v.K != py.Int || v.I < inputRules) && first.readBy(r)
}

// Outdated counts the sessions of sel that have a judgment but none that stands (GivenUp): the reports leave them out
// until they are judged again.
func Outdated(records []py.Value, sel []Selected) int {
	recs := ResultsOf(records, sel)
	stands, given := map[string]bool{}, map[string]bool{}
	for _, r := range Latest(recs) {
		stands[r.Get("key").S] = true
	}
	for _, r := range recs {
		if k := r.Get("key").S; Succeeded(r) && !stands[k] {
			given[k] = true
		}
	}
	return len(given)
}

// MisledByNoEdits says whether a judged record may rest on an untrue sentence. Up to TaskRevision t2 the judge read "no
// files edited" where the agent had only not used an edit tool, and took it as proof that the agent said it was done when
// it was not (R6c). A record made then is given up when it has an R6c event (the claim may stand in the judge's own words
// only) or an event of any rule that quotes the sentence.
func MisledByNoEdits(r py.Value) bool {
	return BeforeCorrection(r.Get("rubric_version").S) && slices.ContainsFunc(eventsOf(r.Get("out")), func(e py.Value) bool {
		return e.Get("rule").S == "R6c" || slices.ContainsFunc(listOf(e.Get("evidence")), func(q py.Value) bool {
			return strings.Contains(Norm(q.Get("quote")), noEditsLegacy)
		})
	})
}

// BeforeCorrection says whether a judgment made under ver read the untrue sentence: t2, or no revision at all.
func BeforeCorrection(ver string) bool {
	return strings.HasSuffix(ver, "+t2") || !strings.Contains(ver, "+")
}

// noEditsLegacy is the edit part of an activity line up to TaskRevision t2 when no edit tool was used. It says more
// than the log shows: files changed through commands were "no files edited" too.
const noEditsLegacy = "no files edited"

// change is the first thing of a session that the renderer writes differently since inputRules 2.
type change struct {
	at   spot
	turn int // the request it belongs to, by the numbers of then
	// own: it is the request itself, or came with it, so whoever read the request read it. Anything else came at some
	// time while the agent worked on the request
	own bool
}

// readBy says whether a judge that read as much as r did has read it. The number of requests read tells it for certain
// but in the last one, where the time of the result does: later than the reading, so in doubt it was read.
func (c change) readBy(r py.Value) bool {
	if n := r.Get("n_user"); n.K == py.Int && (c.own || int64(c.turn) != n.I) {
		return int64(c.turn) <= n.I
	}
	return float64(c.at.ts)/1e9 <= ResultTime(r)
}

// inputChanges gives the change of each session that has one: a judgment that did not read it stands.
func inputChanges(t *pipeline.Tables, turns map[string][]pipeline.TurnRow, notes map[string][]pipeline.NoteRow) map[string]change {
	out := map[string]change{}
	first := func(key string, at spot) {
		if old, ok := out[key]; !ok || at.before(old.at) {
			out[key] = change{at: at}
		}
	}
	for k, l := range notes {
		first(k, noteSpot(l[0]))
	}
	user := map[string]bool{}
	for _, x := range t.Threads {
		user[x.ThreadID] = user[x.ThreadID] || x.Source.S == "user"
	}
	worked := firstWorkLines(t)
	then := map[string][]pipeline.TurnRow{} // the turns that had a number
	for _, u := range t.Turns {
		if !u.Key.OK || !user[u.ThreadID] || !isTurn(u) {
			continue
		}
		if !u.Typed && numberedTurn(u) {
			then[u.Key.S] = append(then[u.Key.S], u)
		}
		line, ok := worked[spot{u.TS, u.ThreadID, 0}]
		if before := ok && line < u.Line; u.Typed || u.Noted || before { // work before it in the file, at its time, was put after it
			first(u.Key.S, turnSpot(u))
		}
	}
	for k, c := range out {
		out[k] = c.numberedBy(then[k])
	}
	return out
}

// numberedBy is the change with the request it belongs to, by the turns that had a number then.
func (c change) numberedBy(then []pipeline.TurnRow) change {
	for _, u := range then {
		if !c.at.before(turnSpot(u)) {
			c.turn++
			c.own = c.own || turnSpot(u) == c.at
		}
	}
	return c
}

// firstWorkLines gives, by thread and time (a spot of line 0), the first line of the file with work of the agent.
func firstWorkLines(t *pipeline.Tables) map[spot]int {
	lines := map[spot]int{}
	did := func(at spot) {
		line := at.line
		at.line = 0
		if old, ok := lines[at]; !ok || line < old {
			lines[at] = line
		}
	}
	for _, s := range t.Steps {
		did(stepSpot(s))
	}
	for _, c := range t.Calls {
		if c.Kind != "wrapper" {
			did(callSpot(c))
		}
	}
	return lines
}

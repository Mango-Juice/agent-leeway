package drift

import (
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Copies knows which Claude Code sessions of the logs are copies (forks) of another: they start with the same user
// turns, at the same times, and with the same responses (by message id). It is the one answer to two questions:
// which sessions are not judged or counted for themselves (Sessions), and which findings of stored results are
// another session's (Results).
type Copies struct {
	by    map[string]*conversation
	alike map[*conversation][]*conversation // the sessions that start with the same turn, itself included
	// of every session of every tool, for the window (inWindow) and for old judgments (LoadResults)
	turns     map[string][]pipeline.TurnRow
	firstWork map[string]spot
	changed   map[string]change
	notes     map[string][]pipeline.NoteRow // what programs sent (sessionNotes)
}

// conversation is one session as the comparison sees it.
type conversation struct {
	key   string
	root  logs.Thread        // the main thread
	turns []pipeline.TurnRow // what the user did, in the order the judge input numbers it
	main  []pipeline.StepRow // the main thread's responses
	ids   map[string]bool    // their message ids
	noID  bool               // one of them has no id: it may be its own
}

// NewCopies compares the sessions of the tables.
func NewCopies(t *pipeline.Tables) *Copies {
	c := &Copies{by: map[string]*conversation{}, alike: map[*conversation][]*conversation{}}
	if config.Legacy { // the reference judges and counts every file
		return c
	}
	c.turns = sessionTurns(t)
	c.notes = sessionNotes(t, c.turns)
	c.firstWork, c.changed = firstWork(t, c.turns), inputChanges(t, c.turns, c.notes)
	mainThread := map[string]bool{}
	for _, x := range t.Threads {
		if x.Tool != "claude" || !x.SessionID.Truthy() || x.Source.S != "user" {
			continue
		}
		mainThread[x.ThreadID] = true
		k := x.Tool + ":" + x.SessionID.S
		v := c.by[k]
		if v == nil {
			c.by[k] = &conversation{key: k, root: x, ids: map[string]bool{}}
		} else if pipeline.StartsBefore(x, v.root) {
			v.root = x
		}
	}
	for k, v := range c.by {
		v.turns = c.turns[k]
	}
	for _, s := range t.Steps {
		v := c.by[s.Key.S]
		if v == nil || !mainThread[s.ThreadID] {
			continue
		}
		v.main = append(v.main, s)
		if s.MsgID == "" {
			v.noID = true
		} else {
			v.ids[s.MsgID] = true
		}
	}
	type first struct {
		ts         int64
		kind, text string
	}
	groups := map[first][]*conversation{}
	for _, v := range c.by {
		if len(v.turns) == 0 {
			continue
		}
		if u := v.turns[0]; u.TS != pipeline.NaT {
			f := first{u.TS, u.Kind, u.Text}
			groups[f] = append(groups[f], v)
		}
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		for _, v := range g {
			c.alike[v] = g
		}
	}
	return c
}

// before is the order of owners, the same as for the cost of a copied response when neither holds the other.
func (v *conversation) before(w *conversation) bool { return pipeline.StartsBefore(v.root, w.root) }

// sharedTurns is how many turns v and w start with in common.
func (v *conversation) sharedTurns(w *conversation) int {
	n := 0
	for n < len(v.turns) && n < len(w.turns) {
		a, b := v.turns[n], w.turns[n]
		if a.TS != b.TS || a.Kind != b.Kind || a.Text != b.Text {
			break
		}
		n++
	}
	return n
}

// holds says whether v has the whole conversation of w with the person: w's turns are the first of v's, and every
// response to them is one of v's. What w's sub-agents did besides is no conversation of its own (their cost counts).
func (v *conversation) holds(w *conversation) bool {
	if v == w || w.noID || w.sharedTurns(v) < len(w.turns) {
		return false
	}
	for id := range w.ids {
		if !v.ids[id] {
			return false
		}
	}
	return true
}

// Sessions is sel without the sessions another one of sel holds whole (conversation.holds): their transcript would
// be judged twice. read says how much of a session its result has read (Read): a session with a result stays until the
// one that holds it has a result that read as much, so no result drops out of the reports before there is another for
// the same words. Of two that hold each other the one whose result read more stays, else the owner (before).
func (c *Copies) Sessions(sel []Selected, read func(key string) int) []Selected {
	in := map[*conversation]bool{}
	for _, s := range sel {
		if v := c.by[s.Key]; v != nil {
			in[v] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(sel), func(s Selected) bool {
		v := c.by[s.Key]
		return slices.ContainsFunc(c.alike[v], func(w *conversation) bool { return in[w] && w.standsFor(v, read) })
	})
}

// standsFor says whether v is left out of the reports for w, by what their results have read (Sessions).
func (w *conversation) standsFor(v *conversation, read func(key string) int) bool {
	if !w.holds(v) {
		return false
	}
	n := v.numbered(len(v.turns))
	byV, byW := min(read(v.key), n), min(read(w.key), n)
	return byW > byV || byW == byV && (!v.holds(w) || w.before(v))
}

// WithoutCopiesOf is sel without the sessions a result of one of by stands for (Sessions). by are not judged now, as
// the conversation running the command: without a result they stand for nothing.
func (c *Copies) WithoutCopiesOf(sel, by []Selected, read func(key string) int) []Selected {
	return slices.DeleteFunc(slices.Clone(sel), func(s Selected) bool {
		v := c.by[s.Key]
		return v != nil && slices.ContainsFunc(by, func(b Selected) bool {
			w := c.by[b.Key]
			return w != nil && read(b.Key) > 0 && w.standsFor(v, read)
		})
	})
}

// Read says, for a session key, how many of its numbered turns the result shown for it (Latest) has read: 0 without a
// result; all it had at the time; only the first when the judge read it with its middle left out. The log may have
// grown since. A record that does not say is taken to have read everything.
func Read(records []py.Value) func(key string) int {
	turns := map[string]int{}
	for _, r := range Latest(records) {
		n := math.MaxInt
		if v := r.Get("n_user"); v.K == py.Int {
			n = max(int(v.I), 1)
		}
		if r.Get("partial").Truthy() {
			n = 1
		}
		turns[r.Get("key").S] = n
	}
	return func(key string) int { return turns[key] }
}

// Results are the records of the selected sessions, in file order, with each finding counted once. Every screen, the
// grouping and the saved checks read results through here, so they agree; the stored file is not changed.
//   - Copies held whole by another session are left out (Sessions).
//   - A finding that lies wholly in what a copy shares with an owner is taken out of the copy's record, and its
//     derived verdict made again without it, in two cases: the owner's result has read that part and stands
//     beside the copy's (standsBeside; then its judgment holds, whatever it found), or it names the same place.
//   - Only what the window's messages gave rise to counts (inWindow).
//
// The events a record keeps apart (LeftOutField) are counted by the same rules.
//
// unplaced counts the findings shown (of the latest results, in the window) of copies whose place is not in the logs any
// more: they stay.
func (c *Copies) Results(records []py.Value, sel []Selected) (out []py.Value, unplaced int) {
	read := Read(records)
	records = ResultsOf(records, c.Sessions(sel, read))
	in := map[*conversation]*judgment{}
	var order []*conversation
	for _, r := range Latest(records) {
		if v := c.by[r.Get("key").S]; v != nil {
			in[v] = &judgment{of: v, result: r, read: read(v.key)}
			order = append(order, v)
		}
	}
	without := func(v *conversation, r py.Value) (py.Value, map[place]bool, map[int]bool) {
		var owners []judgment
		for _, w := range c.alike[v] {
			if j, ok := in[w]; ok && w.before(v) {
				o := *j
				if !standsBeside(o.result, r) {
					o.read = 0
				}
				owners = append(owners, o)
			}
		}
		if len(owners) == 0 || r.Get("out").K != py.Obj {
			return r, nil, nil
		}
		return v.withoutShared(r, owners)
	}
	// the owners first: what one lost to an earlier owner it cannot take from a later copy
	sort.Slice(order, func(a, b int) bool { return order[a].before(order[b]) })
	for _, v := range order {
		r, lost, _ := without(v, in[v].result)
		in[v].named, in[v].lost = v.named(r), lost
	}
	window := map[string]Selected{}
	for _, s := range sel {
		window[s.Key] = s
	}
	for _, r := range records {
		if !GivenUp(r) { // it is shown nowhere, and without some finding it might not look given up any more
			v, stored, w := c.by[r.Get("key").S], r.O, window[r.Get("key").S]
			var noPlace map[int]bool
			apart := r.Get(LeftOutField)
			r, _, noPlace = without(v, r)
			r = c.forReport(c.inWindow(r, w))
			if apart.K == py.Arr {
				a, _, _ := without(v, withField(r, "out", withField(py.Value{K: py.Obj, O: &py.Object{}}, "events", apart)))
				r = withField(r, LeftOutField, c.inWindow(a, w).Get("out").Get("events"))
			}
			if v != nil && in[v] != nil && in[v].result.O == stored {
				for i, e := range eventsOf(r.Get("out")) {
					if noPlace[EventIdx(e, i)] {
						unplaced++
					}
				}
			}
		}
		out = append(out, r)
	}
	return out, unplaced
}

// itemIdx is the field that keeps an event's place in the stored record once events before it were taken out: a
// stored grouping names its members by it (ThemeValue).
const itemIdx = "stored_idx"

// EventIdx is the place of an event in the stored record: i, its place in the list, unless events were taken out.
func EventIdx(e py.Value, i int) int {
	if v := e.Get(itemIdx); v.K == py.Int {
		return int(v.I)
	}
	return i
}

// judgment is what a session's shown result has looked at: its first numbered turns, and the places it names.
type judgment struct {
	of     *conversation
	result py.Value
	read   int
	named  map[place]bool
	lost   map[place]bool // the places of the findings taken out of it for an earlier owner
}

// standsBeside says whether what result a did not find is no problem for result b either: a is newer, or made with
// the same rubric and settings. An older check by other rules does not take back what b found.
func standsBeside(a, b py.Value) bool {
	x, y := strings.Split(a.Get("run_id").S, "|"), strings.Split(b.Get("run_id").S, "|")
	return ResultTime(a) >= ResultTime(b) || len(x) == 4 && len(y) == 4 && x[3] == y[3] && CountsUnder(x[2], y[2])
}

// covers says whether the result has judged v's spots: it has a finding at one, or it read them and lost none there
// (what it lost is not counted in it).
func (j judgment) covers(v *conversation, ps []place) bool {
	return slices.ContainsFunc(ps, func(p place) bool { return j.named[p] }) ||
		!slices.ContainsFunc(ps, func(p place) bool { return j.lost[p] || v.numbered(p.turn+1) > j.read })
}

// named are the places of the record's findings.
func (v *conversation) named(r py.Value) map[place]bool {
	out := map[place]bool{}
	for _, e := range eventsOf(r.Get("out")) {
		ps, _ := v.places(e)
		for _, p := range ps {
			out[p] = true
		}
	}
	return out
}

// findingLists are the lists of a judge's answer that name places in the session.
var findingLists = []string{"events", "defect_reports", "weak_signals", "intent_changes"}

// withDerived is the record with another answer and the verdict that follows from it.
func withDerived(r, out py.Value) py.Value {
	var st Settings
	if r.Get("settings").Truthy() {
		st = SettingsFromValue(r.Get("settings"))
	}
	return withField(withField(r, "out", out), "derived", py.String(DerivedVerdict(out, st)))
}

// withoutShared is the record without the findings that lie wholly in what v shares with one of the owners and that
// one has judged; lost are the places of those, unplaced the events (EventIdx) without a place in the logs.
func (v *conversation) withoutShared(r py.Value, owners []judgment) (_ py.Value, lost map[place]bool, unplaced map[int]bool) {
	out, lost, unplaced := r.Get("out"), map[place]bool{}, map[int]bool{}
	for _, list := range findingLists {
		items := listOf(out.Get(list))
		var keep []py.Value
		for i, e := range items {
			places, ok := v.places(e)
			if !ok && list == "events" {
				unplaced[i] = true
			}
			if ok && slices.ContainsFunc(owners, func(j judgment) bool { return v.allShared(places, j.of) && j.covers(v, places) }) {
				for _, p := range places {
					lost[p] = true
				}
				continue
			}
			if list == "events" {
				e = withField(e, itemIdx, py.Value{K: py.Int, I: int64(i)})
			}
			keep = append(keep, e)
		}
		if len(keep) < len(items) {
			out = withField(out, list, arrOf(keep))
		}
	}
	if len(lost) == 0 {
		return r, nil, unplaced
	}
	return withDerived(r, out), lost, unplaced
}

// place is a spot in a session: a turn (an index into conversation.turns), or what the agent did after it.
type place struct {
	turn  int
	agent bool
}

// places are the spots a finding names, in its location, its other locations and its quotes (instruction files have
// no spot); ok is false when it names none, or one that the logs do not have.
func (v *conversation) places(e py.Value) ([]place, bool) {
	locs := append([]py.Value{e.Get("loc")}, listOf(e.Get("locs"))...)
	for _, q := range listOf(e.Get("evidence")) {
		locs = append(locs, q.Get("loc"))
	}
	var out []place
	for _, l := range locs {
		if l.S == "" || strings.HasPrefix(l.S, "I") {
			continue
		}
		n, err := strconv.Atoi(l.S[1:])
		i := turnAt(v.turns, n)
		if err != nil || i < 0 || !UserLoc(l.S) && l.S[0] != 'A' {
			return nil, false
		}
		out = append(out, place{i, l.S[0] == 'A'})
	}
	return out, len(out) > 0
}

// numberedTurn says whether the judge input numbers a turn (U1, U2, ...): all but an interrupt.
func numberedTurn(u pipeline.TurnRow) bool { return u.Kind != "interrupt" }

// numbered is how many of the first n turns have a number in the judge input.
func (v *conversation) numbered(n int) int {
	k := 0
	for _, u := range v.turns[:n] {
		if numberedTurn(u) {
			k++
		}
	}
	return k
}

// turnAt is the index of the n-th numbered turn (U1 is the first), -1 when there is none.
func turnAt(turns []pipeline.TurnRow, n int) int {
	for i, u := range turns {
		if !numberedTurn(u) {
			continue
		}
		if n--; n == 0 {
			return i
		}
	}
	return -1
}

// allShared says whether w has every one of the spots too. After a turn both have, the agent's part is shared only
// when both hold the same responses there: at the last common turn one of them may have gone another way.
func (v *conversation) allShared(ps []place, w *conversation) bool {
	n := v.sharedTurns(w)
	return !slices.ContainsFunc(ps, func(p place) bool {
		return p.turn >= n || p.agent && !maps.Equal(v.responses(p.turn), w.responses(p.turn))
	})
}

// responses are the message ids of the main thread between a turn and the next one.
func (v *conversation) responses(turn int) map[string]bool {
	lo, hi := turnSpot(v.turns[turn]), endless
	if turn+1 < len(v.turns) {
		hi = turnSpot(v.turns[turn+1])
	}
	ids := map[string]bool{}
	for _, s := range v.main {
		if stepSpot(s).in(lo, hi) {
			id := s.MsgID
			if id == "" { // may be its own: equal to no other
				id = s.ThreadID + "#" + itoa(s.Seq)
			}
			ids[id] = true
		}
	}
	return ids
}

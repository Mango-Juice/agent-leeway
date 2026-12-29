package drift

import (
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// has says whether a time is in the window the session was selected for.
func (s Selected) has(ts int64) bool { return ts != logs.NaT && ts >= s.From && ts < s.To }

// JudgedLocField is, on a finding whose own place is outside the window (inWindow gives it the first one inside), the
// place the judge gave it.
const JudgedLocField = "judged_loc"

// inWindow is the record as the window counts it, for the misses, their total, the kinds, what was resolved and the
// comparison alike: a finding counts when the user's message it is about is in the window, and the session counts when
// what makes it count at all (InBase) holds for its messages in the window alone: the user wrote one of them after the
// agent had done something, and the judge read it. A session whose every message is in the window stays as judged. In
// another, a finding whose message is not known, or has no time, is left out. Of a problem that came up more than once
// the times in the window count. Where the logs do not say when the agent worked, any message will do.
func (c *Copies) inWindow(r py.Value, s Selected) py.Value {
	turns := c.turns[s.Key]
	if s.To == 0 || r.Get("out").K != py.Obj || !slices.ContainsFunc(turns, func(u pipeline.TurnRow) bool { return !s.has(u.TS) }) {
		return r
	}
	out, cut := r.Get("out"), map[sizeGroup]bool{}
	for _, list := range findingLists {
		items := listOf(out.Get(list))
		var keep []py.Value
		for i, e := range items {
			in, ok := withinWindow(e, turns, s)
			if list == "events" && (!ok || len(listOf(in.Get("locs"))) < len(listOf(e.Get("locs")))) {
				cut[sizeGroupOf(e, EventIdx(e, i))] = true
			}
			if !ok {
				continue
			}
			if list == "events" {
				in = withField(in, itemIdx, EventIdx(in, i))
			}
			keep = append(keep, in)
		}
		out = withField(out, list, keep)
	}
	if len(cut) > 0 {
		out = withField(out, "events", notEscalated(eventsOf(out), cut))
	}
	work, known := c.firstWork[s.Key]
	if !slices.ContainsFunc(turnsRead(r, turns), func(u pipeline.TurnRow) bool {
		return u.Kind == "human" && s.has(u.TS) && (!known || work.before(turnSpot(u)))
	}) {
		out = withField(out, "no_user_reaction", true)
	}
	return withDerived(r, out)
}

// ReadSince is records without those that say nothing of the window: the user wrote in it, and the judge read none of
// that, as the session went on after its check. Such a session has no result in this window, and the next check judges it.
func (c *Copies) ReadSince(records []py.Value, since, until time.Time) []py.Value {
	s := Selected{From: since.UnixNano(), To: until.UnixNano()}
	return slices.DeleteFunc(slices.Clone(records), func(r py.Value) bool {
		read, unread := c.requestsRead(r, s)
		return read == 0 && unread > 0
	})
}

// WentOn counts the sessions of sel whose result has read a part of the user's messages in the window, not all.
func (c *Copies) WentOn(records []py.Value, sel []Selected) int {
	in, n := map[string]Selected{}, 0
	for _, s := range sel {
		in[s.Key] = s
	}
	for _, r := range Latest(ResultsOf(records, sel)) {
		if read, unread := c.requestsRead(r, in[r.Get("key").S]); read > 0 && unread > 0 {
			n++
		}
	}
	return n
}

// requestsRead is how many of the user's messages in the window the judge had read, and how many it had not.
func (c *Copies) requestsRead(r py.Value, s Selected) (read, unread int) {
	turns := c.turns[r.Get("key").S]
	n := len(turnsRead(r, turns))
	for i, u := range turns {
		switch {
		case u.Kind != "human" || !s.has(u.TS):
		case i < n:
			read++
		default:
			unread++
		}
	}
	return read, unread
}

// notEscalated are events, those of the cut groups without the size the judge gave them only because the problem came up
// again and again (R8): what is left of the times decides that anew (EffectiveSizes).
// Only judgments made before TaskRevision t4 have escalated.
func notEscalated(events []py.Value, cut map[sizeGroup]bool) []py.Value {
	out := slices.Clone(events)
	for i, e := range out {
		if e.Get("escalated").Truthy() && cut[sizeGroupOf(e, EventIdx(e, i))] {
			out[i] = withField(e, "size", "minor")
		}
	}
	return out
}

// withinWindow is a finding with only its places in the window, its own first (the size of a repeated problem counts
// them), and without the quotes of the places left out; ok is false when it has none there.
func withinWindow(e py.Value, turns []pipeline.TurnRow, s Selected) (_ py.Value, ok bool) {
	var in []py.Value
	left := map[string]bool{} // the numbers of the requests left out
	keep := func(loc py.Value) bool {
		ts := placeTime(loc.S, turns)
		left[requestNo(loc.S)] = !s.has(ts)
		return s.has(ts)
	}
	for _, l := range listOf(e.Get("locs")) {
		if keep(l) {
			in = append(in, l)
		}
	}
	own := keep(e.Get("loc"))
	if !own && len(in) == 0 {
		return e, false
	}
	if !own {
		e = withField(withField(e, JudgedLocField, e.Get("loc")), "loc", in[0])
	}
	if len(in) < len(listOf(e.Get("locs"))) {
		e = withField(e, "locs", in)
	}
	if saysPlaces(e) {
		e = withField(e, correctedAt, slices.DeleteFunc(slices.Clone(listOf(e.Get(correctedAt))), func(l py.Value) bool { return !keep(l) }))
	}
	quotes := slices.DeleteFunc(slices.Clone(listOf(e.Get("evidence"))), func(q py.Value) bool {
		n := requestNo(q.Get("loc").S)
		return n != "" && left[n]
	})
	if len(quotes) < len(listOf(e.Get("evidence"))) {
		e = withField(e, "evidence", quotes)
	}
	return e, true
}

// firstWork is, per session, where the agent first did something after a turn of the user.
func firstWork(t *pipeline.Tables, turns map[string][]pipeline.TurnRow) map[string]spot {
	out := map[string]spot{}
	did := func(key logs.NS, at spot) {
		l := turns[key.S]
		if !key.OK || len(l) == 0 || !at.in(turnSpot(l[0]), endless) {
			return
		}
		if old, ok := out[key.S]; !ok || at.before(old) {
			out[key.S] = at
		}
	}
	for _, s := range t.Steps {
		did(s.Key, stepSpot(s))
	}
	for _, c := range t.Calls {
		did(c.Key, callSpot(c))
	}
	return out
}

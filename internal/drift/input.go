package drift

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// inputRules numbers how a session is made into the judge's input. Raise it, and not TaskRevision, for a change that only
// some sessions show and that Copies can tell from the logs (changed): only their judgments are given up, the others
// stand. inputChanges must then find the new change and keep the number each change came with, or the records made with 2
// are given up for what they read right; groupedGivenUp asks the number too. Raise TaskRevision for a change to what
// every judgment rests on. A record keeps the number, and one without it
// was made before 2. 2: what a program put into the conversation stands apart from what the user
// typed, a message typed while the agent worked is the user's, plan mode is marked (logs.Note), and what a file has at one
// time stands in the file's order (spot). Most sessions have none of these, and read the same byte for byte: only the
// others are judged again (Copies.LoadResults).
const inputRules = 2

const (
	inputRulesField = "input_rules"
	// changedField marks a record in memory whose session reads differently since, or has lost a part of its log: the
	// stored file is not changed
	changedField = "input_changed"
)

// GivenUp says whether a stored judgment no longer stands, because the judge read something untrue, or something
// the log does not have any more: it is not shown, and the next check judges its session again. Every reader of results
// asks it here (DoneIDs, Latest, the comparison, the grouping).
func GivenUp(r py.Value) bool { return MisledByNoEdits(r) || r.Get(changedField).Truthy() }

// LoadResults reads every stored record and marks those made from an input that reads differently now. A caller that has
// the logs reads results through it: the package's LoadResults alone does not mark them.
func (c *Copies) LoadResults(cache string) []py.Value {
	recs := LoadResults(cache)
	for _, r := range recs {
		if c.readsDifferently(r) {
			r.O.Set(changedField, py.Value{K: py.Bool, B: true})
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

// sessionTurns are the user's turns per session, in the order the judge input numbers them.
func sessionTurns(t *pipeline.Tables) map[string][]pipeline.TurnRow {
	out := map[string][]pipeline.TurnRow{}
	for _, u := range t.TurnsHuman {
		if u.Key.OK && isTurn(u) {
			out[u.Key.S] = append(out[u.Key.S], u)
		}
	}
	for _, l := range out {
		sort.SliceStable(l, func(a, b int) bool { return turnSpot(l[a]).before(turnSpot(l[b])) })
	}
	return out
}

func isTurn(u pipeline.TurnRow) bool {
	return u.Kind == "human" || u.Kind == "slash" || u.Kind == "interrupt"
}

// sessionNotes are the notes the judge input shows per session, by time: those from the user's first turn on.
func sessionNotes(t *pipeline.Tables, turns map[string][]pipeline.TurnRow) map[string][]pipeline.NoteRow {
	out := map[string][]pipeline.NoteRow{}
	for _, n := range t.Notes {
		if l := turns[n.Key.S]; n.Key.OK && len(l) > 0 && noteSpot(n).in(turnSpot(l[0]), endless) {
			out[n.Key.S] = append(out[n.Key.S], n)
		}
	}
	for _, l := range out {
		sort.SliceStable(l, func(a, b int) bool { return noteSpot(l[a]).before(noteSpot(l[b])) })
	}
	return out
}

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
	worked := map[spot]int{} // the first line that has the agent's work, by thread and time
	did := func(at spot) {
		line := at.line
		at.line = 0
		if old, ok := worked[at]; !ok || line < old {
			worked[at] = line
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
		for _, u := range then[k] {
			if !c.at.before(turnSpot(u)) {
				c.turn++
				c.own = c.own || turnSpot(u) == c.at
			}
		}
		out[k] = c
	}
	return out
}

// ---------------------------------------------------------------- the report's window

// has says whether a time is in the window the session was selected for.
func (s Selected) has(ts int64) bool { return ts != logs.NaT && ts >= s.From && ts < s.To }

// JudgedLocField is, on a finding whose own place is outside the window (inWindow gives it the first one inside), the
// place the judge gave it.
const JudgedLocField = "judged_loc"

// inWindow is the record as the window counts it. One rule for the misses, their total, the kinds, what was resolved and
// the comparison: a finding counts when the user's message it is about is in the window, and the session counts when
// what makes it count at all (InBase) holds for its messages in the window alone: the user wrote one of them after the
// agent had done something, and the judge read it (the log may have grown since). A session whose every message is in the
// window stays as judged. In another, a finding whose message is not known, or has no time, is left out: nothing shows
// that it is the window's. Of a problem that came up more than once the times in the window count. Where the logs do not
// say when the agent worked, any message of the user in the window that the judge read will do.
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
				in = withField(in, itemIdx, py.Value{K: py.Int, I: int64(EventIdx(in, i))})
			}
			keep = append(keep, in)
		}
		out = withField(out, list, arrOf(keep))
	}
	if len(cut) > 0 {
		out = withField(out, "events", arrOf(notEscalated(eventsOf(out), cut)))
	}
	work, known := c.firstWork[s.Key]
	if !slices.ContainsFunc(turnsRead(r, turns), func(u pipeline.TurnRow) bool {
		return u.Kind == "human" && s.has(u.TS) && (!known || work.before(turnSpot(u)))
	}) {
		out = withField(out, "no_user_reaction", py.Value{K: py.Bool, B: true})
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
			out[i] = withField(e, "size", py.String("minor"))
		}
	}
	return out
}

// turnsRead are the turns the judge read: the first ones, as many as it had then (n_user; a record without it is taken to
// have read all).
func turnsRead(r py.Value, turns []pipeline.TurnRow) []pipeline.TurnRow {
	if n := r.Get("n_user"); n.K == py.Int {
		if i := turnAt(turns, int(n.I)+1); i >= 0 {
			return turns[:i]
		}
	}
	return turns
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
		e = withField(e, "locs", arrOf(in))
	}
	if saysPlaces(e) {
		e = withField(e, correctedAt, arrOf(slices.DeleteFunc(slices.Clone(listOf(e.Get(correctedAt))), func(l py.Value) bool { return !keep(l) })))
	}
	quotes := slices.DeleteFunc(slices.Clone(listOf(e.Get("evidence"))), func(q py.Value) bool {
		n := requestNo(q.Get("loc").S)
		return n != "" && left[n]
	})
	if len(quotes) < len(listOf(e.Get("evidence"))) {
		e = withField(e, "evidence", arrOf(quotes))
	}
	return e, true
}

// requestNo is the number of the request a place is about ("3" of U3 and A3), "" of any other place.
func requestNo(loc string) string {
	if loc == "" || !UserLoc(loc) && loc[0] != 'A' {
		return ""
	}
	return loc[1:]
}

// placeTime is the time of the user's message a place is about: the message itself (U3), or the one the agent was at
// work on there (A3). NaT when the logs have no such message, or it has no time.
func placeTime(loc string, turns []pipeline.TurnRow) int64 {
	n, err := strconv.Atoi(requestNo(loc))
	i := turnAt(turns, n)
	if err != nil || i < 0 {
		return logs.NaT
	}
	return turns[i].TS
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

// NotShownField marks a quote of the person's in a finding that the report must not show as what they said to the agent
// there (forReport).
const NotShownField = "not_shown"

// CutField marks a quote of the person's that begins in the middle of a sentence of theirs (startsInside), and
// SaidAtField gives an event the time of the message it is about (placeTime). Both are only for the report.
const (
	CutField    = "cut"
	SaidAtField = "said_at"
)

// LeftOutField holds, on a record, the events taken out of the answer because nobody knows whether their rule stood when
// the session ran (restsOnFileRule).
const LeftOutField = "unsure_rule_events"

var pastedText = regexp.MustCompile(`(?s)<pasted_content[^>]*>.*?</pasted_content[^>]*>`)

// forReport adds what the report needs from the logs: the fields above. It hides two kinds of quotes. One stands only in text the person pasted, which Claude Code marks in its log
// (Codex does not). The other is the request a finding is about when the action quoted with it (A7 of U7) may be the
// answer to a program, whose message began a turn before the person wrote again. A correction (R2a) is about what was
// done before it, and a review (R4) is shown as a message they sent.
func (c *Copies) forReport(r py.Value) py.Value {
	turns, notes := c.turns[r.Get("key").S], c.notes[r.Get("key").S]
	events := slices.Clone(eventsOf(r.Get("out")))
	marked := false
	for i, e := range events {
		rule, quotes := e.Get("rule").S, slices.Clone(listOf(e.Get("evidence")))
		mark := func(q py.Value, about bool) py.Value {
			loc := q.Get("loc").S
			n, _ := strconv.Atoi(requestNo(loc))
			at := turnAt(turns, n)
			if at < 0 || !UserLoc(loc) {
				return q
			}
			if startsInside(turns[at].Text, q.Get("quote")) {
				marked, q = true, withField(q, CutField, py.Value{K: py.Bool, B: true})
			}
			if rule == "R4" {
				return q
			}
			says := func(text string) bool { return strings.Contains(NormStr(text), Norm(q.Get("quote"))) }
			not := says(turns[at].Text) && !says(pastedText.ReplaceAllString(turns[at].Text, "\n"))
			if about && rule != "R2a" && slices.ContainsFunc(quotes, func(x py.Value) bool { return x.Get("loc").S == "A"+requestNo(loc) }) {
				hi := endless
				if next := turnAt(turns, n+1); next >= 0 { // an interrupt has no number, and is no end either
					hi = turnSpot(turns[next])
				}
				not = not || len(notesIn(notes, turnSpot(turns[at]), hi).later) > 0
			}
			if !not {
				return q
			}
			marked = true
			return withField(q, NotShownField, py.Value{K: py.Bool, B: true})
		}
		for j, q := range quotes {
			l := requestNo(q.Get("loc").S) // U7 is the request of a finding at A7 too
			quotes[j] = mark(q, l == requestNo(e.Get("loc").S) || slices.ContainsFunc(listOf(e.Get("locs")), func(x py.Value) bool { return requestNo(x.S) == l }))
		}
		e = withField(e, "evidence", arrOf(quotes))
		if in := e.Get("instruction"); in.K == py.Obj {
			e = withField(e, "instruction", mark(in, false))
		}
		if ts := placeTime(e.Get("loc").S, turns); ts != logs.NaT {
			marked, e = true, withField(e, SaidAtField, py.Value{K: py.Int, I: ts})
		}
		events[i] = e
	}
	if !marked {
		return r
	}
	return withField(r, "out", withField(r.Get("out"), "events", arrOf(events)))
}

// startsInside says a quote is in the person's message, but at no place where a line or a sentence begins.
func startsInside(text string, quote py.Value) bool {
	words := strings.Fields(Norm(quote))
	if len(words) == 0 {
		return false
	}
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	in := strings.Join(words, `[\s\p{Z}]+`)
	clean, _, _ := CleanTurn(text)
	found, err := regexp.MatchString(in, clean)
	if err != nil || !found {
		return false
	}
	starts, _ := regexp.MatchString(sentenceBegin+in, clean)
	return !starts
}

// sentenceBegin is what stands before the first word of a sentence: the start of the text (also after a command) or of a
// line, or the end of another sentence or of an agent's question; then marks, the number of a list, and what a message
// may open with: "[image]", a linked skill, a program's tag.
const sentenceBegin = `(?:(?:\A(?:/\S+\s)?|\n)[\s\p{Z}]*(?:(?:\[\$[^\]\n]*\]\([^)\n]*\)|\[[^\]\n]*\]|<\w+[_-][^>\n]*>[^<\n]*</[\w-]+>)[\s\p{Z}]*)*` +
	`|[.!?…~]["'”’」)\]*_\x60]*[\s\p{Z}]|[。！？]|\[answered the agent's question\][^\n]*→\s)[\s\p{Z}\pP\pS]*(?:\d+[.)][\s\p{Z}\pP\pS]*)?`

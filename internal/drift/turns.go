package drift

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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

// numberedTurn says whether the judge input numbers a turn (U1, U2, ...): all but an interrupt.
func numberedTurn(u pipeline.TurnRow) bool { return u.Kind != "interrupt" }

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

// turnOf is the index of the turn a place (U3, A3) is about, -1 when the logs have none.
func turnOf(loc string, turns []pipeline.TurnRow) int {
	n, err := strconv.Atoi(requestNo(loc))
	if err != nil {
		return -1
	}
	return turnAt(turns, n)
}

// UserLoc says whether a cited location is a turn of the person (U#), not the agent's (A#) or an instruction file (I#).
func UserLoc(loc string) bool { return strings.HasPrefix(loc, "U") }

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
	i := turnOf(loc, turns)
	if i < 0 {
		return logs.NaT
	}
	return turns[i].TS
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

func lessTS(a, b int64) bool { return a != logs.NaT && (b == logs.NaT || a < b) }

// spot is a place in a session's logs: a time and, for what one file has at one time, the line. What two files have at
// one time has no order.
type spot struct {
	ts     int64
	thread string
	line   int
}

var endless = spot{ts: math.MaxInt64}

func (a spot) before(b spot) bool {
	if a.ts != b.ts {
		return lessTS(a.ts, b.ts)
	}
	return a.thread == b.thread && a.line < b.line
}

// in says whether a is in [lo, hi). Nothing is where a time is missing.
func (a spot) in(lo, hi spot) bool {
	return a.ts != logs.NaT && lo.ts != logs.NaT && hi.ts != logs.NaT && !a.before(lo) && a.before(hi)
}

func turnSpot(u pipeline.TurnRow) spot { return spot{u.TS, u.ThreadID, u.Line} }

func noteSpot(n pipeline.NoteRow) spot { return spot{n.TS, n.ThreadID, n.Line} }

func stepSpot(s pipeline.StepRow) spot { return spot{s.TS, s.ThreadID, s.Line} }

func callSpot(c pipeline.CallRow) spot { return spot{c.TS, c.ThreadID, c.Line} }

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

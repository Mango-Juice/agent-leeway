package pipeline

import (
	"slices"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// copiedSteps finds the responses that more than one Claude Code file holds: a copied (forked) conversation starts
// with the other's responses, under the same message ids, and they were paid for once. Each id has one owner, the
// first file by StartsBefore, but none of a session that goes on as it is in another (endedEarly), which the reports
// leave out for that one; in every other file the response is a copy. The result gives, per file, the copies by
// Step.Seq. A response without an id is never taken for a copy, and a file without a session id, whose responses are
// not counted, owns none.
func copiedSteps(files []*logs.File) map[*logs.File]map[int]bool {
	if config.Legacy { // the reference counts each file on its own
		return nil
	}
	early := endedEarly(files)
	owns := func(a, b *logs.File) bool {
		if x, y := early[a.Thread.SessionID.S], early[b.Thread.SessionID.S]; x != y {
			return y
		}
		return StartsBefore(a.Thread, b.Thread)
	}
	owner := map[string]*logs.File{}
	for _, f := range files {
		if !f.Thread.SessionID.Truthy() {
			continue
		}
		for _, s := range f.Steps {
			if s.MsgID == "" {
				continue
			}
			if o := owner[s.MsgID]; o == nil || owns(f, o) {
				owner[s.MsgID] = f
			}
		}
	}
	out := map[*logs.File]map[int]bool{}
	for _, f := range files {
		for _, s := range f.Steps {
			if s.MsgID == "" || owner[s.MsgID] == f {
				continue
			}
			if out[f] == nil {
				out[f] = map[int]bool{}
			}
			out[f][s.Seq] = true
		}
	}
	return out
}

// endedEarly are the ids of the sessions whose conversation another one holds whole and goes on from: their turns are
// the first of its turns, and it has every one of the responses to them. It is the rule drift.Copies leaves a session
// out by, but for a session with several main files, whose turns are compared one by one.
func endedEarly(files []*logs.File) map[string]bool {
	anywhere := func(u logs.Turn) logs.Turn { u.Line = 0; return u } // a copy may have it on another line
	alike := map[logs.Turn][]*logs.File{}                            // main threads, by their first turn
	for _, f := range files {
		if f.Thread.Source.S == "user" && f.Thread.SessionID.Truthy() && len(f.Turns) > 0 {
			first := anywhere(f.Turns[0])
			alike[first] = append(alike[first], f)
		}
	}
	ids := map[string]map[string]bool{} // per session with one alike, its responses
	for _, g := range alike {
		for _, f := range g {
			if len(g) > 1 {
				ids[f.Thread.SessionID.S] = map[string]bool{}
			}
		}
	}
	for _, f := range files {
		if m := ids[f.Thread.SessionID.S]; m != nil && f.Thread.Source.S == "user" {
			for _, s := range f.Steps {
				m[s.MsgID] = true
			}
		}
	}
	holds := func(b, a *logs.File) bool {
		x, y := ids[a.Thread.SessionID.S], ids[b.Thread.SessionID.S]
		if x[""] || len(x) > len(y) || len(a.Turns) > len(b.Turns) ||
			!slices.EqualFunc(a.Turns, b.Turns[:len(a.Turns)], func(u, v logs.Turn) bool { return anywhere(u) == anywhere(v) }) {
			return false
		}
		for id := range x {
			if !y[id] {
				return false
			}
		}
		return true
	}
	out := map[string]bool{}
	for _, g := range alike {
		for _, a := range g {
			if len(g) > 1 && slices.ContainsFunc(g, func(b *logs.File) bool {
				return b.Thread.SessionID != a.Thread.SessionID && holds(b, a) && !holds(a, b)
			}) {
				out[a.Thread.SessionID.S] = true
			}
		}
	}
	return out
}

// StartsBefore orders threads by who owns what they share, when neither session ended early (copiedSteps): a session's
// main thread before a sub-agent's, then the earlier start, then the lower id.
func StartsBefore(a, b logs.Thread) bool {
	if x, y := a.Source.S == "user", b.Source.S == "user"; x != y {
		return x
	}
	if a.Start != b.Start {
		return lessTS(a.Start, b.Start)
	}
	return a.ThreadID < b.ThreadID
}

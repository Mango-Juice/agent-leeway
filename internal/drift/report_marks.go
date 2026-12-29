package drift

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Fields of a finding that are only for the report (forReport).
const (
	// NotShownField marks a quote of the person's that must not be shown as what they said to the agent there: it stands
	// only in text they pasted (onlyPasted), or the action quoted with it may be the answer to a program (programFollowed)
	NotShownField = "not_shown"
	// CutField marks a quote of the person's that begins in the middle of a sentence of theirs (startsInside)
	CutField = "cut"
	// SaidAtField gives an event the time of the message it is about (placeTime)
	SaidAtField = "said_at"
)

// LeftOutField holds, on a record, the events taken out of the answer because nobody knows whether their rule stood when
// the session ran (restsOnFileRule).
const LeftOutField = "unsure_rule_events"

var pastedText = regexp.MustCompile(`(?s)<pasted_content[^>]*>.*?</pasted_content[^>]*>`)

// forReport adds what the report needs from the logs: the fields above.
func (c *Copies) forReport(r py.Value) py.Value {
	key := r.Get("key").S
	turns := c.turns[key]
	events := slices.Clone(eventsOf(r.Get("out")))
	marked := false
	mark := func(v py.Value, field string, x any) py.Value {
		marked = true
		return withField(v, field, x)
	}
	for i, e := range events {
		rule, quotes := e.Get("rule").S, slices.Clone(listOf(e.Get("evidence")))
		quoted, about := map[string]bool{}, map[string]bool{} // the places quoted, and the requests the finding is about
		for _, q := range quotes {
			quoted[q.Get("loc").S] = true
		}
		for _, l := range append([]py.Value{e.Get("loc")}, listOf(e.Get("locs"))...) {
			about[requestNo(l.S)] = true // U7 is the request of a finding at A7 too
		}
		check := func(q py.Value, evidence bool) py.Value {
			loc := q.Get("loc").S
			at := turnOf(loc, turns)
			if at < 0 || !UserLoc(loc) {
				return q
			}
			no, text, quote := requestNo(loc), turns[at].Text, q.Get("quote")
			if startsInside(text, quote) {
				q = mark(q, CutField, true)
			}
			// a correction (R2a) is about what was done before it, and a review (R4) is shown as a message they sent
			answer := evidence && about[no] && quoted["A"+no] && rule != "R2a" && c.programFollowed(key, at)
			if rule != "R4" && (answer || onlyPasted(text, quote)) {
				q = mark(q, NotShownField, true)
			}
			return q
		}
		for j, q := range quotes {
			quotes[j] = check(q, true)
		}
		e = withField(e, "evidence", quotes)
		if in := e.Get("instruction"); in.K == py.Obj {
			e = withField(e, "instruction", check(in, false))
		}
		if ts := placeTime(e.Get("loc").S, turns); ts != logs.NaT {
			e = mark(e, SaidAtField, ts)
		}
		events[i] = e
	}
	if !marked {
		return r
	}
	return withField(r, "out", withField(r.Get("out"), "events", events))
}

// onlyPasted says whether a quote stands only in text the person pasted, which Claude Code marks in its log (Codex does
// not).
func onlyPasted(text string, quote py.Value) bool {
	says := func(text string) bool { return strings.Contains(NormStr(text), Norm(quote)) }
	return says(text) && !says(pastedText.ReplaceAllString(text, "\n"))
}

// programFollowed says whether a program's message began a turn before the person wrote again: what the agent did after
// the request may be the answer to that message.
func (c *Copies) programFollowed(key string, at int) bool {
	turns, hi := c.turns[key], endless
	if next := slices.IndexFunc(turns[at+1:], numberedTurn); next >= 0 { // an interrupt is no end
		hi = turnSpot(turns[at+1+next])
	}
	return len(notesIn(c.notes[key], turnSpot(turns[at]), hi).later) > 0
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

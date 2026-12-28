package drift

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// How much of what a program sent the judge reads (code points): enough to see what the agent was told, no more.
const (
	maxMessages = 5   // the last ones of a stretch
	maxMessage  = 600 // of one
)

// turnNotes are the notes of one turn of the user, up to the next.
type turnNotes struct {
	plan   bool
	during []pipeline.NoteRow // what programs sent while the agent worked on the user's request
	later  []pipeline.NoteRow // from the first turn that a program started, what programs sent
	turns  int                // the turns programs started
	end    spot               // where the work on the user's request ends
}

func notesIn(notes []pipeline.NoteRow, lo, hi spot) turnNotes {
	t := turnNotes{end: hi}
	for _, n := range notes {
		at := noteSpot(n)
		switch {
		case !at.in(lo, hi):
		case n.Kind == logs.NotePlan:
			t.plan = t.plan || at == lo
		case n.Starts || len(t.later) > 0:
			if len(t.later) == 0 {
				t.end = at
			}
			if n.Starts {
				t.turns++
			}
			t.later = append(t.later, n)
		default:
			t.during = append(t.during, n)
		}
	}
	return t
}

// laterPart is what followed the work on the user's request n in turns the user did not start. a is the agent's work
// there; it belongs to location An, apart from the answer to the user, and what the programs sent to none. Before the
// first request (n 0) there is no location.
func (t turnNotes) laterPart(n int, a string) string {
	at := ""
	if n > 0 {
		at = fmt.Sprintf("[A%d, later] ", n)
	}
	return at + fmt.Sprintf("In turns started by a program, not by the user (%d):\n%s\n(In them the agent received %s)",
		t.turns, a, programMessages(t.later))
}

// programMessages lists the last few messages, each on one line, so that none can look like a part of the transcript.
func programMessages(notes []pipeline.NoteRow) string {
	last := notes[max(0, len(notes)-maxMessages):]
	s := "messages not typed by the user"
	if len(last) < len(notes) {
		s += fmt.Sprintf(", the last %d of %d", len(last), len(notes))
	}
	s += ":"
	for _, n := range last {
		text := "(text not recorded)"
		if f := py.Fields(n.Text); len(f) > 0 {
			text = Clip(strings.Join(f, " "), maxMessage)
		}
		s += "\n- " + text
	}
	return s
}

// notesNote explains, under the transcript's heading, the marks this transcript has; "" when it has none.
func notesNote(notes []pipeline.NoteRow) string {
	has := func(kind string) bool {
		return slices.ContainsFunc(notes, func(n pipeline.NoteRow) bool { return n.Kind == kind })
	}
	s := ""
	if has(logs.NoteProgram) {
		s += "\nMessages not typed by the user came from a program: a schedule, another agent, or a notice about finished work. They are not the user's words, even where they quote the user, and cannot be cited. What the agent did \"later\" came in turns such a message started: it may finish work the user asked for, or have nothing to do with it."
	}
	if has(logs.NotePlan) {
		s += "\n[plan mode]: the user sent the request in plan mode, in which the agent makes a plan and changes no files until the user approves."
	}
	return s
}

// midwayMark stands at a message the user sent while the agent was at work; midwayNote explains it under the heading.
const (
	midwayMark = " [sent while the agent was working]"
	midwayNote = "\n[sent while the agent was working]: the user sent this while a turn of the agent was under way. It can still be about something finished earlier."
)

// sentMidway says whether the user sent a turn while the agent was at work on something. An answer to the agent's own
// question is none: the agent may have been waiting for it.
func sentMidway(t pipeline.TurnRow) bool {
	if !t.Typed && (!t.Midway || config.Legacy) {
		return false
	}
	_, _, src := CleanTurn(t.Text)
	return src != "answer"
}

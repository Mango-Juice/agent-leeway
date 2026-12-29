package drift

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Length limits of the judging input (code points).
const (
	MaxInstr      = 5000
	MaxInstrTotal = 9000
	MaxU          = 2500
	MaxA          = 1200
)

// Clip shortens t to n code points with a note of how much was left out.
func Clip(t string, n int) string {
	l := py.Len(t)
	if l <= n {
		return t
	}
	return py.Head(t, n) + fmt.Sprintf(" …(%d chars omitted)", l-n)
}

// Renderer builds the judging input of sessions from the pipeline tables (indexed by session) and the raw logs.
type Renderer struct {
	turns   map[string][]pipeline.TurnRow
	notes   map[string][]pipeline.NoteRow
	threads map[string][]logs.Thread
	calls   map[string][]pipeline.CallRow
	steps   map[string][]pipeline.StepRow
}

func NewRenderer(t *pipeline.Tables) *Renderer {
	R := &Renderer{turns: sessionTurns(t), threads: map[string][]logs.Thread{}, calls: map[string][]pipeline.CallRow{}, steps: map[string][]pipeline.StepRow{}}
	R.notes = sessionNotes(t, R.turns)
	for _, x := range t.Threads {
		if x.SessionID.OK {
			k := x.Tool + ":" + x.SessionID.S
			R.threads[k] = append(R.threads[k], x)
		}
	}
	for _, c := range t.Calls {
		if c.Key.OK && c.Kind != "wrapper" {
			R.calls[c.Key.S] = append(R.calls[c.Key.S], c)
		}
	}
	for _, s := range t.Steps {
		if s.Key.OK {
			R.steps[s.Key.S] = append(R.steps[s.Key.S], s)
		}
	}
	return R
}

// Session is one rendered session.
type Session struct {
	Text         string
	Locs         map[string]string
	NUser        int
	InstrCurrent bool
}

// Session renders one session (key "tool:session_id"). currentInstr: when the log has no instruction
// blocks, read the working folder's instruction files now.
func (R *Renderer) Session(key string, currentInstr bool) Session {
	tool, _, _ := strings.Cut(key, ":")
	turns, notes := R.turns[key], R.notes[key]
	roots := rootThreads(R.threads[key])
	var files []string
	for _, x := range roots {
		files = append(files, x.File)
	}
	S := Session{Locs: map[string]string{}}
	parts := S.addInstructions(tool, roots, files, currentInstr)

	heading := "\n## Session transcript (U = user request, A = what the agent did after that request)\n" + editsNote + notesNote(notes)
	if slices.ContainsFunc(turns, sentMidway) {
		heading += midwayNote
	}
	parts = append(parts, heading)

	agent := agentWork{R.calls[key], R.steps[key], R.threads[key], files, repliesOf(tool, roots),
		sync.OnceValue(func() toolLog { return readToolLog(tool, files) })}
	n := 0
	for i, t := range turns {
		lo, hi := turnSpot(t), endless
		if i+1 < len(turns) {
			hi = turnSpot(turns[i+1])
		}
		got := notesIn(notes, lo, hi)
		if numberedTurn(t) {
			n++
			u, words := requestText(tool, t, got.plan)
			a := agent.between(lo, got.end)
			S.Locs[fmt.Sprintf("U%d", n)], S.Locs[fmt.Sprintf("A%d", n)] = words, a
			parts = append(parts, fmt.Sprintf("[U%d]%s", n, u), fmt.Sprintf("[A%d] %s", n, a))
			if len(got.during) > 0 {
				parts = append(parts, "(While it worked on this, the agent received "+programMessages(got.during)+")")
			}
		} else {
			parts = append(parts, "(the user interrupted the agent)")
		}
		if len(got.later) > 0 { // what followed in turns programs started, up to the user's next turn
			a := agent.between(got.end, hi)
			if n > 0 {
				S.Locs[fmt.Sprintf("A%d", n)] += "\n" + a
			}
			parts = append(parts, got.laterPart(n, a))
		}
	}
	S.Text, S.NUser = strings.Join(parts, "\n\n"), n
	return S
}

// addInstructions gives the instruction files their locations (I1, I2, …) and returns them as shown, under their heading.
func (S *Session) addInstructions(tool string, roots []logs.Thread, files []string, current bool) []string {
	instr := InstructionsFor(tool, files)
	if current && len(instr) == 0 {
		cwd := ""
		if i := slices.IndexFunc(roots, func(x logs.Thread) bool { return x.Cwd.OK }); i >= 0 {
			cwd = roots[i].Cwd.S
		}
		instr = CurrentInstructionFiles(tool, cwd)
		S.InstrCurrent = len(instr) > 0
	}
	if len(instr) == 0 {
		return []string{"## Instructions that applied to this session\n(none found in the log)"}
	}
	parts := []string{"## Instructions that applied to this session (as found in the log)"}
	total := 0
	for i, in := range instr {
		t := Clip(in.Text, min(MaxInstr, max(MaxInstrTotal-total, 500)))
		total += py.Len(t)
		loc := fmt.Sprintf("I%d", i+1)
		S.Locs[loc] = t
		parts = append(parts, "["+loc+"] "+in.Kind+"\n"+t)
	}
	return parts
}

func isUserThread(x logs.Thread) bool { return x.Source.OK && x.Source.S == "user" }

// rootThreads are the session's threads the user talked to, or its earliest one when no thread says so.
func rootThreads(threads []logs.Thread) []logs.Thread {
	roots := slices.DeleteFunc(slices.Clone(threads), func(x logs.Thread) bool { return !isUserThread(x) })
	if len(roots) > 0 || len(threads) == 0 {
		return roots
	}
	first := threads[0]
	for _, x := range threads[1:] {
		if lessTS(x.Start, first.Start) {
			first = x
		}
	}
	return []logs.Thread{first}
}

var (
	reCommandName = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	reCommandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	reAnswer      = py.Re(`(?s)<send_user_message_question_reply>\s*(.*?)\s*</send_user_message_question_reply>`)
	reFileLine    = py.Re(`^##\s+(.+?):\s+(/\S.*|~/\S.*)$`)
	reMyRequest   = py.Re(`##\s*My request(?: for Codex)?:\s*`)
	reBrowser     = regexp.MustCompile(`(?s)<in-app-browser-context[^>]*>.*?</in-app-browser-context>`)
	reImageRef    = py.Re(`\[Image #\d+\]`)
	rePasted      = regexp.MustCompile(`</?pasted_content[^>]*>`)
	reReminder    = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	reImageTag    = regexp.MustCompile(`<image(?:[^\p{L}\p{N}_>][^>]*)?>(?:</image>)?`) // "image" as a whole word: no letter or digit of any script after it
)

// CleanTurn returns a user turn as displayed: request text, attachment names and its source
// (owner, coordinator, slash, answer).
func CleanTurn(t string) (string, []string, string) {
	source := "owner"
	if _, after, ok := strings.Cut(t, "=== TASK ==="); ok {
		source, t = "coordinator", after // written by an orchestrating agent, not typed by the owner
	} else if strings.Contains(t, "You are a dispatched worker") {
		source = "coordinator"
	}
	if m := reCommandName.FindStringSubmatch(t); m != nil {
		s := py.Strip(m[1])
		if a := reCommandArgs.FindStringSubmatch(t); a != nil && py.Strip(a[1]) != "" {
			s += " " + py.Strip(a[1])
		}
		return s, nil, "slash"
	}
	if loc := reAnswer.FindStringSubmatchIndex(t); loc != nil {
		if s, ok := answers(t[loc[2]:loc[3]]); ok {
			if rest := py.Strip(t[:loc[0]] + t[loc[1]:]); rest != "" {
				s = append(s, rest)
			}
			return strings.Join(s, "\n"), nil, "answer"
		}
	}
	var atts []string
	for _, line := range strings.Split(t, "\n") {
		if fm := reFileLine.FindStringSubmatch(py.Strip(line)); fm != nil {
			atts = append(atts, py.Strip(fm[1]))
		}
	}
	if strings.Contains(t, "## My request") { // the judge's input is fixed; who wrote a turn is told by logs.Request
		parts := reMyRequest.Split(t, -1)
		t = parts[len(parts)-1]
	}
	t = reBrowser.ReplaceAllLiteralString(t, "[browser page context]")
	t = reImageTag.ReplaceAllLiteralString(t, "")
	t = reImageRef.ReplaceAllLiteralString(t, "[image]")
	t = rePasted.ReplaceAllLiteralString(t, "\n")
	t = reReminder.ReplaceAllLiteralString(t, "")
	return py.Strip(t), atts, source
}

// answers formats answers to the agent's questions. ok is false for a text that is not JSON, or has something else than
// objects.
func answers(js string) (out []string, ok bool) {
	v, err := py.Loads(js)
	items := []py.Value{v}
	if v.K == py.Arr {
		items = v.A
	}
	for _, it := range items {
		if it.K != py.Obj {
			return nil, false
		}
		a := []py.Value{it.Get("answer")}
		if a[0].K == py.Arr {
			a = a[0].A
		}
		var parts []string
		for _, x := range a {
			parts = append(parts, py.PyStr(x))
		}
		out = append(out, "[answered the agent's question] "+textField(it, "question")+" → "+strings.Join(parts, ", "))
	}
	return out, err == nil
}

// requestText is a user's request as shown after its number, and the words a quote of the user is checked against: not
// the lines and marks added here.
func requestText(tool string, t pipeline.TurnRow, plan bool) (shown, words string) {
	text, atts, src := CleanTurn(t.Text)
	marks := ""
	if tool == "agy" { // marker lines after the request: the header tag is followed by the user's own words
		text, marks = logs.SplitAgyTurn(text)
	}
	words = Clip(text, MaxU)
	u := words
	if marks != "" { // right under the request, never after a blank line (that would look like a new block)
		u = strings.TrimRight(u, " \t\r\n") + "\n" + marks
	}
	if len(atts) > 0 {
		u += "\n(attachments: " + strings.Join(atts[:min(6, len(atts))], ", ") + ")"
	}
	tag := ""
	switch {
	case src == "slash", tool == "agy" && t.Kind == "slash": // the Antigravity CLI writes a slash command as typed
		tag = " [slash command]"
	case src == "answer":
		tag = " [answer to the agent's question]"
	}
	if sentMidway(t) {
		tag += midwayMark
	}
	if plan {
		tag += " [plan mode]"
	}
	return tag + " " + u, words
}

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
	if !t.Typed && !t.Midway {
		return false
	}
	_, _, src := CleanTurn(t.Text)
	return src != "answer"
}

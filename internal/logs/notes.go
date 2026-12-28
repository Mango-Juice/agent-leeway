package logs

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Note is something a log certainly says about the course of a conversation besides the user's turns: a message a
// program put into it, what the user typed while the agent was at work, or a turn in plan mode. Notes stand apart from
// the turns, which the reference counts.
type Note struct {
	TS   int64
	Line int    // see Turn
	Kind string // NoteProgram, NoteTyped, NotePlan
	Text string // of a program's message its short text (programText), "" when the log has none; typed: the words
	// Starts says that a program's message began a turn of its own: the agent had ended the one before. What the agent
	// does from there on does not answer the user's last request.
	Starts bool
}

const (
	NoteProgram = "program" // a message certainly not typed by the user
	NoteTyped   = "typed"   // a message the user typed while the agent worked, which the log keeps outside the turns
	NotePlan    = "plan"    // the user's turn of this time was sent in plan mode
)

// noteMax is how much of a program's message is kept (code points). It bounds the cache; how much of it the judge reads
// is the renderer's choice.
const noteMax = 2000

// noteParts are the parts of a program's message that say what it is about, in the wrappers Claude Code
// (task-notification), Codex (codex_delegation, heartbeat) and the Antigravity CLI (SYSTEM_MESSAGE) put around one.
var noteParts = []*regexp.Regexp{
	regexp.MustCompile(`(?s)^\s*<task-notification>.*?<summary>(.*?)</summary>`),
	regexp.MustCompile(`(?s)^\s*<codex_delegation>.*?<input>(.*?)</input>`),
	regexp.MustCompile(`(?s)^\s*<heartbeat>.*?<instructions>(.*?)</instructions>`),
	regexp.MustCompile(`(?s)^\s*The following is a <SYSTEM_MESSAGE> not actually sent by the user\..*?\n<SYSTEM_MESSAGE>\s*(.*?)\s*(?:</SYSTEM_MESSAGE>.*)?$`),
}

// programText is the text of a program's message without the wrapper it came in.
func programText(s string) string {
	for _, re := range noteParts {
		if m := re.FindStringSubmatch(s); m != nil {
			s = m[1]
			break
		}
	}
	return strings.Clone(py.Head(strings.TrimSpace(s), noteMax))
}

func (b *builder) note(n Note) {
	n.Line = b.line
	b.notes = append(b.notes, n)
}

// program notes a message a program put into the conversation. It begins a turn only when the agent had ended the one
// before (b.working); one that arrives while the agent works, or before it answered the user, does not. It is the text of
// a Codex turn already noted by its trigger, when that has none yet (b.unsaid).
func (b *builder) program(ts int64, text string) {
	if b.unsaid {
		b.notes[len(b.notes)-1].Text, b.unsaid = programText(text), false
		return
	}
	b.note(Note{TS: ts, Kind: NoteProgram, Text: programText(text), Starts: !b.working})
	b.working = true
}

// acted says that the agent did something: it had read the programs' messages before it. What comes later is not the
// message its turn began with.
func (b *builder) acted() {
	b.actedTo, b.unsaid = len(b.notes), false
	if b.task == asked {
		b.task = atWork
	}
}

// turn adds a turn of the user. One that is a program's message as a whole stays in the list, as the reference has it,
// and is marked. So does the message of a Codex turn whose trigger says that a program began it (b.unsaid).
func (b *builder) turn(t Turn) {
	t.Line = b.line
	if r := Request(b.tool, t.Text); b.unsaid && t.Kind == "human" || agentMail(r) || b.tool == "codex" && codexWrapped(r) {
		t.Noted = true
		b.program(t.TS, AfterNotices(r))
	} else {
		b.unsaid = false
		b.wasWorking, b.working = b.working, t.Kind != "interrupt"
		if b.working {
			b.readWith(t.TS)
			if t.Midway = b.task == atWork; b.task == started {
				b.task = asked
			}
		}
	}
	b.turns = append(b.turns, t)
}

// readWith moves the programs' messages the agent has not acted on yet to the user's message of this time: the agent
// reads them with it.
func (b *builder) readWith(ts int64) {
	b.begun = -1
	for i := b.actedTo; i < len(b.notes); i++ {
		if n := &b.notes[i]; n.Kind == NoteProgram {
			if n.Starts {
				b.begun = i
			}
			n.TS, n.Line, n.Starts = ts, b.line, false
		}
	}
}

// localCommand says that the user's last turn was a command Claude Code ran itself (its output follows): the agent is
// where it was before, and a program's message that had begun a turn still does.
func (b *builder) localCommand() {
	if n := len(b.turns); n > 0 && b.turns[n-1].Kind == "slash" {
		b.working = b.wasWorking
		if b.begun >= 0 {
			b.notes[b.begun].Starts = true
		}
	}
}

// The first and the last line of a mail from another agent, as Orca hands it over. The logs keep such a mail as an
// ordinary message of the user, with no field that tells it from one.
const mailStart = "──── From: "

var (
	mailHead = regexp.MustCompile(`^` + mailStart + `.+ \((?:status|worker_done|escalation|question|handoff)\) ────$`)
	mailEnd  = regexp.MustCompile(`^(?:─{20,}|\[Agent mail\. .*\]|\[Orca: if this needs an answer, .*\])$`)
)

// agentMail says whether a request is a mail from another agent from its first line to its last, behind the notices
// Orca puts there. Only the envelope is looked at. With anything behind it or before it, or with a second mail (words
// may stand between the two), the request may hold a person's words and counts as theirs.
func agentMail(request string) bool {
	s := strings.TrimSpace(AfterNotices(request))
	if !strings.HasPrefix(s, mailStart) {
		return false
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	return mailHead.MatchString(lines[0]) && mailEnd.MatchString(lines[len(lines)-1]) && !slices.ContainsFunc(lines[1:], mailHead.MatchString)
}

// AfterNotices is a request without the notices Orca puts before it: a line "[Orca: ...]", most with a list between
// <<< and >>> under it. What follows the first >>> is not taken for a part of the list.
func AfterNotices(s string) string {
	for strings.HasPrefix(s, "[Orca: ") {
		line, rest, _ := strings.Cut(s, "\n")
		if !strings.HasSuffix(line, "]") {
			return s
		}
		if strings.HasPrefix(rest, "<<<\n") {
			_, rest, _ = strings.Cut(rest, "\n>>>\n")
		}
		s = strings.TrimSpace(rest)
	}
	return s
}

// claudeQueued notes a message Claude Code kept for the agent and handed over by itself (a queued_command attachment), once per
// id. It is the user's only when the log says so; it is a program's when the log says so or it is a whole agent mail. Of
// any other the log does not tell who wrote it: it is left out, as before.
func (b *builder) claudeQueued(a py.Value, ts int64) {
	id := strName(a.Get("source_uuid"))
	if !isStr(a.Get("type"), "queued_command") || b.queued[id] {
		return
	}
	text := claudeText(a.Get("prompt"))
	origin := a.Get("origin").Get("kind")
	switch {
	case strings.TrimSpace(text) == "":
		return
	case claudeProgram(origin, text), isStr(a.Get("commandMode"), "task-notification"), agentMail(text):
		b.program(ts, text)
	case isStr(origin, "human"):
		b.readWith(ts)
		b.working = true
		b.note(Note{TS: ts, Kind: NoteTyped, Text: strings.Clone(text)})
	default:
		return
	}
	if id != "" {
		if b.queued == nil {
			b.queued = map[string]bool{}
		}
		b.queued[id] = true
	}
}

// claudeProgram says that a Claude Code message is certainly not the user's: by its origin, or, in older logs without
// one, as a notice about a background task. Any other origin stays as it was.
func claudeProgram(origin py.Value, text string) bool {
	return inStrs(origin, "task-notification", "peer") || origin.IsNull() && strings.HasPrefix(py.LStrip(text), "<task-notification")
}

// codexProgram are the Codex turn triggers that are certainly not the user: a schedule, and another thread's agent.
// goal, resume_interrupted_task and exec go on with, or carry, what the user asked; those and unknown ones stay as
// they were.
func codexProgram(trigger py.Value) bool {
	return inStrs(trigger, "automation_heartbeat_scheduled", "app_tool_send_message")
}

// codexWrapped says that a text is, from start to end, in a wrapper Codex puts around what a schedule or another
// thread's agent sends. Words behind it, or between two of them, may be the user's.
func codexWrapped(s string) bool {
	s = strings.TrimSpace(s)
	return slices.ContainsFunc([]string{"heartbeat>", "codex_delegation>"}, func(tag string) bool {
		return strings.HasPrefix(s, "<"+tag) && strings.HasSuffix(s, "</"+tag) && strings.Count(s, "</"+tag) == 1
	})
}

// codexTurn is a turn's start: the one before has ended, and the trigger may say that no person began this one. Its
// message, when the log has it, follows, and older logs have only that.
func (b *builder) codexTurn(p py.Value, ts int64) {
	b.working, b.unsaid = false, false
	b.task = started
	b.plan = isStr(p.Get("collaboration_mode_kind"), "plan")
	if codexProgram(b.trigger) {
		b.program(ts, "")
		b.unsaid = true
	}
}

// taskOver ends the Codex task under way: a message after it is not one sent while the agent worked.
func (b *builder) taskOver() { b.task = noTask }

// claudeText is a message's text: a string, or its text parts.
func claudeText(content py.Value) string {
	switch content.K {
	case py.Str:
		return content.S
	case py.Arr:
		var parts []string
		for _, c := range content.A {
			if c.K == py.Obj && isStr(c.Get("type"), "text") {
				parts = append(parts, textOrEmpty(c.Get("text"), c.Has("text")))
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// keptNotes are the notes that stand: without the programs' messages the agent never acted on, as a notice after its last
// answer.
func (b *builder) keptNotes() []Note {
	var out []Note
	for i, n := range b.notes {
		if n.Kind != NoteProgram || i < b.actedTo {
			out = append(out, n)
		}
	}
	return out
}

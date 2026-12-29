package logs

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

var (
	exitRE      = py.Re(`(?:Process exited with code|Exit code:?)\s*(-?\d+)`)
	patchFileRE = py.Re(`\*\*\* (?:Update|Add|Delete) File: (.+)`)
	codexReadRE = py.Re(`^\s*(?:cat|sed -n \S+|head(?: -n ?\d+)?|tail(?: -n ?\d+)?|nl -ba)\s+(\S+)\s*$`)
	claudeRead  = py.Re(`^\s*(?:cat|sed -n \S+|head(?: -n ?\d+)?|tail(?: -n ?\d+)?)\s+(\S+)\s*$`)
)

// builder collects one thread while a file is read.
//
// From where the agent stands (working, task) the notes learn whether a program's message began a turn. A user's turn
// copies working to wasWorking, sets it, and hands the messages not acted on yet (from actedTo) to readWith, which
// keeps in begun the one that had begun a turn; localCommand takes the three back when the turn was only a local
// command. Codex names a program's turn before its message comes: codexTurn sets unsaid, and that message, a user's
// turn or anything the agent does (acted) clears it.
type builder struct {
	tool, path string
	th         Thread
	trigger    py.Value
	steps      []Step
	calls      []Call
	turns      []Turn
	pending    []int
	images     []Image
	imageCall  map[int]int // image index -> call index (Codex: the call's response is known only later)
	startRaw   string
	endRaw     string
	notes      []Note
	line       int             // of the record being read
	actedTo    int             // the notes before this one came before something the agent did
	working    bool            // the agent has something to do: it was given a message and has not ended its turn
	wasWorking bool            // working before the user's last turn
	begun      int             // the note readWith last took a turn's start from, -1 for none
	plan       bool            // Codex: the turn is in plan mode
	task       taskState       // Codex: how far the task under way is
	unsaid     bool            // Codex: the last note is a program's turn whose message has not come yet
	queued     map[string]bool // Claude Code: the ids of the queued messages noted (claudeQueued)
}

// taskState is how far a Codex task is, from its task_started to its end.
type taskState int

const (
	noTask  taskState = iota
	started           // the user has sent no message in it yet
	asked             // the user has
	atWork            // and the agent has acted since
)

// span widens the thread's time span by one record's raw "timestamp".
func (b *builder) span(v py.Value) {
	if v.S == "" {
		return
	}
	if b.startRaw == "" || v.S < b.startRaw {
		b.startRaw = v.S
	}
	b.endRaw = max(b.endRaw, v.S)
}

func (b *builder) addStep(s Step) {
	b.actedTo = len(b.notes) // not acted: Codex may count a compaction before the message its turn began with
	s.Seq, s.Line, s.Trigger, s.InputTotal = len(b.steps), b.line, FromValue(b.trigger), s.Uncached+s.Cached+s.CacheWrite
	b.steps = append(b.steps, s)
	for _, ci := range b.pending {
		b.calls[ci].Step = s.Seq
	}
	b.pending = b.pending[:0]
}

func (b *builder) addCall(c Call, step int) int {
	b.acted()
	b.working = true
	c.Step, c.Line = step, b.line
	b.calls = append(b.calls, c)
	if step < 0 {
		b.pending = append(b.pending, len(b.calls)-1)
	}
	return len(b.calls) - 1
}

func (b *builder) lastStep() int { return len(b.steps) - 1 } // -1 when there is no step yet

// outText is a tool result as the text the model saw.
func outText(v py.Value) string {
	switch v.K {
	case py.Arr:
		parts := make([]string, len(v.A))
		for i, x := range v.A {
			if x.K == py.Obj {
				parts[i] = textOf(x.Get("text").Or(x.Get("content")))
			} else {
				parts[i] = py.PyStr(x)
			}
		}
		return strings.Join(parts, "\n")
	case py.Obj:
		return py.PyStr(v.Get("output").Or(v.Get("content")).Or(py.String(py.Dumps(v))))
	case py.Null:
		return ""
	}
	return py.PyStr(v)
}

func (b *builder) finish() *File {
	for i := range b.calls {
		if b.calls[i].Step < 0 {
			b.calls[i].Step = max(b.lastStep(), 0)
		}
	}
	th := b.th
	th.Tool, th.File, th.Start, th.End = b.tool, b.path, ParseTime(b.startRaw), ParseTime(b.endRaw)
	// one thread id per FILE (Codex continuation files reuse thread ids; Claude sub-agent names repeat)
	if b.tool == "codex" {
		th.ThreadID = fileID(b.path)
	} else {
		base := filepath.Base(b.path) // stored records name threads so: of a .jsonl.zst file as many letters are cut
		th.ThreadID = base[:max(0, len(base)-len(".jsonl"))] + "~" + H(b.path)[:6]
	}
	return &File{Thread: th, Steps: b.steps, Calls: b.calls, Turns: b.turns, Notes: b.keptNotes(), Images: b.images}
}

// codexNameRE is a rollout file name as Codex writes it (codex-rs/rollout/src/rollout_file_name.rs):
// rollout-<timestamp>-<thread id>.jsonl, or rollout-<timestamp>-<thread id>_<rollout id>.jsonl for a reverted
// thread (the thread id stays, the rollout id is new).
var codexNameRE = regexp.MustCompile(`^rollout-\d{4}-\d\d-\d\dT\d\d-\d\d-\d\d-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})?\.jsonl$`)

// CodexThreadID is the thread id in a rollout file name (a path of any system), the id of the file's own session_meta ("" when the name
// has another shape). It is not the thread key (fileID), which must stay unique per file: a reverted thread's
// rollouts share their thread id.
func CodexThreadID(path string) string {
	if m := codexNameRE.FindStringSubmatch(baseName(strings.TrimSuffix(path, ".zst"))); m != nil {
		return m[1]
	}
	return ""
}

// fileID is the key of a Codex thread, taken from its rollout file name (its last 35 letters: unique per
// file, but one letter short of the thread id; see CodexThreadID).
func fileID(path string) string {
	return py.Tail(strings.TrimSuffix(filepath.Base(strings.TrimSuffix(path, ".zst")), ".jsonl"), 35)
}

func inStrs(v py.Value, set ...string) bool { return v.K == py.Str && slices.Contains(set, v.S) }

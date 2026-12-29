package logs

import (
	"crypto/sha1"
	"encoding/hex"
	"math"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// NaT marks a missing or unreadable timestamp. As the smallest int64 it sorts before every time: code that compares
// times says what it does with it.
const NaT int64 = math.MinInt64

// NS is a string that may be absent.
type NS struct {
	S  string
	OK bool
}

// Some returns a present string.
func Some(s string) NS { return NS{s, true} }

// FromValue converts a JSON value: strings stay, null is absent, anything else is its text (py.PyStr).
func FromValue(v py.Value) NS {
	switch v.K {
	case py.Null:
		return NS{}
	case py.Str:
		return NS{v.S, true}
	}
	return NS{py.PyStr(v), true}
}

// fill sets n to v when n is absent or empty.
func (n *NS) fill(v py.Value) {
	if !n.Truthy() {
		*n = FromValue(v)
	}
}

// Truthy says that the string is there and not empty.
func (n NS) Truthy() bool { return n.OK && n.S != "" }

// Tri is yes, no or not known (whether a call failed).
type Tri uint8

const (
	TriNone Tri = iota
	TriFalse
	TriTrue
)

// TriOf converts a bool.
func TriOf(b bool) Tri {
	if b {
		return TriTrue
	}
	return TriFalse
}

// Thread is one log file: a main conversation or a sub-agent.
type Thread struct {
	Tool, File string
	ThreadID   string
	SessionID  NS
	ParentID   NS
	Source     NS
	Cwd        NS
	// Workspace is the Antigravity CLI workspace stored in a conversation's database, set only when the transcript
	// gives no folder (Cwd stays unset): it names the project and nothing else (no instruction files are looked up
	// from it, so the judge's input does not change)
	Workspace  NS
	Start, End int64 // from the earliest and latest timestamp strings (compared as strings)
	Model      NS
	Version    NS
	Originator NS
	Entrypoint NS
	// LaunchSource is Codex's session_meta "source" when it is a plain value (cli, vscode, exec, mcp, ...).
	LaunchSource NS
	// TypedPrompts counts Claude user prompts recorded as typed at the keyboard (promptSource typed,
	// suggestion_accepted or queued), which only the interactive terminal UI records.
	TypedPrompts int
}

// Step is one model response.
type Step struct {
	Seq             int
	TS              int64
	Trigger         NS
	Uncached        int64
	Cached          int64
	CacheWrite      int64
	Output          int64
	InputTotal      int64
	AfterCompaction bool
	// Model is the model recorded on this response (Claude: the message's model; Codex: the turn's model).
	Model NS
	// CW5m and CW1h split CacheWrite by cache lifetime (Claude Code's usage.cache_creation; both 0 when absent).
	CW5m, CW1h int64
	// MsgID is the vendor's id of the response (Claude Code only; "" when the log has none). A copied (forked)
	// conversation repeats the responses it starts with under the same ids.
	MsgID string
	Line  int // see Turn
}

// Call is one tool call.
type Call struct {
	TS       int64
	CallID   NS
	Name     NS
	Kind     string
	Target   NS
	Path     NS
	Failed   Tri
	OutChars int
	Step     int // -1 while waiting for the response that issued it
	Cwd      NS
	HasCwd   bool
	Line     int // see Turn
}

// Turn is one user turn (human request, slash command or interrupt).
type Turn struct {
	TS   int64
	Kind string
	Text string
	// Line is where the file has it: it orders what a file has at one time.
	Line int
	// Noted says that a Note holds this message, so it is no turn of its own: a program's (agentMail), or one the user
	// typed while the agent worked, which the log repeats
	Noted bool
	// Typed says that the user typed it while the agent worked (NoteTyped)
	Typed bool
	// Midway says that a Codex message came in the middle of a task, after an earlier one and after the agent had acted on
	// that. Unlike a Typed one it was always a turn, so older judgments read it, only without the mark
	Midway bool
}

// Event is something that can precede a cache rewrite (model change, tool list change, new request, ...).
type Event struct {
	TS   int64
	Kind string
}

// File is everything read from one log file.
type File struct {
	Thread   Thread
	Steps    []Step
	Calls    []Call
	Turns    []Turn
	Notes    []Note
	Events   []Event
	Stats    Stats
	Setup    *Setup // nil when the file says nothing about the setup
	Images   []Image
	Children []string // Antigravity CLI: the conversations this one started as sub-agents (see LinkAgy)
	// Antigravity CLI: signs that this conversation is one of Leeway's own judge runs (see AgyJudge)
	JudgeMarker, JudgeFolder bool
}

// H is a short hash of a text: the first 16 hex digits of the SHA-1 of its UTF-8, a lone surrogate as "?". Stored
// records hold it, so it must not change.
func H(s string) string {
	sum := sha1.Sum([]byte(py.ReplaceSurrogates(s, "?")))
	return hex.EncodeToString(sum[:])[:16]
}

// callKey is the target of a call known only by its arguments (a search, an MCP call): the hash of the arguments
// as ASCII JSON with sorted keys. The cache keeps it, so another spelling needs a new cacheVersion.
func callKey(args py.Value) string {
	return H(py.DumpsOpt(args, py.DumpOpts{EnsureASCII: true, SortKeys: true}))
}

// isoLayouts are the forms ParseTime reads, the usual one first.
var isoLayouts = func() []string {
	out := []string{time.RFC3339}
	for _, clock := range []string{"T15:04:05", " 15:04:05", "T15:04", " 15:04", "T15", " 15", ""} {
		for _, zone := range []string{"Z07:00", "Z0700", "Z07", ""} {
			out = append(out, time.DateOnly+clock+zone)
		}
	}
	return out
}()

// ParseTime reads an ISO 8601 timestamp in the forms the logs use: a date, optionally a time with a fraction, and
// optionally Z or an offset (without one it is UTC). It returns NaT when it cannot be read.
func ParseTime(s string) int64 {
	if s == "" {
		return NaT
	}
	if utc, ok := strings.CutSuffix(s, "z"); ok {
		s = utc + "Z"
	}
	for _, layout := range isoLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixNano()
		}
	}
	return NaT
}

// tsOf converts a raw "timestamp" value.
func tsOf(v py.Value) int64 { return ParseTime(v.S) }

// maxTokens clamps token counts so a corrupt value cannot overflow or turn negative (conversion of an
// out-of-range float to int64 differs between processors).
const maxTokens = 1 << 53

// tokenCount is a number of tokens, 0 when it is missing or no number.
func tokenCount(v py.Value) int64 {
	f, _ := v.Num()
	if math.IsNaN(f) {
		return 0
	}
	return int64(max(-maxTokens, min(f, maxTokens)))
}

var emptyObj = py.Value{K: py.Obj, O: &py.Object{}}

// equal compares decoded JSON values: the order of an object's keys does not matter, and 5 equals 5.0 except inside
// an array.
func equal(a, b py.Value) bool {
	if a.K == py.Obj && b.K == py.Obj && len(a.O.Keys) == len(b.O.Keys) {
		for i, k := range a.O.Keys {
			if other, ok := b.O.Get(k); !ok || !equal(a.O.Vals[i], other) {
				return false
			}
		}
		return true
	}
	x, isNumber := a.Num()
	if y, ok := b.Num(); ok && isNumber && a.Big == b.Big {
		return x == y
	}
	sorted := py.DumpOpts{SortKeys: true}
	return py.DumpsOpt(a, sorted) == py.DumpsOpt(b, sorted)
}

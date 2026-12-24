// Package pipeline turns parsed log files into the tables the leak and drift checks use: sessions, priced
// responses, per-response waste, who started each response (owner or automation) and the cache-rewrite table.
// It follows the Python reference implementation's sessions, waste, origin and cache-cause steps (not in this
// repository), keeping pandas'
// missing-value rules (NaN/NaT are skipped by sums and never equal anything).
package pipeline

import (
	"math"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// NaT is a missing timestamp.
const NaT = logs.NaT

// NaN is a missing number.
var NaN = math.NaN()

// StepRow is one model response with its thread and price.
type StepRow struct {
	logs.Step
	Tool      string
	ThreadID  string
	SessionID logs.NS
	Key       logs.NS
	// priced (steps_priced). ThreadModel is the thread's first model (the reference prices by it);
	// the product prices each response by Step.Model.
	ThreadModel              logs.NS
	PIn, PRead, PWrite, POut float64
	WCost                    float64
	// TTL is the cache lifetime that applies before this response (0 = the legacy per-tool lifetime).
	TTL time.Duration
	// Assumed names the model when its price came from a fallback row ("" = priced from its own row).
	Assumed string
	// Copied: the response is another conversation's, repeated at the start of this one (see copiedSteps). It is
	// context, and the state the responses after it start from; it costs nothing here and is in no count.
	Copied bool
}

// CallRow is one tool call with its thread.
type CallRow struct {
	logs.Call
	Tool      string
	ThreadID  string
	SessionID logs.NS
	Key       logs.NS
}

// TurnRow is one user turn with its thread.
type TurnRow struct {
	logs.Turn
	Tool      string
	ThreadID  string
	SessionID logs.NS
	Key       logs.NS
}

// NoteRow is one note (logs.Note) with its session.
type NoteRow struct {
	logs.Note
	ThreadID string
	Key      logs.NS
}

// CommitRow is one printed commit.
type CommitRow struct {
	logs.Commit
	Tool      string
	ThreadID  string
	SessionID logs.NS
}

// SetupRow is what one log file says about the setup sent with every request.
type SetupRow struct {
	Tool, ThreadID string
	Key            logs.NS // the session
	Cwd            logs.NS
	Start, End     int64
	Setup          logs.Setup
}

// ImageRow is one image a response read (logs.Image), with its thread.
type ImageRow struct {
	logs.Image
	Tool, ThreadID string
	Key            logs.NS
}

// Tables holds every table, in the reference's row order.
// Steps and Calls keep the rows a copied conversation repeats (StepRow.Copied; a call belongs to its response);
// Sessions, Waste and what is made of them do not.
type Tables struct {
	// OldestClaude is the oldest Claude Code transcript's time (UnixNano; 0 when none was read): Claude Code
	// deletes transcripts after 30 days by default, so earlier windows can lack its logs.
	OldestClaude int64
	// OldestAgy is the same for the Antigravity CLI logs when they are read (0 when none were read).
	OldestAgy int64
	// ReadFrom is the earliest modification time an Antigravity CLI log file had to have to be read (UnixNano; 0 =
	// every file): files older than it were found but not read, so their spend is not in these tables.
	ReadFrom   int64
	Threads    []logs.Thread
	Steps      []StepRow // steps (normalize order); priced fields filled by Sessions()
	Calls      []CallRow
	Turns      []TurnRow
	Notes      []NoteRow // of the user threads, without the typed ones, which are turns
	Commits    []CommitRow
	Events     map[string][]logs.Event // per thread id
	TurnsHuman []TurnRow
	Sessions   []Session
	Waste      []WasteRow
	Origin     []OriginRow
	SessOrigin []SessionOrigin
	ResetEv    []ResetEvent
	ResetSteps []ResetStep
	Stats      logs.Stats
	Setups     []SetupRow // files with setup facts, in discovery order
	Images     []ImageRow // images the model received (size only)
	Files      int
	Skipped    int
	// AgyJudgeSkipped counts Antigravity CLI conversations left out as Leeway's own judge runs (read, then dropped)
	AgyJudgeSkipped int
}

func keyOf(tool string, sid logs.NS) logs.NS {
	if !sid.OK {
		return logs.NS{}
	}
	return logs.Some(tool + ":" + sid.S)
}

// FromFiles concatenates parsed files (in discovery order) into the base tables.
func FromFiles(files []*logs.File) *Tables {
	files, judged := logs.DropAgyJudge(files) // Leeway's own Antigravity CLI judge runs are no sessions of the user
	logs.LinkAgy(files)                       // Antigravity CLI sub-agents are conversations of their own: join them to their parent
	copies := copiedSteps(files)
	t := &Tables{Events: map[string][]logs.Event{}, AgyJudgeSkipped: judged}
	for _, f := range files {
		th := f.Thread
		t.Threads = append(t.Threads, th)
		k := keyOf(th.Tool, th.SessionID)
		copied := copies[f]
		for _, s := range f.Steps {
			t.Steps = append(t.Steps, StepRow{Step: s, Tool: th.Tool, ThreadID: th.ThreadID, SessionID: th.SessionID, Key: k, Copied: copied[s.Seq]})
		}
		for _, c := range f.Calls {
			t.Calls = append(t.Calls, CallRow{Call: c, Tool: th.Tool, ThreadID: th.ThreadID, SessionID: th.SessionID, Key: k})
		}
		for _, u := range f.Turns {
			t.Turns = append(t.Turns, TurnRow{Turn: u, Tool: th.Tool, ThreadID: th.ThreadID, SessionID: th.SessionID, Key: k})
		}
		if !config.Legacy && th.Source.S == "user" { // the reference reads no notes
			for _, n := range f.Notes {
				if n.Kind == logs.NoteTyped {
					t.Turns = append(t.Turns, TurnRow{Turn: logs.Turn{TS: n.TS, Line: n.Line, Kind: "human", Text: n.Text, Typed: true}, Tool: th.Tool, ThreadID: th.ThreadID, SessionID: th.SessionID, Key: k})
					continue
				}
				t.Notes = append(t.Notes, NoteRow{Note: n, ThreadID: th.ThreadID, Key: k})
			}
		}
		for _, c := range f.Commits {
			if copied[c.Step] {
				continue // the owner's
			}
			t.Commits = append(t.Commits, CommitRow{Commit: c, Tool: th.Tool, ThreadID: th.ThreadID, SessionID: th.SessionID})
		}
		t.Events[th.ThreadID] = f.Events
		for _, im := range f.Images {
			t.Images = append(t.Images, ImageRow{Image: im, Tool: th.Tool, ThreadID: th.ThreadID, Key: k})
		}
		if f.Setup != nil {
			t.Setups = append(t.Setups, SetupRow{Tool: th.Tool, ThreadID: th.ThreadID, Key: k, Cwd: th.Cwd, Start: th.Start, End: th.End, Setup: *f.Setup})
		}
		t.Stats.Add(f.Stats)
	}
	t.Files = len(files)
	return t
}

// Build runs every stage after reading.
func (t *Tables) Build() {
	t.BuildSessions()
	t.BuildWaste()
	t.BuildOrigin()
	t.BuildResets()
}

// kahan is pandas' groupby sum (compensated summation; NaN skipped).
type kahan struct{ sum, c float64 }

func (k *kahan) add(x float64) {
	if math.IsNaN(x) {
		return
	}
	y := x - k.c
	t := k.sum + y
	k.c = (t - k.sum) - y
	k.sum = t
}

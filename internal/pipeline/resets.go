package pipeline

import (
	"math"
	"slices"
	"time"
)

// resetThreshold: a response is a cache *reset* when at least this share of the prefix the previous
// response already sent was not read from cache (gap below the TTL, not after a compaction).
const resetThreshold = 0.20

// Priority of events that can explain a reset (the first present one is the primary cause).
var Priority = []string{"model_change", "effort_change", "config_update", "tools_change", "shape_change", "developer_msg",
	"world_state_full", "settings_applied", "new_user_turn", "subagent_activity", "gap_over_5min"}

// ResetStep is a response considered for the reset table (valid previous response, no expiry).
type ResetStep struct {
	*StepRow
	PrevTS             int64
	MissTok, Frac, Mid float64
	Cls                string // reset | partial | clean
}

// ResetEvent is one response of a thread that has at least one reset, with the events before it.
type ResetEvent struct {
	Tool, ThreadID, Key string
	TS                  int64
	Cls                 string
	USD                 float64
	Flags               map[string]bool
}

// Primary is the highest-priority event before a reset, or "no_event_found".
func (e ResetEvent) Primary() string {
	for _, k := range Priority {
		if e.Flags[k] {
			return k
		}
	}
	return "no_event_found"
}

// BuildResets builds the reset table (cache_causes.reset_table).
func (t *Tables) BuildResets() {
	t.ResetSteps, t.ResetEv = nil, nil
	reset := map[string]bool{} // threads with one
	for _, w := range t.Waste {
		if math.IsNaN(w.prevIn) || w.AfterCompaction || w.MissExpiry > 0 || w.Tool == "agy" { // agy misses are shown by gap
			continue
		}
		r := ResetStep{StepRow: w.step, PrevTS: w.prevTS,
			MissTok: w.missed(), Mid: math.Max(w.MissCost-w.MissExpiry, 0), Cls: "clean"}
		r.Frac = r.MissTok / w.prevIn
		if r.Frac >= resetThreshold {
			r.Cls = "reset"
			reset[r.ThreadID] = true
		} else if r.Mid > 1e-9 {
			r.Cls = "partial"
		}
		t.ResetSteps = append(t.ResetSteps, r)
	}
	for _, r := range t.ResetSteps { // thread by thread, as the responses are sorted
		if !reset[r.ThreadID] {
			continue
		}
		flags := map[string]bool{}
		for _, e := range t.Events[r.ThreadID] {
			if e.TS > r.PrevTS && e.TS <= r.TS && slices.Contains(Priority, e.Kind) { // NaT is the smallest int64: before every time
				flags[e.Kind] = true
			}
		}
		if r.TS != NaT && r.PrevTS != NaT && r.TS-r.PrevTS > int64(5*time.Minute) {
			flags["gap_over_5min"] = true
		}
		t.ResetEv = append(t.ResetEv, ResetEvent{Tool: r.Tool, ThreadID: r.ThreadID, Key: r.Key.S, TS: r.TS, Cls: r.Cls, USD: r.Mid, Flags: flags})
	}
}

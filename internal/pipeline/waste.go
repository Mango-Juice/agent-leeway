package pipeline

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// WasteRow is the mechanical waste of one response (step_waste).
type WasteRow struct {
	Key                                string
	Tool, ThreadID                     string
	Seq                                int
	TS                                 int64
	WCost, MissCost, MissExpiry        float64
	Sub, AfterCompaction               bool
	CFail, CRepeat, CReread            float64
	NFail, NRepeat, NReread, NOversize int
	// Gap is, for an Antigravity CLI response with a cache miss, how long after the previous response it came:
	// "short" (under 5 minutes), "mid" (5 to 60) or "long" (over 60). Gemini publishes no cache lifetime, so a
	// miss is shown by gap, never called an expiry.
	Gap      string
	Oversize float64
	// Image is the cost of images first read by this response staying in the context: re-read by every later
	// response of the thread until compaction (at most 200), at the cache-read price. The first read is not counted.
	Image  float64
	NImage int
	// Assumed is the model name when the response was priced with a fallback row; Tokens are its input and output.
	Assumed string
	Tokens  int64
	// kept for the reset table
	prevIn float64
	prevTS int64
	step   *StepRow
}

// geminiReprocessTokens: "For smaller additions, Gemini re-processes the last 2,050 tokens of the previous
// request at the standard input rate" (aistudio.google.com/docs/caching, read 2026-11-26).
const geminiReprocessTokens = 2050

// gapBucket is the time since the previous response, in three bands ("" when either time is unknown).
func gapBucket(ts, prev int64) string {
	if ts == NaT || prev == NaT {
		return ""
	}
	switch d := ts - prev; {
	case d < int64(5*time.Minute):
		return "short"
	case d <= int64(time.Hour):
		return "mid"
	}
	return "long"
}

// stepKey names a response: its thread and number.
type stepKey struct {
	thread string
	seq    int
}

// Why a call's cost was wasted; the first that applies counts.
const (
	callFail   = 1 + iota // 2nd or later failure in a row
	callRepeat            // the same command for the 3rd or later time
	callReread            // the same read of an unchanged file
	callCauses
)

// callSum adds up what the calls of one response cost and wasted.
type callSum struct {
	calls int // without the wrappers: their real commands carry the cost
	over  Sum
	cost  [callCauses]Sum
	n     [callCauses]int
	nOver int
}

// BuildWaste computes per-response waste: cache misses (expiry or mid-session), oversized tool output,
// repeated commands, consecutive failures and unchanged re-reads (waste.build).
func (t *Tables) BuildWaste() {
	rows := t.wasteRows()
	index := map[stepKey]int{}
	last := map[string]int{} // the number of the thread's last response
	for i := range rows {
		rows[i].cacheMiss()
		index[stepKey{rows[i].ThreadID, rows[i].Seq}] = i
		last[rows[i].ThreadID] = rows[i].Seq
	}
	sums := t.callWaste(rows, index, last)
	t.imageWaste(rows, index, last)
	t.Waste = nil
	for _, r := range rows {
		if r.step.Copied { // counted where it was paid for; the rows after it needed it as their previous response
			continue
		}
		x := sums[index[stepKey{r.ThreadID, r.Seq}]]
		r.Oversize, r.NOversize = x.over.Total, x.nOver
		r.CFail, r.CRepeat, r.CReread = x.cost[callFail].Total, x.cost[callRepeat].Total, x.cost[callReread].Total
		r.NFail, r.NRepeat, r.NReread = x.n[callFail], x.n[callRepeat], x.n[callReread]
		t.Waste = append(t.Waste, r)
	}
}

// wasteRows are the rows of the sessions' responses, thread by thread in order, each with what the response before it
// sent.
func (t *Tables) wasteRows() []WasteRow {
	keep := map[string]bool{}
	for _, s := range t.Sessions {
		keep[s.Key] = !s.Exclude
	}
	user := t.userThreads()
	var steps []*StepRow
	for i := range t.Steps {
		if s := &t.Steps[i]; keep[s.Key.S] {
			steps = append(steps, s)
		}
	}
	slices.SortStableFunc(steps, func(a, b *StepRow) int {
		return cmp.Or(cmp.Compare(a.ThreadID, b.ThreadID), cmp.Compare(a.Seq, b.Seq))
	})
	rows := make([]WasteRow, len(steps))
	for i, s := range steps {
		r := WasteRow{Key: s.Key.S, Tool: s.Tool, ThreadID: s.ThreadID, Seq: s.Seq, TS: s.TS, WCost: s.WCost,
			Sub: !user[s.ThreadID], AfterCompaction: s.AfterCompaction, prevIn: NaN, prevTS: NaT, step: s,
			Assumed: s.Assumed, Tokens: s.InputTotal + s.Output}
		if i > 0 && steps[i-1].ThreadID == s.ThreadID {
			r.prevIn, r.prevTS = float64(steps[i-1].InputTotal), steps[i-1].TS
		}
		rows[i] = r
	}
	return rows
}

// cacheMiss prices the prefix the previous response already sent and this one did not read from the cache.
func (r *WasteRow) cacheMiss() {
	s := r.step
	miss := 0.0
	if !math.IsNaN(r.prevIn) && !s.AfterCompaction {
		miss = r.missed()
	}
	if s.Tool == "agy" && miss <= geminiReprocessTokens {
		miss = 0 // not a miss of the cache
	}
	paidPrice := s.PIn
	if paidTok := s.Uncached + s.CacheWrite; paidTok > 0 {
		paidPrice = (float64(s.Uncached)*s.PIn + float64(s.CacheWrite)*s.PWrite) / float64(paidTok)
	}
	r.MissCost = miss * math.Max(paidPrice-s.PRead, 0) / 1e6
	if s.TTL > 0 && s.TS != NaT && r.prevTS != NaT && s.TS-r.prevTS > int64(s.TTL) {
		r.MissExpiry = r.MissCost
	}
	if s.Tool == "agy" && r.MissCost > 0 {
		r.Gap = gapBucket(s.TS, r.prevTS)
	}
}

// missed is how many tokens of the prefix the previous response sent were not read from the cache.
func (r *WasteRow) missed() float64 {
	return math.Max(math.Min(r.prevIn, float64(r.step.InputTotal))-float64(r.step.Cached), 0)
}

// wasteCall is one call of a thread with waste rows.
type wasteCall struct {
	*CallRow
	row   int // of its response, -1 when the response is not among the rows
	cause int // callFail, callRepeat or callReread; 0 when its cost was not wasted
}

// callWaste sums the calls of each row's response.
func (t *Tables) callWaste(rows []WasteRow, index map[stepKey]int, last map[string]int) []callSum {
	sums := make([]callSum, len(rows))
	var calls []wasteCall
	for i := range t.Calls {
		c := &t.Calls[i]
		if _, ok := last[c.ThreadID]; !ok {
			continue
		}
		row, ok := index[stepKey{c.ThreadID, c.Step}]
		if !ok {
			row = -1
		} else if c.Kind != "wrapper" {
			sums[row].calls++
		}
		calls = append(calls, wasteCall{CallRow: c, row: row})
	}
	findCauses(calls)
	for _, c := range calls {
		if c.row < 0 {
			continue
		}
		s, x := rows[c.row].step, &sums[c.row]
		if c.Kind != "wrapper" { // the calls of a response share its cost
			x.cost[c.cause].Add(s.WCost / float64(x.calls))
			x.n[c.cause]++
		}
		// oversized tool output, only outputs the model received: Codex item_completed records
		// ('command', 'file_change', 'mcp:*') hold raw process output that Codex truncates first
		if name := c.Name.S; c.Tool == "codex" && (name == "command" || name == "file_change" || strings.HasPrefix(name, "mcp:")) {
			continue
		}
		excess := math.Max(float64(c.OutChars-config.ExcessOutputChars), 0) / config.CharsPerToken
		x.over.Add(excess * (s.PIn + s.PRead*math.Min(float64(last[s.ThreadID]-s.Seq), 200)) / 1e6)
		if c.OutChars > config.ExcessOutputChars {
			x.nOver++
		}
	}
	return sums
}

// findCauses sorts the calls thread by thread in (time, response) order and sets the cause of each that was wasted.
func findCauses(calls []wasteCall) {
	slices.SortStableFunc(calls, func(a, b wasteCall) int {
		return cmp.Or(cmp.Compare(a.ThreadID, b.ThreadID), cmpTS(a.TS, b.TS), cmp.Compare(a.Step, b.Step))
	})
	var failed bool
	var seen, edits map[logs.NS]int
	var lastRead map[[2]logs.NS]int // by command and file, the edits of the file before it
	for i := range calls {
		c := &calls[i]
		if i == 0 || calls[i-1].ThreadID != c.ThreadID {
			failed, seen, edits, lastRead = false, map[logs.NS]int{}, map[logs.NS]int{}, map[[2]logs.NS]int{}
		}
		switch c.Kind {
		case "edit", "edit_record":
			edits[c.Path]++
		case "exec", "read", "search", "commit", "mcp":
			if c.Kind == "read" && c.Target.Truthy() {
				key := [2]logs.NS{c.Target, c.Path}
				if n, ok := lastRead[key]; ok && n == edits[c.Path] {
					c.cause = callReread
				}
				lastRead[key] = edits[c.Path]
			}
			if seen[c.Target]++; seen[c.Target] >= 3 {
				c.cause = callRepeat
			}
			before := failed
			if failed = c.Failed == logs.TriTrue; failed && before {
				c.cause = callFail
			}
		}
	}
}

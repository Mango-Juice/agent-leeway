package pipeline

import (
	"math"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// The amounts below are worked out by hand from the rules in docs/how-it-works.md, never copied from the program's
// output. The prices are round ones, in USD per million tokens, so a new price table changes nothing here.
var handPrices = config.Price{In: 10, Read: 1, Write: 20, Out: 50}

const mtok = 1_000_000

// wasteOf builds the waste and reset tables of a thread at handPrices.
func wasteOf(f *logs.File) *Tables {
	tb := FromFiles([]*logs.File{f})
	tb.BuildSessions()
	for i := range tb.Steps {
		tb.Steps[i].price(handPrices)
	}
	tb.BuildWaste()
	tb.BuildResets()
	return tb
}

func wantUSD(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s: $%v, want $%v", what, got, want)
	}
}

// The first response sends 1M tokens; the second has 1.1M, of which 0.4M come from the cache. 0.6M of the first
// million are paid again, for the price paid less the 1 a cache read costs.
func TestCacheMissByHand(t *testing.T) {
	uncached, written := logs.Step{Cached: 0.4 * mtok, Uncached: 0.7 * mtok}, logs.Step{Cached: 0.4 * mtok, CacheWrite: 0.7 * mtok}
	compacted := uncached
	compacted.AfterCompaction = true
	for _, c := range []struct {
		name         string
		minute       float64
		second       logs.Step
		miss, expiry float64
		resetSteps   int
	}{
		{"paid as input", 1, uncached, 5.40, 0, 1},                                                // 0.6 x (10 - 1)
		{"paid as a cache write", 1, written, 11.40, 0, 1},                                        // 0.6 x (20 - 1)
		{"a smaller request", 1, logs.Step{Cached: 0.2 * mtok, Uncached: 0.3 * mtok}, 2.70, 0, 1}, // it had room for 0.5 of the first million: 0.3 x (10 - 1)
		{"after a compaction", 1, compacted, 0, 0, 0},                                             // the prefix is new: nothing was lost
		{"past the hour the cache lives", 61, uncached, 5.40, 5.40, 0},                            // an expiry, so no reset
	} {
		tb := wasteOf(thread("claude", "c", opus(0, logs.Step{Uncached: mtok}), opus(c.minute, c.second)))
		wantUSD(t, c.name+", miss", tb.Waste[1].MissCost, c.miss)
		wantUSD(t, c.name+", expiry", tb.Waste[1].MissExpiry, c.expiry)
		if len(tb.ResetSteps) != c.resetSteps {
			t.Errorf("%s: %d responses considered for a reset, want %d", c.name, len(tb.ResetSteps), c.resetSteps)
		}
	}
}

// A reset is a response that did not read at least a fifth of the 1M tokens before it from the cache.
func TestResetShareByHand(t *testing.T) {
	for missed, want := range map[int64]string{200_000: "reset", 199_999: "partial", 0: "clean"} { // 20 %, just under, none
		tb := wasteOf(thread("claude", "c", opus(0, logs.Step{Uncached: mtok}), opus(1, logs.Step{Cached: mtok - missed, Uncached: missed})))
		if got := tb.ResetSteps[0].Cls; got != want {
			t.Errorf("%d tokens missed: %s, want %s", missed, got, want)
		}
	}
}

// Every response costs $5 (0.1M output at 50); its calls share that equally.
func TestWastedCallsByHand(t *testing.T) {
	call := func(step int, kind, target string, failed logs.Tri) logs.Call {
		return logs.Call{TS: at(float64(step)), Step: step, Kind: kind, Target: logs.Some(target), Path: logs.Some("/w/a.go"), Failed: failed}
	}
	ok, bad := logs.TriFalse, logs.TriTrue
	for _, c := range []struct {
		name                   string
		calls                  []logs.Call
		repeat, failed, reread float64
	}{
		{"the third time, beside another call", // half of the third response's 5
			[]logs.Call{call(0, "exec", "ls", ok), call(1, "exec", "ls", ok), call(2, "exec", "ls", ok), call(2, "exec", "pwd", ok)}, 2.50, 0, 0},
		{"twice only", []logs.Call{call(0, "exec", "ls", ok), call(1, "exec", "ls", ok)}, 0, 0, 0},
		{"the second and third failure in a row", // 5 + 5; the first failure is no waste
			[]logs.Call{call(0, "exec", "a", bad), call(1, "exec", "b", bad), call(2, "exec", "c", bad)}, 0, 10, 0},
		{"the same file read again", []logs.Call{call(0, "read", "a", ok), call(1, "read", "a", ok)}, 0, 0, 5},
		{"read again after an edit", // the file may be new to the agent
			[]logs.Call{call(0, "read", "a", ok), call(1, "edit", "e", ok), call(2, "read", "a", ok)}, 0, 0, 0},
		{"read again after a change Codex recorded",
			[]logs.Call{call(0, "read", "a", ok), call(1, "edit_record", "e", ok), call(2, "read", "a", ok)}, 0, 0, 0},
		{"an MCP call for the third time", []logs.Call{call(0, "mcp", "m", ok), call(1, "mcp", "m", ok), call(2, "mcp", "m", ok)}, 5, 0, 0},
	} {
		f := thread("claude", "c", opus(0, logs.Step{Output: mtok / 10}), opus(1, logs.Step{Output: mtok / 10}), opus(2, logs.Step{Output: mtok / 10}))
		f.Calls = c.calls
		var repeat, failed, reread float64
		for _, w := range wasteOf(f).Waste {
			repeat, failed, reread = repeat+w.CRepeat, failed+w.CFail, reread+w.CReread
		}
		wantUSD(t, c.name+", repeated", repeat, c.repeat)
		wantUSD(t, c.name+", failed", failed, c.failed)
		wantUSD(t, c.name+", read again", reread, c.reread)
	}
}

// followed is a thread of two responses and n more, all reading 0.1M tokens from the cache.
func followed(n int) *logs.File {
	steps := []logs.Step{opus(0, logs.Step{Uncached: mtok / 20})}
	for i := range n + 1 {
		steps = append(steps, opus(1+float64(i)/10, logs.Step{Cached: mtok / 10}))
	}
	return thread("claude", "c", steps...)
}

// An output of 440,000 characters is 400,000 over the limit, about 0.1M tokens: $1 when it comes in (at 10), then $0.10
// (at 1) for each later response, 200 at most.
func TestOversizedOutputByHand(t *testing.T) {
	for later, want := range map[int]float64{3: 1.30, 200: 21, 250: 21} { // 1 + 3 x 0.1; 1 + 200 x 0.1
		f := followed(later - 1)
		f.Calls = []logs.Call{{TS: at(0), Kind: "exec", OutChars: 440_000}}
		wantUSD(t, "oversized output", wasteOf(f).Waste[0].Oversize, want)
	}
}

// A picture of 1000 x 1000 is 1,296 tokens (36 x 36 patches, the vendor's example): $0.001296 (at 1) for each later
// response that carries it, 200 at most. The first read is not counted.
func TestCarriedImageByHand(t *testing.T) {
	picture := []logs.Image{{Step: 0, W: 1000, H: 1000}}
	for later, want := range map[int]float64{3: 0.003888, 200: 0.2592, 250: 0.2592} { // 3 x and 200 x 0.001296
		f := followed(later)
		f.Images = picture
		wantUSD(t, "carried image", wasteOf(f).Waste[1].Image, want)
	}
	// it has left the context when the input falls by three quarters of its size, 972 tokens
	for fall, want := range map[int64]float64{972: 0, 971: 0.001296} {
		f := thread("claude", "c", opus(0, logs.Step{Uncached: 1000}), opus(1, logs.Step{Cached: 9000}), opus(2, logs.Step{Cached: 9000 - fall}))
		f.Images = picture
		wantUSD(t, "image after the input fell", wasteOf(f).Waste[1].Image, want)
	}
}

// What a later response pays for the pictures of 1,296 and 100 (280 x 280, 10 x 10 patches) tokens it still carries, at 1.
func TestImagesStillCarriedByHand(t *testing.T) {
	large, small := logs.Image{Step: 0, W: 1000, H: 1000}, logs.Image{Step: 1, W: 280, H: 280} // read by the second and the third response
	for _, c := range []struct {
		name         string
		fourth       logs.Step
		large, small float64 // the third response carries the large one: $0.001296
	}{
		{"both", logs.Step{Cached: 9200}, 0.002592, 0.0001},
		{"after a compaction", logs.Step{Cached: 9200, AfterCompaction: true}, 0.001296, 0},
		{"the input fell by the large one: the older leaves first", logs.Step{Cached: 9200 - 1296}, 0.001296, 0.0001},
		{"only 698 tokens cached, half of the two", logs.Step{Cached: 698, Uncached: 8502}, 0.001944, 0.00005},
	} {
		f := thread("claude", "c", opus(0, logs.Step{Uncached: 1000}), opus(1, logs.Step{Cached: 9000}), opus(2, logs.Step{Cached: 9200}), opus(3, c.fourth))
		f.Images = []logs.Image{large, small}
		w := wasteOf(f).Waste
		wantUSD(t, c.name+", large", w[1].Image, c.large)
		wantUSD(t, c.name+", small", w[2].Image, c.small)
	}
}

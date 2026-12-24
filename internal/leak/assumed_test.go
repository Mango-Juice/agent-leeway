package leak

import (
	"math"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// The same model name in two tools is priced by two rows: each is said for itself.
func TestAssumedPricesPerTool(t *testing.T) {
	resp := func(tool string, tokens int64) Resp {
		return Resp{WasteRow: &pipeline.WasteRow{Tool: tool, Assumed: "local", Tokens: tokens}}
	}
	got := assumedPrices([]Resp{resp("codex", 100), resp("claude", 300), resp("claude", 100)})
	if len(got) != 2 || got[0].Tool != "claude" || got[0].Responses != 2 || math.Abs(got[0].TokenShare-0.8) > 1e-9 ||
		got[1].Tool != "codex" || got[1].Responses != 1 || got[0].PricedLike() == got[1].PricedLike() {
		t.Errorf("%+v", got)
	}
}

package config

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

// A prices.json copied with `prices --edit` before the notes were reworded (they cited an internal design note by number) reads as
// before: the note is free text.
func TestOldPricesCopyStillReads(t *testing.T) {
	old := regexp.MustCompile(`"note": "[^"]*"`).ReplaceAllString(string(assets.Prices), `"note": "docs/13 rubric v2, owner sessions, first run each"`)
	if !strings.Contains(old, "docs/13") {
		t.Fatal("no note to replace")
	}
	a, err := ParsePrices([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ParsePrices(assets.Prices)
	if len(a.Models) != len(b.Models) || a.Fallback["claude"] != b.Fallback["claude"] || a.MeasuredUSD["claude:opus"].USD != b.MeasuredUSD["claude:opus"].USD {
		t.Fatal("the old copy reads differently")
	}
}

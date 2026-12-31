package config

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

func TestPriceTableRowsHaveSources(t *testing.T) {
	p := Prices()
	if len(p.Models) < 30 || p.Read == "" {
		t.Fatalf("%d rows, read %q", len(p.Models), p.Read)
	}
	for _, m := range p.Models {
		if m.Source == "" || m.Read == "" || m.Input <= 0 || m.Output <= 0 {
			t.Errorf("%s: incomplete row %+v", m.ID, m)
		}
		if m.Provider == "anthropic" && (m.CacheWrite5m <= 0 || m.CacheWrite1h <= 0) {
			t.Errorf("%s: Claude rows need both write rates", m.ID)
		}
		if strings.HasPrefix(m.ID, "gpt-5.6") || strings.HasPrefix(m.ID, "gpt-6") {
			if m.CacheWrite <= 0 || m.Long == nil || m.TTLMinutes != 30 {
				t.Errorf("%s: GPT-5.6+ rows need a write rate, long-context rates and the 30-minute lifetime", m.ID)
			}
		}
	}
	for _, id := range []string{"claude-opus-4-8", "claude-sonnet-4-6", "claude-mythos-5-2", "gpt-6-astra", "gpt-6.2-astra", "gpt-6-luna"} {
		if _, ok := p.Lookup("x", id); !ok {
			t.Errorf("no row for %s", id)
		}
	}
	if r, _ := p.Lookup("claude", "claude-fable-5"); r.CacheRead != 1 {
		t.Errorf("Fable 5 cache read is $1 (0.1x), got %v", r.CacheRead)
	}
	for _, m := range p.Models {
		if m.PromoUntil != "" && m.PromoUntil < p.Read {
			t.Errorf("%s: its promotion ended on %s, before the table was read; give it the current price and dated changes", m.ID, m.PromoUntil)
		}
		for i, c := range m.Changes {
			if _, err := time.Parse("2006-01-02", c.From); err != nil || c.Input <= 0 || c.Output <= 0 || (i > 0 && c.From <= m.Changes[i-1].From) {
				t.Errorf("%s: changes need a date, rates and the oldest first: %+v", m.ID, c)
			}
		}
		for i := len(m.Changes) - 1; i >= 0; i-- { // the row has the rates in force when it was read
			if c := m.Changes[i]; c.From <= m.Read {
				if long := c.Long; c.Rates != m.Rates || (long != nil && *long != *m.Long) {
					t.Errorf("%s: the row's rates are not those of its change from %s", m.ID, c.From)
				}
				break
			}
		}
	}
}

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

func TestLookupMatchesIdsNotPrefixes(t *testing.T) {
	p := Prices()
	for model, want := range map[string]string{
		"claude-haiku-4-5-20251001": "claude-haiku-4-5", "claude-opus-5-5[1m]": "claude-opus-5-5", "claude-opus-5-5": "claude-opus-5-5",
		"claude-opus-4-8": "claude-opus-4-8", "gpt-6.2-astra": "gpt-6.2-astra", "claude-fable-5-1": "claude-fable-5-1",
		"gpt-6.3-astra": "gpt-6.3-astra", "gemini-helium": "gemini-helium", "gemini-helium-high": "gemini-helium",
	} {
		r, ok := p.Lookup("claude", model)
		if !ok || r.ID != want {
			t.Errorf("%s -> %s (%v), want %s", model, r.ID, ok, want)
		}
	}
	for _, model := range []string{"gpt-5-codex", "claude-3-5-sonnet-20241022", "", "gpt-6.2-astra-high"} {
		if _, ok := p.Lookup("codex", model); ok {
			t.Errorf("%q should be unknown (priced by the fallback row and reported)", model)
		}
	}
}

func TestResponsePricing(t *testing.T) {
	p := Prices()
	// Haiku 5.5 above 100K prompt tokens pays the long rates for the whole request
	short := p.ResponseAt("claude", "claude-haiku-5-5", time.Time{}, 1000, 90000, 0, 0, 0, true)
	long := p.ResponseAt("claude", "claude-haiku-5-5", time.Time{}, 1000, 100000, 0, 0, 0, true)
	if short.In != 0.10 || long.In != 0.50 || long.Read != 0.05 || long.Out != 2.50 {
		t.Errorf("haiku: short %+v long %+v", short, long)
	}
	// Claude writes: the recorded 5m/1h split decides the rate
	w := p.ResponseAt("claude", "claude-opus-5-5", time.Time{}, 0, 0, 1000, 500, 500, true)
	if w.Write != (500*5.0+500*8.0)/1000 {
		t.Errorf("mixed write rate %v", w.Write)
	}
	if p.ResponseAt("claude", "claude-opus-5-5", time.Time{}, 0, 0, 1000, 0, 0, false).Write != 5 || p.ResponseAt("claude", "claude-opus-5-5", time.Time{}, 0, 0, 1000, 0, 0, true).Write != 8 {
		t.Error("unsplit writes: 5-minute for sub-agents, 1-hour for the main conversation")
	}
	// Codex: long context above 272K, 30-minute lifetime, write rate
	c := p.ResponseAt("codex", "gpt-6-astra", time.Time{}, 300000, 0, 0, 0, 0, true)
	if c.In != 20 || c.Out != 75 || c.TTL != 30*time.Minute {
		t.Errorf("gpt-6-astra long %+v", c)
	}
	if c := p.ResponseAt("codex", "gpt-6.2-astra", time.Time{}, 1000, 0, 0, 0, 0, true); c.In != 8 || c.Read != 0.40 || c.Write != 10 || c.Out != 40 {
		t.Errorf("gpt-6.2-astra %+v", c)
	}
	if c := p.ResponseAt("codex", "gpt-5", time.Time{}, 1000, 0, 0, 0, 0, true); c.TTL != 10*time.Minute || c.Write != 1.25 {
		t.Errorf("gpt-5 (no write charge, short lifetime) %+v", c)
	}
}

func TestJudgePrices(t *testing.T) {
	usd, ok := JudgeUSD("codex:gpt-6.2-astra", Usage{Input: 1e5, CacheRead: 1e5, Output: 1e5}, time.Time{})
	if !ok || usd < (0.8+0.04+4)-1e-12 || usd > (0.8+0.04+4)+1e-12 {
		t.Errorf("astra judge %v %v", usd, ok)
	}
	if usd, ok := JudgeUSD("claude:opus", Usage{Input: 1e6}, time.Time{}); !ok || usd != 4 {
		t.Errorf("opus judge %v", usd)
	}
	if _, ok := JudgeUSD("claude:claude-opus-5-5", Usage{Input: 1}, time.Time{}); !ok {
		t.Error("a full model id is a priced tier")
	}
	if _, ok := JudgeUSD("codex:gpt-9-unknown", Usage{Input: 1}, time.Time{}); ok {
		t.Error("an unknown judge model has no price")
	}
	if m := MeasuredUSDPerSession("codex:gpt-6.2-astra"); m < 0.2 || m > 0.22 {
		t.Errorf("restated astra measurement %v", m)
	}
}

// Task item 6: one line when the price table is old or a promotion it lists has ended.
func TestStalePricesNote(t *testing.T) {
	read, _ := time.Parse("2006-01-02", Prices().Read)
	if n := StalePricesNote(read.Add(3 * 24 * time.Hour)); n != "" {
		t.Errorf("fresh table: %q", n)
	}
	if n := StalePricesNote(read.Add(MaxDataAge + 48*time.Hour)); !strings.Contains(n, "days old") || strings.Contains(n, "\n") {
		t.Errorf("old table: %q", n)
	}
	built := priceTable
	defer func() { priceTable = built }()
	priceTable = &PriceTable{Read: "2026-11-22", Models: []ModelPrice{{ID: "m-1"}, {ID: "m-2", PromoUntil: "2026-11-30"}}}
	if id, _ := Prices().EndedPromotion(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); id != "m-2" {
		t.Errorf("ended promotion: %q", id)
	}
	if n := StalePricesNote(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); !strings.Contains(n, "m-2") {
		t.Errorf("promotion note: %q", n)
	}
}

// A promotion that ended: days before keep the price they had, long prompts included; days after it, and a price asked
// for without a day, have the current one.
func TestEndedPromotionKeepsEarlierDays(t *testing.T) {
	p := Prices()
	at := func(day, model string, in int64) Priced {
		var ts time.Time
		if day != "" {
			ts, _ = time.Parse(time.RFC3339, day)
		}
		return p.ResponseAt("codex", model, ts, in, 0, 0, 0, 0, true)
	}
	for _, c := range []struct {
		day, model string
		in         int64
		want       [4]float64 // input, cache read, cache write, output
	}{
		{"2026-11-30T23:59:59Z", "gpt-5.6-sol", 1000, [4]float64{4, 0.4, 5, 20}},
		{"2026-12-01T00:00:00Z", "gpt-5.6-sol", 1000, [4]float64{5, 0.5, 6.25, 30}},
		{"", "gpt-5.6-sol", 1000, [4]float64{5, 0.5, 6.25, 30}},
		{"2026-11-30T23:59:59Z", "gpt-5.6-sol", 300000, [4]float64{8, 0.8, 10, 30}},
		{"2026-12-01T00:00:00Z", "gpt-5.6-sol", 300000, [4]float64{10, 1, 12.5, 45}},
		{"2026-11-30T23:59:59Z", "gemini-4-carbon-high", 1000, [4]float64{2, 0.1, 2, 10}},
		{"2026-12-01T00:00:00Z", "gemini-4-carbon-high", 1000, [4]float64{4, 0.2, 4, 20}},
		{"", "gemini-4-carbon", 1000, [4]float64{4, 0.2, 4, 20}},
	} {
		if g := at(c.day, c.model, c.in); [4]float64{g.In, g.Read, g.Write, g.Out} != c.want || !g.Known {
			t.Errorf("%s %s %d: %+v, want %v", c.day, c.model, c.in, g, c.want)
		}
	}
}

// The 5.6 models have rows of their own; a model without one is priced like the current Opus.
func TestClaude56Prices(t *testing.T) {
	p := Prices()
	for model, want := range map[string][5]float64{"claude-opus-5-6": {4, 0.2, 5, 8, 20}, "claude-sonnet-5-6[1m]": {2, 0.1, 2.5, 4, 10}, "claude-sonnet-5-6-20261201[1m]": {2, 0.1, 2.5, 4, 10}} {
		r, ok := p.Lookup("claude", model)
		if !ok || [5]float64{r.Input, r.CacheRead, r.CacheWrite5m, r.CacheWrite1h, r.Output} != want {
			t.Errorf("%s: %+v (%v)", model, r, ok)
		}
	}
	if r, ok := p.Lookup("claude", "claude-opus-9"); ok || r.ID != "claude-opus-5-6" {
		t.Errorf("fallback %s (%v)", r.ID, ok)
	}
	if r, ok := p.Lookup("agy", "gemini-pro-orchestrator-neon"); ok || r.ID != "gemini-4-neon" {
		t.Errorf("a model with no published price is an assumed one: %s (%v)", r.ID, ok)
	}
}

// A change without long rates uses the row's, not those of the change before it.
func TestChangeWithoutLongRates(t *testing.T) {
	row := ModelPrice{ID: "m", Provider: "openai", Rates: Rates{Input: 5, Output: 1}, Long: &LongRates{Above: 100, Rates: Rates{Input: 10, Output: 1}},
		Changes: []PriceChange{{From: "2026-01-01", Rates: Rates{Input: 4, Output: 1}, Long: &LongRates{Above: 100, Rates: Rates{Input: 8, Output: 1}}},
			{From: "2026-12-01", Rates: Rates{Input: 5, Output: 1}}}}
	p := &PriceTable{Models: []ModelPrice{row}}
	for day, want := range map[int]float64{1: 8, 335: 10} { // 2 January, 2 December
		if got := p.ResponseAt("codex", "m", time.Date(2026, 1, 1+day, 0, 0, 0, 0, time.UTC), 1000, 0, 0, 0, 0, true).In; got != want {
			t.Errorf("day %d: %v, want %v", day, got, want)
		}
	}
}

func TestBaseModel(t *testing.T) {
	for in, want := range map[string]string{"claude-opus-5-5": "claude-opus-5-5", "claude-opus-5-5[1m]": "claude-opus-5-5",
		"claude-haiku-4-5-20251001": "claude-haiku-4-5", "claude-opus-5-6-20261201[1m]": "claude-opus-5-6", "claude-opus-5@x": "claude-opus-5", "": ""} {
		if got := BaseModel(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// Both sides of a price change: a judge call costs what its model cost at the time, and so does a helper model's part.
func TestJudgeCostHasThePriceOfItsDay(t *testing.T) {
	built := Prices()
	defer func() { priceTable = built }()
	change := []PriceChange{{From: "2027-01-01", Rates: Rates{Input: 3, Output: 30}}}
	priceTable = &PriceTable{Models: []ModelPrice{{ID: "judge", Provider: "google", Rates: Rates{Input: 1, Output: 10}, Changes: change},
		{ID: "helper", Provider: "google", Rates: Rates{Input: 1, Output: 10}, Changes: change}, {ID: "steady", Provider: "google", Rates: Rates{Input: 1, Output: 10}}}}
	before, after := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, tier    string
		u             Usage
		before, after float64
	}{
		{"the judge", "agy:judge", Usage{Input: 1e6, Output: 1e6}, 11, 33},
		{"another model that answered", "agy:steady", Usage{Input: 1e6, Model: "judge", Fallback: true}, 1, 3},
		{"a helper model", "agy:steady", Usage{Input: 1e6, Extra: []ModelTokens{{Model: "helper", Output: 1e6}}}, 11, 31},
	} {
		for at, want := range map[time.Time]float64{before: c.before, after: c.after} {
			if got, ok := JudgeUSD(c.tier, c.u, at); !ok || got != want {
				t.Errorf("%s at %s: %v (%v), want %v", c.name, at.Format(time.RFC3339), got, ok, want)
			}
		}
	}
}

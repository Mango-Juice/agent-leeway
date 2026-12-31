package cli

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// prices shows what is in force today, and a change still to come with its date.
func TestPricesOfToday(t *testing.T) {
	fixtureEnv(t)
	for day, want := range map[string]string{
		"2026-12-31T23:59:59Z": "  gemini-3.8-flash   0.75 / 0.075 / none / 3.75; from 2027-01-01: 1.5 / 0.15 / none / 7.5\n",
		"2027-01-01T00:00:00Z": "  gemini-3.8-flash   1.5 / 0.15 / none / 7.5\n",
	} {
		t.Setenv("LEEWAY_NOW", day)
		if out, _ := mustRun(t, "prices"); !strings.Contains(out, want) {
			t.Errorf("%s: no line %q in\n%s", day, want, out)
		}
	}
}

// Every change still to come is named, with the rates of long prompts it brings or leaves as they are.
func TestPriceLineWithLongRates(t *testing.T) {
	rates := func(in float64) config.Rates { return config.Rates{Input: in, CacheRead: 1, CacheWrite: 2, Output: 9} }
	m := config.ModelPrice{ID: "m", Provider: "openai", Rates: rates(3), Long: &config.LongRates{Above: 200000, Rates: rates(6)}, TTLMinutes: 30,
		Changes: []config.PriceChange{{From: "2027-01-01", Rates: rates(4)}, {From: "2027-02-01", Rates: rates(5), Long: &config.LongRates{Above: 100000, Rates: rates(10)}}}}
	const january = "4 / 1 / 2 / 9; above 200k tokens 6 / 1 / 9"
	const february = "; from 2027-02-01: 5 / 1 / 2 / 9; above 100k tokens 10 / 1 / 9"
	for _, c := range []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC), "3 / 1 / 2 / 9; above 200k tokens 6 / 1 / 9; cache 30 min; from 2027-01-01: " + january + february},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), january + "; cache 30 min" + february},
		{time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), "5 / 1 / 2 / 9; above 100k tokens 10 / 1 / 9; cache 30 min"},
	} {
		if got := strings.TrimSpace(strings.TrimPrefix(priceLine(m, c.now), "  m")); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.now.Format(time.DateOnly), got, c.want)
		}
	}
}

// The plan of a check estimates judging and grouping at the prices of today.
func TestPlanHasThePricesOfToday(t *testing.T) {
	fixtureEnv(t)
	rows := config.Prices().Models
	defer func() { config.Prices().Models = rows }()
	config.Prices().Models = slices.Clone(rows)
	for i := range config.Prices().Models {
		m := &config.Prices().Models[i]
		m.Long, m.Changes = nil, []config.PriceChange{{From: "2026-01-20", Rates: config.Rates{Input: 1000, CacheRead: 1000, CacheWrite: 1000, CacheWrite5m: 1000, CacheWrite1h: 1000, Output: 1000}}}
	}
	amounts := func(now string) (usd [2]float64) {
		t.Setenv("LEEWAY_NOW", now)
		_, errs := mustRun(t, "drift", "--dry-run", "--include-auto", "--no-current-instructions")
		for i, re := range []string{`Estimated total \$([0-9.]+[0-9])`, `grouping call\(s\) .* about \$([0-9.]+[0-9])`} {
			m := regexp.MustCompile(re).FindStringSubmatch(errs)
			if m == nil {
				t.Fatalf("no %s in\n%s", re, errs)
			}
			usd[i], _ = strconv.ParseFloat(m[1], 64)
		}
		return usd
	}
	before, after := amounts("2026-01-19T23:59:59Z"), amounts("2026-01-20T00:00:00Z")
	for i, what := range []string{"judging", "grouping"} {
		if before[i] <= 0 || after[i] < 10*before[i] {
			t.Errorf("%s: $%v before the change, $%v after", what, before[i], after[i])
		}
	}
}

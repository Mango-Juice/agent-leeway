package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

// Rates are USD per million tokens. Claude rows have two write rates (5-minute and 1-hour cache), OpenAI rows one.
type Rates struct {
	Input        float64 `json:"input"`
	CacheRead    float64 `json:"cache_read"`
	CacheWrite   float64 `json:"cache_write,omitempty"`
	CacheWrite5m float64 `json:"cache_write_5m,omitempty"`
	CacheWrite1h float64 `json:"cache_write_1h,omitempty"`
	Output       float64 `json:"output"`
}

// LongRates apply to a whole request whose prompt (input, cache reads and writes) is above Above tokens.
type LongRates struct {
	Above int64 `json:"above"`
	Rates
}

// ModelPrice is one row of the price table.
type ModelPrice struct {
	ID       string `json:"id"`
	Provider string `json:"provider"` // anthropic | openai | google
	Rates
	Long       *LongRates `json:"long,omitempty"`
	TTLMinutes float64    `json:"cache_ttl_minutes,omitempty"` // OpenAI: minimum cache lifetime
	Source     string     `json:"source"`
	Read       string     `json:"read"`
	PromoUntil string     `json:"promo_until,omitempty"`
	Note       string     `json:"note,omitempty"`
	// Changes are dated rates, oldest first: a response is priced at the last one that began on or before its day.
	// The row's own rates are those in force when it was read; they price a response with no known time.
	Changes []PriceChange `json:"changes,omitempty"`
}

// PriceChange is a dated rate change of one row.
type PriceChange struct {
	From string `json:"from"` // YYYY-MM-DD, UTC
	Rates
	Long *LongRates `json:"long,omitempty"` // nil = the row's own long rates
}

// Measured is the average cost of judging one session in a validation run.
type Measured struct {
	USD      float64 `json:"usd"`
	Sessions int     `json:"sessions"`
	Note     string  `json:"note"`
}

// PriceTable is internal/assets/prices.json, or prices.json in the settings folder when present.
type PriceTable struct {
	About       string              `json:"about"`
	Read        string              `json:"read"`
	Fallback    map[string]string   `json:"fallback"`     // tool -> model id used for an unknown model
	JudgeModels map[string]string   `json:"judge_models"` // judge alias a person writes -> the model it means today
	MeasuredUSD map[string]Measured `json:"measured_judge_usd_per_session"`
	Caching     map[string]string   `json:"caching"`
	Models      []ModelPrice        `json:"models"`
	Path        string              `json:"-"` // where it was read from ("" = built in)
}

var (
	priceOnce  sync.Once
	priceTable *PriceTable
	priceErr   error
)

// PricesPath is where a user's own price table goes.
func PricesPath() string { return filepath.Join(ConfigDir(), "prices.json") }

// ParsePrices reads a price table.
func ParsePrices(b []byte) (*PriceTable, error) {
	var t PriceTable
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// Prices is the price table in use (read once).
func Prices() *PriceTable {
	priceOnce.Do(func() {
		if b, err := os.ReadFile(PricesPath()); err == nil {
			if t, err := ParsePrices(b); err == nil {
				t.Path = PricesPath()
				priceTable = t
				return
			} else {
				priceErr = err
			}
		}
		t, err := ParsePrices(assets.Prices)
		if err != nil {
			panic("built-in prices.json: " + err.Error())
		}
		priceTable = t
	})
	return priceTable
}

// PricesError reports a user price table that could not be read (the built-in one is used instead).
func PricesError() error { Prices(); return priceErr }

// datedSuffix is what may follow a model id: a date, then a bracketed suffix or "@...".
const datedSuffix = `(-\d{8})?(\[.*\]|@.*)?$`

var suffix, trailingSuffix = regexp.MustCompile(`^` + datedSuffix), regexp.MustCompile(datedSuffix)

// BaseModel is a model name without a date, a bracketed suffix or "@...": claude-opus-5-5 for
// claude-opus-5-5-20261101[1m].
func BaseModel(model string) string { return trailingSuffix.ReplaceAllString(model, "") }

// effortSuffix is how Antigravity names a Gemini model with its thinking effort (gemini-4-neon-high,
// gemini-4-hydrogen-tiered-xhigh); it matches Google rows only.
var effortSuffix = regexp.MustCompile(`^(-tiered)?-(minimal|low|medium|high|xhigh|max)$`)

// AgyEffortNamed says whether an agy model name ends with its thinking effort (gemini-4-neon-medium): agy logs
// and bills a model by that full name, so a judge model is named with it.
func AgyEffortNamed(model string) bool { return effortNamed.MatchString(model) }

var effortNamed = regexp.MustCompile(`(?i)-(minimal|low|medium|high|xhigh|max)$`)

// FallbackRow is the row that stands in for a model of the tool that has no row of its own.
func (t *PriceTable) FallbackRow(tool string) *ModelPrice {
	row, _ := t.Lookup(tool, "")
	return row
}

// Lookup finds the row for a model name: the id itself, or the id followed by a date ("-20251001"), a
// bracketed suffix ("[1m]") or "@...", or a date and one of these. known is false when the fallback row of the tool was used.
func (t *PriceTable) Lookup(tool, model string) (*ModelPrice, bool) {
	best := -1
	for i := range t.Models {
		id := t.Models[i].ID
		rest := strings.TrimPrefix(model, id)
		if model == id || (strings.HasPrefix(model, id) && (suffix.MatchString(rest) || (t.Models[i].Provider == "google" && effortSuffix.MatchString(rest)))) {
			if best < 0 || len(id) > len(t.Models[best].ID) {
				best = i
			}
		}
	}
	if best >= 0 {
		return &t.Models[best], true
	}
	fb := t.Fallback[tool]
	for i := range t.Models {
		if t.Models[i].ID == fb {
			return &t.Models[i], false
		}
	}
	return &ModelPrice{ID: "unknown", Provider: tool}, false
}

// Priced is what one response costs per token kind, and how long its cache lives.
type Priced struct {
	In, Read, Write, Out float64
	TTL                  time.Duration // 0 = decided by the caller (Claude: by the recorded write lifetime)
	Row                  *ModelPrice
	Known                bool
}

// Response prices one response. cw5m/cw1h are Claude's per-lifetime write counts (both 0 when the log has no
// split); defaultLong tells which lifetime to assume for unsplit writes (true = 1 hour).
func (t *PriceTable) Response(tool, model string, uncached, cached, cw, cw5m, cw1h int64, defaultLong bool) Priced {
	return t.ResponseAt(tool, model, time.Time{}, uncached, cached, cw, cw5m, cw1h, defaultLong)
}

// ResponseAt is Response for a response made at ts: a dated change of the row applies from its day on.
func (t *PriceTable) ResponseAt(tool, model string, ts time.Time, uncached, cached, cw, cw5m, cw1h int64, defaultLong bool) Priced {
	row, known := t.Lookup(tool, model)
	r, long := row.Rates, row.Long
	for _, c := range row.Changes {
		if from, err := time.Parse("2006-01-02", c.From); err == nil && !ts.IsZero() && !ts.Before(from) {
			r, long = c.Rates, row.Long
			if c.Long != nil {
				long = c.Long
			}
		}
	}
	if long != nil && uncached+cached+cw > long.Above {
		r = long.Rates
	}
	p := Priced{In: r.Input, Read: r.CacheRead, Out: r.Output, Row: row, Known: known}
	if row.Provider == "anthropic" {
		w5, w1 := r.CacheWrite5m, r.CacheWrite1h
		switch {
		case cw5m+cw1h > 0:
			p.Write = (float64(cw5m)*w5 + float64(cw1h)*w1) / float64(cw5m+cw1h)
		case defaultLong:
			p.Write = w1
		default:
			p.Write = w5
		}
	} else {
		p.Write = r.CacheWrite
		if p.Write == 0 {
			p.Write = r.Input // models that do not bill cache writes charge them as input
		}
		if row.TTLMinutes > 0 {
			p.TTL = time.Duration(row.TTLMinutes * float64(time.Minute))
		}
	}
	return p
}

// StoredJudgeModels are the exact models the short tier keys stand for in stored results. Never change an entry: the
// results judged with Opus 5.5 are stored under "claude:opus". A newer model is stored under its full id
// ("claude:claude-opus-5-6"); what "opus" means when a person writes it is judge_models in the price table.
var StoredJudgeModels = map[string]string{
	"claude:opus": "claude-opus-5-5", "claude:sonnet": "claude-sonnet-5-5", "claude:haiku": "claude-haiku-5-5",
}

// JudgeModel maps a stored judge tier ("claude:opus", "codex:gpt-6.2-astra") to its exact model.
func JudgeModel(tier string) string {
	if m, ok := StoredJudgeModels[tier]; ok {
		return m
	}
	_, m, _ := strings.Cut(tier, ":")
	return m
}

// JudgeRow is the price row of a judge tier; ok is false when the tier's model has no row.
func (t *PriceTable) JudgeRow(tier string) (*ModelPrice, bool) {
	prov, _, _ := strings.Cut(tier, ":")
	return t.Lookup(prov, JudgeModel(tier))
}

// MaxDataAge is how old the price table may get before outputs say so. Providers changed these pages at
// every model launch in 2026 (roughly every two to three months, with promotions in between), so after 90
// days a table is likely to be missing a model or a price change; a shorter limit would nag between launches.
const MaxDataAge = 90 * 24 * time.Hour

// Staleness says whether data read on date `read` (YYYY-MM-DD) is older than MaxDataAge at now, and its age in
// days. It is shared by the price table and, later, the advice catalogue.
func Staleness(read string, now time.Time) (days int, stale bool) {
	t, err := time.Parse("2006-01-02", read)
	if err != nil {
		return 0, false
	}
	age := now.Sub(t)
	return int(age.Hours() / 24), age > MaxDataAge
}

// EndedPromotion is the first row whose promotional price ended before now ("" when none).
func (t *PriceTable) EndedPromotion(now time.Time) (string, string) {
	for _, m := range t.Models {
		if m.PromoUntil == "" {
			continue
		}
		if end, err := time.Parse("2006-01-02", m.PromoUntil); err == nil && now.After(end.Add(24*time.Hour)) {
			return m.ID, m.PromoUntil
		}
	}
	return "", ""
}

// StalePricesNote is one line for outputs when the price table is old or a promotion it lists has ended
// ("" otherwise).
func StalePricesNote(now time.Time) string {
	t := Prices()
	if days, stale := Staleness(t.Read, now); stale {
		return fmt.Sprintf("Note: the price table is %d days old (read %s); compare `agent-leeway prices` with the providers' pages, or update agent-leeway.", days, t.Read)
	}
	if id, end := t.EndedPromotion(now); id != "" {
		return fmt.Sprintf("Note: the promotional price of %s in the price table ended on %s; check `agent-leeway prices`, or update agent-leeway.", id, end)
	}
	return ""
}

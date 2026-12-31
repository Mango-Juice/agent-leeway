package config

import (
	"strings"
	"time"
)

// JudgeDefault is the judging model per provider ("<provider>:<model alias for that provider's CLI>").
// A session is judged only by its own provider. Fable-class models are never a default. Antigravity CLI sessions
// are not judged unless a judge is chosen for them (--model agy=... or settings.json "judge"); "agy" here is the
// model --model agy=agy uses, Gemini 4 Neon Medium, the one validated for them.
var JudgeDefault = map[string]string{"claude": "claude:opus", "codex": "codex:gpt-6.2-astra", "agy": "agy:gemini-4-neon-medium"}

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

// CodexEffort is the reasoning effort passed to codex exec per model.
var CodexEffort = map[string]string{"gpt-6.2-astra": "medium", "gpt-6.2-sol": "medium", "gpt-6-luna": "low"}

// MeasuredUSDPerSession is the measured average cost of judging one session (0 when not measured).
func MeasuredUSDPerSession(tier string) float64 {
	return Prices().MeasuredUSD[tier].USD
}

// Usage is token usage of one judge call. CacheWrite5m/1h split Claude's writes when the CLI reports them.
type Usage struct {
	Input, CacheRead, CacheWrite, Output float64
	CacheWrite5m, CacheWrite1h           float64
	Model                                string
	// Fallback: the CLI answered with another model than the one asked for (Model names it); priced as that model.
	Fallback bool
	// Extra is usage the judge CLI reported for other models in the same call (the Claude CLI makes its own
	// small helper calls, e.g. with a Haiku model). It is priced at each model's own list price.
	Extra []ModelTokens
}

// ModelTokens is one model's token counts inside a judge call.
type ModelTokens struct {
	Model                                string
	Input, CacheRead, CacheWrite, Output float64
}

// extraUSD prices the extra models of a judge call (cache writes at the 5-minute rate when no split is known).
func extraUSD(u Usage, at time.Time) float64 {
	t, sum := Prices(), 0.0
	for _, e := range u.Extra {
		p := t.ResponseAt("claude", e.Model, at, int64(e.Input), int64(e.CacheRead), int64(e.CacheWrite), 0, 0, false)
		sum += p.USD(e.Input, e.CacheRead, e.CacheWrite, e.Output)
	}
	return sum
}

// JudgePriced says whether the tier's model has a price row.
func JudgePriced(tier string) bool {
	_, ok := Prices().JudgeRow(tier)
	return ok
}

// JudgeUSD prices a judge call at the list price of its time; ok is false when the tier's model has no price row.
func JudgeUSD(tier string, u Usage, at time.Time) (float64, bool) {
	t := Prices()
	row, ok := t.JudgeRow(tier)
	if u.Fallback { // priced as the model that answered; no price row, no dollar amount
		prov, _, _ := strings.Cut(tier, ":")
		row, ok = t.Lookup(prov, u.Model)
	}
	if !ok {
		return 0, false
	}
	p := t.ResponseAt(row.Provider, row.ID, at, int64(u.Input), int64(u.CacheRead), int64(u.CacheWrite), int64(u.CacheWrite5m), int64(u.CacheWrite1h), true)
	return p.USD(u.Input, u.CacheRead, u.CacheWrite, u.Output) + extraUSD(u, at), true
}

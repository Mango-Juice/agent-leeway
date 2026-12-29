package drift

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Judging models. The rubric is the product; the judging model is a replaceable part chosen per tool from
// internal/assets/judges.json: the newest checked version that is available, then a newer unchecked version of
// a preferred family, then the CLI's own default model. --model overrides the choice. A model is never changed
// after the user approved a run without asking again (ErrModel stops the run).

// Family is a preferred model family of one tool.
type Family struct {
	Name    string         `json:"name"`
	Alias   string         `json:"alias"` // the CLI's alias for the newest version of the family ("" when none)
	Match   string         `json:"match"` // exact pattern of the family's model ids (excludes tier variants)
	Checked []checkedModel `json:"checked"`
	re      *regexp.Regexp
}

// checkedModel is an exact version that passed the fixed test set, and with which rules ("v2.1").
type checkedModel struct {
	Model string   `json:"model"`
	Rules []string `json:"rules"`
}

// judgeFamilies are the preferred families of each tool, in order.
var judgeFamilies = sync.OnceValue(func() map[string][]*Family {
	var d struct {
		Tools map[string]struct {
			Families []*Family `json:"families"`
		} `json:"tools"`
	}
	_ = json.Unmarshal(assets.Judges, &d)
	fams := map[string][]*Family{}
	for t, v := range d.Tools {
		for _, f := range v.Families {
			f.re = regexp.MustCompile(f.Match)
		}
		fams[t] = v.Families
	}
	return fams
})

// Checked says whether an exact model id (or a tier) passed the fixed test set.
func Checked(tierOrModel string) bool { return checkedAs(tierOrModel) != nil }

func checkedAs(tierOrModel string) *checkedModel {
	tool, m := splitTier(tierOrModel)
	for t, fams := range judgeFamilies() {
		if tool != "" && t != tool {
			continue
		}
		for _, f := range fams {
			if i := slices.IndexFunc(f.Checked, func(c checkedModel) bool { return c.Model == m }); i >= 0 {
				return &f.Checked[i]
			}
		}
	}
	return nil
}

// agyRules are the rules AgyValidated's judges were validated with.
var agyRules = []string{"v2.1"}

// MeasuredWith says whether a judge that passed its tests (Checked; for Antigravity CLI sessions AgyValidated) passed
// them with these rules ("v2.2").
func MeasuredWith(sessionTool, tier, rules string) bool {
	if sessionTool == "agy" {
		return slices.Contains(agyRules, rules)
	}
	c := checkedAs(tier)
	return c != nil && slices.Contains(c.Rules, rules)
}

// AgyValidated says whether a judge tier passed the validation for Antigravity CLI sessions: agy itself with Gemini
// 4 Neon Medium (the default), or Claude Opus 5.5 (agy=claude:claude-opus-5-5). No other model was run on these sessions.
func AgyValidated(tier string) bool {
	tool, m := splitTier(tier)
	return tool == "agy" && m == "gemini-4-neon-medium" || tool == "claude" && m == "claude-opus-5-5"
}

// splitTier -> tool, exact model id ("claude:opus" is Opus 5.5, see config.StoredJudgeModels).
func splitTier(s string) (string, string) {
	tool, _, ok := strings.Cut(s, ":")
	if !ok {
		return "", s
	}
	return tool, config.JudgeModel(s)
}

// JudgedModel is the exact model that judged a stored result: the model id recorded with it, without a date or a
// bracketed suffix, else the model its tier stands for (a result without a recorded id was judged when "claude:opus"
// was Opus 5.5); "" when neither names one (the CLI's unnamed default). It is the one answer for every reader of
// stored results (label, done check, cost, comparison), which use it directly or through RecordTier and ResultModel.
func JudgedModel(tier, recorded string) string {
	tool, m := splitTier(tier)
	_, asked, _ := strings.Cut(tier, ":")
	if first, _, _ := strings.Cut(recorded, ","); first != "" && first != asked { // parseClaude joins the names one model was reported under
		m = first
	}
	switch {
	case m == "default" || strings.HasSuffix(m, "@latest"):
		return ""
	case tool == "claude" && claudeID.MatchString(m):
		return config.BaseModel(m)
	}
	return m
}

var claudeID = regexp.MustCompile(`^claude-[a-z]+-\d`)

// recordedModel is the model name written in a result ("" when none).
func recordedModel(r py.Value) string {
	return r.Get("usage").Get("model").Or(r.Get("model")).StrOr("")
}

// ResultModel is JudgedModel of a stored result.
func ResultModel(r py.Value) string { return JudgedModel(r.Get("tier").S, recordedModel(r)) }

// ResultJudge is what a stored result's judge is listed as: its exact model, or its tier when that is not known.
func ResultJudge(r py.Value) string {
	if m := ResultModel(r); m != "" {
		return m
	}
	return r.Get("tier").S
}

// RecordTier is the tier key of a stored result, by the model that judged it (JudgedModel): a result stored under
// "claude:opus" whose recorded model is Opus 5.6 is "claude:claude-opus-5-6", never mixed with the 5.5 ones. With no
// recorded model it is the key the results of a chosen tier are read under. Only Claude has short keys, so other tiers
// stay as they are.
func RecordTier(tier, recorded string) string {
	tool, _, _ := strings.Cut(tier, ":")
	if m := JudgedModel(tier, recorded); tool == "claude" && claudeID.MatchString(m) {
		return exactTier(tool, m)
	}
	return tier
}

// ResolveTier is the tier key for a judge a person or a default names: an alias ("claude:opus") means the model
// judge_models gives it today. The CLI is given the exact id that was named, so a dated or bracketed id stays in the
// tier (its results are read under RecordTier of it).
func ResolveTier(tier string) string {
	tool, m, _ := strings.Cut(tier, ":")
	if x, ok := config.Prices().JudgeModels[tier]; ok {
		m = x
	}
	if m == "" {
		return tier
	}
	return exactTier(tool, m)
}

// exactTier is the one key a model's results are stored under: its short key when it has one
// (config.StoredJudgeModels), else "<tool>:<model>".
func exactTier(tool, model string) string {
	for key, m := range config.StoredJudgeModels {
		if m == model && strings.HasPrefix(key, tool+":") {
			return key
		}
	}
	return tool + ":" + model
}

// LowerTier says whether a judge is a lower-tier model, which invents citations more often (a warning is
// shown): gpt-6-luna and every Claude Sonnet and Haiku version, by id or by alias ("sonnet@latest").
func LowerTier(tier string) bool {
	_, m := splitTier(tier)
	family := strings.TrimPrefix(m, "claude-")
	return tier == "codex:gpt-6-luna" || strings.HasPrefix(family, "sonnet") || strings.HasPrefix(family, "haiku")
}

var digits = regexp.MustCompile(`\d+`)

// compareVersions compares the numbers in two version or model names ("gpt-6.2-astra" -> 6,2; "claude-opus-5-5" -> 5,5).
func compareVersions(a, b string) int {
	nums := func(s string) (out []int) {
		for _, x := range digits.FindAllString(s, -1) {
			n, _ := strconv.Atoi(x)
			out = append(out, n)
		}
		return out
	}
	return slices.Compare(nums(a), nums(b))
}

// Candidate is one judging model to try.
type Candidate struct {
	Tier    string // the tier key results are stored under
	Model   string // what the CLI is given ("" = no --model / -m: the CLI's default)
	Name    string // readable name
	Checked bool
	Default bool // the CLI's own default model
}

// Arg is what --model is given to choose this candidate: a checked version by its exact id (the alias would mean
// today's model, which may be the one just refused), another one as its tier names it.
func (c Candidate) Arg() string {
	if c.Checked {
		return c.Model
	}
	_, m, _ := strings.Cut(c.Tier, ":")
	return m
}

// TierOf is the tier key of a candidate model ("" = the CLI's default).
func TierOf(tool, model string) string { return exactTier(tool, cmp.Or(model, "default")) }

// CLIModel is the model argument for a tier ("" = leave the CLI's default). A short key ("claude:opus") is passed as its
// exact id: the alias alone would follow a newer version the user did not choose. "claude:opus@latest" gives "opus".
func CLIModel(tier string) string {
	tool, m, _ := strings.Cut(tier, ":")
	alias, latest := strings.CutSuffix(m, "@latest")
	switch {
	case latest:
		return alias
	case tool == "claude" && m != "default":
		return config.JudgeModel(tier)
	case tool != "claude" && m == "default":
		return ""
	}
	return m
}

// Candidates lists the models to try for a tool, best first, leaving out those known not to work with this CLI
// version. catalog is the account's model list when the CLI can show it without a model call (Codex), nil when
// unknown; catalogDefault is the CLI's default model from it ("" when unknown).
func Candidates(tool string, catalog []string, catalogDefault string, unavailable map[string]bool) []Candidate {
	var out []Candidate
	add := func(c Candidate) {
		if !unavailable[c.Tier] && !slices.ContainsFunc(out, func(o Candidate) bool { return o.Tier == c.Tier }) {
			out = append(out, c)
		}
	}
	model := func(m string) Candidate {
		return Candidate{Tier: TierOf(tool, m), Model: m, Name: ModelName(m), Checked: Checked(tool + ":" + m)}
	}
	newestFirst := func(a, b string) int { return compareVersions(b, a) }
	for _, f := range judgeFamilies()[tool] {
		var checked, unpriced []string
		newest := ""
		for _, c := range f.Checked {
			if newest == "" || compareVersions(c.Model, newest) > 0 {
				newest = c.Model
			}
			// without a price row (a prices.json of the user's own from before the model) the estimate and --budget would
			// stop working, so these come after the others
			if _, priced := config.JudgeUSD(TierOf(tool, c.Model), config.Usage{}); priced {
				checked = append(checked, c.Model)
			} else {
				unpriced = append(unpriced, c.Model)
			}
		}
		newer := slices.DeleteFunc(slices.Clone(catalog), func(m string) bool {
			return !f.re.MatchString(m) || Checked(tool+":"+m) || newest != "" && compareVersions(m, newest) <= 0
		})
		// The checked versions first, also those a catalog does not list (it is only a hint: the first call tells), then
		// a newer unchecked version of the family, from the catalog or through the family alias.
		for _, models := range [][]string{checked, unpriced, newer} {
			slices.SortStableFunc(models, newestFirst)
			for _, m := range models {
				add(model(m))
			}
		}
		if catalog == nil && f.Alias != "" {
			add(Candidate{Tier: tool + ":" + f.Alias + "@latest", Model: f.Alias, Name: ModelName(f.Alias) + messages.Drift["model_newest"]})
		}
	}
	// at last the CLI's own default model
	def := Candidate{Tier: tool + ":default", Model: CLIModel(tool + ":default"), Name: map[string]string{"claude": "Claude Code", "codex": "Codex"}[tool]}
	if catalogDefault != "" {
		def = model(catalogDefault)
	}
	def.Default = true
	add(def)
	return out
}

// ---------------------------------------------------------------- readable names

var (
	namesMu    sync.Mutex
	codexNames = map[string]string{} // slug -> display name, from the Codex catalog
)

// ModelName is a readable name: "Claude Opus 5.5" for claude-opus-5-5 (and the opus tier), the Codex catalog's
// display name, "GPT-6.2 Astra" for gpt ids, "Gemini 4 Neon Medium" for gemini ones, otherwise the id.
func ModelName(tierOrModel string) string {
	_, m := splitTier(tierOrModel)
	if alias, ok := strings.CutSuffix(m, "@latest"); ok {
		return ModelName(alias) + messages.Drift["model_newest"]
	}
	if m == "opus" || m == "sonnet" || m == "haiku" {
		return "Claude " + capitalised(m)
	}
	if rest, ok := strings.CutPrefix(m, "gemini-"); ok {
		return "Gemini " + capitalised(rest)
	}
	if rest, ok := strings.CutPrefix(m, "gpt-"); ok {
		version, words, _ := strings.Cut(rest, "-")
		return strings.TrimSpace("GPT-" + version + " " + capitalised(words))
	}
	namesMu.Lock()
	n := codexNames[m]
	namesMu.Unlock()
	if n != "" {
		return n
	}
	rest, ok := strings.CutPrefix(m, "claude-")
	if !ok {
		return m
	}
	var words, version []string // in any order: claude-opus-5-5, claude-3-5-sonnet
	for _, p := range strings.Split(rest, "-") {
		if _, err := strconv.Atoi(p); err == nil {
			version = append(version, p)
		} else {
			words = append(words, p)
		}
	}
	return strings.TrimSpace("Claude " + capitalised(strings.Join(words, "-")) + " " + strings.Join(version, "."))
}

// capitalised is the words of a model id: "neon-medium" -> "Neon Medium".
func capitalised(id string) string {
	words := strings.FieldsFunc(id, func(r rune) bool { return r == '-' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// CodexCatalog reads the account's model list with `codex debug models` (no model call; the CLI refreshes the
// catalog for the logged-in account, else shows its bundled one). It is a debugging command, not a documented
// stable interface, so any failure returns nil and the first judge call decides instead.
func CodexCatalog() (slugs []string, def string) {
	exe, err := Resolve("codex")
	if err != nil || JudgeCmd() != "" {
		return nil, ""
	}
	out, err := runText(exe, "debug", "models")
	if err != nil || !strings.Contains(out, "{") {
		// the account list could not be read: the CLI's bundled list (offline) still names its default model,
		// so "the CLI's default" is a known model and is recorded as such; no list of available models
		b, berr := runText(exe, "debug", "models", "--bundled")
		if berr != nil {
			return nil, ""
		}
		_, def := parseCatalog(b)
		return nil, def
	}
	return parseCatalog(out)
}

// parseCatalog reads `codex debug models` output: the slugs and the default model (codex-rs models-manager
// default_model_from_available: is_default among those listed, else the first by priority).
func parseCatalog(out string) (slugs []string, def string) {
	d, _ := Parse(out)
	models := slices.DeleteFunc(listOf(d.Get("models")), func(x py.Value) bool { return x.Get("slug").S == "" })
	namesMu.Lock()
	defer namesMu.Unlock()
	for _, x := range models {
		slugs = append(slugs, x.Get("slug").S)
		if n := x.Get("display_name").S; n != "" {
			codexNames[x.Get("slug").S] = n
		}
	}
	listed := slices.DeleteFunc(models, func(x py.Value) bool { return x.Get("visibility").StrOr("list") != "list" })
	slices.SortStableFunc(listed, func(a, b py.Value) int { return cmp.Compare(num(a.Get("priority")), num(b.Get("priority"))) })
	if len(listed) == 0 {
		return slugs, ""
	}
	first := max(0, slices.IndexFunc(listed, func(x py.Value) bool { return x.Get("is_default").Truthy() }))
	return slugs, listed[first].Get("slug").S
}

func modelsFile(cache string) string { return filepath.Join(cache, "drift", "judge-models.json") }

var modelsMu sync.Mutex

// RefusalTTL is how long a stored refusal is used: an account can gain access, so it is tried again later.
const RefusalTTL = 7 * 24 * time.Hour

// Unavailable is the set of tiers this CLI version refused within RefusalTTL (as stored by MarkUnavailable). An
// explicit --model never consults it.
func Unavailable(cache, tool, version string) map[string]bool {
	modelsMu.Lock()
	defer modelsMu.Unlock()
	out := map[string]bool{}
	for t, at := range readRefusals(cache)[tool+" "+version] {
		if when, err := time.Parse(time.RFC3339, at); err == nil && time.Since(when) < RefusalTTL {
			out[t] = true
		}
	}
	return out
}

func readRefusals(cache string) map[string]map[string]string {
	d := map[string]map[string]string{}
	if b, err := os.ReadFile(modelsFile(cache)); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	return d
}

// MarkUnavailable remembers, with the time, that this CLI version refused a tier.
func MarkUnavailable(cache, tool, version, tier string) {
	modelsMu.Lock()
	defer modelsMu.Unlock()
	d := readRefusals(cache)
	k := tool + " " + version
	if d[k] == nil {
		d[k] = map[string]string{}
	}
	d[k][tier] = time.Now().UTC().Format(time.RFC3339)
	_ = os.MkdirAll(filepath.Dir(modelsFile(cache)), 0o700)
	b, _ := json.MarshalIndent(d, "", " ")
	_ = os.WriteFile(modelsFile(cache), b, 0o600)
}

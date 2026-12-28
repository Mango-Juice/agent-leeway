package drift

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// What a stored result says about its judge: tier and recorded model -> the exact model, the key it counts under, the
// name shown, and whether the 5.5 cost average applies.
func TestJudgedModelTable(t *testing.T) {
	for _, c := range []struct {
		what, tier, recorded  string
		model, key, name      string
		checked, has55Average bool
	}{
		{"old record, no model", "claude:opus", "", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"old record, the alias as model", "claude:opus", "opus", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"5.5 record", "claude:opus", "claude-opus-5-5", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"5.5 record, dated id", "claude:opus", "claude-opus-5-5-20261101[1m]", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"5.5 record, two names joined", "claude:opus", "claude-opus-5-5,claude-opus-5-5[1m]", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"5.5 record under its full id", "claude:claude-opus-5-5", "claude-opus-5-5", "claude-opus-5-5", "claude:opus", "Claude Opus 5.5", true, true},
		{"5.6 record", "claude:claude-opus-5-6", "claude-opus-5-6", "claude-opus-5-6", "claude:claude-opus-5-6", "Claude Opus 5.6", true, false},
		{"5.6 record under the short key", "claude:opus", "claude-opus-5-6", "claude-opus-5-6", "claude:claude-opus-5-6", "Claude Opus 5.6", true, false},
		{"5.6 under a dated id, no model", "claude:claude-opus-5-6-20261201", "", "claude-opus-5-6", "claude:claude-opus-5-6", "Claude Opus 5.6", true, false},
		{"Sonnet 5.5", "claude:sonnet", "claude-sonnet-5-5", "claude-sonnet-5-5", "claude:sonnet", "Claude Sonnet 5.5", false, false},
		{"Claude Code's default, unnamed", "claude:default", "", "", "claude:default", "default", false, false},
		{"Codex", "codex:gpt-6.2-astra", "gpt-6.2-astra", "gpt-6.2-astra", "codex:gpt-6.2-astra", "GPT-6.2 Astra", true, true},
		{"a stand-in's own name", "claude:opus", "fake-model", "fake-model", "claude:opus", "Claude Opus 5.5", true, true},
		{"Codex's default, unnamed", "codex:default", "", "", "codex:default", "default", false, false},
		{"agy", "agy:gemini-4-neon-medium", "gemini-4-neon-medium", "gemini-4-neon-medium", "agy:gemini-4-neon-medium", "Gemini 4 Neon Medium", false, false},
	} {
		if m := JudgedModel(c.tier, c.recorded); m != c.model {
			t.Errorf("%s: model %q, want %q", c.what, m, c.model)
		}
		key := RecordTier(c.tier, c.recorded)
		if key != c.key || ModelName(key) != c.name || Checked(key) != c.checked {
			t.Errorf("%s: key %q, name %q, checked %v; want %q, %q, %v", c.what, key, ModelName(key), Checked(key), c.key, c.name, c.checked)
		}
		if got := config.MeasuredUSDPerSession(key) > 0; got != c.has55Average {
			t.Errorf("%s: measured average applies: %v, want %v", c.what, got, c.has55Average)
		}
	}
}

func storeJudged(t *testing.T, cache string, st Settings, session, tier, model string) {
	t.Helper()
	o := &py.Object{}
	for k, v := range map[string]string{"run_id": RunID(session, tier, "v1", st), "key": session, "tool": "claude", "tier": tier} {
		o.Set(k, py.String(v))
	}
	if model != "" {
		o.Set("model", py.String(model))
	}
	o.Set("out", py.Value{K: py.Obj, O: func() *py.Object { x := &py.Object{}; x.Set("verdict", py.String("as_intended")); return x }()})
	_ = os.MkdirAll(filepath.Dir(ResultsPath(cache)), 0o700)
	if err := appendRecord(cache, py.Value{K: py.Obj, O: o}); err != nil {
		t.Fatal(err)
	}
}

// A results file with old, 5.5 and 5.6 results: --recheck with a model judges again exactly the sessions that model has
// not judged, the usual check none, and of a session judged by both versions the newest
// result counts, once; the comparison still finds both.
func TestMixedVersionsRecheckAndLatest(t *testing.T) {
	cache, st := t.TempDir(), Settings{"S1": {Name: "x", Value: "3"}}
	storeJudged(t, cache, st, "claude:old", "claude:opus", "")
	storeJudged(t, cache, st, "claude:55", "claude:opus", "claude-opus-5-5")
	storeJudged(t, cache, st, "claude:56", "claude:claude-opus-5-6", "claude-opus-5-6")
	storeJudged(t, cache, st, "claude:56short", "claude:opus", "claude-opus-5-6")
	storeJudged(t, cache, st, "claude:56latest", "claude:opus@latest", "claude-opus-5-6")
	storeJudged(t, cache, st, "claude:both", "claude:opus", "claude-opus-5-5")
	storeJudged(t, cache, st, "claude:both", "claude:opus", "claude-opus-5-6")
	recs := LoadResults(cache)
	sessions := []string{"claude:old", "claude:55", "claude:56", "claude:56short", "claude:56latest", "claude:both", "claude:new"}
	pending := func(done map[string]bool, tier string) string {
		var items []Item
		for _, s := range sessions {
			items = append(items, Item{Key: s, Tier: tier})
		}
		_, todo, _ := EstimateLines(items, done, "v1", st, 0)
		var out []string
		for _, it := range todo {
			out = append(out, strings.TrimPrefix(it.Key, "claude:"))
		}
		return strings.Join(out, " ")
	}
	for tier, want := range map[string]string{"claude:opus": "56 56short 56latest new", "claude:claude-opus-5-6": "old 55 new",
		"claude:opus@latest": "old 55 56 56short both new", "claude:claude-opus-5-5[1m]": "56 56short 56latest new"} {
		if got := pending(DoneIDsExact(recs), tier); got != want {
			t.Errorf("--recheck with %s: %q, want %q", tier, got, want)
		}
		if got := pending(DoneIDs(recs), tier); got != "new" {
			t.Errorf("a check with %s: %q, want only the new session", tier, got)
		}
	}
	judges := func(recs []py.Value) string {
		var got []string
		for _, r := range recs {
			if r.Get("key").S == "claude:both" {
				got = append(got, ModelName(r.Get("tier").S))
			}
		}
		sort.Strings(got)
		return strings.Join(got, ", ")
	}
	models := Summarize(recs, 80).Get("models")
	if len(models.O.Keys) != 2 || models.Get("claude-opus-5-5").I != 2 || models.Get("claude-opus-5-6").I != 4 {
		t.Errorf("the summary's judging models: %v %v", models.O.Keys, models.O.Vals)
	}
	if got := judges(Latest(recs)); got != "Claude Opus 5.6" {
		t.Errorf("a session judged by both versions counts with %q", got)
	}
	if got := judges(LatestByJudge(recs)); got != "Claude Opus 5.5, Claude Opus 5.6" {
		t.Errorf("a session judged by both versions, for the comparison: %q", got)
	}
}

// Both rules at once, one case per cell: whose judgment a stored record is (JudgedModel) x whether it counts under the
// rules in use (carry.go) x the model asked for x --recheck. A given-up record is done for nobody, one that stands is done for a
// usual check whatever the model asked for, and for --recheck only when that model judged it with the rules in use.
func TestJudgingModelAndCarryOver(t *testing.T) {
	const now = "v2.1-aaaa+t4" // a rubric of the user's own: the bundled one is in earlier_rules_test.go
	if TaskRevision != "t4" {
		t.Fatalf("TaskRevision is %s: decide what the judgments made with t4 count for, then extend this table", TaskRevision)
	}
	st, other := Settings{"S1": {Name: "x", Value: "3"}}, Settings{"S1": {Name: "x", Value: "4"}}
	for _, by := range []struct{ tier, model, key string }{
		{"claude:opus", "", "claude:opus"},
		{"claude:opus", "claude-opus-5-5", "claude:opus"},
		{"claude:claude-opus-5-5", "claude-opus-5-5", "claude:opus"}, // as an earlier version stored the full id
		{"claude:opus", "claude-opus-5-6", "claude:claude-opus-5-6"},
		{"claude:claude-opus-5-6", "claude-opus-5-6", "claude:claude-opus-5-6"},
	} {
		for _, rec := range []struct {
			ver, rule     string
			shown, counts bool
		}{
			{"v2.1-aaaa+t4", "R2a", true, true}, {"v2.1-aaaa+t4", "R6c", true, true},
			{"v2.1-aaaa+t3", "R2a", true, true}, {"v2.1-aaaa+t3", "R6c", true, true},
			{"v2.1-aaaa+t2", "R2a", true, true}, {"v2.1-aaaa+t2", "R6c", false, false},
			{"v2.1-aaaa", "R2a", true, false}, {"v2.1-aaaa", "R6c", false, false},
			{"v2.1-bbbb+t2", "R2a", true, false}, {"v2.1-bbbb+t2", "R6c", false, false},
			{"v2.1-bbbb+t3", "R2a", true, false}, {"v2.1-bbbb+t3", "R6c", true, false},
		} {
			what := strings.Join([]string{by.tier, by.model, rec.ver, rec.rule}, " ")
			cache := t.TempDir()
			r := judged(rec.ver, "x", rec.rule, "A1", "Done.", st, 1)
			for k, v := range map[string]string{"key": "claude:s", "tool": "claude", "tier": by.tier, "model": by.model,
				"run_id": "claude:s|" + by.tier + "|" + rec.ver + "|" + settingsHash(st)} {
				r.O.Set(k, py.String(v))
			}
			_ = os.MkdirAll(filepath.Dir(ResultsPath(cache)), 0o700)
			if err := appendRecord(cache, r); err != nil {
				t.Fatal(err)
			}
			recs := LoadResults(cache)
			shown := Latest(recs)
			if (len(shown) == 1) != rec.shown || rec.shown && shown[0].Get("tier").S != by.key {
				t.Errorf("%s: shown %v, want %v under %s", what, shown, rec.shown, by.key)
			}
			if got := IsDoneAnyModel(DoneIDs(recs), "claude:s", now, st); got != rec.counts || IsDoneAnyModel(DoneIDs(recs), "claude:s", now, other) {
				t.Errorf("%s: done by any model %v, want %v, and never under other settings", what, got, rec.counts)
			}
			for _, asked := range []string{"claude:opus", "claude:claude-opus-5-5", "claude:claude-opus-5-6"} {
				same := RecordTier(asked, "") == by.key
				for recheck, done := range map[bool]map[string]bool{false: DoneIDs(recs), true: DoneIDsExact(recs)} {
					want := rec.counts && (!recheck || same && rec.ver == now)
					_, todo, _ := EstimateLines([]Item{{Key: "claude:s", Tool: "claude", Tier: asked}}, done, now, st, 0)
					if got := len(todo) == 0; got != want {
						t.Errorf("%s, asked %s, recheck %v: done %v, want %v", what, asked, recheck, got, want)
					}
				}
			}
		}
	}
}

// judge_models says "opus" is 5.6: a person's "claude:opus" means 5.6 under a key of its own, stored 5.5 results stay
// 5.5, and 5.5 can still be chosen by its id.
func TestResolveTierSinceTheAliasMoved(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", cfg)
	for in, want := range map[string]string{"claude:opus": "claude:claude-opus-5-6", "claude:claude-opus-5-6": "claude:claude-opus-5-6",
		"claude:claude-opus-5-5": "claude:opus", "claude:opus@latest": "claude:opus@latest", "claude:default": "claude:default", "claude": "claude",
		"agy:": "agy:", "codex:gpt-6.2-astra": "codex:gpt-6.2-astra"} {
		if got := JudgeTier("claude", map[string]string{"claude": in}); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
	if got := JudgeTier("claude", nil); got != "claude:claude-opus-5-6" || CLIModel(got) != "claude-opus-5-6" {
		t.Errorf("the default: %q", got)
	}
	_ = os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"judge": {"claude": "claude:opus"}}`), 0o600)
	if got := JudgeTier("claude", nil); got != "claude:claude-opus-5-6" {
		t.Errorf("settings.json: %q", got)
	}
	if CLIModel("claude:opus") != "claude-opus-5-5" || ModelName("claude:opus") != "Claude Opus 5.5" {
		t.Errorf("the stored key moved: %s", ModelName("claude:opus"))
	}
}

// The candidate offered after a refusal is named so that --model picks that one: Opus 5.5 by its id, not "opus".
func TestCandidateArg(t *testing.T) {
	for want, c := range map[string]Candidate{"claude-opus-5-5": {Tier: "claude:opus", Model: "claude-opus-5-5", Checked: true},
		"opus@latest": {Tier: "claude:opus@latest", Model: "opus"}, "default": {Tier: "claude:default", Model: "default"},
		"gpt-6.2-sol": {Tier: "codex:gpt-6.2-sol", Model: "gpt-6.2-sol"}} {
		if got := c.Arg(); got != want {
			t.Errorf("%+v: %q, want %q", c, got, want)
		}
	}
}

func TestLowerTier(t *testing.T) {
	for tier, want := range map[string]bool{"claude:sonnet": true, "claude:haiku": true, "claude:claude-sonnet-5-6": true, "claude:haiku@latest": true, "codex:gpt-6-luna": true,
		"claude:opus": false, "claude:claude-opus-5-6": false, "codex:gpt-6.2-astra": false} {
		if LowerTier(tier) != want {
			t.Errorf("%s: want %v", tier, want)
		}
	}
}

// The alias a person writes and the newest checked version are one model: judge_models and judges.json move together.
func TestJudgeAliasIsTheNewestCheckedOpus(t *testing.T) {
	if c := Candidates("claude", nil, "", nil)[0]; config.Prices().JudgeModels["claude:opus"] != c.Model {
		t.Errorf("judge_models has %s, judges.json %s", config.Prices().JudgeModels["claude:opus"], c.Model)
	}
}

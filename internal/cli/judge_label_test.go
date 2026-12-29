package cli

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// Results judged by Opus 5.5 and a later version in one report: each is named as the model that judged it, with its own
// count, also when the later ones were stored under the short key, and only a version without a test result says so.
func TestReportNamesEachJudgingVersion(t *testing.T) {
	for _, c := range []struct{ tier, model, name string }{
		{"claude:claude-opus-5-6", "claude-opus-5-6", "Claude Opus 5.6"},
		{"claude:opus", "claude-opus-5-6", "Claude Opus 5.6"},
		{"claude:claude-opus-5-7", "claude-opus-5-7", "Claude Opus 5.7 (accuracy not measured yet)"},
		{"claude:opus", "claude-opus-5-7", "Claude Opus 5.7 (accuracy not measured yet)"},
	} {
		w := newWorld(t, 0)
		w.sessions(day0, 30, 12, "app")
		w.check(day0, every(2), visitOpts{most: 5})
		w.check(day0.Add(time.Hour), every(2), visitOpts{most: 7, tier: c.tier, model: c.model})
		_, md, _ := w.report(day0.Add(2 * time.Hour))
		got := strings.Join(regexp.MustCompile(`(?m)^ *- .*Claude Opus 5\..*$`).FindAllString(md, -1), "\n")
		if strings.Contains(got, "judged by") || strings.Count(got, "Claude Opus 5.") != 2 || strings.Count(got, "  - Claude Opus 5.5:") != 1 || strings.Count(got, "  - "+c.name+":") != 1 {
			t.Errorf("%s stored under %s:\n%s", c.model, c.tier, got)
		}
	}
}

// A check with a judge named by a dated or bracketed id leaves a comparison record, and a check recorded by an earlier
// version, which kept the names as they were, is still the baseline of the same model.
func TestCheckRecordsUnderOtherSpellings(t *testing.T) {
	for _, c := range []struct{ tier, model, nowTier, nowModel string }{
		{"claude:claude-opus-5-5[1m]", "claude-opus-5-5[1m]", "claude:claude-opus-5-5[1m]", "claude-opus-5-5[1m]"},
		{"claude:claude-haiku-4-5-20251001", "claude-haiku-4-5-20251001", "claude:claude-haiku-4-5-20251001", "claude-haiku-4-5-20251001"},
		{"claude:opus", "claude-opus-5-5,claude-opus-5-5[1m]", "claude:opus", "claude-opus-5-5"},
		{"claude:opus", "opus", "claude:opus", "claude-opus-5-5"},
		{"claude:claude-opus-5-5", "claude-opus-5-5", "claude:opus", "claude-opus-5-5"},
	} {
		w := newWorld(t, 120)
		keys := w.visit(day0, 24, every(2), visitOpts{tier: c.tier, model: c.model})
		if n := len(loadChecks(w.cache)); n != 1 {
			t.Errorf("%s: %d check records, want 1", c.tier, n)
			continue
		}
		// as an earlier version wrote it
		src := loadChecks(w.cache)[0]
		src.Tier, src.Model, src.Family = c.tier, c.model, "claude:old"
		writeFile(t, checksPath(w.cache), quoted(src)+"\n")
		// that report still finds the record its own sessions came from
		recs, _ := report.Records(drift.LoadResults(w.cache), 0)
		now := &comparison{src: map[string]string{"claude": src.Source}, hours: src.WindowHours, inWin: map[string]int{"claude": len(keys)}, scope: src.Scope}
		if cur, why, _ := now.currentCheck("claude", recs, loadChecks(w.cache), nil); cur == nil || cur.Checked != 24 {
			t.Errorf("%s: the record does not match its results: %+v %q", c.tier, cur, why)
		}
		d1 := day0.AddDate(0, 0, 30)
		w.visit(d1, 24, every(6), visitOpts{tier: c.nowTier, model: c.nowModel})
		if h, _, _ := w.report(d1); !hasCheckCard(h) {
			t.Errorf("%s (%s), then %s: no comparison: %v", c.tier, c.model, c.nowModel, pills(h))
		}
	}
}

// A stored check's judge, as an earlier version wrote it and as it is read.
func TestNormalizeJudge(t *testing.T) {
	for _, c := range [][5]string{ // tier, model -> tier, model, family
		{"claude:opus", "", "claude:opus", "", "claude:claude-opus"},
		{"claude:claude-opus-5-7", "", "claude:claude-opus-5-7", "", "claude:claude-opus"},
		{"claude:opus", "opus", "claude:opus", "claude-opus-5-5", "claude:claude-opus"},
		{"claude:opus", "claude-opus-5-6", "claude:claude-opus-5-6", "claude-opus-5-6", "claude:claude-opus"},
		{"claude:claude-opus-5-5[1m]", "claude-opus-5-5[1m]", "claude:opus", "claude-opus-5-5", "claude:claude-opus"},
		{"codex:gpt-6.2-astra", "gpt-6.2-astra", "codex:gpt-6.2-astra", "gpt-6.2-astra", "codex:gpt-astra"},
		{"codex:default", "", "codex:default", "", "codex:default"},
	} {
		r := report.CheckAgg{Tier: c[0], Model: c[1], Family: "old"}
		for range 2 { // reading a record that was read and written back changes nothing
			if normalizeJudge(&r); [3]string{r.Tier, r.Model, r.Family} != [3]string{c[2], c[3], c[4]} {
				t.Errorf("%s, %q: %q %q %q, want %q", c[0], c[1], r.Tier, r.Model, r.Family, c[2:])
			}
		}
	}
}

// "opus@latest" moved to a new version between two checks of one window: the second check counts sessions of both, so
// it is not saved, and the first does not stand for the report.
func TestCheckByTwoVersionsIsNotSaved(t *testing.T) {
	w := newWorld(t, 120)
	latest := func(v string) visitOpts {
		return visitOpts{tier: "claude:claude-opus-" + v, asked: "claude:opus@latest", model: "claude-opus-" + v}
	}
	w.visit(day0, 48, every(2), latest("5-6"))
	d1 := day0.AddDate(0, 0, 32)
	w.visit(d1, 48, every(6), latest("5-6"))
	d2 := d1.AddDate(0, 0, 5)
	w.sessions(d2, 4, 15, "app")
	w.check(d2, every(1), latest("5-7"))
	if recs := loadChecks(w.cache); len(recs) != 2 || recs[1].Model != "claude-opus-5-6" || recs[1].Checked != 48 {
		t.Fatalf("records: %+v", recs)
	}
	if h, _, _ := w.report(d2); hasCheckCard(h) || !strings.Contains(h, mixedJudges) {
		t.Errorf("compared as one model: %v", pills(h))
	}
}

// The command for the next model after a refusal picks that model for every session the refused one judged.
func TestNextModelAfterRefusal(t *testing.T) {
	t.Setenv("LEEWAY_CONFIG", t.TempDir())
	jm := config.Prices().JudgeModels // "opus" means 5.6, and the CLI refused it
	was := jm["claude:opus"]
	jm["claude:opus"] = "claude-opus-5-6"
	defer func() { jm["claude:opus"] = was }()
	opus55 := drift.Candidate{Tier: "claude:opus", Model: "claude-opus-5-5", Checked: true}
	sol := drift.Candidate{Tier: "codex:gpt-6.2-sol", Model: "gpt-6.2-sol"}
	for _, c := range []struct {
		cur, refused string
		next         drift.Candidate
		want         string
	}{
		{"", "claude:claude-opus-5-6", opus55, "claude=claude-opus-5-5"},
		{"claude=opus,codex=gpt-6.2-astra", "claude:claude-opus-5-6", opus55, "codex=gpt-6.2-astra,claude=claude-opus-5-5"},
		{"agy=claude", "claude:claude-opus-5-6", opus55, "agy=claude,claude=claude-opus-5-5"},
		{"agy=claude:claude-opus-5-6", "claude:claude-opus-5-6", opus55, "claude=claude-opus-5-5,agy=claude:claude-opus-5-5"},
		{"agy=codex:gpt-6.2-astra", "codex:gpt-6.2-astra", sol, "codex=gpt-6.2-sol,agy=codex:gpt-6.2-sol"},
		{"claude=sonnet,agy=claude:claude-opus-5-6", "claude:claude-opus-5-6", opus55, "claude=sonnet,agy=claude:claude-opus-5-5"},
		{"agy=agy", "codex:gpt-6.2-astra", sol, "agy=agy,codex=gpt-6.2-sol"},
	} {
		if got := nextModel(c.cur, c.refused, c.next); got != c.want {
			t.Errorf("%q, %s refused: %q, want %q", c.cur, c.refused, got, c.want)
		}
	}
}

// A Sonnet chosen by its exact id gets the lower-tier warning, as the alias does.
func TestLowerTierWarningForAnExactId(t *testing.T) {
	fixtureEnv(t)
	for _, m := range []string{"sonnet", "claude-sonnet-5-6"} {
		_, errs, rc := run(t, "drift", "--dry-run", "--tool", "claude", "--include-auto", "--no-current-instructions", "--lang", "en", "--model", "claude="+m)
		if rc != 0 || !strings.Contains(errs, "Warning (claude:"+m+"): Lower-tier judging models") {
			t.Errorf("%s: rc %d\n%s", m, rc, errs)
		}
	}
}

// The terminal line lists each judging model once, whatever spelling its results recorded, and an unnamed default by
// its tier, so the tools' defaults stay apart.
func TestJudgeModelsLine(t *testing.T) {
	var recs []py.Value
	for i, r := range [][3]string{{"claude", "claude:opus", "claude-opus-5-5"}, {"claude", "claude:opus", "claude-opus-5-5[1m]"}, {"claude", "claude:opus", ""},
		{"codex", "codex:default", ""}, {"claude", "claude:default", ""}} {
		recs = append(recs, pyValue(t, `{"key": "k%d", "tool": %q, "tier": %q, "model": %q, "out": {"verdict": "as_intended"}}`, i, r[0], r[1], r[2]))
	}
	if got, want := judgeModels(recs, drift.Summarize(recs).Models), "claude-opus-5-5, claude:default, codex:default"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// The drift summary line lists verdicts in the rubric's order (R11) whatever order the records came in, and the
// judging models by tool, then name; a model that judges two tools goes with the first of them.
func TestSummaryLineOrder(t *testing.T) {
	verdicts := map[string]int{"undeterminable": 2, "as_intended": 1, "minor_drift": 3, "agent_drift": 4}
	models := map[string]int{"opus": 1, "gpt-6.2-astra": 1, "gemini-4-neon-high": 1}
	var want []string
	for _, v := range []string{"agent_drift", "minor_drift", "as_intended", "undeterminable"} {
		want = append(want, verdictCounts(map[string]int{v: verdicts[v]}))
	}
	if got := verdictCounts(verdicts); got != strings.Join(want, ", ") {
		t.Errorf("verdicts %q, want %q", got, want)
	}
	// an Antigravity CLI session judged by opus comes first in the records, then the Codex one and the Claude Code one
	recs := pyValue(t, `[{"tool": "agy", "model": "opus"}, {"tool": "agy", "model": "gemini-4-neon-high"}, {"tool": "codex", "model": "gpt-6.2-astra"}, {"tool": "claude", "model": "opus"}]`)
	if m := judgeModels(recs.A, models); m != "opus, gpt-6.2-astra, gemini-4-neon-high" {
		t.Errorf("models: %s", m)
	}
}

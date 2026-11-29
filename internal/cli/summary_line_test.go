package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The drift summary line lists verdicts in the rubric's order (R11) whatever order the records came in, and the
// judging models by tool, then name; a model that judges two tools goes with the first of them.
func TestSummaryLineOrder(t *testing.T) {
	obj := func(kv ...any) py.Value {
		o := &py.Object{}
		for i := 0; i+1 < len(kv); i += 2 {
			switch v := kv[i+1].(type) {
			case string:
				o.Set(kv[i].(string), py.String(v))
			case int:
				o.Set(kv[i].(string), py.Value{K: py.Int, I: int64(v)})
			case py.Value:
				o.Set(kv[i].(string), v)
			}
		}
		return py.Value{K: py.Obj, O: o}
	}
	D := obj("verdicts", obj("undeterminable", 2, "as_intended", 1, "minor_drift", 3, "agent_drift", 4),
		"models", obj("opus", 1, "gpt-6.2-astra", 1, "gemini-4-neon-high", 1))
	got := verdictCounts(D)
	var at []int
	for _, k := range []string{"agent_drift", "minor_drift", "as_intended", "undeterminable"} {
		at = append(at, strings.Index(got, verdictLabel(k)))
	}
	for i := 1; i < len(at); i++ {
		if at[i-1] < 0 || at[i] < at[i-1] {
			t.Fatalf("verdicts not in the rubric's order: %s", got)
		}
	}
	// an Antigravity CLI session judged by opus comes first in the records, then the Codex one and the Claude Code one
	recs := []py.Value{obj("tool", "agy", "model", "opus"), obj("tool", "agy", "model", "gemini-4-neon-high"),
		obj("tool", "codex", "model", "gpt-6.2-astra"), obj("tool", "claude", "model", "opus")}
	if m := judgeModels(recs, D); m != "opus, gpt-6.2-astra, gemini-4-neon-high" {
		t.Errorf("models: %s", m)
	}
}

func verdictLabel(k string) string {
	D := py.Value{K: py.Obj, O: &py.Object{}}
	v := &py.Object{}
	v.Set(k, py.Value{K: py.Int, I: 1})
	D.O.Set("verdicts", py.Value{K: py.Obj, O: v})
	return strings.TrimSuffix(verdictCounts(D), " 1")
}

// --agy-unlock lists the refusals it releases by when they happened, then id, whatever order the judge log holds
// them in (judge runs at once write them in the order they ended).
func TestAgyUnlockListsByTime(t *testing.T) {
	fixtureEnv(t)
	cache := filepath.Join(t.TempDir(), "c")
	log := filepath.Join(cache, "drift", "agy-judge.jsonl")
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	lines := `{"at":"2026-11-29T03:00:00Z","conversation_id":"zz-late","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
{"at":"2026-11-29T01:00:00Z","conversation_id":"mm-early","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
{"at":"2026-11-29T01:00:00Z","conversation_id":"aa-early","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
`
	if err := os.WriteFile(log, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errs, rc := run(t, "drift", "--agy-unlock", "--yes", "--cache", cache)
	a, m, z := strings.Index(errs, "aa-early"), strings.Index(errs, "mm-early"), strings.Index(errs, "zz-late")
	if rc != 0 || a < 0 || !(a < m && m < z) {
		t.Errorf("rc %d, order aa %d mm %d zz %d:\n%s", rc, a, m, z, errs)
	}
}

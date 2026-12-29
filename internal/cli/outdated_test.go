package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

// A result whose session reads differently now (a Codex schedule started a turn in it) is not in the report, which says
// how many wait for a new check; a result of a session that reads the same is.
func TestReportLeavesOutdatedResultsOut(t *testing.T) {
	fixtureEnv(t)
	cache := os.Getenv("LEEWAY_CACHE")
	lines := ""
	for _, k := range []string{"codex:00000000-0000-4000-8000-000000000201", "codex:00000000-0000-4000-8000-000000000202"} {
		lines += `{"run_id":"` + k + `|codex:gpt-6.2-astra|v+t3|h","key":"` + k + `","tool":"codex","tier":"codex:gpt-6.2-astra","rubric_version":"v+t3","ts":1768800000,"derived":"as_intended","out":{"events":[],"verdict":"as_intended"}}` + "\n"
	}
	writeFile(t, drift.ResultsPath(cache), lines)
	if c := counts(t, "codex", "--include-auto"); c.Judged != 1 || c.Outdated != 1 || c.Unjudged < 1 {
		t.Errorf("%+v, want 1 judged and 1 outdated", c)
	}
	const said = "Of all sessions still to check, 1 was checked before, but Leeway now reads its log more accurately, so it needs a new check."
	for _, c := range []struct {
		stored string
		want   bool
	}{{lines, true}, {"", false}} { // the plan says it only when there is one
		writeFile(t, drift.ResultsPath(cache), c.stored)
		if _, errs, _ := run(t, "drift", "--dry-run", "--tool", "codex", "--include-auto", "--max-sessions", "1"); strings.Contains(errs, said) != c.want {
			t.Errorf("plan, want it said: %v\n%s", c.want, errs)
		}
	}
}

// A session that went on after its check, with nothing of the period read, counts as not checked and is checked next.
func TestSessionThatWentOnIsCheckedAgain(t *testing.T) {
	tmp := fixtureEnv(t)
	log := ""
	for i, day := range []string{"02", "19"} { // the first message lies before the period
		n := string(rune('1' + i))
		log += `{"type":"user","sessionId":"long","uuid":"u` + n + `","entrypoint":"cli","timestamp":"2026-01-` + day + `T09:00:00Z","message":{"role":"user","content":"fix ` + n + `"}}
{"type":"assistant","sessionId":"long","timestamp":"2026-01-` + day + `T09:01:00Z","message":{"id":"m` + n + `","model":"claude-opus-5-5","usage":{"input_tokens":1000,"output_tokens":10},"content":[{"type":"text","text":"ok"}]}}
`
	}
	dir, cache := filepath.Join(tmp, "went-on", "p"), os.Getenv("LEEWAY_CACHE")
	writeFile(t, filepath.Join(dir, "long.jsonl"), log)
	t.Setenv("LEEWAY_CLAUDE_DIR", filepath.Dir(dir))
	rb, err := drift.LoadRubric(drift.RubricPath(""))
	if err != nil {
		t.Fatal(err)
	}
	store := func(read string) {
		t.Helper()
		stored := `{"run_id":"` + drift.RunID("claude:long", "claude:claude-opus-5-5", rb.Version, rb.Settings) + `","key":"claude:long","tool":"claude","tier":"claude:claude-opus-5-5","rubric_version":"` + rb.Version + `","ts":1768800000,"n_user":` + read + `,"derived":"as_intended","out":{"events":[],"verdict":"as_intended"}}` + "\n"
		writeFile(t, drift.ResultsPath(cache), stored)
	}
	for read, judged := range map[string]int{"1": 0, "2": 1} {
		store(read)
		if c := counts(t, "claude", "--since", "7d"); c.Judged != judged || c.Unjudged != 1-judged {
			t.Errorf("%s of 2 read: %+v", read, c)
		}
		if in, errs := planned(t, "--tool", "claude", "--since", "7d"); len(in) != 1-judged {
			t.Errorf("%s of 2 read: the plan has %d sessions\n%s", read, len(in), errs)
		}
	}
	// a judgment given up (one of an older version, on a claim of done) still counts as one when the session went on after
	// it, in the report and in the plan
	old := `{"run_id":"claude:long|claude:claude-opus-5-5|v2.1-b636272b|h","key":"claude:long","tool":"claude","tier":"claude:claude-opus-5-5","rubric_version":"v2.1-b636272b","ts":1768800000,"n_user":1,"derived":"agent_drift","out":{"events":[{"loc":"U1","rule":"R6c","cause":"agent_error","size":"major"}],"verdict":"agent_drift"}}` + "\n"
	writeFile(t, drift.ResultsPath(cache), old)
	_, plan := planned(t, "--tool", "claude", "--since", "7d")
	if c := counts(t, "claude", "--since", "7d"); c.Outdated != 1 || !strings.Contains(plan, "1 was checked before") {
		t.Errorf("not counted as given up: %+v %s", c, plan)
	}
	// read in part: the report says that the session went on, but not of the conversation that asks for it
	store("1")
	const said = "1 checked session went on after its check."
	for caller, want := range map[string]bool{"": true, "long": false} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
		if md, _, _ := reportOf(t, "--tool", "claude", "--since", "30d", "--lang", "en"); strings.Contains(md, said) != want {
			t.Errorf("caller %q: want it said: %v", caller, want)
		}
	}
}

// `privacy` names all that goes out, the sentence of the plan included.
func TestPrivacyNamesProgramMessages(t *testing.T) {
	fixtureEnv(t)
	for _, lang := range []string{"en", "ko"} {
		out, _, _ := run(t, "privacy", "--lang", lang)
		if !strings.Contains(out, "  - "+messages.Drift["includes_notes"]+"\n") {
			t.Errorf("%s: not said", lang)
		}
	}
}

// A report and a check end at the time they are made: what the logs have after it is not theirs.
func TestNothingAfterTheEndCounts(t *testing.T) {
	tmp := fixtureEnv(t)
	dir := filepath.Join(tmp, "logs", "p")
	for id, at := range map[string]string{"before": "23:00:00", "after": "23:59:50"} {
		log := `{"type":"user","sessionId":"` + id + `","uuid":"u-` + id + `","entrypoint":"cli","timestamp":"2026-01-20T` + at + `Z","message":{"role":"user","content":"fix ` + id + `"}}
{"type":"assistant","sessionId":"` + id + `","timestamp":"2026-01-20T` + at + `Z","message":{"id":"m-` + id + `","model":"claude-opus-5-5","usage":{"input_tokens":100000,"output_tokens":1000},"content":[{"type":"text","text":"ok"}]}}
`
		writeFile(t, filepath.Join(dir, id+".jsonl"), log)
	}
	t.Setenv("LEEWAY_CLAUDE_DIR", filepath.Dir(dir))
	var spent [2]float64
	for i, now := range []string{"23:59:45", "23:59:55"} {
		t.Setenv("LEEWAY_NOW", "2026-01-20T"+now+"Z")
		if c := counts(t, "claude"); c.Sessions != i+1 {
			t.Errorf("report at %s: %+v", now, c)
		}
		if in, _ := planned(t, "--tool", "claude"); len(in) != i+1 {
			t.Errorf("check at %s: %d sessions", now, len(in))
		}
		out, _ := mustRun(t, "leak", "--json", "--tool", "claude")
		var l struct {
			USD float64 `json:"total_usd"`
		}
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatal(err)
		}
		spent[i] = l.USD
	}
	if spent[0] <= 0 || spent[1] <= spent[0] {
		t.Errorf("the later session's cost is in the leak report: %v", spent)
	}
}

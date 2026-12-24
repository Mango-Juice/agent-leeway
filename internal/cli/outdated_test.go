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
	if err := os.MkdirAll(filepath.Join(cache, "drift"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := ""
	for _, k := range []string{"codex:00000000-0000-4000-8000-000000000201", "codex:00000000-0000-4000-8000-000000000202"} {
		lines += `{"run_id":"` + k + `|codex:gpt-6.2-astra|v+t3|h","key":"` + k + `","tool":"codex","tier":"codex:gpt-6.2-astra","rubric_version":"v+t3","ts":1768800000,"derived":"as_intended","out":{"events":[],"verdict":"as_intended"}}` + "\n"
	}
	if err := os.WriteFile(drift.ResultsPath(cache), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, rc := run(t, "report", "--tool", "codex", "--include-auto", "--out", t.TempDir(), "--json")
	var v struct {
		Tools map[string]struct{ InWindow, Judged, Unjudged, Outdated int }
	}
	if rc != 0 || json.Unmarshal([]byte(out), &v) != nil {
		t.Fatalf("rc %d %s %s", rc, out, errs)
	}
	if c := v.Tools["codex"]; c.Judged != 1 || c.Outdated != 1 || c.Unjudged < 1 {
		t.Errorf("%+v, want 1 judged and 1 outdated", c)
	}
	const said = "Of all sessions still to check, 1 was checked before, but Leeway now reads its log more accurately, so it needs a new check."
	for _, c := range []struct {
		stored string
		want   bool
	}{{lines, true}, {"", false}} { // the plan says it only when there is one
		if err := os.WriteFile(drift.ResultsPath(cache), []byte(c.stored), 0o600); err != nil {
			t.Fatal(err)
		}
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
	for _, d := range []string{dir, filepath.Join(cache, "drift")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "long.jsonl"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEEWAY_CLAUDE_DIR", filepath.Dir(dir))
	t.Setenv("LEEWAY_NOW", "2026-01-20T00:00:00Z")
	rb, err := drift.LoadRubric(drift.RubricPath(""))
	if err != nil {
		t.Fatal(err)
	}
	store := func(read string) {
		t.Helper()
		stored := `{"run_id":"` + drift.RunID("claude:long", "claude:claude-opus-5-5", rb.Version, rb.Settings) + `","key":"claude:long","tool":"claude","tier":"claude:claude-opus-5-5","rubric_version":"` + rb.Version + `","ts":1768800000,"n_user":` + read + `,"derived":"as_intended","out":{"events":[],"verdict":"as_intended"}}` + "\n"
		if err := os.WriteFile(drift.ResultsPath(cache), []byte(stored), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for read, judged := range map[string]int{"1": 0, "2": 1} {
		store(read)
		out, errs, _ := run(t, "report", "--tool", "claude", "--since", "7d", "--out", t.TempDir(), "--json")
		var v struct {
			Tools map[string]struct{ Judged, Unjudged int }
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || v.Tools["claude"].Judged != judged || v.Tools["claude"].Unjudged != 1-judged {
			t.Errorf("%s of 2 read: %+v %s", read, v.Tools, errs)
		}
		dir := t.TempDir()
		_, errs, _ = run(t, "drift", "--dry-run", "--tool", "claude", "--since", "7d", "--write-inputs", dir)
		if in, _ := filepath.Glob(filepath.Join(dir, "*-claude-*")); len(in) != 1-judged {
			t.Errorf("%s of 2 read: the plan has %d sessions\n%s", read, len(in), errs)
		}
	}
	// a judgment given up (one of an older version, on a claim of done) still counts as one when the session went on after
	// it, in the report and in the plan
	old := `{"run_id":"claude:long|claude:claude-opus-5-5|v2.1-b636272b|h","key":"claude:long","tool":"claude","tier":"claude:claude-opus-5-5","rubric_version":"v2.1-b636272b","ts":1768800000,"n_user":1,"derived":"agent_drift","out":{"events":[{"loc":"U1","rule":"R6c","cause":"agent_error","size":"major"}],"verdict":"agent_drift"}}` + "\n"
	if err := os.WriteFile(drift.ResultsPath(cache), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, _ := run(t, "report", "--tool", "claude", "--since", "7d", "--out", t.TempDir(), "--json")
	_, plan, _ := run(t, "drift", "--dry-run", "--tool", "claude", "--since", "7d")
	if !strings.Contains(strings.Join(strings.Fields(out), ""), `"outdated":1`) || !strings.Contains(plan, "1 was checked before") {
		t.Errorf("not counted as given up: %s %s", out, plan)
	}
	// read in part: the report says that the session went on, but not of the conversation that asks for it
	store("1")
	const said = "1 checked session went on after its check."
	for caller, want := range map[string]bool{"": true, "long": false} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
		out := t.TempDir()
		run(t, "report", "--tool", "claude", "--since", "30d", "--lang", "en", "--out", out)
		md, _ := filepath.Glob(filepath.Join(out, "*.md"))
		if len(md) != 1 {
			t.Fatalf("%d reports", len(md))
		}
		if b, _ := os.ReadFile(md[0]); strings.Contains(string(b), said) != want {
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, at := range map[string]string{"before": "23:00:00", "after": "23:59:50"} {
		log := `{"type":"user","sessionId":"` + id + `","uuid":"u-` + id + `","entrypoint":"cli","timestamp":"2026-01-20T` + at + `Z","message":{"role":"user","content":"fix ` + id + `"}}
{"type":"assistant","sessionId":"` + id + `","timestamp":"2026-01-20T` + at + `Z","message":{"id":"m-` + id + `","model":"claude-opus-5-5","usage":{"input_tokens":100000,"output_tokens":1000},"content":[{"type":"text","text":"ok"}]}}
`
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LEEWAY_CLAUDE_DIR", filepath.Dir(dir))
	of := func(now string, args ...string) string {
		t.Setenv("LEEWAY_NOW", "2026-01-20T"+now+"Z")
		out, errs, rc := run(t, append(args, "--tool", "claude")...)
		if rc != 0 {
			t.Fatalf("%v: %s", args, errs)
		}
		return out
	}
	var spent [2]float64
	for i, now := range []string{"23:59:45", "23:59:55"} {
		var v struct {
			Tools map[string]struct{ Sessions int }
		}
		if err := json.Unmarshal([]byte(of(now, "report", "--out", t.TempDir(), "--json")), &v); err != nil || v.Tools["claude"].Sessions != i+1 {
			t.Errorf("report at %s: %+v %v", now, v.Tools, err)
		}
		in := t.TempDir()
		of(now, "drift", "--dry-run", "--write-inputs", in)
		if files, _ := filepath.Glob(filepath.Join(in, "*-claude-*")); len(files) != i+1 {
			t.Errorf("check at %s: %d sessions", now, len(files))
		}
		var l struct {
			USD float64 `json:"total_usd"`
		}
		if err := json.Unmarshal([]byte(of(now, "leak", "--json")), &l); err != nil {
			t.Fatal(err)
		}
		spent[i] = l.USD
	}
	if spent[0] <= 0 || spent[1] <= spent[0] {
		t.Errorf("the later session's cost is in the leak report: %v", spent)
	}
}

// A session that went on after its check has been checked before, so the message does not say "not checked yet"; nor does
// it say that its log is read more accurately now.
func TestSessionThatWentOnIsNotNeverChecked(t *testing.T) {
	w := newWorld(t)
	w.sessions(day0.AddDate(0, 0, -20), 1, 1, "app") // before the period, until the line added below
	old, _ := filepath.Glob(filepath.Join(w.claudeDir, "*", "*.jsonl"))
	w.sessions(day0, 1, 1, "app")
	w.check(day0, every(2), visitOpts{readOne: true})
	f, err := os.OpenFile(old[0], os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSuffix(filepath.Base(old[0]), ".jsonl")
	_, err = f.WriteString(`{"type":"user","sessionId":"` + id + `","cwd":"/tmp/app","version":"1.0.80","timestamp":"` + day0.AddDate(0, 0, 1).Format("2006-01-02T15:04:05.000Z") +
		`","uuid":"later","message":{"role":"user","content":"And now the tests."},"origin":{"kind":"human"}}` + "\n")
	if err != nil || f.Close() != nil {
		t.Fatal(err)
	}
	_, _, term := w.report(day0.AddDate(0, 0, 2), "--since", "7d")
	term = strings.Join(strings.Fields(term), " ")
	if !strings.Contains(term, "covers only 1 session. 1 has no in-depth result yet.") || strings.Contains(term, "more accurately") {
		t.Errorf("%s", term)
	}
}

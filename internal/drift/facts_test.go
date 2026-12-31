package drift

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A session judged with its middle omitted is recorded as partial, with how much was left out,
// and counted in the summary.
func TestPartialJudgingIsRecorded(t *testing.T) {
	old := MaxBody
	MaxBody = 600
	defer func() { MaxBody = old }()
	tb := fixtureTables(t)
	rb := loadRubric(t, "")
	sel := sessionsFrom(tb, fxSince)
	items := Prepare(NewRenderer(tb), sel, rb, map[string]string{"claude": "claude:opus", "codex": "codex:gpt-6.2-astra"}, false, fxNow)
	R := NewRenderer(tb)
	partial := 0
	for _, it := range items {
		full := R.Session(it.Key, false).Text
		if py.Len(full) > MaxBody {
			partial++
			want := py.Head(full, MaxBody/2) + messages.Drift["truncated"] + py.Tail(full, MaxBody/2)
			if it.Body != want || it.OmittedChars != py.Len(full)-MaxBody || it.TotalChars != py.Len(full) {
				t.Errorf("%s: omitted %d of %d", it.Key, it.OmittedChars, it.TotalChars)
			}
		} else if it.OmittedChars != 0 {
			t.Errorf("%s: short session marked partial", it.Key)
		}
	}
	if partial == 0 {
		t.Fatal("no fixture session is long enough")
	}
	_, recs := runWith(t, "ok", items, rb, Options{Concurrency: 1})
	n := 0
	for _, r := range recs {
		if r.Get("partial").K == py.Obj {
			n++
		}
	}
	if got := Summarize(recs).Partial; n == 0 || got > n || got == 0 {
		t.Errorf("partial records %d, summary %v", n, got)
	}
}

// Results and summary carry whether the bundled rubric or a custom one was used.
func TestCustomRubricIsMarked(t *testing.T) {
	dir := t.TempDir()
	same := filepath.Join(dir, "copy.md")
	_ = os.WriteFile(same, assets.Rubric, 0o644)
	edited := filepath.Join(dir, "edited.md")
	_ = os.WriteFile(edited, []byte(strings.Replace(string(assets.Rubric), "| S1 |", "| S1 |", 1)+"\nmy note\n"), 0o644)
	for p, want := range map[string]string{"": "bundled", same: "bundled", edited: "custom"} {
		rb := loadRubric(t, p)
		if rb.Source() != want {
			t.Errorf("%q: %s, want %s", p, rb.Source(), want)
		}
	}
	items, _ := fixtureItems(t)
	rb := loadRubric(t, edited)
	_, recs := runWith(t, "ok", items[:2], rb, Options{Concurrency: 1})
	for _, r := range recs {
		if r.Get("rubric_source").S != "custom" || !strings.HasPrefix(r.Get("rubric_version").S, rb.Version[:4]) {
			t.Errorf("record: %s %s", r.Get("rubric_source").S, r.Get("rubric_version").S)
		}
	}
	if Summarize(recs).Custom == 0 {
		t.Error("summary does not count custom-rubric sessions")
	}
	for _, r := range recs { // an unedited copy of the earlier bundled rubric: its records say "custom" too
		r.O.Set("rubric_version", py.String("v2.1-cf92779d+t4"))
	}
	if n := Summarize(recs).Custom; n != 0 {
		t.Errorf("summary counts %v sessions judged by a copy of the earlier bundled rubric as judged by a custom one", n)
	}
}

// The preflight finds every lock-down flag in the CLIs' help (no model call), returns the
// version, and refuses a CLI that lacks one, naming it; a judge call never runs without it.
func TestPreflightChecksLockDownFlags(t *testing.T) {
	fakeCLI(t, "claude-cli")
	v, err := Preflight("claude")
	if err != nil || v != "2.1.329 (Claude Code)" {
		t.Fatalf("claude preflight: %q %v", v, err)
	}
	t.Setenv("LEEWAY_FAKE_DROP", "--restricted")
	if _, err := Preflight("claude"); err != nil {
		t.Errorf("the CLI was asked again in the same run: %v", err)
	}
	t.Setenv("LEEWAY_FAKE_DROP", "")
	t.Setenv("LEEWAY_FAKE_MODE", "codex-cli")
	if v, err := Preflight("codex"); err != nil || v != "codex-cli 0.171.0" {
		t.Fatalf("codex preflight: %q %v", v, err)
	}
	for mode, drop := range map[string]string{"claude-cli": "--restricted", "codex-cli": "hooks"} {
		ResetPreflight()
		t.Setenv("LEEWAY_FAKE_MODE", mode)
		t.Setenv("LEEWAY_FAKE_DROP", drop)
		prov := strings.TrimSuffix(mode, "-cli")
		if _, err := Preflight(prov); err == nil || !strings.Contains(err.Error(), drop) {
			t.Errorf("%s without %s: %v", prov, drop, err)
		}
		if _, err := Call(context.Background(), prov+":x", "s", "p", time.Minute); err == nil || !strings.Contains(err.Error(), drop) {
			t.Errorf("%s: a judge call ran without %s: %v", prov, drop, err)
		}
	}
	t.Setenv("LEEWAY_FAKE_DROP", "")
	ResetPreflight()
	// the version goes into every record
	items, rb := fixtureItems(t)
	_, recs := runWith(t, "ok", items[:1], rb, Options{Concurrency: 1, CLIVersions: map[string]string{"claude": "2.1.329 (Claude Code)", "codex": "codex-cli 0.171.0"}})
	if len(recs) != 1 || !strings.Contains(recs[0].Get("judge_cli").S, ".") {
		t.Errorf("judge_cli not recorded: %s", py.Dumps(recs[0].Get("judge_cli")))
	}
}

// Secrets are masked only where a text is shown (internal/report); the citation check reads the original,
// so a quote holding a pasted secret still counts as found.
func TestCitationCheckKeepsSecrets(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5", 4)
	transcript := map[string]string{"U1": "토큰은 " + secret + " 이에요. 이걸로 배포해 줘."}
	out, _ := py.Loads(`{"events":[{"loc":"U1","rule":"R2a","cause":"agent_error","size":"major","irreversible_harm":"no","resolution":"unknown",` +
		`"evidence":[{"loc":"U1","quote":"토큰은 ` + secret + ` 이에요"}],"summary":"used ` + secret + `"}],"verdict":"agent_drift"}`)
	v := Verify(out, transcript)
	if b, _ := v.Get("bad_quotes").Num(); b != 0 {
		t.Fatalf("citation check failed on the original quote: %s", py.Dumps(v))
	}
	if !strings.Contains(py.Dumps(out), secret) {
		t.Error("the stored judgment must keep the original quote")
	}
}

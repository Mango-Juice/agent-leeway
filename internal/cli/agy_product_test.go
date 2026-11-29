package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// agyBrain copies the fixture conversation n times into a new brain folder (a different id each), so a test has
// more Antigravity CLI sessions than the default limit.
func agyBrain(t *testing.T, n int) string {
	t.Helper()
	src, err := os.ReadFile(repo("testdata", "logs", "agy", "brain", "7a9e0000-0000-4000-8000-00000000a001", ".system_generated", "logs", "transcript_full.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	brain := filepath.Join(t.TempDir(), "brain")
	for i := 0; i < n; i++ {
		d := filepath.Join(brain, fmt.Sprintf("7a9e0000-0000-4000-8000-%012d", 100+i), ".system_generated", "logs")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "transcript_full.jsonl"), src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return brain
}

// The default number of Antigravity CLI sessions in a check is 30: the limit of a --tool agy run, and a cap on the
// agy sessions in a run of several tools (whose limit stays 50); --max-sessions replaces both.
func TestAgyDefaultLimit(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 32))
	agyOptIn(t)
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "at most 30)") || !strings.Contains(errs, "Only the 30 most recent of the 32 sessions") ||
		!strings.Contains(errs, "the 30 most recent not checked yet will be checked") || !strings.Contains(errs, "They use your agy plan's usage") ||
		!strings.Contains(errs, "The 30 Antigravity CLI session(s) are judged by agy itself") || !strings.Contains(errs, "converted at API list prices") {
		t.Fatalf("--tool agy: rc %d %s", rc, errs)
	}
	_, errs, _ = run(t, "drift", "--tool", "agy", "--dry-run", "--max-sessions", "0")
	if strings.Contains(errs, "most recent of the") || !strings.Contains(errs, "the 32 most recent not checked yet") {
		t.Errorf("--max-sessions 0: %s", errs)
	}
	_, errs, rc = run(t, "drift", "--tool", "all", "--dry-run", "--lang", "ko")
	if rc != 0 || !strings.Contains(errs, "최대 50개") || !strings.Contains(errs, "Antigravity CLI 세션은 아직 점검하지 않은 32개 중 최근 30개만 점검합니다") ||
		!strings.Contains(errs, "이 기간 세션: Claude Code") || !strings.Contains(errs, "· Antigravity CLI 32개") {
		t.Fatalf("--tool all: rc %d %s", rc, errs)
	}
	_, errs, _ = run(t, "drift", "--tool", "all", "--dry-run", "--max-sessions", "40")
	if strings.Contains(errs, "Antigravity CLI sessions: only the") {
		t.Errorf("--max-sessions 40 still capped agy: %s", errs)
	}
}

// agyFake puts the test binary on PATH as a fake agy CLI (no LEEWAY_JUDGE_CMD), with a fresh home.
func agyFake(t *testing.T) string {
	t.Helper()
	exe, _ := os.Executable()
	bin := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(bin, 0o755)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	src, _ := os.ReadFile(exe)
	_ = os.WriteFile(filepath.Join(bin, "agy"+ext), src, 0o755)
	home := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_MODE", "agy-cli")
	t.Setenv("LEEWAY_FAKE_TEXT", `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`)
	drift.ResetPreflight()
	t.Cleanup(drift.ResetPreflight)
	return home
}

// A quota or credit message from agy stops the check at once, without a retry: nothing is recorded for that call,
// and the run says how to continue (the same handling as a Claude or Codex usage limit).
func TestAgyLimitStops(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 3))
	agyFake(t)
	agyOptIn(t)
	t.Setenv("LEEWAY_FAKE_AGY_VERSION", drift.AgyTested) // the version the lock-down was checked on: no warning
	if _, errs, _ := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", t.TempDir()); !strings.Contains(errs, "Expected judging model: Gemini 4 Neon Medium\n") ||
		strings.Contains(errs, "is not the version") {
		t.Errorf("plan with the agy CLI: %s", errs)
	}
	t.Setenv("LEEWAY_FAKE_AGY", "credit")
	cache := filepath.Join(t.TempDir(), "c")
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--concurrency", "1", "--cache", cache)
	if rc == 0 || !strings.Contains(out+errs, "usage-limit response; stopped immediately") || !strings.Contains(out+errs, "Run the same command again to continue") {
		t.Fatalf("rc %d\n%s\n%s", rc, out, errs)
	}
	if n := len(drift.LoadResults(cache)); n != 0 {
		t.Errorf("%d results recorded after a limit", n)
	}
	if n := len(drift.AgyJudgeIDs(cache)); n != 1 {
		t.Errorf("%d agy calls made; want 1 (no retry, no further call)", n)
	}
}

// The report counts Antigravity CLI sessions as a third tool when its logs are read: judged results (agy's own
// judge) are shown after Claude Code and Codex, the unjudged line names agy, and a report for agy alone says what it
// read.
func TestAgyReport(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	out, _, rc := run(t, "report", "--out", t.TempDir())
	if rc != 0 || !strings.Contains(out, "Antigravity CLI") || !strings.Contains(out, "agent-leeway drift --dry-run --since 30d") {
		t.Fatalf("report before judging: rc %d %s", rc, out)
	}
	if _, errs, rc := run(t, "drift", "--tool", "all", "--yes", "--no-grouping", "--model", "agy=agy"); rc != 0 {
		t.Fatalf("drift: rc %d %s", rc, errs)
	}
	dir := t.TempDir()
	out, errs, rc := run(t, "report", "--out", dir)
	if rc != 0 {
		t.Fatalf("report: rc %d %s", rc, errs)
	}
	flat := strings.Join(strings.Fields(out), " ") // the terminal summary wraps
	c, a := strings.Index(flat, "Claude Code · judged by"), strings.Index(flat, "Antigravity CLI · judged by Gemini 4 Neon Medium")
	if c < 0 || a < 0 || a < c || strings.Contains(out, "not validated") {
		t.Errorf("judge lines: %s", out)
	}
	md, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	b, _ := os.ReadFile(md[0])
	if !strings.Contains(string(b), "Claude Code, Codex and Antigravity CLI logs on this computer") ||
		!strings.Contains(string(b), "for Antigravity CLI sessions the judge chosen for them (agy itself") || !strings.Contains(string(b), "Each judge is calibrated differently") {
		t.Errorf("method notes:\n%s", b)
	}
	dir = t.TempDir()
	if out, errs, rc = run(t, "report", "--tool", "agy", "--out", dir, "--json"); rc != 0 || !strings.Contains(out, `"agy": {`) || strings.Contains(out, `"claude"`) {
		t.Fatalf("report --tool agy --json: rc %d %s %s", rc, out, errs)
	}
	md, _ = filepath.Glob(filepath.Join(dir, "*.md"))
	b, _ = os.ReadFile(md[0])
	if !strings.Contains(string(b), "Antigravity CLI logs on this computer") || !strings.Contains(string(b), "Antigravity CLI · judged by Gemini 4 Neon Medium") {
		t.Errorf("--tool agy report:\n%s", b)
	}
}

package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// Judging Antigravity CLI sessions: off by default (said, exit 0); --model agy=agy has agy judge them itself
// (Gemini 4 Neon Medium, at most 30 sessions, with Google's notice and its consent text); --model agy=claude sends them to the Claude judge with its own consent text. Records keep the session's
// tool (agy) and the judge's tier. With agy as the judge (a fake agy on PATH), its run is recorded and left out of
// the next log reading.
func TestAgyDriftRouting(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "1 Antigravity CLI session(s) were not checked") || strings.Contains(errs, "judged by agy itself") ||
		strings.Contains(errs, "In-depth check ·") {
		t.Fatalf("default: rc %d %s", rc, errs)
	}
	_, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--model", "agy=agy")
	if rc != 0 || !strings.Contains(errs, "judged by agy itself") || !strings.Contains(errs, "at most 30") ||
		!strings.Contains(errs, "Sessions in the window: Antigravity CLI 1") || strings.Contains(errs, "Anthropic") {
		t.Fatalf("default judge: rc %d %s", rc, errs)
	}
	_, errs, _ = run(t, "drift", "--tool", "agy", "--dry-run", "--max-sessions", "5", "--model", "agy=agy")
	if !strings.Contains(errs, "at most 5") {
		t.Errorf("--max-sessions not kept: %s", errs)
	}
	_, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--model", "agy=claude", "--lang", "ko")
	if rc != 0 || !strings.Contains(errs, "Anthropic에 보냅니다") || !strings.Contains(errs, "판정을 맡은 공식 CLI") {
		t.Fatalf("agy=claude: rc %d %s", rc, errs)
	}
	if strings.Contains(errs, "Claude Code 로그를") || strings.Contains(errs, "Codex 로그를") { // --tool agy reads only its own logs
		t.Errorf("--tool agy read other tools' logs: %s", errs)
	}
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--model", "agy=claude", "--no-grouping")
	if rc != 0 || strings.Contains(out, "code.claude.com") {
		t.Fatalf("agy=claude run: rc %d %s %s", rc, out, errs)
	}
	recs := drift.LoadResults(os.Getenv("LEEWAY_CACHE"))
	if len(recs) != 1 || recs[0].Get("tool").S != "agy" || !strings.HasPrefix(recs[0].Get("tier").S, "claude:") {
		t.Fatalf("records: %v", recs)
	}
	// agy as the judge, through a fake agy CLI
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
	own := filepath.Join(t.TempDir(), "own-cache") // --cache, not LEEWAY_CACHE, holds the judge folder and log
	_, errs, rc = run(t, "drift", "--tool", "agy", "--yes", "--model", "agy=agy:gemini-4-neon-high", "--no-grouping", "--cache", own)
	if rc != 0 || !strings.Contains(errs, "judged by agy itself") {
		t.Fatalf("agy=agy run: rc %d %s", rc, errs)
	}
	if _, err := os.Stat(filepath.Join(own, "drift", "agy-judge.jsonl")); err != nil {
		t.Errorf("judge log not under --cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(own, "judge-agy", ".agents", "hooks.json")); err != nil {
		t.Errorf("judge folder not under --cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")); err == nil {
		t.Error("judge log written to the default cache too")
	}
	for _, r := range drift.LoadResults(own) {
		if r.Get("model").S != "gemini-4-neon-high" {
			t.Errorf("model not recorded: %q", r.Get("model").S)
		}
	}
	ids := drift.AgyJudgeIDs(own)
	if len(ids) != 1 {
		t.Fatalf("judge ids %v", ids)
	}
	// the judge run, saved under the fake home, is not one of the user's sessions: skipped by its id, and without
	// the id log still dropped by its marker and folder
	brain := filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	since, _ := parseSince("400d", config.Now())
	o := logOpts{since: "400d", agyDir: brain, claudeDir: repo("testdata", "logs", "claude"), codexDir: t.TempDir(), cache: own}
	tb, err := loadTables(&o, since, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range tb.Threads {
		if th.Tool == "agy" {
			t.Errorf("judge run read as a session: %s", th.ThreadID)
		}
	}
	if err := os.Remove(filepath.Join(own, "drift", "agy-judge.jsonl")); err != nil {
		t.Fatal(err)
	}
	o.refresh = true
	tb, err = loadTables(&o, since, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	nAgy := 0
	for _, th := range tb.Threads {
		if th.Tool == "agy" {
			nAgy++
		}
	}
	if tb.AgyJudgeSkipped != 1 || nAgy != 0 {
		t.Errorf("without the id log: skipped %d, agy threads %d", tb.AgyJudgeSkipped, nAgy)
	}
}

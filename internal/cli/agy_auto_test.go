package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// agyHome puts n copies of the fixture conversation in the default Antigravity CLI folder of the test's home.
func agyHome(t *testing.T, n int) string {
	t.Helper()
	dst := filepath.Join(os.Getenv("HOME"), ".gemini", "antigravity-cli", "brain")
	src := agyBrain(t, n)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

func writeSettings(t *testing.T, body string) {
	t.Helper()
	d := os.Getenv("LEEWAY_CONFIG")
	_ = os.MkdirAll(d, 0o755)
	if err := os.WriteFile(filepath.Join(d, "settings.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// agyOptIn chooses agy as the judge of Antigravity CLI sessions in settings.json (judging them is off by default),
// for the tests of agy's own judging.
func agyOptIn(t *testing.T) {
	t.Helper()
	writeSettings(t, `{"judge": {"agy": "agy"}}`)
}

// The Antigravity CLI logs are read whenever their default folder exists, like the other tools' logs, and not at
// all without it; settings.json "agy": false turns that off, and LEEWAY_AGY_DIR and --tool agy still read them.
func TestAgyReadWhenFound(t *testing.T) {
	fixtureEnv(t)
	_, errs, rc := run(t, "leak")
	if rc != 0 || strings.Contains(errs, "Antigravity") {
		t.Fatalf("no agy folder: rc %d %s", rc, errs)
	}
	agyHome(t, 2)
	out, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, "Read Antigravity CLI logs: "+config.AgyStandardDir()) || !strings.Contains(out, "Antigravity CLI") {
		t.Fatalf("found: rc %d %s %s", rc, out, errs)
	}
	writeSettings(t, `{"agy": false}`)
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity") {
		t.Errorf("\"agy\": false still read it: %s", errs)
	}
	if _, errs, _ = run(t, "leak", "--tool", "agy"); !strings.Contains(errs, "Read Antigravity CLI logs") {
		t.Errorf("--tool agy with \"agy\": false: %s", errs)
	}
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity CLI logs") {
		t.Errorf("LEEWAY_AGY_DIR with \"agy\": false still read it: %s", errs)
	}
}

// With the folder found: a check asked for one tool (as the skill does) leaves the agy sessions out and says how
// many; a check with no --tool judges Claude Code and Codex and says the agy sessions are not checked (off by
// default); with agy chosen as their judge it takes all three tools, agy at most 30 of the 50, with agy's consent line.
func TestAgyFoundDriftScope(t *testing.T) {
	fixtureEnv(t)
	agyHome(t, 32)
	_, errs, rc := run(t, "drift", "--tool", "claude", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "32 Antigravity CLI session(s) in the window are not judged in this run") ||
		strings.Contains(errs, "judged by agy itself") || strings.Contains(errs, "Antigravity CLI trail-planner") {
		t.Fatalf("--tool claude: rc %d %s", rc, errs)
	}
	agyOptIn(t)
	_, errs, rc = run(t, "drift", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "at most 50)") || !strings.Contains(errs, "Antigravity CLI sessions: only the 30 most recent of the 32") ||
		!strings.Contains(errs, "The 30 Antigravity CLI session(s) are judged by agy itself") || !strings.Contains(errs, "use your agy plan's usage") ||
		!strings.Contains(errs, "Sessions in the window: Claude Code 7 · Codex 3 · Antigravity CLI 32") {
		t.Fatalf("no --tool: rc %d %s", rc, errs)
	}
	if !strings.Contains(errs, "The 10 checked with Claude Code and Codex: on a subscription") || !strings.Contains(errs, "The 30 checked by agy use your agy plan's usage") ||
		!strings.Contains(errs, "the agy part, $") {
		t.Errorf("mixed amounts: %s", errs)
	}
	_, errs, _ = run(t, "drift", "--dry-run", "--lang", "ko")
	if !strings.Contains(errs, "Claude Code와 Codex로 점검하는 10개는 구독이면 요금제 사용량을 쓰고, API 키면 정가로 약 $") ||
		!strings.Contains(errs, "agy가 점검하는 30개는 agy 요금제 사용량을 쓰며, API 정가로 환산하면 약 $") || !strings.Contains(errs, "agy 몫 $") {
		t.Errorf("mixed amounts, ko: %s", errs)
	}
}

// A judge run saved in the default folder is left out when that folder is read because it was found: by its id,
// and without the id log by its marker and judge folder.
func TestAgyFoundLeavesJudgeRunsOut(t *testing.T) {
	fixtureEnv(t)
	agyFake(t) // a new home: the fake agy saves its run under it
	agyOptIn(t)
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	if _, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc != 0 {
		t.Fatalf("judge run: rc %d %s", rc, errs)
	}
	t.Setenv("LEEWAY_AGY_DIR", "")
	brain := filepath.Join(os.Getenv("HOME"), ".gemini", "antigravity-cli", "brain")
	if _, err := os.Stat(brain); err != nil {
		t.Fatalf("the fake agy saved no run: %v", err)
	}
	since, _ := parseSince("400d", config.Now())
	o := logOpts{since: "400d", claudeDir: repo("testdata", "logs", "claude"), codexDir: t.TempDir(), cache: cache}
	if dirs := o.agy(); len(dirs) != 1 || dirs[0] != brain {
		t.Fatalf("found folder not read: %q", o.agy())
	}
	for _, refresh := range []bool{false, true} {
		if refresh {
			_ = os.Remove(filepath.Join(cache, "drift", "agy-judge.jsonl"))
		}
		o.refresh = refresh
		tb, err := loadTables(&o, since, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range tb.Threads {
			if th.Tool == "agy" {
				t.Errorf("refresh %v: judge run read as a session: %s", refresh, th.ThreadID)
			}
		}
		if refresh && tb.AgyJudgeSkipped != 1 {
			t.Errorf("without the id log: skipped %d", tb.AgyJudgeSkipped)
		}
	}
}

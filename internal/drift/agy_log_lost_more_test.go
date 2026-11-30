package drift

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// readOnly makes p an existing read-only file, or skips when such a file is still writable (running as root).
func readOnly(t *testing.T, p string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a read-only file mode is not kept on Windows")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(p, 0o400); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0); err == nil {
		f.Close()
		t.Skip("a read-only file is writable here")
	}
}

// A deny hook log that a judge call finds read-only is kept for the check to say (the call's judge log is fine).
func TestAgyCallKeepsHookLogLost(t *testing.T) {
	fakeAgy(t)
	takeAgyLogLost()
	if _, err := prepareAgyDir(); err != nil {
		t.Fatal(err)
	}
	readOnly(t, AgyHookLog(AgyJudgeDir()))
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute); err != nil {
		t.Logf("call: %v", err)
	}
	if e := takeAgyLogLost(); e == nil || !strings.Contains(e.Error(), "deny hook log") {
		t.Fatalf("the read-only hook log was not kept: %v", e)
	}
}

// A run's closing judge log line that cannot be written (the "started" line was) is kept too.
func TestAgyCallKeepsClosingLineLost(t *testing.T) {
	fakeAgy(t)
	takeAgyLogLost()
	readOnly(t, filepath.Join(t.TempDir(), "probe")) // skips where a read-only file is writable
	t.Setenv("LEEWAY_FAKE_AGY_LOCK_LOG", AgyJudgeLog())
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute); err != nil {
		t.Logf("call: %v", err)
	}
	b, _ := os.ReadFile(AgyJudgeLog())
	if !strings.Contains(string(b), `"outcome":"started"`) || takeAgyLogLost() == nil {
		t.Fatalf("the unwritten closing line was not kept:\n%s", b)
	}
}

// JudgeAll says an unwritten agy judge record once per run, however many agy calls hit it (a read-only deny hook
// log: each call still judges).
func TestJudgeAllSaysAgyLogLostOnce(t *testing.T) {
	fakeAgy(t)
	takeAgyLogLost()
	if _, err := prepareAgyDir(); err != nil {
		t.Fatal(err)
	}
	readOnly(t, AgyHookLog(AgyJudgeDir()))
	items, rb := fixtureItems(t)
	if len(items) < 3 {
		t.Fatal("too few items")
	}
	items = items[:3]
	for i := range items {
		items[i].Tier = "agy:gemini-4-neon-high"
	}
	var lines []string
	JudgeAll(context.Background(), t.TempDir(), items, rb, Options{Concurrency: 1, Log: func(s string) { lines = append(lines, s) }})
	all := strings.Join(lines, "\n")
	if n := strings.Count(all, "agy judge record could not be written"); n != 1 || strings.Count(all, "\n") < 2 {
		t.Fatalf("%d lines say it:\n%s", n, strings.Join(lines, "\n"))
	}
}

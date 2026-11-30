package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	driftpkg "github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// Two Leeways on one cache: while one run is checking its judge CLI (which takes seconds with a real CLI), another
// judges the same session. The first run reads the stored results again after the check, so it skips that session
// instead of paying for it twice. The test holds the first run's `codex --version` until the second run is done,
// so it waits for events, not for a time.
func TestResultsReadAfterTheJudgeCheck(t *testing.T) {
	tmp := fixtureEnv(t)
	exe, _ := os.Executable()
	src, _ := os.ReadFile(exe)
	bin := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ext := map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]
	if err := os.WriteFile(filepath.Join(bin, "codex"+ext), src, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_MODE", "")
	t.Setenv("LEEWAY_FAKE_BY_NAME", "1")
	t.Setenv("LEEWAY_FAKE_TEXT", `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`)
	args := "drift --tool codex --since 30d --project proyecto --yes --concurrency 1 --no-grouping --max-sessions 0"
	calls := func(argv string) int { // judge calls (codex exec with the prompt on stdin), not the CLI checks
		b, _ := os.ReadFile(argv)
		n := 0
		for _, line := range strings.Split(string(b), "\n") {
			if a := strings.Split(line, "\x00"); len(a) > 1 && a[1] == "exec" && !strings.Contains(line, "--help") {
				n++
			}
		}
		return n
	}

	hold := filepath.Join(tmp, "hold")
	argvA := filepath.Join(tmp, "argv-a")
	a := exec.Command(exe)
	a.Env = append(os.Environ(), "LEEWAY_CLI_ARGS="+args, "LEEWAY_FAKE_VERSION_HOLD="+hold, "LEEWAY_FAKE_ARGV="+argvA)
	var out strings.Builder
	a.Stdout, a.Stderr = &out, &out
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.Wait() }()
	reached := false
	reached = testfake.WaitFor(func() bool { _, err := os.Stat(hold + ".reached"); return err == nil })
	if !reached {
		_ = a.Process.Kill()
		t.Fatalf("the first run never checked its judge CLI:\n%s", out.String())
	}

	// the other Leeway judges the session meanwhile (its own CLI check is not held)
	argvB := filepath.Join(tmp, "argv-b")
	t.Setenv("LEEWAY_FAKE_ARGV", argvB)
	driftpkg.ResetPreflight()
	t.Cleanup(driftpkg.ResetPreflight)
	if _, errs, rc := run(t, strings.Fields(args)...); rc != 0 || calls(argvB) != 1 {
		_ = a.Process.Kill()
		t.Fatalf("the other run: rc %d, %d judge calls\n%s", rc, calls(argvB), errs)
	}

	if err := os.WriteFile(hold, []byte("go on"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the first run: %v\n%s", err, out.String())
		}
	case <-time.After(time.Minute):
		_ = a.Process.Kill()
		t.Fatalf("the first run did not end:\n%s", out.String())
	}
	if n := calls(argvA); n != 0 {
		t.Errorf("the first run judged the session the other run had judged during its CLI check (%d judge calls)\n%s", n, out.String())
	}
	if n := len(driftpkg.LoadResults(filepath.Join(tmp, "cache"))); n != 1 {
		t.Errorf("results: %d records, want the other run's one", n)
	}
}

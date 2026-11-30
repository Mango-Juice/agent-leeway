package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// LEEWAY_JUDGE_CMD of only spaces counts as unset: the run looks for the judge CLIs as usual (none here, so it
// says so and exits 1) instead of panicking in a judge call. The CLI runs as a child process so a panic would
// end only that.
func TestBlankJudgeCmdIsUnset(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("PATH", "")
	exe, _ := os.Executable()
	c := exec.Command(exe)
	c.Env = append(os.Environ(), "LEEWAY_CLI_ARGS=drift --since 30d --yes --max-sessions 1 --concurrency 1", "LEEWAY_JUDGE_CMD=   ", "LEEWAY_FAKE_MODE=")
	out, err := c.CombinedOutput()
	code := 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	}
	if strings.Contains(string(out), "panic") || code != 1 || !strings.Contains(string(out), "No judge CLI is available") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

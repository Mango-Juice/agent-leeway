package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

const (
	fixConv   = "7a9e0000-0000-4000-8000-00000000a001"
	orcaHome1 = "0123456789abcdef0123456789abcde1"
	orcaHome2 = "0123456789abcdef0123456789abcde2"
)

func agyFixture() string { return repo("testdata", "logs", "agy", "brain") }

// agyEnv is fixtureEnv with the Antigravity CLI fixture read too.
func agyEnv(t *testing.T) string {
	t.Helper()
	tmp := fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyFixture())
	return tmp
}

// agyConv is a made-up conversation id.
func agyConv(n int) string { return fmt.Sprintf("7a9e0000-0000-4000-8000-%012d", n) }

// agyTranscript is where agy keeps a conversation's transcript.
func agyTranscript(brain, conv string) string {
	return filepath.Join(brain, conv, ".system_generated", "logs", "transcript_full.jsonl")
}

// copyFixture saves the fixture conversation under another id, last changed at the time given.
func copyFixture(t *testing.T, brain, conv string, at ...time.Time) string {
	t.Helper()
	p := agyTranscript(brain, conv)
	writeFile(t, p, readFile(t, agyTranscript(agyFixture(), fixConv)), at...)
	return p
}

// agyBrain is a new brain folder with n copies of the fixture conversation, so a test has more Antigravity CLI sessions
// than the default limit.
func agyBrain(t *testing.T, n int) string {
	t.Helper()
	brain := filepath.Join(t.TempDir(), "brain")
	for i := range n {
		copyFixture(t, brain, agyConv(100+i))
	}
	return brain
}

// agyHome puts n copies of the fixture conversation in the default Antigravity CLI folder of the test's home.
func agyHome(t *testing.T, n int) string {
	t.Helper()
	for i := range n {
		copyFixture(t, config.AgyStandardDir(), agyConv(100+i))
	}
	return config.AgyStandardDir()
}

// orcaBrain is the conversation folder of one of the test home's Orca agy homes.
func orcaBrain(name string) string {
	return strings.Replace(config.AgyOrcaPattern(), "*", name, 1)
}

func writeSettings(t *testing.T, body string) {
	t.Helper()
	writeFile(t, filepath.Join(os.Getenv("LEEWAY_CONFIG"), "settings.json"), body)
}

// agyOptIn chooses agy as the judge of Antigravity CLI sessions in settings.json (judging them is off by default).
func agyOptIn(t *testing.T) {
	t.Helper()
	writeSettings(t, `{"judge": {"agy": "agy"}}`)
}

// fakeCLIs puts copies of the test binary with these names on PATH, each the fake of the CLI it is named after, and no
// other judge CLI. Every judge call answers "as intended".
func fakeCLIs(t *testing.T, names ...string) {
	t.Helper()
	exe, _ := os.Executable()
	src, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range names {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(bin, name), src, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"PATH": bin + string(os.PathListSeparator) + "/usr/bin:/bin", "LEEWAY_JUDGE_CMD": "", "LEEWAY_FAKE_MODE": "", "LEEWAY_FAKE_BY_NAME": "1",
		"LEEWAY_FAKE_TEXT": `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`} {
		t.Setenv(k, v)
	}
	drift.ResetPreflight()
	t.Cleanup(drift.ResetPreflight)
}

// judgeCalls are the calls that asked this fake CLI for a judgment (not --version or --help), as recorded in the file
// LEEWAY_FAKE_ARGV names.
func judgeCalls(argvFile, cli string) (n int) {
	b, _ := os.ReadFile(argvFile)
	for line := range strings.Lines(string(b)) {
		args := strings.Split(line, "\x00")
		judges := map[string]bool{"agy": strings.Contains(line, "--output-format"), "codex": len(args) > 1 && args[1] == "exec" && !strings.Contains(line, "--help")}
		if strings.HasPrefix(filepath.Base(args[0]), cli) && judges[cli] {
			n++
		}
	}
	return n
}

// agyThreads are the Antigravity CLI conversations read, by id.
func agyThreads(tb *pipeline.Tables) (ids []string) {
	for _, x := range tb.Threads {
		if x.Tool == "agy" {
			ids = append(ids, x.ThreadID)
		}
	}
	return ids
}

// harsh says whether a screen text uses the words the agy lines leave to the docs (breach, suspension, warning).
func harsh(s string) bool {
	for _, w := range []string{"위반", "정지", "주의", "violat", "breach", "suspen", "Warning: Google", "Note: Google"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

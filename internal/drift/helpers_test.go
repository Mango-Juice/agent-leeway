package drift

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// The test binary doubles as the fake judge (LEEWAY_FAKE_MODE set), see internal/testfake.
func TestMain(m *testing.M) {
	AgyTranscriptPoll = 10 * time.Millisecond // the fake agy saves its transcript before it ends
	testfake.QuickExit()
	if mode := os.Getenv("LEEWAY_FAKE_MODE"); mode != "" {
		os.Exit(testfake.Main(mode))
	}
	// a cache folder of their own for all tests: judge calls make their working folders there, never in ~/.cache
	cache, err := os.MkdirTemp("", "leeway-test-cache-")
	if err != nil {
		panic(err)
	}
	os.Setenv("LEEWAY_CACHE", cache)
	rc := m.Run()
	os.RemoveAll(cache)
	os.Exit(rc)
}

func useFake(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(exe, " \t") {
		t.Skip("test binary path contains spaces")
	}
	judge, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "judge"))
	t.Setenv("LEEWAY_JUDGE_CMD", exe)
	t.Setenv("LEEWAY_FAKE_MODE", mode)
	t.Setenv("FIXTURE_JUDGE_DIR", judge)
}

func fixtureItems(t *testing.T) ([]Item, *Rubric) {
	tb := fixtureTables(t)
	rb := loadRubric(t, validatedRubricPath())
	return Prepare(NewRenderer(tb), sessionsFrom(tb, fxSince), rb, map[string]string{"claude": "claude:opus", "codex": "codex:gpt-6.2-astra"}, false, fxNow), rb
}

var (
	fxNow   = time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	fxSince = fxNow.Add(-30 * 24 * time.Hour)
)

func fixtureTables(t *testing.T) *pipeline.Tables {
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	srcs := logs.Discover(logs.Discovery{CodexDirs: []string{filepath.Join(root, "codex")}, ClaudeDir: filepath.Join(root, "claude")})
	files, _ := logs.Load(srcs, 4, nil)
	return tablesOf(files...)
}

// loadRubric is the rubric in a file, the bundled one for "".
func loadRubric(t *testing.T, path string) *Rubric {
	t.Helper()
	rb, err := LoadRubric(path)
	if err != nil {
		t.Fatal(err)
	}
	return rb
}

// sessionsFrom are the sessions a check of the window from then to fxNow takes, those started by programs included.
func sessionsFrom(tb *pipeline.Tables, from time.Time) []Selected {
	return Select(tb, from, fxNow, nil, "", true, 0)
}

// countedFrom is the one stored result as a report counts it whose window starts then.
func countedFrom(tb *pipeline.Tables, from time.Time, stored py.Value) py.Value {
	got, _ := NewCopies(tb).Results([]py.Value{stored}, sessionsFrom(tb, from))
	return got[0]
}

// atNine is a minute after nine on the day of convo's and claudeTables' sessions.
func atNine(minute int) time.Time { return time.Date(2026, 1, 15, 9, minute, 0, 0, time.UTC) }

// storeResults adds records to a cache's stored results.
func storeResults(t *testing.T, cache string, recs ...py.Value) {
	t.Helper()
	for _, r := range recs {
		if err := errors.Join(os.MkdirAll(filepath.Dir(ResultsPath(cache)), 0o700), appendJSONL(ResultsPath(cache), r)); err != nil {
			t.Fatal(err)
		}
	}
}

// validatedRubricPath is the rubric file exactly as validated (v2.1-b636272b). Tests with stored outputs, which carry the
// version id, load it instead of the bundled copy, so an edit of the rules does not change them.
func validatedRubricPath() string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "rubric-v2.1-b636272b.md"))
	return p
}

// fakeCLI puts copies of the test binary, named as the judge CLIs (claude and codex when none is given), first on PATH.
// It returns the file in which each one records its command line.
func fakeCLI(t *testing.T, mode string, names ...string) (argv string) {
	t.Helper()
	if names == nil {
		names = []string{"claude", "codex"}
	}
	exe, _ := os.Executable()
	src, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	bin := filepath.Join(t.TempDir(), "bin with space")
	_ = os.MkdirAll(bin, 0o755)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(bin, n+ext), src, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_MODE", mode)
	t.Setenv("LEEWAY_CACHE", filepath.Join(t.TempDir(), "cache"))
	argv = filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	ResetPreflight()
	t.Cleanup(ResetPreflight)
	return argv
}

// readText is a file's text, "" when it cannot be read.
func readText(p string) string { b, _ := os.ReadFile(p); return string(b) }

func writeText(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// tablesOf are the tables of these sessions.
func tablesOf(files ...*logs.File) *pipeline.Tables {
	tb := pipeline.FromFiles(files)
	tb.Build()
	return tb
}

// jsonValue reads a value a test writes as JSON.
func jsonValue(t *testing.T, s string) py.Value {
	t.Helper()
	v, err := py.Loads(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

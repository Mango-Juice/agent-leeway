package leak

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// The fixtures are read at this clock, in this zone and for this window.
var (
	fxNow   = time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	fxSince = fxNow.Add(-30 * 24 * time.Hour)
)

func fxLoc(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func testdata(path ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata"}, path...)...)
}

func fixtureTables() *pipeline.Tables {
	srcs := logs.Discover(logs.Discovery{CodexDirs: []string{testdata("logs", "codex")}, ClaudeDir: testdata("logs", "claude")})
	files, _ := logs.Load(srcs, 4, nil)
	tb := pipeline.FromFiles(files)
	tb.Build()
	return tb
}

// reports are those of the window (all, a person's, automatic) and of the window before it.
type reports struct{ R, H, A, P, PH, PA *Report }

func fixtureReports(t *testing.T, tb *pipeline.Tables, tool string) reports {
	t.Helper()
	E, loc := LoadEvents(tb, tool), fxLoc(t)
	now := func(origin string) *Report { return Compute(E, fxSince, fxNow.Add(time.Minute), tool, origin, loc) }
	before := func(origin string) *Report {
		return Compute(E, fxSince.Add(-fxNow.Sub(fxSince)), fxSince, tool, origin, loc)
	}
	return reports{now(""), now("human"), now("auto"), before(""), before("human"), before("auto")}
}

func (x reports) text(t *testing.T) string {
	return Render(x.R, 5, x.P, x.H, x.A, x.PH, x.PA, fxNow, fxLoc(t)) + "\n"
}

func (x reports) json() py.Value { return JSON(x.R, x.H, x.A, x.P, x.PH, x.PA) }

// The leak check of the fixtures is the stored one, byte for byte: the text with and without a previous window and of one
// tool, the JSON document, and the comparison of its two windows, also with a document that was saved and read again.
func TestLeakGolden(t *testing.T) {
	// the price table's age is part of the output: measure it on the table's own date, not on the wall clock
	t.Setenv("LEEWAY_NOW", config.Prices().Read+"T12:00:00Z")
	tb := fixtureTables()
	x := fixtureReports(t, tb, "")
	doc, before := x.json(), reports{R: x.P, H: x.PH, A: x.PA}.json()
	text := py.DumpsOpt(doc, py.DumpOpts{Indent: 1}) + "\n"
	saved, err := py.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{
		"leak.txt":        x.text(t),
		"leak.json":       text,
		"leak_noprev.txt": reports{R: x.R, H: x.H, A: x.A}.text(t),
		"leak_claude.txt": reports{R: fixtureReports(t, tb, "claude").R}.text(t),
		"leak_codex.txt":  reports{R: fixtureReports(t, tb, "codex").R}.text(t),
		"compare.txt":     Compare(before, doc) + "\n",
	} {
		sameText(t, name, testfake.Golden(t, name, got), got)
	}
	if Compare(before, saved) != Compare(before, doc) {
		t.Error("the comparison changes when a document is saved and read again")
	}
}

// sameText reports the first line that differs.
func sameText(t *testing.T, name, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < min(len(w), len(g))-1 && w[i] == g[i] {
		i++
	}
	t.Errorf("%s line %d (of %d, here %d):\n  stored: %q\n  here:   %q", name, i+1, len(w), len(g), w[i], g[i])
}

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

const day = 24 * time.Hour

// A window the Claude Code logs do not fully cover is never saved as a snapshot (it would later be a confident but
// half-empty baseline); a covered one is. One under a day is not compared.
func TestCompareSnapshotOnlyForCoveredWindows(t *testing.T) {
	tmp := cmpEnv(t, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 40, 42, 44) // the oldest left is 44 days old
	saved := func(tool string) int {
		f, _ := filepath.Glob(filepath.Join(tmp, "cache", "compare", tool+"-*.json"))
		return len(f)
	}
	if c := runCompare(t, &driftOpts{}, 12*time.Hour); c != nil {
		t.Errorf("12-hour window compared: %+v", c)
	}
	if c := runCompare(t, &driftOpts{}, 60*day); c == nil || saved("claude") != 0 {
		t.Errorf("60-day window with logs from 44 days back: %v, %d saved", c, saved("claude"))
	}
	if runCompare(t, &driftOpts{}, 30*day); saved("claude") != 1 || saved("codex") != 0 { // Codex had no spend, nothing to save
		t.Errorf("covered 30-day window: %d saved, %d of Codex", saved("claude"), saved("codex"))
	}
}

// Logs that start inside the previous window cover it only when Claude Code's retention setting reaches back past it
// and was not changed since before it began.
func TestCompareCoverageRule(t *testing.T) {
	tmp := cmpEnv(t, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 40, 42, 44)
	want := func(name, why string) {
		t.Helper()
		if c := runCompare(t, &driftOpts{}, 30*day); c.Cost != nil || c.CostWhy != why {
			t.Errorf("%s: %+v, want %s", name, c, why)
		}
	}
	want("default 30 days, logs from 44 days back, no earlier report", "cmp_first")
	claudeSettings(t, tmp, `{"cleanupPeriodDays": 90}`, cmpNow.AddDate(0, 0, -1))
	want("retention raised yesterday", "cmp_why_cost_gone")
	claudeSettings(t, tmp, `{"cleanupPeriodDays": 90}`, cmpNow.AddDate(0, 0, -100))
	want("the logs cover the previous window, which has 3 sessions", "cmp_why_cost_few")
}

// The folder hash: other folders or a fixed clock give other names.
func TestCompareSnapshotSources(t *testing.T) {
	at := func(now, claudeDir string) map[string]string {
		t.Setenv("LEEWAY_NOW", now)
		return snapSources(&logOpts{claudeDir: claudeDir, codexDir: "/x/codex"})
	}
	a, b := at("", "/x/claude"), at("", "/y/claude")
	if a["claude"] == b["claude"] || a["codex"] != b["codex"] {
		t.Errorf("per-tool folder hash: %v %v", a, b)
	}
	// without a fixed clock the name is the one 0.1.5 and 0.1.6 used, so their saved numbers still count
	abs, _ := filepath.Abs("/x/claude")
	sum := sha256.Sum256([]byte(abs + "\x00now="))
	if a["claude"] != hex.EncodeToString(sum[:])[:10] {
		t.Error("the name changed for real runs")
	}
	made := at("2026-01-20T00:00:00Z", "/x/claude")
	if made["claude"] == a["claude"] {
		t.Error("a fixed clock must not share records with real runs")
	}
	if later := at("2026-03-01T00:00:00Z", "/x/claude"); later["claude"] != made["claude"] {
		t.Error("runs at different made-up times share records (the example site and simulations need that)")
	}
}

// ClaudeCleanupDays: missing file, malformed, missing key, 0, negative, a value.
func TestClaudeCleanupDays(t *testing.T) {
	tmp := emptyHome(t)
	if d, ch := config.ClaudeCleanupDays(); d != 30 || !ch.IsZero() {
		t.Errorf("no file: %d %v", d, ch)
	}
	for body, want := range map[string]int{`{`: 30, `{}`: 30, `{"cleanupPeriodDays": "x"}`: 30, `{"cleanupPeriodDays": 0}`: 0, `{"cleanupPeriodDays": -5}`: 30, `{"cleanupPeriodDays": 90}`: 90} {
		claudeSettings(t, tmp, body, cmpNow)
		if d, ch := config.ClaudeCleanupDays(); d != want || ch.IsZero() {
			t.Errorf("%s: %d (want %d), changed %v", body, d, want, ch)
		}
	}
}

// Per-tool sums from the events already loaded equal those from reading the tables per tool.
func TestEventsForToolMatchesLoadEvents(t *testing.T) {
	fixtureEnv(t)
	o := &logOpts{}
	now := config.Now()
	since := now.AddDate(0, 0, -60)
	x, tb, err := leakReports(o, since, now, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"claude", "codex"} {
		a := leak.Compute(x.E.ForTool(tool), since, now, tool, "", time.Local)
		b := leak.Compute(leak.LoadEvents(tb, tool), since, now, tool, "", time.Local)
		if a.TotalUSD != b.TotalUSD || a.LeakUSD != b.LeakUSD || len(a.Sessions) != len(b.Sessions) || len(a.Habits) != len(b.Habits) || a.Info.PartialMiss != b.Info.PartialMiss || a.TotalUSD == 0 {
			t.Errorf("%s: %v/%v vs %v/%v", tool, a.TotalUSD, a.LeakUSD, b.TotalUSD, b.LeakUSD)
		}
	}
}

// `leak` compares with the previous window under the report's rule: not when Claude Code deleted part of it.
func TestLeakPreviousWindowNeedsCoverage(t *testing.T) {
	tmp := cmpEnv(t, 1, 3, 5, 7, 9, 40, 42, 44) // the oldest transcript left is 44 days old
	out, _, rc := run(t, "leak", "--json")
	if rc != 0 || strings.Contains(out, `"previous"`) {
		t.Errorf("logs from 44 days back, default retention: no previous window (rc %d)", rc)
	}
	if out, _, _ := run(t, "leak"); !strings.Contains(out, "Claude Code deleted its older logs, so there is no comparison with the previous window.") {
		t.Error("text output: the reason, in the report's words")
	}
	// some Codex logs (the fixtures; their dates do not matter here)
	if err := os.CopyFS(filepath.Join(tmp, "codex"), os.DirFS(repo("testdata", "logs", "codex"))); err != nil {
		t.Fatal(err)
	}
	if out, errs, _ := run(t, "leak", "--tool", "codex", "--json"); !strings.Contains(out, `"previous"`) {
		t.Log(errs)
		t.Error("--tool codex keeps its comparison: only Claude Code's logs are missing")
	}
	if out, _, _ := run(t, "leak", "--tool", "codex"); strings.Contains(out, "Claude Code deleted") {
		t.Error("--tool codex: no reason line")
	}
	claudeSettings(t, tmp, `{"cleanupPeriodDays": 90}`, cmpNow.AddDate(0, 0, -100))
	if out, _, _ := run(t, "leak", "--json"); !strings.Contains(out, `"previous"`) {
		t.Error("covered by the retention setting: the previous window is compared")
	}
}

// agyLogs is the Antigravity CLI part of a baseline: these numbers from its logs, which "cover" any window or none.
func agyLogs(a report.Agg, cover bool) func(since, until time.Time) (report.Agg, bool) {
	return func(time.Time, time.Time) (report.Agg, bool) { return a, cover }
}

var costSources = map[string]string{"claude": "aaaa", "codex": "bbbb"}

// The cost baseline when the logs are gone: the most recent earlier report of the same length, at most 60 days old,
// whose window ends before this one starts, and only like for like.
func TestCostRecordPick(t *testing.T) {
	now := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	since, d0 := now.AddDate(0, 0, -30), now.AddDate(0, 0, -45)
	month := func(end time.Time) snapshot {
		return snapshot{Start: end.AddDate(0, 0, -30).Format(time.RFC3339), Hours: 720, TotalUSD: 80, LeakUSD: 16, MaxLeak: 2, Sessions: 15, Habits: map[string]float64{}}
	}
	save := func(cache string, end time.Time, days int, aggs map[string]report.Agg) {
		if err := saveSnapshots(cache, costSources, end.AddDate(0, 0, -days), end, days*24, aggs); err != nil {
			t.Fatal(err)
		}
	}
	both := map[string]report.Agg{"claude": aggOf(80, 16, 15), "codex": aggOf(20, 4, 5)}
	file := func(cache string, s snapshot, nameSet int) {
		writeFile(t, filepath.Join(snapDir(cache), snapName("claude", "aaaa", s.start(), s.Hours, nameSet)), quoted(s))
	}
	for name, c := range map[string]struct {
		saved func(cache string)
		why   string // "": the report of d0 is the baseline
	}{
		"no report saved yet": {func(string) {}, "cmp_first"},
		"45 days old":         {func(cache string) { save(cache, d0, 30, both) }, ""},
		"next to a newer one of 0.1.7": {func(cache string) {
			save(cache, d0, 30, both)
			s := month(now.AddDate(0, 0, -35))
			s.End = now.AddDate(0, 0, -35).Format(time.RFC3339)
			file(cache, s, 1)
		}, ""},
		"next to a later one that overlaps": {func(cache string) {
			save(cache, d0, 30, both)
			save(cache, now.AddDate(0, 0, -10), 30, map[string]report.Agg{"claude": aggOf(50, 1, 12)})
		}, ""},
		"61 days old":                           {func(cache string) { save(cache, now.AddDate(0, 0, -61), 30, both) }, "cmp_why_cost_old"},
		"another window length":                 {func(cache string) { save(cache, d0, 14, both) }, "cmp_why_cost_gone"},
		"of 0.1.6, which counted fewer causes":  {func(cache string) { file(cache, month(d0), 1) }, "cmp_why_cost_causes"},
		"without an end, which is start+length": {func(cache string) { s := month(d0); s.Causes = leak.CauseSet; file(cache, s, leak.CauseSet) }, ""},
		"a cause set that is not its name's":    {func(cache string) { s := month(d0); s.Causes = leak.CauseSet; file(cache, s, 1) }, "cmp_first"},
		"more leaked than spent": {func(cache string) {
			s := month(d0)
			s.Causes, s.LeakUSD = leak.CauseSet, 90
			file(cache, s, leak.CauseSet)
		}, "cmp_first"},
	} {
		cache := t.TempDir()
		c.saved(cache)
		cmp := &comparison{cache: cache, src: costSources, since: since, now: now, hours: 720, agyCost: agyLogs(report.Agg{}, true)}
		got, why := cmp.costFromReport(aggOf(100, 8, 20), true, map[string]any{})
		if why != c.why || (got != nil) != (c.why == "") {
			t.Errorf("%s: %+v %q, want %q", name, got, why, c.why)
		} else if got != nil && (got.Base != report.BaseReport || !got.BaseAt.Equal(d0) || got.Prev != 0.2) {
			t.Errorf("%s: %+v, want the report of %v", name, got, d0)
		}
	}
	// a 0.1.7 binary reads only "...h.json": this version's records are named so that it never picks them up
	if n := snapName("claude", "aaaa", d0, 720, leak.CauseSet); !strings.HasSuffix(n, "h.c2.json") {
		t.Errorf("new record name %q is readable by 0.1.7", n)
	}
}

// A report saved before Antigravity CLI was read (Claude Code and Codex records only) is still a baseline once agy
// is read: agy's part comes from its logs for the record's own window, never another one, and only when its logs
// reach back over that window; otherwise there is no cost comparison (the two sides would cover other tools).
func TestCostRecordWithAgy(t *testing.T) {
	now := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -30)
	none, gone := agyLogs(report.Agg{}, true), agyLogs(report.Agg{}, false)
	comparing := func(cache string, agy func(from, to time.Time) (report.Agg, bool)) *comparison {
		return &comparison{cache: cache, src: costSources, since: since, now: now, hours: 720, agyCost: agy}
	}
	for _, age := range []int{0, 29} { // a record ending where this window starts, and one nearly 60 days old
		cache := t.TempDir()
		end := since.AddDate(0, 0, -age)
		start := end.AddDate(0, 0, -30)
		if err := saveSnapshots(cache, costSources, start, end, 720, map[string]report.Agg{"claude": aggOf(80, 16, 15), "codex": aggOf(20, 4, 5)}); err != nil {
			t.Fatal(err)
		}
		agy := func(s, u time.Time) (report.Agg, bool) {
			if !s.Equal(start) || !u.Equal(end) {
				t.Errorf("age %d: agy asked for %v to %v, want the record's window %v to %v", age, s, u, start, end)
			}
			return aggOf(50, 5, 10), true
		}
		if c, why := comparing(cache, agy).costFromReport(aggOf(160, 12, 40), false, nil); c == nil || why != "" || c.NPrv != 30 || c.Prev != 25.0/150 || c.NNow != 40 {
			t.Errorf("age %d: records plus agy: %+v %q", age, c, why)
		}
		if c, why := comparing(cache, gone).costFromReport(aggOf(160, 12, 40), false, nil); c != nil || why != "cmp_why_cost_agy" {
			t.Errorf("age %d: agy logs short of the record's window: %+v %q", age, c, why)
		}
		if c, _ := comparing(cache, none).costFromReport(aggOf(100, 8, 20), false, nil); c == nil || c.Prev != 0.2 || c.NPrv != 20 {
			t.Errorf("age %d: no agy: %+v", age, c)
		}
	}
	// the previous window from the logs: compared only when the agy logs reach back over it too
	if c, why := comparing(t.TempDir(), gone).costFromLogs(aggOf(160, 12, 40), aggOf(150, 25, 30)); c != nil || why != "cmp_why_cost_agy" {
		t.Errorf("previous window, agy short: %+v %q", c, why)
	}
	if c, _ := comparing(t.TempDir(), none).costFromLogs(aggOf(160, 12, 40), aggOf(150, 25, 30)); c == nil || c.Base != report.BasePrior {
		t.Errorf("previous window, agy covered: %+v", c)
	}
}

// agyCovers: no agy logs, or the oldest at most a day after the window's start.
func TestAgyCovers(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for oldest, want := range map[int64]bool{0: true, start.UnixNano(): true, start.Add(23 * time.Hour).UnixNano(): true, start.Add(49 * time.Hour).UnixNano(): false} {
		if got := agyCovers(&pipeline.Tables{OldestAgy: oldest}, start); got != want {
			t.Errorf("oldest %d: %v", oldest, got)
		}
	}
}

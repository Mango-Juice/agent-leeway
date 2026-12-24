package cli

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// The report is the same whatever order the judged records were written in: judge calls running at once append
// them in the order they end. The same results.jsonl lines, shuffled, give the same terminal summary, Markdown,
// HTML and --json, in English and Korean.
func TestReportSameForAnyRecordOrder(t *testing.T) {
	tmp := fixtureEnv(t)
	if _, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--concurrency", "1"); rc != 0 {
		t.Fatalf("drift: rc %d %s", rc, errs)
	}
	judged := os.Getenv("LEEWAY_CACHE") // the cache right after judging: every round starts from a copy of it
	b, err := os.ReadFile(drift.ResultsPath(judged))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 5 {
		t.Fatalf("only %d records", len(lines))
	}
	outputs := func(i int, records []string) string {
		cache := filepath.Join(tmp, "order", "cache", strings.Repeat("x", i+1))
		copyTree(t, judged, cache)
		if err := os.WriteFile(drift.ResultsPath(cache), []byte(strings.Join(records, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("LEEWAY_CACHE", cache)
		var all []string
		for _, lang := range []string{"en", "ko"} {
			dir := filepath.Join(tmp, "order", lang, strings.Repeat("x", i+1))
			out, errs, rc := run(t, "report", "--include-auto", "--lang", lang, "--out", dir)
			if rc != 0 {
				t.Fatalf("report: rc %d %s", rc, errs)
			}
			md, _ := filepath.Glob(filepath.Join(dir, "*.md"))
			if len(md) != 1 {
				t.Fatalf("report files %v", md)
			}
			m, _ := os.ReadFile(md[0])
			h, _ := os.ReadFile(strings.TrimSuffix(md[0], ".md") + ".html")
			js, errs, rc := run(t, "report", "--include-auto", "--lang", lang, "--json", "--out", dir)
			if rc != 0 {
				t.Fatalf("report --json: rc %d %s", rc, errs)
			}
			all = append(all, scrubPaths(out, dir, "<dir>", cache, "<cache>"), scrubPaths(string(m), dir, "<dir>", cache, "<cache>"),
				scrubPaths(string(h), dir, "<dir>", cache, "<cache>"), scrubPaths(js, dir, "<dir>", cache, "<cache>"))
		}
		return strings.Join(all, "\x00")
	}
	want := outputs(0, lines)
	rng := rand.New(rand.NewSource(1))
	for i := 1; i <= 6; i++ {
		shuffled := append([]string(nil), lines...)
		if i == 1 { // reversed, then random orders
			for a, z := 0, len(shuffled)-1; a < z; a, z = a+1, z-1 {
				shuffled[a], shuffled[z] = shuffled[z], shuffled[a]
			}
		} else {
			rng.Shuffle(len(shuffled), func(a, z int) { shuffled[a], shuffled[z] = shuffled[z], shuffled[a] })
		}
		if got := outputs(i, shuffled); got != want {
			t.Fatalf("order %d: the report differs:\n%s", i, firstLineDiff(want, got))
		}
	}
}

// copyTree copies the files of one folder into another.
func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Within one session the records keep their file order, so the comparison record takes the session's most recent
// judgment as before: an older record with the asked-for tier and a newer one the CLI answered with another model
// (requested_tier is the asked-for tier) both match that judge, and the newer one is kept.
func TestSessionOrderKeepsTheLatestJudgment(t *testing.T) {
	fixtureEnv(t)
	if _, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--concurrency", "1", "--tool", "claude"); rc != 0 {
		t.Fatalf("drift: rc %d %s", rc, errs)
	}
	recs := drift.LoadResults(os.Getenv("LEEWAY_CACHE"))
	if len(recs) == 0 {
		t.Fatal("no records")
	}
	set := func(r py.Value, kv ...any) py.Value {
		c, _ := py.Loads(py.Dumps(r))
		for i := 0; i+1 < len(kv); i += 2 {
			switch v := kv[i+1].(type) {
			case string:
				c.O.Set(kv[i].(string), py.String(v))
			case int:
				c.O.Set(kv[i].(string), py.Value{K: py.Int, I: int64(v)})
			}
		}
		return c
	}
	asked := "claude:opus@latest"
	older := set(recs[0], "tier", asked, "ts", 1, "derived", "as_intended")
	newer := set(recs[0], "tier", "claude:claude-sonnet-5", "requested_tier", asked, "ts", 2, "derived", "agent_drift")
	key, rubric := recs[0].Get("key").S, recs[0].Get("rubric_version").S
	pick := func(raw []py.Value) string {
		rs := report.RecordsByJudge(raw)
		mine := oneJudge(rs, asked, rubric)
		if len(mine) != 1 {
			t.Fatalf("%d records for the judge", len(mine))
		}
		return mine[0].Tier
	}
	file := []py.Value{older, newer}
	before := pick(file) // without the session order, as before it was added
	if after := pick(drift.InSessionOrder(file, []string{key})); after != before || after != "claude:claude-sonnet-5" {
		t.Errorf("picked %q, before the session order %q; want the newer record (claude:claude-sonnet-5)", after, before)
	}
}

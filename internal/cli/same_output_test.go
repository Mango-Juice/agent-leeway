package cli

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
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
	fixtureEnv(t)
	mustRun(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--concurrency", "1")
	judged := os.Getenv("LEEWAY_CACHE") // the cache right after judging: every round starts from a copy of it
	lines := slices.Collect(strings.Lines(readFile(t, drift.ResultsPath(judged))))
	if len(lines) < 5 {
		t.Fatalf("only %d records", len(lines))
	}
	outputs := func(records []string) string {
		dir := t.TempDir()
		cache := filepath.Join(dir, "cache")
		if err := os.CopyFS(cache, os.DirFS(judged)); err != nil {
			t.Fatal(err)
		}
		writeFile(t, drift.ResultsPath(cache), strings.Join(records, ""))
		t.Setenv("LEEWAY_CACHE", cache)
		all := ""
		for _, lang := range []string{"en", "ko"} {
			reports := filepath.Join(dir, lang)
			md, html, term := reportIn(t, reports, "--include-auto", "--lang", lang)
			js, _ := mustRun(t, "report", "--include-auto", "--lang", lang, "--json", "--out", reports)
			all += scrubPaths(strings.Join([]string{term, md, html, js}, "\x00"), reports, "<dir>", cache, "<cache>")
		}
		return all
	}
	want := outputs(lines)
	rng := rand.New(rand.NewSource(1))
	slices.Reverse(lines) // reversed, then random orders
	for i := range 6 {
		if got := outputs(lines); got != want {
			t.Fatalf("order %d: the report differs:\n%s", i+1, firstLineDiff(want, got))
		}
		rng.Shuffle(len(lines), func(a, z int) { lines[a], lines[z] = lines[z], lines[a] })
	}
}

// Within one session the records keep their file order, so the comparison record takes the session's most recent
// judgment: an older one with the asked-for tier and a newer one the CLI answered with another model (requested_tier is
// the asked-for tier) both match that judge.
func TestSessionOrderKeepsTheLatestJudgment(t *testing.T) {
	const asked = "claude:opus@latest"
	file := []py.Value{pyValue(t, `{"key":"claude:a","tier":%q,"rubric_version":"v","ts":1,"derived":"as_intended","out":{"verdict":"as_intended"}}`, asked),
		pyValue(t, `{"key":"claude:a","tier":"claude:claude-sonnet-5","requested_tier":%q,"rubric_version":"v","ts":2,"derived":"agent_drift","out":{"verdict":"agent_drift"}}`, asked)}
	for name, raw := range map[string][]py.Value{"as in the file": file, "in session order": drift.ResultsInOrder(file, []drift.Selected{{Key: "claude:a"}})} {
		if got := oneJudge(report.RecordsByJudge(raw), asked, "v"); len(got) != 1 || got[0].Tier != "claude:claude-sonnet-5" {
			t.Errorf("%s: %+v, want the newer record", name, got)
		}
	}
}

// The same logs give the same output on every run, the note on unknown record types included (it lists them by
// tool, then type: a map read in Go's random order used to change it from run to run). Each run has a cache and
// report folder of its own, so no run sees what an earlier one left.
func TestSameLogsSameOutput(t *testing.T) {
	agyEnv(t)
	for _, args := range [][]string{
		{"leak", "--since", "400d", "--refresh"},
		{"leak", "--since", "400d", "--json", "--refresh"},
		{"report", "--since", "400d", "--json", "--refresh"},
	} {
		var first string
		for i := 0; i < 8; i++ {
			tmp := t.TempDir()
			t.Setenv("LEEWAY_CACHE", filepath.Join(tmp, "cache"))
			t.Setenv("LEEWAY_REPORTS", filepath.Join(tmp, "reports"))
			out, errs, rc := run(t, args...)
			got := scrubPaths(out+"\n\x00\n"+errs, tmp, "<tmp>")
			if i == 0 {
				first = got
				if rc != 0 || !strings.Contains(errs, "(codex:mystery_record, agy:NEW_STEP_KIND)") {
					t.Fatalf("%v: rc %d\n%s", args, rc, errs)
				}
				continue
			}
			if got != first {
				t.Fatalf("%v: run %d differs from the first:\n%s", args, i+1, firstLineDiff(first, got))
			}
		}
	}
}

// scrubPaths replaces each path in s by its token (pairs: path, token, path, token, ...) in every form a command
// prints a path in, on any system: as it is, with forward slashes, and JSON-escaped (in --json a Windows path's
// backslashes are doubled). Longer forms go first, so a path that starts another one is not cut into it.
func scrubPaths(s string, pairs ...string) string {
	type form struct{ text, token string }
	var forms []form
	for i := 0; i+1 < len(pairs); i += 2 {
		p, tok := pairs[i], pairs[i+1]
		for _, v := range []string{p, strings.ReplaceAll(p, `\`, "/")} {
			forms = append(forms, form{v, tok})
			forms = append(forms, form{strings.Trim(quoted(v), `"`), tok})
		}
	}
	slices.SortStableFunc(forms, func(a, b form) int { return len(b.text) - len(a.text) })
	for _, f := range forms {
		s = strings.ReplaceAll(s, f.text, f.token)
	}
	return s
}

// The path helper on Windows-shaped and POSIX paths, so it is checked on every system.
func TestScrubPaths(t *testing.T) {
	win := `C:\Users\RUNNER~1\AppData\Local\Temp\TestX1\001\order\en\x`
	winLong := win + "x"
	for _, c := range []struct{ in, want string }{
		{`"markdown": "C:\\Users\\RUNNER~1\\AppData\\Local\\Temp\\TestX1\\001\\order\\en\\x\\report-1.md",`, `"markdown": "<dir>\\report-1.md",`},
		{`Report: C:\Users\RUNNER~1\AppData\Local\Temp\TestX1\001\order\en\x\report-1.md`, `Report: <dir>\report-1.md`},
		{`file:///C:/Users/RUNNER~1/AppData/Local/Temp/TestX1/001/order/en/x/report-1.html`, `file:///<dir>/report-1.html`},
		{`"C:\\Users\\RUNNER~1\\AppData\\Local\\Temp\\TestX1\\001\\order\\en\\xx\\r.md"`, `"<long>\\r.md"`},
		{`/tmp/a b/c/x/report.md and "/tmp/a b/c/x/r.json"`, `<p>/report.md and "<p>/r.json"`},
	} {
		if got := scrubPaths(c.in, win, "<dir>", winLong, "<long>", "/tmp/a b/c/x", "<p>"); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

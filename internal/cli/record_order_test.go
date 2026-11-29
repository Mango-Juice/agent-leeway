package cli

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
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
			all = append(all, strings.ReplaceAll(strings.ReplaceAll(out, dir, "<dir>"), cache, "<cache>"), string(m), string(h),
				strings.ReplaceAll(strings.ReplaceAll(js, dir, "<dir>"), cache, "<cache>"))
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

package drift

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A judgment that cannot be written to results.jsonl (here a folder stands in its place) is paid for but not on
// disk: the check says so, stops before the next call, and does not end as a success.
func TestUnsavedJudgmentStops(t *testing.T) {
	items, rb := fixtureItems(t)
	useFake(t, "ok")
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	cache := t.TempDir()
	if err := os.MkdirAll(ResultsPath(cache), 0o700); err != nil {
		t.Fatal(err)
	}
	res := JudgeAll(context.Background(), cache, items, rb, Options{Concurrency: 1})
	b, _ := os.ReadFile(argv)
	calls := strings.Count(string(b), "\n")
	if !res.Failed || !strings.Contains(res.StoppedReason, "could not be saved") || calls != 1 || res.Done != 0 || len(items) < 2 {
		t.Fatalf("failed %v, stopped %q, %d calls, %d done (of %d)", res.Failed, res.StoppedReason, calls, res.Done, len(items))
	}
}

// A grouping result that cannot be written is said, and the outcome marks the run as not a success.
func TestUnsavedGroupingIsSaid(t *testing.T) {
	recs := judgedFixture(t)
	cache := t.TempDir()
	if err := os.MkdirAll(GroupsPath(cache), 0o700); err != nil {
		t.Fatal(err)
	}
	ans := `{"themes": [{"label": "keep", "events": ["e1", "e2"], "stated": {"e1": "keep the table as it is", "e2": "표는 그대로 둬"}, "rule": null}]}`
	out, _ := groupWith(t, cache, "text", ans, recs, Options{})
	if !out.Unsaved || !strings.Contains(strings.Join(out.Lines, "\n"), "could not be saved") {
		t.Fatalf("unsaved %v: %v", out.Unsaved, out.Lines)
	}
}

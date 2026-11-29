package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The same logs give the same output on every run, the note on unknown record types included (it lists them by
// tool, then type: a map read in Go's random order used to change it from run to run). Each run has a cache and
// report folder of its own, so no run sees what an earlier one left.
func TestSameLogsSameOutput(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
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

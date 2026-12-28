package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// testdata/grouping-check must reach the grouping whole when it is run as its README says: a session taken for a copy of
// another one, or for one that went on after its check, would leave with its events, and planted themes with it. No model
// is called: the stand-in's answer is no grouping, and the record of the call says how many events it was asked about.
func TestGroupingSetReachesTheGrouping(t *testing.T) {
	truths, _ := filepath.Glob(repo("testdata", "grouping-check", "*", "truth.json"))
	if len(truths) != 6 {
		t.Fatalf("%d sets, want 6", len(truths))
	}
	for _, p := range truths {
		var truth struct {
			Truth map[string][]struct{ Event string }
		}
		if err := json.Unmarshal([]byte(readFile(t, p)), &truth); err != nil {
			t.Fatal(err)
		}
		for _, tool := range []string{"claude", "codex"} {
			tmp := fixtureEnv(t)
			set := filepath.Join(filepath.Dir(p), tool)
			t.Setenv("LEEWAY_RUBRIC", "")
			none := t.TempDir() // the other tool has no sessions here
			t.Setenv("LEEWAY_CLAUDE_DIR", none)
			t.Setenv("LEEWAY_CODEX_DIR", none)
			t.Setenv("LEEWAY_"+strings.ToUpper(tool)+"_DIR", filepath.Join(set, "logs"))
			cache := filepath.Join(tmp, "cache")
			if err := os.MkdirAll(filepath.Join(cache, "drift"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(drift.ResultsPath(cache), []byte(readFile(t, drift.ResultsPath(filepath.Join(set, "cache")))), 0o600); err != nil {
				t.Fatal(err)
			}
			_, errs, _ := run(t, "drift", "--group-only", "--tool", tool, "--since", "30d", "--no-current-instructions", "--yes", "--lang", "en")
			gs := drift.LoadGroups(cache)
			if len(gs) != 1 {
				t.Fatalf("%s: %d grouping calls\n%s", set, len(gs), errs)
			}
			if got, want := gs[0].Get("n_events").I, int64(len(truth.Truth[tool])); got != want {
				t.Errorf("%s: %d of %d events reach the grouping", set, got, want)
			}
		}
	}
}

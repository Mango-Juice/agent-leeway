package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// A project's folder is the workspace agy stored for its newest session that has one: sessions whose workspace is
// unknown are passed over, newest first, however many (as privacy says); a project with none known has no rows.
func TestAgySetupWalksBackToAStoredWorkspace(t *testing.T) {
	fixtureEnv(t)
	root := t.TempDir()
	brain := filepath.Join(root, "brain")
	proj := filepath.Join(root, "p")
	for _, d := range []string{brain, filepath.Join(proj, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "GEMINI.md"), []byte(strings.Repeat(strings.Repeat("x", 99)+"\n", 300)), 0o644); err != nil {
		t.Fatal(err)
	}
	agyStoredWorkspace(t, root, "c4", proj) // only the oldest of four sessions has one
	tb := &pipeline.Tables{}
	var chosen []drift.Selected
	for _, c := range []string{"c1", "c2", "c3", "c4", "q1"} { // newest first; q is another project
		tb.Threads = append(tb.Threads, logs.Thread{Tool: "agy", ThreadID: c, SessionID: logs.Some(c),
			File: filepath.Join(brain, c, ".system_generated", "logs", "transcript_full.jsonl")})
		chosen = append(chosen, drift.Selected{Key: "agy:" + c, Tool: "agy", Project: c[:1]})
	}
	o := &driftOpts{}
	o.agyDir = brain
	items := agySetup(tb, chosen, time.Now())
	if len(items) != 1 || items[0].Kind != "rulesize" || items[0].Project != "c" || items[0].N != 30000 {
		t.Fatalf("rows: %+v", items)
	}
}

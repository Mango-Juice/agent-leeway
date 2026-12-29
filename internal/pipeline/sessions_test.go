package pipeline

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

func TestEachResponsePricedByItsOwnModel(t *testing.T) {
	tb := tables(thread("claude", "c",
		logs.Step{TS: at(0), Model: logs.Some("claude-haiku-5-5"), Uncached: 50000},
		opus(1, logs.Step{Uncached: 50000}),
		logs.Step{TS: at(2), Model: logs.Some("claude-3-weird"), Uncached: 10}))
	if math.Abs(tb.Steps[0].WCost-0.005) > 1e-12 || math.Abs(tb.Steps[1].WCost-0.2) > 1e-12 {
		t.Errorf("haiku then opus: %v, %v (the thread's first model must not price the switch)", tb.Steps[0].WCost, tb.Steps[1].WCost)
	}
	if tb.Steps[2].Assumed != "claude-3-weird" || tb.Steps[1].Assumed != "" {
		t.Errorf("assumed: %q %q", tb.Steps[2].Assumed, tb.Steps[1].Assumed)
	}
}

func TestCacheLifetimeFromRecordedWrites(t *testing.T) {
	// Claude: a 5-minute write expires after 10 minutes, a 1-hour write does not
	tb := tables(thread("claude", "c",
		opus(0, logs.Step{CacheWrite: 10000, CW5m: 10000}),
		opus(10, logs.Step{CacheWrite: 10000, CW1h: 10000}),
		opus(20, logs.Step{CacheWrite: 10000, CW1h: 10000})),
		// Codex GPT-5.6+: 30 minutes
		thread("codex", "x",
			logs.Step{TS: at(0), Model: logs.Some("gpt-6-astra"), Uncached: 10000},
			logs.Step{TS: at(20), Model: logs.Some("gpt-6-astra"), Uncached: 10000},
			logs.Step{TS: at(60), Model: logs.Some("gpt-6-astra"), Uncached: 10000}))
	exp := map[string][]bool{}
	for _, w := range tb.Waste {
		exp[w.ThreadID] = append(exp[w.ThreadID], w.MissExpiry > 0)
	}
	if got := exp["c"]; len(got) != 3 || !got[1] || got[2] {
		t.Errorf("claude expiries %v: want the 5m write to expire at 10 min and the 1h write not at 10 min", got)
	}
	if got := exp["x"]; len(got) != 3 || got[1] || !got[2] {
		t.Errorf("codex expiries %v: want no expiry at 20 min and one at 40 min", got)
	}
	// Codex with a model whose price row gives no lifetime: 10 minutes
	tb2 := tables(thread("codex", "y", opus(0, logs.Step{Uncached: 10000}), opus(10, logs.Step{Uncached: 10000}), opus(20.1, logs.Step{Uncached: 10000})))
	if tb2.Waste[1].MissExpiry > 0 || tb2.Waste[2].MissExpiry == 0 {
		t.Errorf("no lifetime known: %+v, want an expiry after 10.1 minutes, not after 10", tb2.Waste)
	}
	// the 5-minute write is priced at 1.25x input, the 1-hour write at 2x
	if math.Abs(tb.Steps[0].PWrite-5) > 1e-9 || math.Abs(tb.Steps[1].PWrite-8) > 1e-9 {
		t.Errorf("write rates %v %v", tb.Steps[0].PWrite, tb.Steps[1].PWrite)
	}
}

// A session is named by its working folder, else, for an agy conversation whose transcript gives none, by the workspace
// agy stored.
func TestProjectName(t *testing.T) {
	for want, th := range map[string]logs.Thread{
		"trail-planner": {Workspace: logs.Some("/w/none-such/trail-planner")},
		"a":             {Cwd: logs.Some("/w/none-such/a"), Workspace: logs.Some("/w/none-such/b")},
		"unknown":       {},
	} {
		f := thread("agy", "c", logs.Step{TS: at(0), Uncached: 10})
		f.Thread.Cwd, f.Thread.Workspace = th.Cwd, th.Workspace
		if s := tables(f).Sessions; len(s) != 1 || s[0].Project != want {
			t.Errorf("%+v, want %s", s, want)
		}
	}
}

// A person's turns are those of a session's own thread: what they typed while the agent worked counts, a message that is
// a note, a sub-agent's prompt and a thread without a session id do not.
func TestTurnsOfThePerson(t *testing.T) {
	own, sub, nameless := thread("claude", "own", opus(0, logs.Step{})), thread("claude", "sub", opus(1, logs.Step{})), thread("claude", "nameless", opus(2, logs.Step{}))
	own.Turns = []logs.Turn{{TS: at(0), Kind: "human", Text: "Fix it."}, {TS: at(1), Kind: "human", Text: "From another agent.", Noted: true}}
	own.Notes = []logs.Note{{TS: at(2), Kind: logs.NoteTyped, Text: "Also the test."}, {TS: at(3), Kind: logs.NoteProgram, Text: "Done."}}
	sub.Thread.SessionID, sub.Thread.Source = logs.Some("own"), logs.Some("subagent")
	sub.Turns = []logs.Turn{{TS: at(1), Kind: "human", Text: "Look for it."}}
	nameless.Thread.SessionID = logs.NS{}
	nameless.Turns = []logs.Turn{{TS: at(2), Kind: "human", Text: "Who asked?"}}
	tb := tables(own, sub, nameless)
	var got []string
	for _, u := range tb.TurnsHuman {
		got = append(got, u.Tool+": "+u.Text)
	}
	if !slices.Equal(got, []string{"claude: Fix it.", "claude: Also the test."}) {
		t.Errorf("%q", got)
	}
	if len(tb.Notes) != 1 || tb.Notes[0].Text != "Done." {
		t.Errorf("notes: %+v", tb.Notes)
	}
}

// A session has the folder of its own thread, though a sub-agent's thread in another folder began before it.
func TestSessionNamedByItsOwnThread(t *testing.T) {
	own, sub := thread("claude", "own", opus(5, logs.Step{})), thread("claude", "sub", opus(0, logs.Step{}))
	own.Thread.Cwd, sub.Thread.Cwd = logs.Some("/w/none-such/own"), logs.Some("/w/none-such/other")
	sub.Thread.SessionID, sub.Thread.Source = logs.Some("own"), logs.Some("subagent")
	if s := tables(own, sub).Sessions; len(s) != 1 || s[0].Project != "own" || s[0].Start != at(0) || s[0].End != at(5) || s[0].NSteps != 2 {
		t.Errorf("%+v", s)
	}
}

// A folder in a git repository, a linked worktree included, has the name of the main one's top folder.
func TestProjectOfARepository(t *testing.T) {
	repo, linked := filepath.Join(t.TempDir(), "planner"), filepath.Join(t.TempDir(), "feature")
	for _, args := range [][]string{
		{"init", "-q", repo}, {"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", linked},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	sub := filepath.Join(repo, "docs")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{repo, sub, linked} {
		if got := ProjectOf(logs.Some(dir)); got != "planner" {
			t.Errorf("%s: %s, want planner", dir, got)
		}
	}
}

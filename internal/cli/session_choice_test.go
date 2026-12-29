package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

var uuidRE = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// The conversation that runs Leeway (named by its tool's variable) is left out of the in-depth check, in the plan
// and in the run alike; the next session takes its place under --max-sessions; an id no session has, or none (a
// terminal), leaves nothing out. Claude Code, Codex and the Antigravity CLI, en and ko.
func TestCallerLeftOut(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 3))
	agyOptIn(t)
	for _, c := range []struct{ tool, env string }{{"claude", "CLAUDE_CODE_SESSION_ID"}, {"codex", "CODEX_THREAD_ID"}, {"agy", "ANTIGRAVITY_CONVERSATION_ID"}} {
		all, errs := planned(t, "--tool", c.tool, "--max-sessions", "0")
		if len(all) < 2 || strings.Contains(errs, "still going") {
			t.Fatalf("%s from a terminal: %v %s", c.tool, all, errs)
		}
		t.Setenv(c.env, all[0])
		got, errs := planned(t, "--tool", c.tool, "--max-sessions", "1")
		if len(got) != 1 || got[0] != all[1] || !strings.Contains(errs, "This conversation is still going, so it is left out of this check; a later check takes it.") ||
			!strings.Contains(errs, "In-depth check · 1 session") {
			t.Errorf("%s caller %s: %v %s", c.tool, all[0], got, errs)
		}
		if got, _ := planned(t, "--tool", c.tool, "--max-sessions", "0"); len(got) != len(all)-1 {
			t.Errorf("%s: %d of %d", c.tool, len(got), len(all))
		}
		if _, errs := planned(t, "--tool", c.tool, "--max-sessions", "1", "--lang", "ko"); !strings.Contains(errs, "지금 이 대화는 아직 진행 중이라 이번 점검에서 뺐습니다. 다음 점검 때 점검합니다.") {
			t.Errorf("%s ko: %s", c.tool, errs)
		}
		t.Setenv(c.env, "00000000-0000-4000-8000-000000000999") // no session has it
		if got, errs := planned(t, "--tool", c.tool, "--max-sessions", "1"); len(got) != 1 || got[0] != all[0] || strings.Contains(errs, "still going") {
			t.Errorf("%s unknown id: %v %s", c.tool, got, errs)
		}
		t.Setenv(c.env, "")
	}
}

// A run from a conversation judges the others and records nothing for it: a later run from a terminal takes it.
func TestCallerNotRecorded(t *testing.T) {
	fixtureEnv(t)
	all, _ := planned(t, "--tool", "claude", "--max-sessions", "0")
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("CLAUDE_CODE_SESSION_ID", all[0])
	if _, errs := mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping", "--cache", cache); !strings.Contains(errs, "still going") {
		t.Fatal(errs)
	}
	if b := readFile(t, drift.ResultsPath(cache)); strings.Contains(b, all[0]) || !strings.Contains(b, all[1]) {
		t.Fatalf("results: caller recorded or others missing")
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	next, errs := planned(t, "--tool", "claude", "--cache", cache, "--max-sessions", "0")
	if len(next) == 0 || next[0] != all[0] || strings.Contains(errs, "still going") {
		t.Errorf("the left-out conversation is not taken first by the next run: %v of %v", next, all)
	}
	// once checked, a run from it says nothing about leaving it out: nothing was left out
	mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping", "--cache", cache)
	t.Setenv("CLAUDE_CODE_SESSION_ID", all[0])
	if _, errs := planned(t, "--tool", "claude", "--cache", cache, "--max-sessions", "0"); strings.Contains(errs, "still going") {
		t.Errorf("an already checked caller is said to be left out: %s", errs)
	}
}

// Under the default of 30 Antigravity CLI sessions, the calling conversation's place goes to the 31st.
func TestCallerUnderAgyDefault(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 31))
	agyOptIn(t)
	all, _ := planned(t, "--tool", "agy", "--max-sessions", "0")
	first, _ := planned(t, "--tool", "agy")
	if len(all) != 31 || len(first) != 30 {
		t.Fatalf("fixture: %d %d", len(all), len(first))
	}
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", first[0])
	got, errs := planned(t, "--tool", "agy")
	if !slices.Equal(got, all[1:]) || !strings.Contains(errs, "still going") {
		t.Errorf("caller %s: %v %s", first[0], got, errs)
	}
}

// checkedLine is what the summary says of the sessions that were checked ("Serious misses in 1 of 2 sessions · Of 3
// sessions, 2 checked, 2 rated by AI"), wherever its lines are broken.
func checkedLine(t *testing.T, args ...string) string {
	t.Helper()
	out, errs, rc := run(t, args...)
	line := regexp.MustCompile(`(Serious misses|No serious)[^·]*·[^·]*·`).FindString(flat(out))
	if rc != 0 || line == "" {
		t.Fatalf("%v: rc %d\n%s\n%s", args, rc, out, errs)
	}
	return line
}

// drift and report sum up the same results: also when the conversation running drift was checked before.
func TestDriftAndReportSumUpTheSameSessions(t *testing.T) {
	fixtureEnv(t)
	all, _ := planned(t, "--tool", "claude", "--max-sessions", "0")
	checkedLine(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
	want := checkedLine(t, "report", "--tool", "claude", "--out", t.TempDir())
	for _, caller := range append(all, "") {
		t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
		if got := checkedLine(t, "drift", "--tool", "claude", "--yes", "--no-grouping"); got != want {
			t.Errorf("run by %q: drift says %q, report %q", caller, got, want)
		}
	}
}

// A Codex session whose first file was last written before the window's logs is the same session for both commands: a
// person's, though a later file starts with an Orca event.
func TestCodexSessionOverTwoFilesIsOneClass(t *testing.T) {
	fixtureEnv(t)
	dir, now := t.TempDir(), config.Now()
	const id = "00000000-0000-4000-8000-0000000000d1"
	write := func(thread, text string, at time.Time) {
		s := at.UTC().Format("2006-01-02T15:04:05.000Z")
		p := filepath.Join(dir, "rollout-"+at.UTC().Format("2006-01-02T15-04-05")+"-"+thread+".jsonl")
		lines := fmt.Sprintf(`{"timestamp":%[1]q,"type":"session_meta","payload":{"id":%[2]q,"session_id":%[3]q,"cwd":"/w/demo","thread_source":"user","originator":"orca_desktop"}}
{"timestamp":%[1]q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":%[4]q}]}}
{"timestamp":%[1]q,"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"output_tokens":5},"total_token_usage":{"input_tokens":100}}}}
`, s, thread, id, text)
		writeFile(t, p, lines, at)
	}
	const event = "[Orca: your other chats active now]\n\n[Orca event: worker_done]\nDone."
	t.Setenv("LEEWAY_CODEX_DIR", dir)
	for _, c := range []struct {
		name, first, second string
		n                   int
	}{{"a person's", "Fix the typo.", event, 1}, {"an app's", event, "Go on.", 0}} {
		write(id, c.first, now.Add(-11*24*time.Hour))
		write("00000000-0000-4000-8000-0000000000d2", c.second, now.Add(-2*24*time.Hour))
		got, errs := planned(t, "--tool", "codex", "--since", "7d")
		if n := counts(t, "codex", "--since", "7d").Sessions; len(got) != c.n || n != c.n {
			t.Errorf("%s: drift plans %d, the report has %d, want %d\n%s", c.name, len(got), n, c.n, errs)
		}
	}
}

// Also when nothing is left for drift to judge: the only session is the one running it, checked before.
func TestDriftShowsTheCallersOwnResult(t *testing.T) {
	fixtureEnv(t)
	dir := t.TempDir()
	const id = "00000000-0000-4000-8000-000000000101"
	writeFile(t, filepath.Join(dir, "demo", id+".jsonl"), readFile(t, repo("testdata", "logs", "claude", "demo-project", id+".jsonl")))
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	args := []string{"drift", "--tool", "claude", "--yes", "--no-grouping"}
	run(t, args...)
	want, _, _ := run(t, args...) // the other tools' sessions, not checked, are said too
	t.Setenv("CLAUDE_CODE_SESSION_ID", id)
	if got, _, rc := run(t, args...); rc != 0 || got != want || !strings.Contains(got, "3 Codex sessions") {
		t.Errorf("rc %d\n%s\nwant\n%s", rc, got, want)
	}
	if _, errs, _ := run(t, "drift", "--tool", "claude", "--dry-run"); !strings.Contains(errs, "No new sessions to check.") {
		t.Errorf("dry run: %s", errs)
	}
}

// drift reads logs from before its window, as the report does, but speaks of the window asked for.
func TestDriftSpeaksOfItsOwnWindow(t *testing.T) {
	fixtureEnv(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "demo", "a.jsonl"), "{}\n", config.Now().AddDate(0, 0, -10))
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	t.Setenv("LEEWAY_CODEX_DIR", t.TempDir())
	if _, errs, _ := run(t, "drift", "--dry-run", "--since", "7d"); !strings.Contains(errs, "1 session files, 0 touched in this window") {
		t.Errorf("%s", errs)
	}
}

// Two Leeways on one cache: while one run is checking its judge CLI (which takes seconds with a real CLI), another
// judges the same session. The first run reads the stored results again after the check, so it skips that session
// instead of paying for it twice. The test holds the first run's `codex --version` until the second run is done,
// so it waits for events, not for a time.
func TestResultsReadAfterTheJudgeCheck(t *testing.T) {
	tmp := fixtureEnv(t)
	fakeCLIs(t, "codex")
	args := "drift --tool codex --since 30d --project proyecto --yes --concurrency 1 --no-grouping --max-sessions 0"
	hold := filepath.Join(tmp, "hold")
	argvA := filepath.Join(tmp, "argv-a")
	exe, _ := os.Executable()
	a := exec.Command(exe)
	a.Env = append(os.Environ(), "LEEWAY_CLI_ARGS="+args, "LEEWAY_FAKE_VERSION_HOLD="+hold, "LEEWAY_FAKE_ARGV="+argvA)
	var out strings.Builder
	a.Stdout, a.Stderr = &out, &out
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.Wait() }()
	reached := testfake.WaitFor(func() bool { _, err := os.Stat(hold + ".reached"); return err == nil })
	if !reached {
		_ = a.Process.Kill()
		t.Fatalf("the first run never checked its judge CLI:\n%s", out.String())
	}

	// the other Leeway judges the session meanwhile (its own CLI check is not held)
	argvB := filepath.Join(tmp, "argv-b")
	t.Setenv("LEEWAY_FAKE_ARGV", argvB)
	drift.ResetPreflight()
	if _, errs, rc := run(t, strings.Fields(args)...); rc != 0 || judgeCalls(argvB, "codex") != 1 {
		_ = a.Process.Kill()
		t.Fatalf("the other run: rc %d, %d judge calls\n%s", rc, judgeCalls(argvB, "codex"), errs)
	}

	writeFile(t, hold, "go on")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the first run: %v\n%s", err, out.String())
		}
	case <-time.After(time.Minute):
		_ = a.Process.Kill()
		t.Fatalf("the first run did not end:\n%s", out.String())
	}
	if n := judgeCalls(argvA, "codex"); n != 0 {
		t.Errorf("the first run judged the session the other run had judged during its CLI check (%d judge calls)\n%s", n, out.String())
	}
	if n := len(drift.LoadResults(filepath.Join(tmp, "cache"))); n != 1 {
		t.Errorf("results: %d records, want the other run's one", n)
	}
}

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// checkedLine is what the summary says of the sessions that were checked ("Serious misses in 1 of 2 sessions · Of 3
// sessions, 2 checked, 2 rated by AI"), wherever its lines are broken.
func checkedLine(t *testing.T, args ...string) string {
	t.Helper()
	out, errs, rc := run(t, args...)
	line := regexp.MustCompile(`(Serious misses|No serious)[^·]*·[^·]*·`).FindString(strings.Join(strings.Fields(out), " "))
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
		if err := os.WriteFile(p, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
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
		out, _, rc := run(t, "report", "--tool", "codex", "--since", "7d", "--json", "--out", t.TempDir())
		if len(got) != c.n || rc != 0 || !strings.Contains(strings.Join(strings.Fields(out), ""), fmt.Sprintf(`"codex":{"sessions":%d,`, c.n)) {
			t.Errorf("%s: drift plans %d, want %d sessions in both\n%s\n%s", c.name, len(got), c.n, errs, out)
		}
	}
}

// Also when nothing is left for drift to judge: the only session is the one running it, checked before.
func TestDriftShowsTheCallersOwnResult(t *testing.T) {
	fixtureEnv(t)
	dir := t.TempDir()
	const id = "00000000-0000-4000-8000-000000000101"
	b, err := os.ReadFile(repo("testdata", "logs", "claude", "demo-project", id+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "demo", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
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
	p := filepath.Join(dir, "demo", "a.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := config.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	t.Setenv("LEEWAY_CODEX_DIR", t.TempDir())
	if _, errs, _ := run(t, "drift", "--dry-run", "--since", "7d"); !strings.Contains(errs, "1 session files, 0 touched in this window") {
		t.Errorf("%s", errs)
	}
}

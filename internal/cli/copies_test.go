package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// forkLogs is a Claude folder with one conversation that has a finding at its second request, a copy of it that
// stopped at once, and a copy that went on with a request of its own.
func forkLogs(t *testing.T) string {
	t.Helper()
	const orig = "00000000-0000-4000-8000-000000000101"
	log := strings.TrimRight(readFile(t, repo("testdata", "logs", "claude", "demo-project", orig+".jsonl")), "\n") + "\n"
	dir := t.TempDir()
	write := func(id, more string) {
		writeFile(t, filepath.Join(dir, "demo", id+".jsonl"), strings.ReplaceAll(log+more, orig, id))
	}
	more := func(text string) string {
		return `{"type":"user","sessionId":"` + orig + `","entrypoint":"cli","timestamp":"2026-01-10T12:00:00.000Z","message":{"role":"user","content":"` + text + `"},"origin":{"kind":"human"}}
{"type":"assistant","sessionId":"` + orig + `","entrypoint":"cli","timestamp":"2026-01-10T12:00:30.000Z","message":{"id":"msg_` + text + `","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":10,"output_tokens":5}}}
`
	}
	write(orig, more("Legend"))
	write("00000000-0000-4000-8000-0000000000c1", "")
	write("00000000-0000-4000-8000-0000000000c2", more("Colours"))
	return dir
}

// setAside takes a conversation of forkLogs out of its folder; back puts it back.
func setAside(t *testing.T, dir, id string) (back func()) {
	t.Helper()
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	p, aside := filepath.Join(dir, "demo", id+".jsonl"), filepath.Join(t.TempDir(), "x")
	move(p, aside)
	return func() { t.Helper(); move(aside, p) }
}

// changeResult replaces what re matches in the stored results of one session.
func changeResult(t *testing.T, id, re, by string) {
	t.Helper()
	p := drift.ResultsPath(os.Getenv("LEEWAY_CACHE"))
	out, changed := "", false
	for line := range strings.Lines(readFile(t, p)) {
		if strings.Contains(line, id) {
			line, changed = regexp.MustCompile(re).ReplaceAllString(line, by), true
		}
		out += line
	}
	if !changed {
		t.Fatalf("no result of %s", id)
	}
	writeFile(t, p, out)
}

// Every screen counts a copied conversation the same way: the bare copy is not a session, and the finding both
// others hold at the shared request is one finding of one session.
func TestCopiesOnEveryScreen(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_CLAUDE_DIR", forkLogs(t))
	for lang, says := range map[string]string{"en": "Left out: 1 session(s) that only repeat another", "ko": "되풀이하는 세션 1개는 뺐습니다"} {
		got, errs := planned(t, "--tool", "claude", "--lang", lang)
		if len(got) != 2 || !strings.Contains(errs, says) {
			t.Errorf("%s plan: %v\n%s", lang, got, errs)
		}
	}
	out, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
	if rc != 0 || !strings.Contains(out, "Agent drift 1, As intended 1") {
		t.Errorf("drift: rc %d, want one of the two sessions with the finding\n%s\n%s", rc, out, errs)
	}
	saved := loadChecks(os.Getenv("LEEWAY_CACHE"))
	if len(saved) != 1 || saved[0].Checked != 2 || saved[0].InWindow != 2 || saved[0].Base != 2 || saved[0].Serious != 1 {
		t.Errorf("saved check: %+v, want the two sessions, one with the finding", saved)
	}
	if c := counts(t, "claude"); c.Sessions != 2 || c.Judged != 2 || c.Unjudged != 0 {
		t.Errorf("report: %+v, want 2 sessions, both judged", c)
	}
	if md, _, _ := reportOf(t, "--tool", "claude"); !strings.Contains(md, "1 of 2") {
		t.Errorf("the finding is not one of the 2 sessions':\n%s", md)
	}
}

// A conversation that was checked before stands for its copies when it runs the command itself: its bare copy is not
// judged (and paid for) again, and the other that went on does not take over the shared finding.
func TestCheckedCallerStandsForItsCopies(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_CLAUDE_DIR", forkLogs(t))
	const caller = "00000000-0000-4000-8000-0000000000c2" // owns what the two that went on share: the same start, the lower id
	t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
	if got, _ := planned(t, "--tool", "claude"); len(got) != 1 {
		t.Errorf("not checked yet: %v, want the other one that went on, which holds the bare copy", got)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
	t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
	if got, _ := planned(t, "--tool", "claude"); len(got) != 0 {
		t.Errorf("checked before: %v is to be judged", got)
	}
	if got, _ := planned(t, "--tool", "claude", "--recheck", "--model", "claude=sonnet"); len(got) != 1 {
		t.Errorf("--recheck: %v is to be judged, want only the other one that went on", got)
	}
	out, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
	if rc != 0 || !strings.Contains(out, "Agent drift 1, As intended 1") {
		t.Errorf("want the caller with its finding and the other without it, as in the report: rc %d\n%s\n%s", rc, out, errs)
	}
}

// With --recheck a caller's result, which is not replaced, stands for its bare copy only where the report shows it for
// that copy: when it has read as much.
func TestRecheckOfACallersCopy(t *testing.T) {
	fixtureEnv(t)
	dir := forkLogs(t)
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	const caller, bare = "00000000-0000-4000-8000-0000000000c2", "00000000-0000-4000-8000-0000000000c1"
	setAside(t, dir, "00000000-0000-4000-8000-000000000101")
	back := setAside(t, dir, caller)
	mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping") // the bare copy
	back()
	mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping") // the one that went on
	t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
	recheck := func() []string {
		got, _ := planned(t, "--tool", "claude", "--recheck", "--model", "claude=sonnet")
		return got
	}
	if got := recheck(); len(got) != 0 {
		t.Errorf("%v is to be judged, but the caller's result stands for it", got)
	}
	changeResult(t, caller, `"n_user": ?\d+`, `"n_user": 1`)
	if got := recheck(); len(got) != 1 || got[0] != bare {
		t.Errorf("%v is to be judged, want the copy the caller's result read less of", got)
	}
}

// Only the bare copy was judged, and a finding of the copy that went on has no place in its log.
func TestCopiesWithOlderResults(t *testing.T) {
	fixtureEnv(t)
	dir := forkLogs(t)
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	const first, second = "00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-0000000000c2"
	firstBack, secondBack := setAside(t, dir, first), setAside(t, dir, second)
	judge := func() string {
		out, errs := mustRun(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
		return out + errs
	}
	judge()
	firstBack()
	secondBack()
	if c := counts(t, "claude"); c.Sessions != 3 || c.Judged != 1 {
		t.Errorf("report: %+v; the copy's result must stay until another stands for it", c)
	}
	if _, errs := planned(t, "--tool", "claude"); !strings.Contains(errs, "Claude Code 3") {
		t.Errorf("the plan counts other sessions than the report:\n%s", errs)
	}
	// with --recheck that result is replaced, so it holds nothing: the bare copy is left out
	if got, errs := planned(t, "--tool", "claude", "--recheck", "--model", "claude=sonnet"); !strings.Contains(errs, "Claude Code 2") || len(got) != 2 {
		t.Errorf("--recheck: %v\n%s", got, errs)
	}
	judge()
	if c := counts(t, "claude"); c.Sessions != 2 || c.Judged != 2 {
		t.Errorf("report: %+v; want the two that went on", c)
	}
	changeResult(t, first, `"U2"`, `"U9"`) // not the owner
	const says = "of a copied (forked) conversation could not be placed in its log"
	if out := judge(); !strings.Contains(flat(out), says) {
		t.Errorf("drift does not say so:\n%s", out)
	}
	if _, html, _ := reportOf(t, "--tool", "claude"); !strings.Contains(html, says) {
		t.Error("the report does not say so")
	}
}

// A judging model without a price gives no dollar estimate for the grouping call either.
func TestGroupingPlanWithoutAPrice(t *testing.T) {
	fixtureEnv(t)
	for model, want := range map[string]bool{"claude=opus": false, "claude=opus@latest": true} {
		_, errs := planned(t, "--tool", "claude", "--model", model)
		if !strings.Contains(errs, "grouping call(s)") || strings.Contains(errs, "grouping call(s) (Claude Code), no dollar estimate") != want {
			t.Errorf("%s:\n%s", model, errs)
		}
	}
}

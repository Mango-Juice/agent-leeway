package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// forkLogs is a Claude folder with one conversation that has a finding at its second request, a copy of it that
// stopped at once, and a copy that went on with a request of its own.
func forkLogs(t *testing.T) string {
	t.Helper()
	const orig = "00000000-0000-4000-8000-000000000101"
	b, err := os.ReadFile(repo("testdata", "logs", "claude", "demo-project", orig+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(id, more string) {
		p := filepath.Join(dir, "demo", id+".jsonl")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(strings.ReplaceAll(strings.TrimRight(string(b), "\n")+"\n"+more, orig, id)), 0o644); err != nil {
			t.Fatal(err)
		}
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
	dir := t.TempDir()
	out, errs, rc = run(t, "report", "--tool", "claude", "--json", "--out", dir)
	var v struct {
		Markdown string
		Tools    map[string]struct{ Sessions, Judged, Unjudged int }
	}
	if err := json.Unmarshal([]byte(out), &v); rc != 0 || err != nil {
		t.Fatalf("rc %d %v %s", rc, err, errs)
	}
	if c := v.Tools["claude"]; c.Sessions != 2 || c.Judged != 2 || c.Unjudged != 0 {
		t.Errorf("report: %+v, want 2 sessions, both judged", c)
	}
	md, _ := os.ReadFile(v.Markdown)
	if !strings.Contains(string(md), "1 of 2") {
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
	if _, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping"); rc != 0 {
		t.Fatal(errs)
	}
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
	if err := os.Remove(filepath.Join(dir, "demo", "00000000-0000-4000-8000-000000000101.jsonl")); err != nil {
		t.Fatal(err)
	}
	judge := func() {
		t.Helper()
		if _, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping"); rc != 0 {
			t.Fatal(errs)
		}
	}
	went, aside := filepath.Join(dir, "demo", caller+".jsonl"), filepath.Join(t.TempDir(), "x")
	if err := os.Rename(went, aside); err != nil {
		t.Fatal(err)
	}
	judge() // the bare copy
	if err := os.Rename(aside, went); err != nil {
		t.Fatal(err)
	}
	judge() // the one that went on
	t.Setenv("CLAUDE_CODE_SESSION_ID", caller)
	recheck := func() []string {
		got, _ := planned(t, "--tool", "claude", "--recheck", "--model", "claude=sonnet")
		return got
	}
	if got := recheck(); len(got) != 0 {
		t.Errorf("%v is to be judged, but the caller's result stands for it", got)
	}
	p := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "results.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines, n := strings.Split(string(b), "\n"), 0
	for i, l := range lines {
		if strings.Contains(l, caller) {
			lines[i] = regexp.MustCompile(`"n_user": ?\d+`).ReplaceAllString(l, `"n_user": 1`)
			n++
		}
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o600); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if got := recheck(); len(got) != 1 || got[0] != bare {
		t.Errorf("%v is to be judged, want the copy the caller's result read less of", got)
	}
}

// Only the bare copy was judged, and a finding of the copy that went on has no place in its log.
func TestCopiesWithOlderResults(t *testing.T) {
	fixtureEnv(t)
	dir := forkLogs(t)
	t.Setenv("LEEWAY_CLAUDE_DIR", dir)
	cache := os.Getenv("LEEWAY_CACHE")
	aside := t.TempDir()
	move := func(id, from, to string) {
		if err := os.Rename(filepath.Join(from, id+".jsonl"), filepath.Join(to, id+".jsonl")); err != nil {
			t.Fatal(err)
		}
	}
	went := []string{"00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-0000000000c2"}
	for _, id := range went {
		move(id, filepath.Join(dir, "demo"), aside)
	}
	judge := func() string {
		out, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping")
		if rc != 0 {
			t.Fatal(errs)
		}
		return out + errs
	}
	judged := func() (sessions, n int) {
		out, errs, rc := run(t, "report", "--tool", "claude", "--json", "--out", t.TempDir())
		var v struct {
			Tools map[string]struct{ Sessions, Judged int }
		}
		if err := json.Unmarshal([]byte(out), &v); rc != 0 || err != nil {
			t.Fatalf("rc %d %v %s", rc, err, errs)
		}
		return v.Tools["claude"].Sessions, v.Tools["claude"].Judged
	}
	judge()
	for _, id := range went {
		move(id, aside, filepath.Join(dir, "demo"))
	}
	if s, n := judged(); s != 3 || n != 1 {
		t.Errorf("report: %d sessions, %d judged; the copy's result must stay until another stands for it", s, n)
	}
	if _, errs := planned(t, "--tool", "claude"); !strings.Contains(errs, "Claude Code 3") {
		t.Errorf("the plan counts other sessions than the report:\n%s", errs)
	}
	// with --recheck that result is replaced, so it holds nothing: the bare copy is left out
	if got, errs := planned(t, "--tool", "claude", "--recheck", "--model", "claude=sonnet"); !strings.Contains(errs, "Claude Code 2") || len(got) != 2 {
		t.Errorf("--recheck: %v\n%s", got, errs)
	}
	judge()
	if s, n := judged(); s != 2 || n != 2 {
		t.Errorf("report: %d sessions, %d judged; want the two that went on", s, n)
	}

	p := filepath.Join(cache, "drift", "results.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if strings.Contains(l, went[0]) { // not the owner
			lines[i] = strings.ReplaceAll(l, `"U2"`, `"U9"`)
		}
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	const says = "of a copied (forked) conversation could not be placed in its log"
	if out := judge(); !strings.Contains(strings.Join(strings.Fields(out), " "), says) {
		t.Errorf("drift does not say so:\n%s", out)
	}
	out := t.TempDir()
	if _, errs, rc := run(t, "report", "--tool", "claude", "--out", out); rc != 0 {
		t.Fatal(errs)
	}
	html, _ := filepath.Glob(filepath.Join(out, "*.html"))
	if len(html) != 1 {
		t.Fatal(html)
	}
	if h, _ := os.ReadFile(html[0]); !strings.Contains(string(h), says) {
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

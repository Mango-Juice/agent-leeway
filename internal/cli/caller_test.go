package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var uuidRE = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// planned runs a dry run that writes the judge inputs and returns the session ids it would judge, in order, and
// its stderr.
func planned(t *testing.T, args ...string) ([]string, string) {
	t.Helper()
	dir := t.TempDir()
	_, errs, rc := run(t, append([]string{"drift", "--dry-run", "--write-inputs", dir}, args...)...)
	if rc != 0 {
		t.Fatalf("%v: rc %d %s", args, rc, errs)
	}
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".txt") && e.Name()[0] >= '0' && e.Name()[0] <= '9' {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	full := map[string]string{} // the input files name a session by its id's last 12 characters
	for _, root := range []string{os.Getenv("LEEWAY_CLAUDE_DIR"), os.Getenv("LEEWAY_CODEX_DIR"), os.Getenv("LEEWAY_AGY_DIR")} {
		_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
			for _, id := range uuidRE.FindAllString(p, -1) {
				full[id[len(id)-12:]] = id
			}
			return nil
		})
	}
	var ids []string
	for _, n := range names {
		parts := strings.SplitN(strings.TrimSuffix(n, ".txt"), "-", 3)
		ids = append(ids, full[parts[len(parts)-1]])
	}
	return ids, errs
}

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
	if _, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping", "--cache", cache); rc != 0 || !strings.Contains(errs, "still going") {
		t.Fatalf("rc %d %s", rc, errs)
	}
	b, _ := os.ReadFile(filepath.Join(cache, "drift", "results.jsonl"))
	if strings.Contains(string(b), all[0]) || !strings.Contains(string(b), all[1]) {
		t.Fatalf("results: caller recorded or others missing")
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	next, errs := planned(t, "--tool", "claude", "--cache", cache, "--max-sessions", "0")
	if len(next) == 0 || next[0] != all[0] || strings.Contains(errs, "still going") {
		t.Errorf("the left-out conversation is not taken first by the next run: %v of %v", next, all)
	}
	// once checked, a run from it says nothing about leaving it out: nothing was left out
	if _, errs, rc := run(t, "drift", "--tool", "claude", "--yes", "--no-grouping", "--cache", cache); rc != 0 {
		t.Fatalf("terminal run: rc %d %s", rc, errs)
	}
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
	in := map[string]bool{}
	for _, id := range got {
		in[id] = true
	}
	if len(got) != 30 || in[first[0]] || !in[all[30]] || !strings.Contains(errs, "still going") {
		t.Errorf("caller %s: %d %v %s", first[0], len(got), in[all[30]], errs)
	}
}

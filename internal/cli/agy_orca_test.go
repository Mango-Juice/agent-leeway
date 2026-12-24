package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

const (
	orcaHome1 = "0123456789abcdef0123456789abcde1"
	orcaHome2 = "0123456789abcdef0123456789abcde2"
	fixConv   = "7a9e0000-0000-4000-8000-00000000a001"
)

// orcaBrain is the conversation folder of one of the test home's Orca agy homes.
func orcaBrain(name string) string {
	return strings.Replace(config.AgyOrcaPattern(), "*", name, 1)
}

// orcaConv saves the fixture conversation under an id in one of Orca's agy homes, last changed at mod.
func orcaConv(t *testing.T, home, conv string, mod time.Time) string {
	t.Helper()
	src, err := os.ReadFile(repo("testdata", "logs", "agy", "brain", fixConv, ".system_generated", "logs", "transcript_full.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(orcaBrain(home), conv, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	return p
}

func agyThreads(tb *pipeline.Tables) map[string]string {
	out := map[string]string{}
	for _, x := range tb.Threads {
		if x.Tool == "agy" {
			out[x.ThreadID] = x.File
		}
	}
	return out
}

// Conversations agy saved in Orca's homes are read with the standard folder's, said in one line for all homes;
// "agy": false turns them off with it, and a folder the user names is read instead of all of them.
func TestAgyOrcaHomesRead(t *testing.T) {
	fixtureEnv(t)
	now := config.Now()
	old, recent := now.Add(-9*24*time.Hour), now.Add(-24*time.Hour)
	orcaConv(t, orcaHome1, "7a9e0000-0000-4000-8000-0000000000b1", old)
	orcaConv(t, orcaHome2, "7a9e0000-0000-4000-8000-0000000000b2", recent)
	orca := "Read Antigravity CLI logs: " + config.AgyOrcaPattern() + " (2 session files, 2 touched in this window)"
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, orca) || strings.Count(errs, "Antigravity") != 1 {
		t.Fatalf("without the standard folder: rc %d %s", rc, errs)
	}
	std := agyHome(t, 3)
	_, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, orca) || !strings.Contains(errs, "Read Antigravity CLI logs: "+std+" (3 session files") {
		t.Fatalf("with the standard folder: rc %d %s", rc, errs)
	}
	o := logOpts{tool: "agy", cache: t.TempDir()}
	tb, err := loadTables(&o, now.Add(-30*24*time.Hour), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(agyThreads(tb)); n != 5 || tb.OldestAgy != old.UnixNano() { // not the last folder's: the oldest of all
		t.Errorf("%d conversations, oldest %v", n, time.Unix(0, tb.OldestAgy).UTC())
	}
	fix := repo("testdata", "logs", "agy", "brain")
	if _, errs, _ = run(t, "leak", "--agy-dir", fix); !strings.Contains(errs, "logs: "+fix) || strings.Count(errs, "Read Antigravity") != 1 {
		t.Errorf("--agy-dir: %s", errs)
	}
	writeSettings(t, `{"agy": false}`)
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity") {
		t.Errorf("\"agy\": false: %s", errs)
	}
}

// An Orca home that cannot be read is said and skipped; the others are read.
func TestAgyOrcaHomeUnreadable(t *testing.T) {
	fixtureEnv(t)
	recent := config.Now().Add(-24 * time.Hour)
	orcaConv(t, orcaHome1, "7a9e0000-0000-4000-8000-0000000000b1", recent)
	orcaConv(t, orcaHome2, "7a9e0000-0000-4000-8000-0000000000b2", recent)
	shut := filepath.Dir(orcaBrain(orcaHome1))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("this user reads folders without permission (Windows, root)")
	}
	_, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, "The Antigravity CLI log folder "+orcaBrain(orcaHome1)+" cannot be read") ||
		!strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files, 1 touched") {
		t.Errorf("rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "leak", "--tool", "claude"); rc != 0 || strings.Contains(errs, "Antigravity") {
		t.Errorf("--tool claude: rc %d %s", rc, errs)
	}
}

// Neither an unreadable standard folder nor an unreadable list of Orca homes stops a check of the other tools; the
// list is said.
func TestAgyDefaultFoldersUnreadable(t *testing.T) {
	fixtureEnv(t)
	agyHome(t, 1)
	orcaConv(t, orcaHome1, "7a9e0000-0000-4000-8000-0000000000b1", config.Now())
	gemini, root := filepath.Join(os.Getenv("HOME"), ".gemini"), filepath.Dir(filepath.Dir(config.AgyOrcaPattern()))
	for _, d := range []string{gemini, root} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	}
	if _, err := os.ReadDir(root); err == nil {
		t.Skip("this user reads folders without permission (Windows, root)")
	}
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, "The Antigravity CLI log folder "+root+" cannot be read") {
		t.Errorf("rc %d %s", rc, errs)
	}
	if out, _, _ := run(t, "privacy"); !strings.Contains(out, "(0 found now") {
		t.Errorf("the list counted as a home: %s", out)
	}
	// asked for, the standard folder's error is not hidden by an Orca home that can be read
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, errs, rc := run(t, "leak", "--tool", "agy"); rc != 1 || !strings.Contains(errs, "The Antigravity CLI log folder "+config.AgyStandardDir()+" cannot be read") {
		t.Errorf("--tool agy: rc %d %s", rc, errs)
	}
}

// With no Antigravity CLI folder found, --tool agy says where it looked; a folder the user named that is missing is
// an error, however it was named.
func TestAgyFolderMissing(t *testing.T) {
	fixtureEnv(t)
	for _, cmd := range [][]string{{"leak"}, {"drift", "--dry-run"}} {
		if _, errs, rc := run(t, append(cmd, "--tool", "agy")...); rc != 1 || !strings.Contains(errs, "No Antigravity CLI logs at "+config.AgyStandardDir()) {
			t.Errorf("%s --tool agy: rc %d %s", cmd[0], rc, errs)
		}
		none := filepath.Join(t.TempDir(), "none")
		want := "The Antigravity CLI log folder " + none + " does not exist"
		check := func(how string, args ...string) {
			t.Helper()
			if _, errs, rc := run(t, append(cmd, args...)...); rc != 1 || !strings.Contains(errs, want) {
				t.Errorf("%s, %s: rc %d %s", cmd[0], how, rc, errs)
			}
		}
		check("flag", "--agy-dir", none)
		t.Setenv("LEEWAY_AGY_DIR", none)
		check("environment")
		t.Setenv("LEEWAY_AGY_DIR", "")
		writeSettings(t, `{"agy_dir": "`+filepath.ToSlash(none)+`"}`)
		want = "The Antigravity CLI log folder " + filepath.ToSlash(none) + " does not exist"
		check("settings")
		writeSettings(t, `{}`)
	}
}

// Leeway's own judge runs are left out of an Orca home too: by their recorded id, and without it by the judge
// message and the judge folder.
func TestAgyOrcaHomeLeavesJudgeRunsOut(t *testing.T) {
	fixtureEnv(t)
	home := agyFake(t)
	agyOptIn(t)
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	if _, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc != 0 {
		t.Fatalf("judge run: rc %d %s", rc, errs)
	}
	t.Setenv("LEEWAY_AGY_DIR", "")
	orcaConv(t, orcaHome2, "7a9e0000-0000-4000-8000-0000000000b2", config.Now()) // one conversation of the user's
	moved := filepath.Dir(orcaBrain(orcaHome1))
	if err := os.Rename(filepath.Join(home, ".gemini", "antigravity-cli"), moved); err != nil {
		t.Fatal(err)
	}
	if ents, err := os.ReadDir(filepath.Join(moved, "brain")); err != nil || len(ents) != 1 {
		t.Fatalf("the judge run is not in the Orca home: %v %v", ents, err)
	}
	for _, idLog := range []bool{true, false} {
		if !idLog {
			if err := os.Remove(filepath.Join(cache, "drift", "agy-judge.jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		o := logOpts{tool: "agy", cache: cache, refresh: true}
		tb, err := loadTables(&o, config.Now().Add(-400*24*time.Hour), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if got := agyThreads(tb); len(got) != 1 || got["7a9e0000-0000-4000-8000-0000000000b2"] == "" {
			t.Errorf("id log %v: %v", idLog, got)
		}
	}
}

// The "Your setup" rows take the workspace from the database of the home the session was read from, and from the
// session's own conversation, not from a sub-agent's that sorts before it.
func TestAgySetupWorkspaceOfAnOrcaHome(t *testing.T) {
	fixtureEnv(t)
	root := t.TempDir()
	proj, other := filepath.Join(root, "p"), filepath.Join(root, "other")
	for _, d := range []string{filepath.Join(proj, ".git"), filepath.Join(other, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "GEMINI.md"), []byte(strings.Repeat(strings.Repeat("x", 99)+"\n", 300)), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Dir(orcaBrain(orcaHome1))
	agyStoredWorkspace(t, home, "a-child", other)
	agyStoredWorkspace(t, home, "b-session", proj)
	tb := &pipeline.Tables{}
	for _, c := range []string{"a-child", "b-session"} {
		tb.Threads = append(tb.Threads, logs.Thread{Tool: "agy", ThreadID: c, SessionID: logs.Some("b-session"),
			File: filepath.Join(home, "brain", c, ".system_generated", "logs", "transcript_full.jsonl")})
	}
	items := agySetup(tb, []drift.Selected{{Key: "agy:b-session", Tool: "agy", Project: "p"}}, time.Now())
	if len(items) != 1 || items[0].Kind != "rulesize" || items[0].N != 30000 {
		t.Fatalf("rows: %+v", items)
	}
}

// privacy names both places, read or not, and only the folder the user chose when there is one.
func TestAgyOrcaPrivacy(t *testing.T) {
	fixtureEnv(t)
	std, orca := config.AgyStandardDir(), config.AgyOrcaPattern()
	for _, lang := range []string{"en", "ko"} {
		if out, _, _ := run(t, "privacy", "--lang", lang); !strings.Contains(out, std) || !strings.Contains(out, orca) {
			t.Errorf("%s, not read: %s", lang, out)
		}
	}
	orcaConv(t, orcaHome1, "7a9e0000-0000-4000-8000-0000000000b1", config.Now())
	if out, _, _ := run(t, "privacy"); !strings.Contains(out, std+" and "+orca+", the agy homes of the Orca app (1 found now") {
		t.Errorf("read: %s", out)
	}
	if out, _, _ := run(t, "privacy", "--agy-dir", "chosen"); !strings.Contains(out, "(experimental): chosen\n") || strings.Contains(out, orca) {
		t.Errorf("--agy-dir: %s", out)
	}
}

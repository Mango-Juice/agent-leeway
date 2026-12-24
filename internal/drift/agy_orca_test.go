package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

const orcaHomeName = "0123456789abcdef0123456789abcdef"

func saveRun(t *testing.T, brain, conv string, lines ...string) string {
	t.Helper()
	p := filepath.Join(brain, conv, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A judge run saved in one of Orca's agy homes is checked like one in the standard folder: a tool step that may have
// run refuses agy judging, also when the other folder has a copy without that step; with a copy that cannot be read,
// nothing is known of the run.
func TestAgyJudgeRunInAnOrcaHome(t *testing.T) {
	fakeAgy(t)
	std, orca := config.AgyStandardDir(), strings.Replace(config.AgyOrcaPattern(), "*", orcaHomeName, 1)
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	open := []agyLogRec{{AgyCheck: AgyCheck{At: past, Deadline: past, Conversation: "r", Outcome: "started"}}}
	state := func() AgyToolState { return openAgyRuns(open, time.Now())[0].state }

	if got := state(); got != AgyUnknown {
		t.Errorf("no transcript: %v", got)
	}
	inOrca := saveRun(t, orca, "r", cutUser, cutCall)
	if got := state(); got != AgyMayHaveRun {
		t.Errorf("in an Orca home: %v", got)
	}
	inStd := saveRun(t, std, "r", cutUser)
	if got := state(); got != AgyMayHaveRun {
		t.Errorf("in both, the tool step in one: %v", got)
	}
	saveRun(t, orca, "r", cutUser)
	if got := state(); got != AgyClean {
		t.Errorf("in both, no tool step: %v", got)
	}
	for _, shut := range []string{inStd, inOrca, std} {
		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		_, err := os.ReadFile(filepath.Join(std, "r", ".system_generated", "logs", "transcript_full.jsonl"))
		_, err2 := os.ReadFile(inOrca)
		got := state()
		_ = os.Chmod(shut, 0o755)
		if err == nil && err2 == nil {
			t.Skip("this user reads files without permission (Windows, root)")
		}
		if got != AgyUnknown {
			t.Errorf("%s cannot be read: %v", shut, got)
		}
	}
}

// Of a judge run saved in two folders, each sign counts only when both copies have it; with a copy that cannot be
// read, no sign counts. A link to the standard folder is not another copy.
func TestAgyVerifyExcludedEveryCopy(t *testing.T) {
	fakeAgy(t)
	std, orca := config.AgyStandardDir(), strings.Replace(config.AgyOrcaPattern(), "*", orcaHomeName, 1)
	judge := filepath.Join(t.TempDir(), "judge-agy")
	save := func(brain string, signs bool) string {
		text, folder := "x", "/other"
		if signs {
			text, folder = logs.AgyJudgeMarker, filepath.ToSlash(judge)
		}
		if !strings.HasPrefix(folder, "/") {
			folder = "/" + folder
		}
		db := filepath.Join(filepath.Dir(brain), "conversations", "r.db")
		if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db, []byte("file://"+folder+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return saveRun(t, brain, "r", `{"step_index":0,"type":"USER_INPUT","source":"USER_EXPLICIT","content":"<USER_REQUEST>`+text+`</USER_REQUEST>"}`)
	}
	check := func(name string, seen, signs bool) {
		t.Helper()
		c := AgyCheck{Conversation: "r"}
		verifyExcluded(&c, judge)
		if c.TranscriptSeen != seen || c.MarkerCaught != signs || c.FolderCaught != signs {
			t.Errorf("%s: %+v", name, c)
		}
	}
	for _, c := range [][2]bool{{true, true}, {true, false}, {false, true}} {
		save(std, c[0])
		save(orca, c[1])
		check(fmt.Sprint(c), true, c[0] && c[1])
	}
	save(std, true)
	p := save(orca, true)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(p); err != nil { // not on Windows or as root
		check("a copy that cannot be read", false, false)
	}
	if err := os.RemoveAll(filepath.Dir(orca)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(orca), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(std, orca); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	check("a link to the standard folder", true, true)
}

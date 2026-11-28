package pipeline

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// An agy thread with no working folder is named by the workspace agy stored; a working folder always wins.
func TestProjectDirWorkspace(t *testing.T) {
	if got := ProjectOf(projectDir(logs.Thread{Workspace: logs.Some("/w/none-such/trail-planner")})); got != "trail-planner" { // privacy-ok: made-up path
		t.Errorf("%q", got)
	}
	if got := ProjectOf(projectDir(logs.Thread{Cwd: logs.Some("/w/none-such/a"), Workspace: logs.Some("/w/none-such/b")})); got != "a" {
		t.Errorf("%q", got)
	}
	if got := ProjectOf(projectDir(logs.Thread{})); got != "unknown" {
		t.Errorf("%q", got)
	}
}

// From the log to the session: an agy conversation whose transcript gives no folder, with the workspace in its
// database, is a session of that project (not "unknown"), and its working folder stays unset.
func TestAgyWorkspaceNamesSession(t *testing.T) {
	base := t.TempDir()
	ws := filepath.Join(base, "w", "예시", "trail-planner") // privacy-ok: made-up path
	_ = os.MkdirAll(ws, 0o755)
	conv := "7a9e0000-0000-4000-8000-00000000e001"
	d := filepath.Join(base, "brain", conv, ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	_ = os.MkdirAll(filepath.Join(base, "conversations"), 0o755)
	p := filepath.Join(d, "transcript_full.jsonl")
	_ = os.WriteFile(p, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T00:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`+"\n"), 0o644)
	s := filepath.ToSlash(ws)
	if !strings.HasPrefix(s, "/") { // file:///C:/… on Windows
		s = "/" + s
	}
	uri := "file://" + (&url.URL{Path: s}).EscapedPath()
	str := func(tag byte, s string) []byte {
		b := []byte{tag}
		for n := len(s); ; n >>= 7 {
			if n < 0x80 {
				b = append(b, byte(n))
				break
			}
			b = append(b, byte(n&0x7f|0x80))
		}
		return append(b, s...)
	}
	entry := string(append(str(0x0a, uri), str(0x12, uri)...))
	db := append([]byte("SQLite format 3\x00…"), str(0x0a, entry)...)
	db = append(db, str(0x3a, uri)...)
	_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db"), db, 0o644)
	f, err := logs.ParseAgy(p)
	if err != nil {
		t.Fatal(err)
	}
	tb := FromFiles([]*logs.File{f})
	tb.Build()
	if len(tb.Sessions) != 1 || tb.Sessions[0].Project != "trail-planner" || tb.Sessions[0].Cwd.OK {
		t.Fatalf("sessions: %+v", tb.Sessions)
	}
}

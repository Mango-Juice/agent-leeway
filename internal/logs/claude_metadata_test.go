package logs

import (
	"os"
	"path/filepath"
	"testing"
)

// Claude Code's metadata records (data-flow-records, data-flow-incomplete, derived-from, frame-link) are known
// types, and one at the top of a file naming another session (derived-from names where a session came from) does
// not become the file's session id: every testdata transcript, with such records put before its first line, reads
// with the same session id and no unknown record.
func TestClaudeMetadataRecords(t *testing.T) {
	src, err := filepath.Glob(filepath.Join("..", "..", "testdata", "logs", "claude", "*", "*.jsonl"))
	if err != nil || len(src) == 0 {
		t.Fatal("no testdata transcripts", err)
	}
	head := `{"type":"derived-from","v":1,"sessionId":"other-session","sessions":[{"type":"claude_code_session","id":"origin","via":"resume"}]}` + "\n" +
		`{"type":"data-flow-incomplete","v":1,"sessionId":"other-session","codes":[1]}` + "\n" +
		`{"type":"frame-link","sessionId":"other-session","timestamp":"2030-01-01T00:00:00Z","artifactCount":1}` + "\n" +
		`{"type":"data-flow-records","v":1,"sessionId":"other-session","records":[{"response_id":"x","listed":[]}]}` + "\n"
	ids := map[string]bool{}
	for _, p := range src {
		want, err := ParseClaude(p)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		q := filepath.Join(t.TempDir(), filepath.Base(p))
		if err := os.WriteFile(q, append([]byte(head), b...), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ParseClaude(q)
		if err != nil {
			t.Fatal(err)
		}
		if got.Thread.SessionID != want.Thread.SessionID {
			t.Errorf("%s: session id %v, want %v", filepath.Base(p), got.Thread.SessionID, want.Thread.SessionID)
		}
		for k := range got.Stats.Unknown {
			if want.Stats.Unknown[k] != got.Stats.Unknown[k] {
				t.Errorf("%s: unknown %s", filepath.Base(p), k)
			}
		}
		if len(got.Steps) != len(want.Steps) || len(got.Turns) != len(want.Turns) || len(got.Events) != len(want.Events) {
			t.Errorf("%s: %d/%d steps, %d/%d turns, %d/%d events", filepath.Base(p), len(got.Steps), len(want.Steps), len(got.Turns), len(want.Turns), len(got.Events), len(want.Events))
		}
		ids[want.Thread.SessionID.S] = true
	}
	if len(ids) < 2 {
		t.Fatalf("the testdata has %d session ids", len(ids))
	}
}

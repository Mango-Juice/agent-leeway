package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Claude Code's api-request-route and call-started records (2.1.335 and later, 2.1.351 and later) are known types
// and change no number: the Claude Code testdata, with an api-request-route before every assistant line and a
// call-started for each of its tool calls, gives a leak --json byte for byte the same as without them, and no
// note on records of an unknown type.
func TestClaudeRouteAndCallStartedRecords(t *testing.T) {
	fixtureEnv(t)
	src := repo("testdata", "logs", "claude")
	tmp := t.TempDir()
	plain, with := filepath.Join(tmp, "plain"), filepath.Join(tmp, "with")
	routes, starts := 0, 0
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		for _, line := range bytes.SplitAfter(b, []byte("\n")) {
			var o struct {
				Type      string `json:"type"`
				SessionID string `json:"sessionId"`
				Timestamp string `json:"timestamp"`
				Message   struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			var calls []struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			}
			if json.Unmarshal(line, &o) == nil && o.Type == "assistant" {
				route, _ := json.Marshal(map[string]string{"type": "api-request-route", "provider": "anthropic", "credential": "login", "sessionId": o.SessionID, "timestamp": o.Timestamp})
				out.Write(append(route, '\n'))
				routes++
				_ = json.Unmarshal(o.Message.Content, &calls) // a string content has no tool calls
			}
			out.Write(line)
			needNL := len(line) > 0 && line[len(line)-1] != '\n' // the file's last line, without a newline
			for _, c := range calls {
				if c.Type != "tool_use" {
					continue
				}
				if needNL {
					out.WriteByte('\n')
					needNL = false
				}
				cs, _ := json.Marshal(map[string]any{"type": "call-started", "sessionId": o.SessionID, "timestamp": o.Timestamp,
					"toolUseId": c.ID, "name": c.Name, "input": c.Input, "promptUuid": "p", "lastRowUuid": "r"})
				out.Write(append(cs, '\n'))
				starts++
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		for dir, body := range map[string][]byte{plain: b, with: out.Bytes()} {
			q := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(q), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(q, body, 0o600); err != nil {
				return err
			}
			if err := os.Chtimes(q, info.ModTime(), info.ModTime()); err != nil { // both copies keep the testdata's file times, which reports also read
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if routes == 0 || starts == 0 {
		t.Fatalf("added %d api-request-route and %d call-started records; the testdata should give both", routes, starts)
	}
	leak := func(dir string) (string, string) {
		out, errs, rc := run(t, "leak", "--json", "--lang", "en", "--tool", "claude", "--since", "3650d", "--claude-dir", dir, "--cache", filepath.Join(t.TempDir(), "c"))
		if rc != 0 {
			t.Fatalf("%s: rc %d\n%s", dir, rc, errs)
		}
		return out, errs
	}
	// the Claude Code testdata must have no unknown kinds of its own, or the check on the run with the records added
	// could not tell them apart
	const unknownNote = "of a type this version does not know"
	unknownClaude := func(errs string) bool {
		for _, l := range strings.Split(errs, "\n") {
			if strings.Contains(l, unknownNote) && strings.Contains(l, "claude:") {
				return true
			}
		}
		return false
	}
	want, plainErrs := leak(plain)
	got, errs := leak(with)
	if !strings.Contains(plainErrs, unknownNote) { // the testdata's one codex record
		t.Fatalf("no note on unknown records at all, so the check below would pass on any wording:\n%s", plainErrs)
	}
	if unknownClaude(plainErrs) {
		t.Fatalf("the Claude Code testdata has records of an unknown type, so the note cannot be checked:\n%s", plainErrs)
	}
	if got != want {
		t.Errorf("leak --json differs with the records added:\n%s", firstLineDiff(want, got))
	}
	if unknownClaude(errs) {
		t.Errorf("unknown-record note for known types:\n%s", errs)
	}
}

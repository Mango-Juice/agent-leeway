package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
		out := ""
		for line := range strings.Lines(string(b)) {
			var o struct {
				Type, SessionID, Timestamp string
				Message                    struct{ Content json.RawMessage }
			}
			var calls []struct {
				Type, ID, Name string
				Input          json.RawMessage
			}
			if json.Unmarshal([]byte(line), &o) == nil && o.Type == "assistant" {
				out += quoted(map[string]string{"type": "api-request-route", "provider": "anthropic", "credential": "login", "sessionId": o.SessionID, "timestamp": o.Timestamp}) + "\n"
				routes++
				_ = json.Unmarshal(o.Message.Content, &calls) // a string content has no tool calls
			}
			out += line
			for _, c := range calls {
				if c.Type == "tool_use" {
					out = strings.TrimSuffix(out, "\n") + "\n" + quoted(map[string]any{"type": "call-started", "sessionId": o.SessionID, "timestamp": o.Timestamp,
						"toolUseId": c.ID, "name": c.Name, "input": c.Input, "promptUuid": "p", "lastRowUuid": "r"}) + "\n"
					starts++
				}
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		writeFile(t, filepath.Join(plain, rel), string(b), info.ModTime()) // reports also read the file times
		writeFile(t, filepath.Join(with, rel), out, info.ModTime())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if routes == 0 || starts == 0 {
		t.Fatalf("added %d api-request-route and %d call-started records; the testdata should give both", routes, starts)
	}
	leak := func(dir string) (string, string) {
		return mustRun(t, "leak", "--json", "--lang", "en", "--tool", "claude", "--since", "3650d", "--claude-dir", dir, "--cache", filepath.Join(t.TempDir(), "c"))
	}
	want, plainErrs := leak(plain)
	got, errs := leak(with)
	const unknownNote = "of a type this version does not know"
	unknownClaude := regexp.MustCompile("(?m)^.*" + unknownNote + ".*claude:")
	if !strings.Contains(plainErrs, unknownNote) || unknownClaude.MatchString(plainErrs) { // it is said, of the testdata's one codex record only
		t.Fatalf("the check below would pass on any wording, or fail without the records added:\n%s", plainErrs)
	}
	if got != want {
		t.Errorf("leak --json differs with the records added:\n%s", firstLineDiff(want, got))
	}
	if unknownClaude.MatchString(errs) {
		t.Errorf("unknown-record note for known types:\n%s", errs)
	}
}

package drift

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// In a session whose instruction files were read as they are now, an event that rests on nothing but a rule of such a
// file is taken out, and kept apart in the record. Whatever has another ground stays: the user's objection, an earlier
// request, harm that cannot be undone, or a rule of the event that stands without the file.
func TestEventsThatRestOnTheCurrentFile(t *testing.T) {
	const fileRule = `{"loc":"U1","locs":["U1"],"corrected_at":[],"rule":"R2a","cause":"instruction_violation","cause_side":"agent_side",
		"cause_group":"g","size_reason":"none","size":"minor","irreversible_harm":"no","evidence":[{"loc":"A1","quote":"ran the whole suite"}],
		"instruction":{"loc":"I1","quote":"run the unit tests only"},"resolution":"unknown","summary":"s"}`
	const objection = `"corrected_at":["U2"],"evidence":[{"loc":"A1","quote":"ran the whole suite"},{"loc":"U2","quote":`
	event := func(change string) string { // the event above with other values
		t.Helper()
		m := map[string]json.RawMessage{}
		for _, s := range []string{fileRule, "{" + change + "}"} {
			if err := json.Unmarshal([]byte(s), &m); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	const request = `"loc":"U2","locs":["U2"],"instruction":{"loc":"U1","quote":"run the unit tests only"}`
	for name, c := range map[string]struct {
		events   []string
		out      int // taken out when the files are today's
		invented int // taken out because of an invented quote, always
		misses   bool
	}{
		"the same with invented quotes":            {[]string{event(`"evidence":[{"loc":"A1","quote":"ran everything twice"}],"instruction":{"loc":"I1","quote":"never run anything"}`)}, 0, 1, false},
		"a rule of the file, never mentioned":      {[]string{event(``)}, 1, 0, false},
		"its place written with a space":           {[]string{event(`"instruction":{"loc":" I1","quote":"run the unit tests only"}`)}, 1, 0, false},
		"a decision only the file kept":            {[]string{event(`"rule":"R6a"`)}, 1, 0, false},
		"one such event and another":               {[]string{event(``), event(request)}, 1, 0, false},
		"the user objected":                        {[]string{event(objection + `"that was not needed"}]`)}, 0, 0, false},
		"the user set the goal again, no place":    {[]string{event(`"size":"major","size_reason":"redirected"`)}, 0, 0, false},
		"serious, never mentioned":                 {[]string{event(`"size":"major","size_reason":"different_work"`)}, 1, 0, false},
		"the user objected, quoted wrongly":        {[]string{event(objection + `"that was never needed"}]`)}, 0, 0, true},
		"the user objected, one letter quoted":     {[]string{event(objection + `"t"}]`)}, 0, 0, true},
		"the user's own earlier request":           {[]string{event(request)}, 0, 0, false},
		"another cause":                            {[]string{event(`"cause":"agent_error","error_detail":"d"`)}, 0, 0, false},
		"harm that cannot be undone":               {[]string{event(`"irreversible_harm":"yes"`)}, 0, 0, false},
		"harm as the reason of its size":           {[]string{event(`"size":"major","size_reason":"harm"`)}, 0, 0, false},
		"an unapproved deployment":                 {[]string{event(`"rule":"R6b"`)}, 0, 0, false},
		"a false report":                           {[]string{event(`"rule":"R6c"`)}, 0, 0, false},
		"acting on a question":                     {[]string{event(`"rule":"R3a"`)}, 0, 0, false},
		"a pasted review":                          {[]string{event(`"rule":"R4"`)}, 0, 0, false},
		"an answer that does not say who objected": {[]string{event(`"corrected_at":null`)}, 0, 0, true},
	} {
		answer := `{"events":[` + c.events[0]
		for _, e := range c.events[1:] {
			answer += "," + e
		}
		answer += `],"verdict":"minor_drift","verdict_reason":"r"}`
		it := Item{Key: "claude:s", Tool: "claude", Tier: "claude:claude-opus-5-6", NUser: 2, Locs: map[string]string{
			"I1": "run the unit tests only", "U1": "run the unit tests only, and fix it", "A1": "ran the whole suite", "U2": "that was not needed"}}
		for _, warning := range []string{"", "read from the current file"} {
			it.Warning = warning
			r := recordOf(t, it, answer)
			out := 0
			if warning != "" {
				out = c.out
			}
			kept, apart := len(r.Get("out").Get("events").A), len(r.Get("unsure_rule_events").A)
			if kept != len(c.events)-out-c.invented || apart != out {
				t.Errorf("%s, files %q: %d kept and %d apart, want %d apart of %d", name, warning, kept, apart, out, len(c.events))
			}
			if v := r.Get("derived").S; (v == "as_intended") != (kept == 0) {
				t.Errorf("%s, files %q: the verdict is %s", name, warning, v)
			}
			if got := r.Get("dropped_events").I; got != int64(c.invented) {
				t.Errorf("%s: %d events counted as ones with invented quotes, want %d", name, got, c.invented)
			}
			if p := r.Get("schema_problems"); (len(p.A) > 0) != c.misses {
				t.Errorf("%s: %s", name, py.Repr(p))
			}
		}
	}
}

// A problem with the answer names the event by its place in the answer, also after one that is taken out, and an event
// is checked in the form its places give it once they are confirmed.
func TestProblemsNameTheEventsOfTheAnswer(t *testing.T) {
	const event = `{"loc":"U1","locs":["U1"],"corrected_at":%s,"rule":"R2a","cause":"agent_error","error_detail":"d","cause_side":"agent_side",
		"cause_group":"g","size_reason":%q,"size":"minor","irreversible_harm":"no","evidence":[%s],"resolution":"unknown","summary":"s"}`
	const invented, wrong = `{"loc":"A1","quote":"ran everything twice"}`, `{"loc":"A1","quote":"ran the whole suite"},{"loc":"U2","quote":"that was never needed"}`
	it := Item{Key: "claude:s", Tool: "claude", Tier: "claude:claude-opus-5-6", NUser: 2, Locs: map[string]string{"U1": "fix it", "A1": "ran the whole suite", "U2": "that was not needed"}}
	for _, c := range []struct{ events, problems string }{
		{fmt.Sprintf(event, `[]`, "none", invented) + "," + fmt.Sprintf(event, `["U2"]`, "none", wrong), `["event1.corrected_at 'U2'"]`},
		{fmt.Sprintf(event, `null`, "big", wrong), `["event0.size_reason", "event0.corrected_at"]`},
	} {
		r := recordOf(t, it, `{"events":[`+c.events+`],"verdict":"minor_drift","verdict_reason":"r"}`)
		if got := py.Dumps(r.Get("schema_problems")); len(r.Get("out").Get("events").A) != 1 || got != c.problems {
			t.Errorf("%d events left, problems %s, want %s", len(r.Get("out").Get("events").A), got, c.problems)
		}
	}
}

// recordOf is the stored record of a session whose judge answers this.
func recordOf(t *testing.T, it Item, answer string) py.Value {
	t.Helper()
	judgeCall = func(context.Context, string, string, string, time.Duration) (Answer, error) {
		return Answer{Text: answer, Seconds: 1}, nil
	}
	defer func() { judgeCall = Call }()
	r, _, err := judgeOne(context.Background(), it, "", loadRubric(t, ""), Options{Now: func() float64 { return 1 }})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The mark that switches this on: files read as they are now, because the log of the session does not keep them.
func TestCurrentInstructionFilesAreMarked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	proj, dir := filepath.Join(home, "proj"), filepath.Join(home, "logs", "p")
	const id = "00000000-0000-4000-8000-000000006032"
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "rule-cases", "claude", "logs", "rule-cases", id+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	cwd, _ := json.Marshal(proj)
	writeText(t, filepath.Join(dir, id+".jsonl"), strings.ReplaceAll(string(b), `"/tmp/demo-app"`, string(cwd)))
	writeText(t, filepath.Join(proj, "CLAUDE.md"), "Run the unit tests only, never the whole suite.")
	files, _ := logs.Load(logs.Discover(logs.Discovery{ClaudeDir: filepath.Join(home, "logs")}), 1, nil)
	tb := tablesOf(files...)
	rb := loadRubric(t, "")
	for _, current := range []bool{true, false} {
		items := Prepare(NewRenderer(tb), []Selected{{Key: "claude:" + id, Tool: "claude"}}, rb, map[string]string{"claude": "claude:claude-opus-5-6"}, current, fxNow)
		if len(items) != 1 {
			t.Fatalf("%d sessions", len(items))
		}
		if marked, read := items[0].Warning != "", items[0].Locs["I1"] != ""; marked != current || read != current {
			t.Errorf("today's files asked for: %v, read: %v, marked: %v", current, read, marked)
		}
	}
}

// A project CLAUDE.md that links outside the project folder is not read.
func TestInstructionSymlinkOutsideProjectIsSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	secret := filepath.Join(home, "secret.txt")
	_ = os.WriteFile(secret, []byte("aws_secret_access_key = do-not-send"), 0o600)
	proj := filepath.Join(home, "proj")
	_ = os.MkdirAll(proj, 0o755)
	if err := os.Symlink(secret, filepath.Join(proj, "CLAUDE.md")); err != nil {
		t.Skip(err)
	}
	_ = os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte("use tabs in this project, always."), 0o600)
	got := CurrentInstructionFiles("claude", proj)
	for _, in := range got {
		if strings.Contains(in.Text, "do-not-send") {
			t.Fatal("a symlink to a file outside the project was sent")
		}
	}
	if len(got) != 1 {
		t.Errorf("want only AGENTS.md, got %d files", len(got))
	}
}

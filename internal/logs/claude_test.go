package logs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Claude Code's metadata records are known types, and one at the top of a file naming another session (derived-from
// names where a session came from) does not become the file's session id: every testdata transcript, with such records
// put before its first line, reads the same.
func TestClaudeMetadataRecords(t *testing.T) {
	src, err := filepath.Glob(filepath.Join("..", "..", "testdata", "logs", "claude", "*", "*.jsonl"))
	if err != nil || len(src) < 2 {
		t.Fatal("no testdata transcripts", err)
	}
	head := `{"type":"derived-from","v":1,"sessionId":"other-session","sessions":[{"type":"claude_code_session","id":"origin","via":"resume"}]}
{"type":"data-flow-incomplete","v":1,"sessionId":"other-session","codes":[1]}
{"type":"frame-link","sessionId":"other-session","timestamp":"2030-01-01T00:00:00Z","artifactCount":1}
{"type":"data-flow-records","v":1,"sessionId":"other-session","records":[{"response_id":"x","listed":[]}]}
`
	for _, p := range src {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		q := filepath.Join(t.TempDir(), filepath.Base(p))
		writeFile(t, q, append([]byte(head), b...))
		got, want := parse(t, ParseClaude, q), parse(t, ParseClaude, p)
		if got.Thread.SessionID != want.Thread.SessionID {
			t.Errorf("%s: session id %v, want %v", filepath.Base(p), got.Thread.SessionID, want.Thread.SessionID)
		}
		if countsOf(got) != countsOf(want) {
			t.Errorf("%s: %v, want %v", filepath.Base(p), countsOf(got), countsOf(want))
		}
	}
}

// Where a file's session id comes from: a user or assistant record's sessionId first; a file whose turns name none
// takes the first sessionId any record names, so it is not left out.
func TestClaudeSessionIDShapes(t *testing.T) {
	const system, other = `{"type":"system","subtype":"x","sessionId":"S1"}`, `{"type":"derived-from","v":1,"sessionId":"OTHER"}`
	in := func(id string) string { return `,"sessionId":"` + id + `"` }
	u1, a1 := user("do it", in("S1")), `{"type":"assistant","message":{"id":"m1","content":[]}`+in("S1")+`}`
	for name, c := range map[string]struct {
		lines []string
		want  string // "" for none
	}{
		"a summary first, no session id":                      {[]string{`{"type":"summary","summary":"x"}`, u1, a1}, "S1"},
		"a system record first, the same session":             {[]string{system, u1}, "S1"},
		"a metadata record first naming another session":      {[]string{other, u1}, "S1"},
		"the first user without one, the next with it":        {[]string{user("do it"), u1}, "S1"},
		"only the response with it":                           {[]string{user("do it"), a1}, "S1"},
		"two sessions one after the other":                    {[]string{u1, user("do it", in("S2"))}, "S1"},
		"turns without one, a system record with it":          {[]string{system, user("do it"), says("ok")}, "S1"},
		"turns without one, a metadata record naming another": {[]string{other, user("do it"), says("ok")}, "OTHER"},
		"no session id anywhere":                              {[]string{user("do it"), says("ok")}, ""},
	} {
		if got := claudeOf(t, c.lines...).Thread.SessionID; got.S != c.want || got.OK != (c.want != "") {
			t.Errorf("%s: session id %+v, want %q", name, got, c.want)
		}
	}
}

// Output is counted in characters (code points), not bytes.
func TestCodePointLengthsNotBytes(t *testing.T) {
	out := js(strings.Repeat("é", 40001))
	f := claudeOf(t, uses("t", "Bash", `{"command":"cat a"}`), `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":`+out+`}]}}`)
	if f.Calls[0].OutChars != 40001 || f.Calls[0].Kind != "read" {
		t.Errorf("call %+v", f.Calls[0])
	}
}

func TestClaudeModelAndCacheWritesPerResponse(t *testing.T) {
	f := claudeOf(t,
		`{"type":"assistant","message":{"id":"a","model":"claude-haiku-5-5","usage":{"input_tokens":1,"cache_creation_input_tokens":30,"cache_creation":{"ephemeral_5m_input_tokens":10,"ephemeral_1h_input_tokens":20}}}}`,
		`{"type":"assistant","message":{"id":"b","model":"claude-opus-5-5","usage":{"input_tokens":1}}}`)
	if len(f.Steps) != 2 || f.Steps[0].Model.S != "claude-haiku-5-5" || f.Steps[1].Model.S != "claude-opus-5-5" || f.Steps[0].CW5m != 10 || f.Steps[0].CW1h != 20 {
		t.Errorf("%+v", f.Steps)
	}
}

// A call keeps the time of its response, its id and its name; a tool Leeway knows nothing of is its own target.
func TestClaudeCallOfAnyTool(t *testing.T) {
	f := claudeOf(t, `{"type":"assistant","timestamp":"2026-11-20T10:00:00Z","message":{"id":"a","model":"claude-opus-5-5","usage":{"input_tokens":1},"content":[{"type":"tool_use","id":"t1","name":"TodoWrite","input":{}}]}}`)
	if len(f.Calls) != 1 {
		t.Fatalf("%+v", f.Calls)
	}
	if c := f.Calls[0]; c.TS != f.Steps[0].TS || c.TS == NaT || c.CallID.S != "t1" || c.Name.S != "TodoWrite" || c.Target.S != "TodoWrite" || c.Kind != "tool" {
		t.Errorf("%+v", c)
	}
}

// Another model and a person's message can explain a cache reset; a record Claude Code wrote in a model's place, and a
// message no person sent, cannot.
func TestClaudeEvents(t *testing.T) {
	said := func(model string) string {
		return `{"type":"assistant","message":{"id":"` + model + `","model":"` + model + `","usage":{"input_tokens":1}}}`
	}
	f := claudeOf(t, said("claude-opus-5-5"), said("<synthetic>"), said("claude-opus-5-5"),
		`{"type":"user","message":{"role":"user","content":"Done."},"origin":{"kind":"task-notification"}}`, said("claude-haiku-5-5"),
		`{"type":"user","message":{"role":"user","content":"Go on."},"origin":{"kind":"human"}}`)
	var got []string
	for _, e := range f.Events {
		got = append(got, e.Kind)
	}
	if !slices.Equal(got, []string{"model_change", "new_user_turn"}) {
		t.Errorf("%v", got)
	}
}

// The target of a search is its arguments, whatever their order and script; the log cache keeps it.
func TestCallKey(t *testing.T) {
	key := func(args string) string {
		v, err := py.Loads(args)
		if err != nil {
			t.Fatal(err)
		}
		return callKey(v)
	}
	if a, b := key(`{"b":"é","a":1}`), key(`{"a":1,"b":"\u00e9"}`); a != b || a != H(`{"a": 1, "b": "\u00e9"}`) {
		t.Errorf("%s, %s", a, b)
	}
}

// The order of an object's keys makes no difference, also inside a list.
func TestEqualValues(t *testing.T) {
	a, err1 := py.Loads(`[{"b":1,"a":2}]`)
	b, err2 := py.Loads(`[{"a":2,"b":1}]`)
	if err1 != nil || err2 != nil || !equal(a, b) {
		t.Errorf("%v %v: not equal (%v, %v)", a, b, err1, err2)
	}
}

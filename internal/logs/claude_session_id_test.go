package logs

import (
	"os"
	"path/filepath"
	"testing"
)

// Where a Claude Code file's session id comes from, by the shape of the file: a user or assistant record's
// sessionId first; a file whose turns name none takes the first sessionId any record names, so it is not left
// out. Against the parser before metadata records were known, only a metadata record naming another session reads
// differently (it named the file's session then).
func TestClaudeSessionIDShapes(t *testing.T) {
	u := func(sid, uuid, ts string) string {
		s := `{"type":"user","uuid":"` + uuid + `","timestamp":"` + ts + `","cwd":"/w/p","message":{"role":"user","content":"do it"}`
		if sid != "" {
			s += `,"sessionId":"` + sid + `"`
		}
		return s + "}"
	}
	a := func(sid, id, ts string) string {
		s := `{"type":"assistant","timestamp":"` + ts + `","message":{"id":"` + id + `","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}`
		if sid != "" {
			s += `,"sessionId":"` + sid + `"`
		}
		return s + "}"
	}
	const t0, t1 = "2026-01-01T00:00:00Z", "2026-01-01T00:00:01Z"
	system := `{"type":"system","subtype":"x","sessionId":"S1","timestamp":"` + t0 + `"}`
	for _, c := range []struct {
		name  string
		lines []string
		want  string // "" for none
	}{
		{"a summary first, no session id", []string{`{"type":"summary","summary":"x","leafUuid":"l"}`, u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"a system record first, the same session", []string{system, u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"permission-mode first naming another session", []string{`{"type":"permission-mode","permissionMode":"default","sessionId":"OTHER"}`, u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"derived-from first naming another session", []string{`{"type":"derived-from","v":1,"sessionId":"OTHER"}`, u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"an attachment first, the same session", []string{`{"type":"attachment","sessionId":"S1","timestamp":"` + t0 + `","attachment":{}}`, u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"the first user without one, the next with it", []string{u("", "u0", t0), u("S1", "u1", t0), a("S1", "m1", t1)}, "S1"},
		{"two sessions one after the other", []string{u("S1", "u1", t0), a("S1", "m1", t1), u("S2", "u2", "2026-01-02T00:00:00Z"), a("S2", "m2", "2026-01-02T00:00:01Z")}, "S1"},
		{"turns without one, a system record with it", []string{system, u("", "u1", t0), a("", "m1", t1)}, "S1"},
		{"turns without one, a metadata record naming another", []string{`{"type":"derived-from","v":1,"sessionId":"OTHER"}`, u("", "u1", t0), a("", "m1", t1)}, "OTHER"},
		{"no session id anywhere", []string{u("", "u1", t0), a("", "m1", t1)}, ""},
	} {
		p := filepath.Join(t.TempDir(), "s.jsonl")
		b := ""
		for _, l := range c.lines {
			b += l + "\n"
		}
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := ParseClaude(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Thread.SessionID; got.S != c.want || got.OK != (c.want != "") {
			t.Errorf("%s: session id %+v, want %q", c.name, got, c.want)
		}
	}
}

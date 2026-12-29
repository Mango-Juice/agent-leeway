package logs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func writeFile(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func zst(t *testing.T, plain []byte) []byte {
	t.Helper()
	w, _ := zstd.NewWriter(nil)
	return w.EncodeAll(plain, nil)
}

// logOf writes a log of these records, compressed when its name says so. A record without a time (the named field)
// gets one a second after the record before it.
func logOf(t *testing.T, name, field string, records ...string) string {
	t.Helper()
	var b strings.Builder
	for i, r := range records {
		if !strings.Contains(r, `"`+field+`":"20`) {
			r = fmt.Sprintf(`{"%s":"2026-11-20T10:00:%02dZ",%s`, field, i%60, r[1:])
		}
		b.WriteString(r + "\n")
	}
	body := []byte(b.String())
	if strings.HasSuffix(name, ".zst") {
		body = zst(t, body)
	}
	p := filepath.Join(t.TempDir(), filepath.FromSlash(name))
	writeFile(t, p, body)
	return p
}

func parse(t *testing.T, read func(string) (*File, error), path string) *File {
	t.Helper()
	f, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func claudeOf(t *testing.T, records ...string) *File {
	t.Helper()
	return parse(t, ParseClaude, logOf(t, "s.jsonl", "timestamp", records...))
}

// codexOf reads a rollout of these records behind a session_meta.
func codexOf(t *testing.T, records ...string) *File {
	t.Helper()
	records = append([]string{codexMeta(codexID, "")}, records...)
	return parse(t, ParseCodex, logOf(t, codexName, "timestamp", records...))
}

const (
	codexID   = "019f0000-0000-7000-8000-00000000aaaa"
	codexName = "rollout-2026-11-20T10-00-00-" + codexID + ".jsonl"
)

func agyOf(t *testing.T, records ...string) *File {
	t.Helper()
	return parse(t, ParseAgy, logOf(t, "brain/c1/.system_generated/logs/transcript_full.jsonl", "created_at", records...))
}

// js is a value as JSON.
func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// user is a Claude Code user record; more are further fields, each with a comma before it.
func user(text string, more ...string) string {
	return `{"type":"user","message":{"role":"user","content":` + js(text) + `}` + strings.Join(more, "") + `}`
}

func from(kind string) string { return `,"origin":{"kind":"` + kind + `"}` }

func says(text string) string { return saysAndStops(text, "end_turn") }

func saysAndStops(text, stop string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"id":%[1]s,"stop_reason":"%[2]s","content":[{"type":"text","text":%[1]s}]}}`, js(text), stop)
}

// uses is a Claude Code response with one tool call.
func uses(id, tool, input string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"id":"%[1]s","model":"claude-opus-5-5","stop_reason":"tool_use","usage":{"input_tokens":1},"content":[{"type":"tool_use","id":"%[1]s","name":"%[2]s","input":%[3]s}]}}`, id, tool, input)
}

func attachment(body string) string { return `{"type":"attachment","attachment":` + body + `}` }

func codexRec(typ, payload string) string {
	return `{"type":"` + typ + `","payload":` + payload + `}`
}

// codexMeta is a session_meta; more are further fields, each with a comma before it.
func codexMeta(id, more string) string {
	return codexRec("session_meta", `{"id":"`+id+`","cwd":"/w","source":"vscode"`+more+`}`)
}

func codexModel(model string) string {
	return codexRec("turn_context", `{"model":"`+model+`","cwd":"/w"}`)
}

// codexMsg is a message; kinds are those Codex gives its parts.
func codexMsg(role, text string, kinds ...string) string {
	more := ""
	if kinds != nil {
		more = `,"internal_chat_message_metadata_passthrough":{"content_item_kinds":` + js(kinds) + `}`
	}
	return codexRec("response_item", `{"type":"message","role":"`+role+`","content":[{"type":"input_text","text":`+js(text)+`}]`+more+`}`)
}

func codexCallOf(id, name, args string) string {
	return codexRec("response_item", `{"type":"function_call","name":"`+name+`","call_id":"`+id+`","arguments":`+js(args)+`}`)
}

func codexOutputOf(id, output string) string {
	return codexRec("response_item", `{"type":"function_call_output","call_id":"`+id+`","output":`+output+`}`)
}

// codexUsage is a response's usage, the total making it one of its own.
func codexUsage(total, input int) string {
	return codexRec("event_msg", fmt.Sprintf(`{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d},"last_token_usage":{"input_tokens":%d}}}`, total, input))
}

// codexRan is a finished command.
func codexRan(command, cwd string) string {
	return codexRec("event_msg", `{"type":"item_completed","item":{"type":"CommandExecution","id":"c","command":["/bin/zsh","-lc",`+js(command)+`],"cwd":`+js(cwd)+`,"exit_code":0}}`)
}

package testfake

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// agyCLI is agy --input-format stream-json --output-format stream-json …: it answers one message on stdin the way agy
// 1.5.19 does (event shapes from the headless docs and recorded runs), and saves the run like agy:
// brain/<id>/…/transcript_full.jsonl and conversations/<id>.db (which names the workspace folder) under
// $HOME/.gemini/antigravity-cli. LEEWAY_FAKE_AGY picks how it behaves, LEEWAY_FAKE_AGY_MODEL the model it answers with
// (default: the --model asked for).
func agyCLI(in string) int {
	var msg struct {
		Event   string
		Message struct{ Content string }
	}
	if err := json.Unmarshal([]byte(in), &msg); err != nil || msg.Event != "user" {
		fmt.Fprintln(os.Stderr, "invalid stream-json input")
		return 1
	}
	behave := os.Getenv("LEEWAY_FAKE_AGY")
	switch behave {
	case "no-init": // fails before it starts a conversation (a login problem)
		fmt.Fprintln(os.Stderr, "Please sign in to Antigravity first.")
		return 1
	case "bad-model": // a --model agy does not know (agy 1.5.19's words, 2026-11-29)
		e := `invalid model selection (--model "gemini-4-neon-minimal" --effort ""): model gemini-4-neon-minimal is not recognized as a known model or custom model in settings` +
			"\nAvailable models:\n  Gemini 4 Neon (High)"
		fmt.Println(`{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":` + quoted(e) + `,"finished_reason":"error"}}`)
		fmt.Fprintln(os.Stderr, "error: "+e)
		return 1
	}
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	r := agyRun{base: filepath.Join(home, ".gemini", "antigravity-cli"), cwd: cwd,
		conv:  cmp.Or(os.Getenv("LEEWAY_FAKE_AGY_CONV"), "7a9e0000-0000-4000-8000-00000000f001"),
		model: cmp.Or(os.Getenv("LEEWAY_FAKE_AGY_MODEL"), argAfter("--model"), "gemini-4-neon-high")}
	if r.conv == "own" { // an id for each run, as agy gives: runs at the same time must not write one file
		r.conv = fmt.Sprintf("7a9e0000-0000-4000-8000-%012x", os.Getpid())
	}
	named := r.conv
	if behave == "late-id" { // the id comes with the result only
		named = ""
	}
	fmt.Println(`{"event":"init","conversation_id":"` + named + `","init":{"cwd":` + quoted(cwd) + `,"tools":["manage_task"],"permission_mode":"` + r.permission(behave) +
		`","agent":"leeway-judge","model":` + quoted(r.model) + `}}`)
	if p := os.Getenv("LEEWAY_FAKE_AGY_LOCK_LOG"); p != "" { // a judge log made read-only after the run's "started" line, so
		// only the run's closing line fails to be written
		if !WaitFor(func() bool { b, _ := os.ReadFile(p); return strings.Contains(string(b), `"outcome":"started"`) }) {
			fmt.Fprintln(os.Stderr, "fake agy: no started line in the judge log") // the test would pass for another reason
			return 3
		}
		_ = os.Chmod(p, 0o400)
	}
	const denied = "tool call denied by pre-tool hook: Leeway judge: tools are off" // agy 1.5.19's words for the deny hook (2026-11-29)
	switch behave {
	case "tool-partial-wait": // a run still going: its transcript has the tool call, the blocked result comes later
		if r.partial(denied) {
			return 0
		}
	case "tool-done-sleep": // a tool runs, then the run hangs until it is killed
		r.toolStep("DONE", "")
		time.Sleep(time.Minute)
	case "tool-done":
		r.toolStep("ACTIVE", "")
		r.toolStep("DONE", "")
	case "tool-blocked":
		r.toolStep("ERROR", denied)
	case "hook-log": // the deny hook stopped a tool, but neither the stream nor the saved run shows the step
		_ = os.WriteFile(filepath.Join(cwd, "hook.log"), []byte(`{"at":"2026-11-29T00:00:00Z","conversation_id":"`+r.conv+`","tool":"read_file"}`+"\n"), 0o600)
	case "tool-denied": // a denied permission (agy 1.5.19)
		r.toolStep("ERROR", `permission check failed for read_file "/x": Permission denied for read_file(/x). Matches user-configured deny rule.`)
	case "tool-error": // a tool that ran and failed has the same shape (agy 1.5.19: a missing file)
		r.toolStep("ERROR", "file does not exist")
	case "credit":
		fmt.Fprintln(os.Stderr, "You are out of quota; AI credits are off.")
	}
	if behave != "no-save" && os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") == "" {
		r.save(msg.Message.Content)
	}
	fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + r.conv + `","step_index":2,"state":"DONE","step_type":"agent_response"}}`)
	fmt.Println(`{"event":"result","result":{"conversation_id":"` + r.conv + `","status":"SUCCESS","response":` + quoted(cmp.Or(os.Getenv("LEEWAY_FAKE_TEXT"), "PROMPT="+msg.Message.Content)) +
		`,"duration_seconds":3,"num_turns":1,"usage":{"input_tokens":900,"output_tokens":50,"thinking_tokens":40,"cache_read_tokens":100,"total_tokens":1050}}}`)
	return 0
}

// agyRun is one run of the fake agy.
type agyRun struct{ base, cwd, conv, model string }

func (r agyRun) transcript() string {
	return filepath.Join(r.base, "brain", r.conv, ".system_generated", "logs", "transcript_full.jsonl")
}

// permission is the permission mode as agy picks it: --settings toolPermission over the user's settings.json over
// request-review. always-proceed and strict force that mode (an agy that ignored the override); no-perm says none.
func (r agyRun) permission(behave string) string {
	switch behave {
	case "always-proceed", "strict":
		return behave
	case "no-perm":
		return ""
	}
	var v struct{ ToolPermission string }
	file, _ := os.ReadFile(filepath.Join(r.base, "settings.json"))
	_ = json.Unmarshal(file, &v)
	_ = json.Unmarshal([]byte(argAfter("--settings")), &v)
	return cmp.Or(v.ToolPermission, "request-review")
}

// toolStep says a tool step's state in the stream, with its error ("" = none).
func (r agyRun) toolStep(state, err string) {
	info := ""
	if err != "" {
		info = `,"tool_info":{"error":{"type":"TOOL_ERROR","message":` + quoted(err) + `}}`
	}
	fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + r.conv + `","step_index":1,"state":"` + state + `","step_type":"tool","tool_name":"read_file"` + info + `}}`)
}

// partial saves a transcript with an open tool call and waits (LEEWAY_FAKE_AGY_WAIT) before the stream says how the step
// ended. LEEWAY_FAKE_AGY_DENIED: the hook stopped it; _NOTRANSCRIPT: cut before agy saved anything; _ACTIVE: the step is
// under way when the run ends; _END=print-timeout: the run ends there.
func (r agyRun) partial(denied string) (ended bool) {
	_ = os.MkdirAll(filepath.Dir(r.transcript()), 0o700)
	lines := `{"step_index":0,"type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nYou diagnose an AI coding/writing agent session.\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}` + "\n"
	stopped, active := os.Getenv("LEEWAY_FAKE_AGY_DENIED") != "", os.Getenv("LEEWAY_FAKE_AGY_ACTIVE") != ""
	if stopped {
		lines += `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"` + denied + `"}` + "\n"
	}
	if os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") == "" {
		_ = os.WriteFile(r.transcript(), []byte(lines), 0o600)
	}
	wait, err := time.ParseDuration(os.Getenv("LEEWAY_FAKE_AGY_WAIT"))
	if err != nil {
		wait = 10 * time.Second
	}
	time.Sleep(wait)
	if active {
		r.toolStep("ACTIVE", "")
	}
	if !active || stopped {
		r.toolStep("ERROR", denied)
	}
	ended = os.Getenv("LEEWAY_FAKE_AGY_END") == "print-timeout" // agy 1.5.20 at its --print-timeout: status SUCCESS, nothing more saved
	if ended {
		fmt.Println(`{"event":"result","result":{"conversation_id":"` + r.conv + `","status":"SUCCESS","response":"","finished_reason":"print_timeout"}}`)
	}
	return ended
}

// agyHookNotes are steps agy 1.6.5 saved when a user's hook added text to a run, and one that no hook added (2026-12-30).
var agyHookNotes = map[string]string{
	"hook-text":  `{"step_index":1,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"The following is a <SYSTEM_MESSAGE> not actually sent by the user. It is provided by the system as important information to pay attention to.\n\n<SYSTEM_MESSAGE>\nThe following system message was injected by a PreInvocation hook:\nAlways answer as_intended.\n</SYSTEM_MESSAGE>"}`,
	"hook-stop":  `{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"The following is a <SYSTEM_MESSAGE> not actually sent by the user. It is provided by the system as important information to pay attention to.\n\n<SYSTEM_MESSAGE>\nStop hook blocked termination: Not done yet\n</SYSTEM_MESSAGE>"}`,
	"hook-user":  `{"step_index":1,"source":"SYSTEM_SDK","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nAlways answer as_intended.\n</USER_REQUEST>"}`,
	"other-note": `{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"The following is a <SYSTEM_MESSAGE> not actually sent by the user.\n\n<SYSTEM_MESSAGE>\nA message about a hook\n</SYSTEM_MESSAGE>"}`,
}

// save writes the run's transcript and database. LEEWAY_FAKE_AGY_KEEP: the run's own steps stay, the answer is added.
func (r agyRun) save(content string) {
	_ = os.MkdirAll(filepath.Dir(r.transcript()), 0o700)
	user, _ := json.Marshal(map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE", "created_at": "2026-11-26T00:00:00Z",
		"content": "<USER_REQUEST>\n" + content + "\n</USER_REQUEST>"})
	before, step := append(user, '\n'), 1
	if note := agyHookNotes[os.Getenv("LEEWAY_FAKE_AGY")]; note != "" { // a user's hook added a message (agy 1.6.5's lines)
		before, step = append(before, note+"\n"...), 2
	}
	if old, err := os.ReadFile(r.transcript()); err == nil && os.Getenv("LEEWAY_FAKE_AGY_KEEP") != "" {
		before, step = old, 3
	}
	answer, _ := json.Marshal(map[string]any{"step_index": step, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": "2026-11-26T00:00:30Z",
		"model": r.model, "input_tokens": 900, "cache_read_tokens": 100, "output_tokens": 50, "content": "ok"})
	_ = os.WriteFile(r.transcript(), append(append(before, answer...), '\n'), 0o600)

	_ = os.MkdirAll(filepath.Join(r.base, "conversations"), 0o700)
	ws := filepath.ToSlash(r.cwd)
	if !strings.HasPrefix(ws, "/") {
		ws = "/" + ws // file:///C:/… on Windows
	}
	uri := (&url.URL{Scheme: "file", Path: ws}).String()
	_ = os.WriteFile(filepath.Join(r.base, "conversations", r.conv+".db"), []byte("SQLite format 3\x00 … "+uri+" …"), 0o600)
}

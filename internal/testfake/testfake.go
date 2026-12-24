// Package testfake is a stand-in for the judge CLIs in tests (no model calls). Test binaries run it when
// LEEWAY_FAKE_MODE is set: they read {"tier","system","prompt"} (or a CLI's stdin) and answer with
// testdata/judge/<tag>.txt for the "[fx:<tag>]" marker in the prompt (FIXTURE_JUDGE_DIR).
package testfake

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

var tagRE = regexp.MustCompile(`\[fx:(\w+)\]`)

// Main is the fake judge: modes ok (canned answers), echo (returns the prompt), text (a fixed answer file), limit, fail, sleep,
// grandchild (starts a child that hangs, writes its pid to LEEWAY_FAKE_PID), claude-cli and codex-cli
// (the official CLIs' protocols). LEEWAY_FAKE_ARGV records argv.
func Main(mode string) int {
	if p := os.Getenv("LEEWAY_FAKE_ARGV"); p != "" {
		f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, strings.Join(os.Args, "\x00"))
		f.Close()
	}
	if mode == "claude-cli" || mode == "codex-cli" || mode == "agy-cli" { // the CLIs' own help and version output (preflight)
		// LEEWAY_FAKE_VERSION_HOLD=<file>: --version notes <file>.reached, then waits until <file> exists (for up to
		// a minute), so a test can act while a run is checking its judge CLI
		if p := os.Getenv("LEEWAY_FAKE_VERSION_HOLD"); p != "" && strings.Contains(strings.Join(os.Args[1:], " "), "--version") {
			_ = os.WriteFile(p+".reached", []byte("checking"), 0o600)
			WaitFor(func() bool { _, err := os.Stat(p); return err == nil })
		}
		if out, ok := cliInfo(mode, os.Args[1:]); ok {
			fmt.Print(out)
			return 0
		}
	}
	in, _ := readAll(os.Stdin)
	switch mode {
	case "claude-cli": // `claude -p ... --system-prompt-file F` with the prompt on stdin
		sys := ""
		for i, a := range os.Args {
			if a == "--system-prompt-file" && i+1 < len(os.Args) {
				b, _ := os.ReadFile(os.Args[i+1])
				sys = string(b)
			}
		}
		o := &py.Object{}
		o.Set("result", py.String("SYSTEM="+strconv.Itoa(py.Len(sys))+" PROMPT="+in))
		u := &py.Object{}
		u.Set("input_tokens", py.Value{K: py.Int, I: 10})
		u.Set("output_tokens", py.Value{K: py.Int, I: 5})
		o.Set("usage", py.Value{K: py.Obj, O: u})
		mu := &py.Object{}
		mu.Set("claude-opus-5-5", py.Value{K: py.Obj, O: &py.Object{}})
		o.Set("modelUsage", py.Value{K: py.Obj, O: mu})
		fmt.Println(py.Dumps(py.Value{K: py.Obj, O: o}))
		return 0
	case "codex-cli": // `codex exec ... -` with the prompt on stdin, JSONL events on stdout
		// LEEWAY_FAKE_CODEX: shapes recorded from codex-cli 0.169.0 (`codex exec --json`, 2026-11-23)
		notice := `{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Model metadata for ` + "`gpt-6.2-astra`" + ` not found. Defaulting to fallback metadata; this can degrade performance and cause issues."}}`
		switch os.Getenv("LEEWAY_FAKE_CODEX") {
		case "notice-ok":
			fmt.Println(`{"type":"thread.started","thread_id":"t"}`)
			fmt.Println(notice)
			fmt.Println(`{"type":"turn.started"}`)
		case "notice-fail":
			home, _ := os.UserHomeDir()
			for i := 0; i < 20; i++ { // verbose CLI logging: only the last lines reach the diagnostics file
				fmt.Fprintf(os.Stderr, "2026-11-23T00:00:%02dZ DEBUG codex_core: verbose line %d\n", i, i)
			}
			fmt.Fprintln(os.Stderr, "ERROR codex_api: unauthorized for someone@example.com, config at "+home+"/.codex/config.toml")
			fmt.Println(`{"type":"thread.started","thread_id":"t"}`)
			fmt.Println(notice)
			fmt.Println(`{"type":"turn.started"}`)
			fmt.Println(`{"type":"error","message":"Reconnecting... 2/5 (unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses)"}`)
			fmt.Println(`{"type":"item.completed","item":{"id":"item_1","type":"error","message":"Falling back from WebSockets to HTTPS transport. unexpected status 401 Unauthorized"}}`)
			fmt.Println(`{"type":"error","message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses"}`)
			fmt.Println(`{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses"}}`)
			return 1
		case "refuse":
			fmt.Println(`{"type":"turn.started"}`)
			fmt.Println(`{"type":"error","message":"The 'gpt-6.2-astra' model is not supported when using Codex with a ChatGPT account."}`)
			fmt.Println(`{"type":"turn.failed","error":{"message":"The 'gpt-6.2-astra' model is not supported when using Codex with a ChatGPT account."}}`)
			return 1
		case "reroute": // the request was rerouted to another model (an error item, ModelRerouted in codex-rs)
			fmt.Println(`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"model rerouted: gpt-6.2-astra -> gpt-6.2-sol (HighRiskCyberActivity)"}}`)
		case "unauthorized-dotless": // an unrelated failure for a dot-less model id: not a model refusal
			fmt.Println(`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Model metadata for ` + "`gpt-7-astra`" + ` not found. Defaulting to fallback metadata; this can degrade performance and cause issues."}}`)
			fmt.Println(`{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"}}`)
			fmt.Fprintln(os.Stderr, "Model metadata for `gpt-7-astra` not found")
			return 1
		case "tool":
			fmt.Println(`{"type":"item.started","item":{"id":"item_0","type":"command_execution","command":"ls","status":"in_progress"}}`)
		}
		answer := "PROMPT=" + in
		if a := os.Getenv("LEEWAY_FAKE_TEXT"); a != "" {
			answer = a
		}
		fmt.Println(`{"type":"item.completed","item":{"type":"agent_message","text":` + py.Dumps(py.String(answer)) + `}}`)
		fmt.Println(`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":7,"reasoning_output_tokens":3}}`)
		return 0
	case "agy-cli": // agy --input-format stream-json --output-format stream-json …: one message on stdin
		return agyCLI(in)
	case "refuse": // the judge CLI refuses the model (codex-cli 0.171.0 wording, 2026-11-23)
		fmt.Fprintln(os.Stderr, "The 'gpt-6.2-astra' model is not supported when using Codex with a ChatGPT account.")
		return 1
	case "limit":
		fmt.Fprintln(os.Stderr, "Error: rate limit reached (429)")
		return 1
	case "fail":
		fmt.Println("not json")
		return 1
	case "sleep":
		time.Sleep(3 * time.Second)
	case "grandchild":
		c := exec.Command(os.Args[0], "-fake-judge")
		c.Env = append(os.Environ(), "LEEWAY_FAKE_MODE=hang", "LEEWAY_CLI_ARGS=")
		_ = c.Start()
		if p := os.Getenv("LEEWAY_FAKE_PID"); p != "" {
			_ = os.WriteFile(p, []byte(strconv.Itoa(c.Process.Pid)), 0o600)
		}
		time.Sleep(60 * time.Second)
	case "hang":
		time.Sleep(120 * time.Second)
		return 0
	}
	req, err := py.Loads(in)
	if err != nil {
		return 3
	}
	prompt := req.Get("prompt").S
	tag := "none"
	if m := tagRE.FindStringSubmatch(prompt); m != nil {
		tag = m[1]
	}
	text := `{"events": [], "verdict": "as_intended"}`
	if b, err := os.ReadFile(filepath.Join(os.Getenv("FIXTURE_JUDGE_DIR"), tag+".txt")); err == nil {
		text = string(b)
	}
	if mode == "echo" { // returns the prompt so tests can check it survived unchanged
		text = prompt
	}
	if mode == "text" { // returns the file LEEWAY_FAKE_TEXT and records the request in LEEWAY_FAKE_REQ
		b, _ := os.ReadFile(os.Getenv("LEEWAY_FAKE_TEXT"))
		text = string(b)
		if p := os.Getenv("LEEWAY_FAKE_REQ"); p != "" {
			f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			fmt.Fprintln(f, in)
			f.Close()
		}
	}
	o := &py.Object{}
	o.Set("text", py.String(text))
	u := &py.Object{}
	for _, kv := range []struct {
		k string
		v int64
	}{{"input", 3000}, {"cache_read", 100}, {"cache_write", 0}, {"output", 400}} {
		u.Set(kv.k, py.Value{K: py.Int, I: kv.v})
	}
	o.Set("usage", py.Value{K: py.Obj, O: u})
	fmt.Println(py.Dumps(py.Value{K: py.Obj, O: o}))
	return 0
}

func readAll(f *os.File) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1<<16)
	for {
		n, err := f.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String(), nil
		}
	}
}

// cliInfo answers --version, --help, exec --help and features list like the tested CLIs, minus the flag
// named in LEEWAY_FAKE_DROP (to test the preflight refusing an older CLI).
func cliInfo(mode string, args []string) (string, bool) {
	drop := os.Getenv("LEEWAY_FAKE_DROP")
	keep := func(lines ...string) string {
		var out []string
		for _, l := range lines {
			if drop == "" || !strings.Contains(l, drop) {
				out = append(out, l)
			}
		}
		return strings.Join(out, "\n") + "\n"
	}
	a := strings.Join(args, " ")
	switch {
	case mode == "agy-cli" && strings.Contains(a, "--version"):
		v := "1.5.19"
		if e := os.Getenv("LEEWAY_FAKE_AGY_VERSION"); e != "" {
			v = e
		}
		if p := os.Getenv("LEEWAY_FAKE_AGY_VFILE"); p != "" { // the version after the first --version (an update mid-run)
			if _, err := os.Stat(p); err == nil {
				v = "1.5.20"
			}
			_ = os.WriteFile(p, []byte("x"), 0o600)
		}
		return v + "\n", true
	case mode == "agy-cli" && strings.Contains(a, "--help"):
		return keep("  --input-format", "  --output-format", "  --model", "  --agent", "  --disable-slash-commands", "  --settings", "  --print-timeout"), true
	case strings.Contains(a, "--version"):
		if mode == "claude-cli" {
			return "2.1.329 (Claude Code)\n", true
		}
		if v := os.Getenv("LEEWAY_FAKE_CODEX_VERSION"); v != "" {
			return v + "\n", true
		}
		return "codex-cli 0.171.0\n", true
	case mode == "claude-cli" && strings.Contains(a, "--help"):
		return keep("  -p, --print", "  --model <model>", "  --output-format <format>", "  --tools <tools...>", "  --restricted", "  --safe-mode",
			"  --strict-mcp-config", "  --disable-slash-commands", "  --permission-prompts <target>", "  --no-session-persistence",
			"  --system-prompt-file <file>"), true
	case mode == "codex-cli" && strings.Contains(a, "exec --help"):
		return keep("  -m, --model <MODEL>", "  -c, --config <key=value>", "      --disable <FEATURE>", "      --ephemeral", "      --skip-git-repo-check",
			"      --ignore-user-config", "      --ignore-rules", "  -s, --sandbox <SANDBOX_MODE>", "      --json", "  -C, --cd <DIR>"), true
	case mode == "codex-cli" && strings.Contains(a, "debug models") && os.Getenv("LEEWAY_FAKE_CATALOG") == "offline":
		if strings.Contains(a, "--bundled") { // no account list, but the bundled list names the default
			return `{"models":[{"slug":"gpt-6.1-terra","display_name":"GPT-6.1 Terra","visibility":"list","priority":1}]}` + "\n", true
		}
		return "Error: could not refresh the model list\n", true
	case mode == "codex-cli" && strings.Contains(a, "debug models"):
		// the shape of `codex debug models` (codex-cli 0.171.0, 2026-11-23), cut to the fields read;
		// LEEWAY_FAKE_CATALOG=no-astra leaves GPT-6.2-Astra out (an account without access)
		models := []string{`{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list","priority":1}`,
			`{"slug":"gpt-6.2-astra","display_name":"GPT-6.2-Astra","visibility":"list","priority":2}`,
			`{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide","priority":4}`}
		if os.Getenv("LEEWAY_FAKE_CATALOG") == "no-astra" {
			models = append(models[:1], models[2:]...)
		}
		return `{"models":[` + strings.Join(models, ",") + `]}` + "\n", true
	case mode == "codex-cli" && strings.Contains(a, "features list"):
		var lines []string
		for _, f := range []string{"shell_tool", "unified_exec", "view_image", "apps", "plugins", "remote_plugin", "hooks", "memories", "multi_agent",
			"image_generation", "browser_use", "computer_use", "skill_search", "tool_suggest", "goals"} {
			lines = append(lines, f+"   stable   true")
		}
		return keep(lines...), true
	}
	return "", false
}

// agyCLI answers one stream-json message the way agy 1.5.19 does (event shapes from the headless docs and recorded
// runs), and saves the run like agy: brain/<id>/…/transcript_full.jsonl and conversations/<id>.db (which names the
// workspace folder) under $HOME/.gemini/antigravity-cli. LEEWAY_FAKE_AGY: tool-done, tool-blocked, credit,
// always-proceed, strict, no-perm, no-save, tool-done-sleep (a tool runs, then the run hangs until it is killed), no-init
// (fails before any conversation). LEEWAY_FAKE_AGY_LOCK_LOG: a judge log made read-only after the run's "started"
// line. LEEWAY_FAKE_AGY_MODEL: the model the run answers with (default: the --model asked
// for).
func agyCLI(in string) int {
	var msg struct {
		Event   string `json:"event"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(in)), &msg); err != nil || msg.Event != "user" {
		fmt.Fprintln(os.Stderr, "invalid stream-json input")
		return 1
	}
	conv := "7a9e0000-0000-4000-8000-00000000f001"
	switch c := os.Getenv("LEEWAY_FAKE_AGY_CONV"); c {
	case "":
	case "own": // an id for each run, as agy gives: runs at the same time must not write one file
		conv = fmt.Sprintf("7a9e0000-0000-4000-8000-%012x", os.Getpid())
	default:
		conv = c
	}
	behave := os.Getenv("LEEWAY_FAKE_AGY")
	if behave == "no-init" { // fails before it starts a conversation (a login problem)
		fmt.Fprintln(os.Stderr, "Please sign in to Antigravity first.")
		return 1
	}
	if behave == "bad-model" { // a --model agy does not know (agy 1.5.19's words, 2026-11-29)
		e := `invalid model selection (--model "gemini-4-neon-minimal" --effort ""): model gemini-4-neon-minimal is not recognized as a known model or custom model in settings`
		fmt.Println(`{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":` + py.Dumps(py.String(e+"\nAvailable models:\n  Gemini 4 Neon (High)")) + `,"finished_reason":"error"}}`)
		fmt.Fprintln(os.Stderr, "error: "+e+"\nAvailable models:\n  Gemini 4 Neon (High)")
		return 1
	}
	cwd, _ := os.Getwd()
	// the permission mode as agy picks it: --settings toolPermission over the user's settings.json over
	// request-review; always-proceed forces it (an agy that ignored the override), strict reports another mode
	perm := "request-review"
	home0, _ := os.UserHomeDir()
	if b, err := os.ReadFile(filepath.Join(home0, ".gemini", "antigravity-cli", "settings.json")); err == nil {
		var v struct {
			P string `json:"toolPermission"`
		}
		if json.Unmarshal(b, &v) == nil && v.P != "" {
			perm = v.P
		}
	}
	for i, a := range os.Args {
		if a == "--settings" && i+1 < len(os.Args) {
			var v struct {
				P string `json:"toolPermission"`
			}
			if json.Unmarshal([]byte(os.Args[i+1]), &v) == nil && v.P != "" {
				perm = v.P
			}
		}
	}
	switch behave {
	case "always-proceed", "strict":
		perm = behave
	case "no-perm": // the run says no mode
		perm = ""
	}
	model, answered := "", "gemini-4-neon-high"
	for i, a := range os.Args {
		if a == "--model" && i+1 < len(os.Args) {
			answered = os.Args[i+1]
		}
	}
	if m := os.Getenv("LEEWAY_FAKE_AGY_MODEL"); m != "" {
		answered = m
	}
	model = `,"model":` + py.Dumps(py.String(answered))
	fmt.Println(`{"event":"init","conversation_id":"` + conv + `","init":{"cwd":` + py.Dumps(py.String(cwd)) + `,"tools":["manage_task"],"permission_mode":"` + perm + `","agent":"leeway-judge"` + model + `}}`)
	if p := os.Getenv("LEEWAY_FAKE_AGY_LOCK_LOG"); p != "" { // once Leeway has written the run's "started" line, the
		// judge log turns read-only, so only the run's closing line fails to be written
		if !WaitFor(func() bool { b, _ := os.ReadFile(p); return strings.Contains(string(b), `"outcome":"started"`) }) {
			fmt.Fprintln(os.Stderr, "fake agy: no started line in the judge log") // the test would pass for another reason
			os.Exit(3)
		}
		_ = os.Chmod(p, 0o400)
	}
	switch behave {
	case "tool-partial-wait": // a run still going: its transcript has the tool call, the blocked result comes later
		home, _ := os.UserHomeDir()
		d := filepath.Join(home, ".gemini", "antigravity-cli", "brain", conv, ".system_generated", "logs")
		_ = os.MkdirAll(d, 0o700)
		lines := `{"step_index":0,"type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n` +
			`You diagnose an AI coding/writing agent session.\n</USER_REQUEST>"}` + "\n" + `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}` + "\n"
		if os.Getenv("LEEWAY_FAKE_AGY_DENIED") != "" { // the call's result says the hook stopped it
			lines += `{"step_index":2,"type":"GENERIC","status":"ERROR","error":"tool call denied by pre-tool hook: Leeway judge: tools are off"}` + "\n"
		}
		if os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") == "" { // else cut before agy saved anything
			_ = os.WriteFile(filepath.Join(d, "transcript_full.jsonl"), []byte(lines), 0o600)
		}
		os.Stdout.Sync()
		wait := 10 * time.Second
		if v, err := time.ParseDuration(os.Getenv("LEEWAY_FAKE_AGY_WAIT")); err == nil {
			wait = v
		}
		time.Sleep(wait)
		if os.Getenv("LEEWAY_FAKE_AGY_ACTIVE") != "" { // the tool step is under way when the run ends
			fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"read_file"}}`)
		}
		if os.Getenv("LEEWAY_FAKE_AGY_ACTIVE") == "" || os.Getenv("LEEWAY_FAKE_AGY_DENIED") != "" {
			fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ERROR","step_type":"tool","tool_name":"read_file","tool_info":{"error":{"type":"TOOL_ERROR","message":"tool call denied by pre-tool hook: Leeway judge: tools are off"}}}}`)
		}
		if os.Getenv("LEEWAY_FAKE_AGY_END") == "print-timeout" { // agy 1.5.20 at its --print-timeout: status SUCCESS, nothing more saved
			fmt.Println(`{"event":"result","result":{"conversation_id":"` + conv + `","status":"SUCCESS","response":"","finished_reason":"print_timeout"}}`)
			return 0
		}
	case "tool-done-sleep":
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"DONE","step_type":"tool","tool_name":"read_file"}}`)
		os.Stdout.Sync()
		if p := os.Getenv("LEEWAY_FAKE_AGY_MARK"); p != "" { // the tool step is out: a test may end the run now
			_ = os.WriteFile(p, []byte("tool done"), 0o600)
		}
		time.Sleep(time.Minute)
	case "tool-done":
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"read_file"}}`)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"DONE","step_type":"tool","tool_name":"read_file"}}`)
	case "tool-blocked": // agy 1.5.19's words for the deny hook (2026-11-29)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ERROR","step_type":"tool","tool_name":"read_file","tool_info":{"error":{"type":"TOOL_ERROR","message":"tool call denied by pre-tool hook: Leeway judge: tools are off"}}}}`)
	case "tool-denied": // a denied permission (agy 1.5.19)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ERROR","step_type":"tool","tool_name":"read_file","tool_info":{"error":{"type":"TOOL_ERROR","message":"permission check failed for read_file \"/x\": Permission denied for read_file(/x). Matches user-configured deny rule."}}}}`)
	case "tool-error": // a tool that ran and failed has the same shape (agy 1.5.19: a missing file)
		fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":1,"state":"ERROR","step_type":"tool","tool_name":"read_file","tool_info":{"error":{"type":"TOOL_ERROR","message":"file does not exist"}}}}`)
	case "credit":
		fmt.Fprintln(os.Stderr, "You are out of quota; AI credits are off.")
	}
	answer := "PROMPT=" + msg.Message.Content
	if a := os.Getenv("LEEWAY_FAKE_TEXT"); a != "" {
		answer = a
	}
	if behave != "no-save" && os.Getenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT") == "" {
		home, _ := os.UserHomeDir()
		base := filepath.Join(home, ".gemini", "antigravity-cli")
		d := filepath.Join(base, "brain", conv, ".system_generated", "logs")
		_ = os.MkdirAll(d, 0o700)
		u, _ := json.Marshal(map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE", "created_at": "2026-11-26T00:00:00Z",
			"content": "<USER_REQUEST>\n" + msg.Message.Content + "\n</USER_REQUEST>"})
		r, _ := json.Marshal(map[string]any{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": "2026-11-26T00:00:30Z",
			"model": answered, "input_tokens": 900, "cache_read_tokens": 100, "output_tokens": 50, "content": "ok"})
		tr := filepath.Join(d, "transcript_full.jsonl")
		if old, err := os.ReadFile(tr); err == nil && os.Getenv("LEEWAY_FAKE_AGY_KEEP") != "" { // the run's own steps stay, the answer is added
			r, _ = json.Marshal(map[string]any{"step_index": 3, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": "2026-11-26T00:00:30Z",
				"model": answered, "input_tokens": 900, "cache_read_tokens": 100, "output_tokens": 50, "content": "ok"})
			_ = os.WriteFile(tr, append(old, append(r, '\n')...), 0o600)
		} else {
			_ = os.WriteFile(tr, append(append(u, '\n'), append(r, '\n')...), 0o600)
		}
		_ = os.MkdirAll(filepath.Join(base, "conversations"), 0o700)
		ws := filepath.ToSlash(cwd)
		if !strings.HasPrefix(ws, "/") {
			ws = "/" + ws // file:///C:/… on Windows
		}
		uri := (&url.URL{Scheme: "file", Path: ws}).String() // a file URI, escaped as one
		_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db"), []byte("SQLite format 3\x00 … "+uri+" …"), 0o600)
	}
	fmt.Println(`{"event":"step_update","step_update":{"conversation_id":"` + conv + `","step_index":2,"state":"DONE","step_type":"agent_response"}}`)
	fmt.Println(`{"event":"result","result":{"conversation_id":"` + conv + `","status":"SUCCESS","response":` + py.Dumps(py.String(answer)) +
		`,"duration_seconds":3,"num_turns":1,"usage":{"input_tokens":900,"output_tokens":50,"thinking_tokens":40,"cache_read_tokens":100,"total_tokens":1050}}}`)
	return 0
}

// WaitFor polls cond every 10 ms for up to a minute (a slow machine's bound, not a sleep) and says whether it held.
func WaitFor(cond func() bool) bool {
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// QuickExit makes the processes a test starts (fake CLIs and the CLI under test, all copies of the test binary)
// end without the race detector's one-second pause at exit (GORACE atexit_sleep_ms, 1000 by default), which
// made a race run of the cli and drift tests spend most of its time waiting. A GORACE the caller set that
// already names atexit_sleep_ms is kept. It changes nothing outside race builds.
func QuickExit() {
	if g := os.Getenv("GORACE"); !strings.Contains(g, "atexit_sleep_ms") {
		os.Setenv("GORACE", strings.TrimSpace(g+" atexit_sleep_ms=0"))
	}
}

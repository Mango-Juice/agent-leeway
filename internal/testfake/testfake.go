// Package testfake is a stand-in for the judge CLIs in tests (no model calls). Test binaries run it when
// LEEWAY_FAKE_MODE is set: they read {"tier","system","prompt"} (or a CLI's stdin) and answer with
// testdata/judge/<tag>.txt for the "[fx:<tag>]" marker in the prompt (FIXTURE_JUDGE_DIR).
package testfake

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var tagRE = regexp.MustCompile(`\[fx:(\w+)\]`)

// Main is the fake judge: modes ok (canned answers), echo (returns the prompt), text (the file LEEWAY_FAKE_TEXT), limit,
// fail, sleep, grandchild (starts a child that hangs, writes its pid to LEEWAY_FAKE_PID), and claude-cli, codex-cli and
// agy-cli (the official CLIs' protocols). LEEWAY_FAKE_ARGV records argv.
func Main(mode string) int {
	if p := os.Getenv("LEEWAY_FAKE_ARGV"); p != "" {
		appendLine(p, strings.Join(os.Args, "\x00"))
	}
	if strings.HasSuffix(mode, "-cli") {
		// LEEWAY_FAKE_VERSION_HOLD=<file>: --version notes <file>.reached, then waits until <file> exists, so a test can
		// act while a run is checking its judge CLI
		if p := os.Getenv("LEEWAY_FAKE_VERSION_HOLD"); p != "" && slices.Contains(os.Args[1:], "--version") {
			_ = os.WriteFile(p+".reached", []byte("checking"), 0o600)
			WaitFor(func() bool { _, err := os.Stat(p); return err == nil })
		}
		if out, ok := cliInfo(mode, strings.Join(os.Args[1:], " ")); ok {
			fmt.Println(out)
			return 0
		}
	}
	stdin, _ := io.ReadAll(os.Stdin)
	in := string(stdin)
	switch mode {
	case "claude-cli":
		return claudeCLI(in)
	case "codex-cli":
		return codexCLI(in)
	case "agy-cli":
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
	var req struct{ Prompt string }
	if json.Unmarshal(stdin, &req) != nil {
		return 3
	}
	tag := "none"
	if m := tagRE.FindStringSubmatch(req.Prompt); m != nil {
		tag = m[1]
	}
	text := `{"events": [], "verdict": "as_intended"}`
	if b, err := os.ReadFile(filepath.Join(os.Getenv("FIXTURE_JUDGE_DIR"), tag+".txt")); err == nil {
		text = string(b)
	}
	switch mode {
	case "echo":
		text = req.Prompt
	case "text": // LEEWAY_FAKE_REQ records the request
		b, _ := os.ReadFile(os.Getenv("LEEWAY_FAKE_TEXT"))
		text = string(b)
		if p := os.Getenv("LEEWAY_FAKE_REQ"); p != "" {
			appendLine(p, in)
		}
	}
	fmt.Println(`{"text": ` + quoted(text) + `, "usage": {"input": 3000, "cache_read": 100, "cache_write": 0, "output": 400}}`)
	return 0
}

func appendLine(path, line string) {
	f, _ := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	defer f.Close()
	fmt.Fprintln(f, line)
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// argAfter is the value of a flag on the command line ("" when it is not there).
func argAfter(flag string) string {
	if i := slices.Index(os.Args, flag); i >= 0 && i+1 < len(os.Args) {
		return os.Args[i+1]
	}
	return ""
}

// claudeCLI is `claude -p ... --system-prompt-file F` with the prompt on stdin.
func claudeCLI(in string) int {
	system, _ := os.ReadFile(argAfter("--system-prompt-file"))
	fmt.Println(`{"result": ` + quoted(fmt.Sprintf("SYSTEM=%d PROMPT=%s", len([]rune(string(system))), in)) +
		`, "usage": {"input_tokens": 10, "output_tokens": 5}, "modelUsage": {"claude-opus-5-5": {}}}`)
	return 0
}

// codexCLI is `codex exec ... -` with the prompt on stdin and JSONL events on stdout. LEEWAY_FAKE_CODEX: shapes recorded
// from codex-cli 0.169.0 (`codex exec --json`, 2026-11-23).
func codexCLI(in string) int {
	errorItem := func(msg string) string {
		return `{"type":"item.completed","item":{"id":"item_0","type":"error","message":` + quoted(msg) + `}}`
	}
	noMetadata := func(model string) string {
		return errorItem("Model metadata for `" + model + "` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.")
	}
	say := func(events ...string) { fmt.Println(strings.Join(events, "\n")) }
	const started, turn = `{"type":"thread.started","thread_id":"t"}`, `{"type":"turn.started"}`
	switch os.Getenv("LEEWAY_FAKE_CODEX") {
	case "notice-ok":
		say(started, noMetadata("gpt-6.2-astra"), turn)
	case "notice-fail":
		home, _ := os.UserHomeDir()
		for i := 0; i < 20; i++ { // verbose CLI logging: only the last lines reach the diagnostics file
			fmt.Fprintf(os.Stderr, "2026-11-23T00:00:%02dZ DEBUG codex_core: verbose line %d\n", i, i)
		}
		fmt.Fprintln(os.Stderr, "ERROR codex_api: unauthorized for someone@example.com, config at "+home+"/.codex/config.toml")
		const unauthorized = "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses"
		say(started, noMetadata("gpt-6.2-astra"), turn,
			`{"type":"error","message":"Reconnecting... 2/5 (`+unauthorized+`)"}`,
			errorItem("Falling back from WebSockets to HTTPS transport. unexpected status 401 Unauthorized"),
			`{"type":"error","message":"`+unauthorized+`"}`,
			`{"type":"turn.failed","error":{"message":"`+unauthorized+`"}}`)
		return 1
	case "refuse":
		const refused = `The 'gpt-6.2-astra' model is not supported when using Codex with a ChatGPT account.`
		say(turn, `{"type":"error","message":"`+refused+`"}`, `{"type":"turn.failed","error":{"message":"`+refused+`"}}`)
		return 1
	case "reroute": // the request was rerouted to another model (ModelRerouted in codex-rs)
		say(errorItem("model rerouted: gpt-6.2-astra -> gpt-6.2-sol (HighRiskCyberActivity)"))
	case "unauthorized-dotless": // an unrelated failure for a dot-less model id: not a model refusal
		say(noMetadata("gpt-7-astra"), `{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header"}}`)
		fmt.Fprintln(os.Stderr, "Model metadata for `gpt-7-astra` not found")
		return 1
	case "tool":
		say(`{"type":"item.started","item":{"id":"item_0","type":"command_execution","command":"ls","status":"in_progress"}}`)
	}
	say(`{"type":"item.completed","item":{"type":"agent_message","text":`+quoted(cmp.Or(os.Getenv("LEEWAY_FAKE_TEXT"), "PROMPT="+in))+`}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":7,"reasoning_output_tokens":3}}`)
	return 0
}

// cliInfo answers --version, --help, exec --help, debug models and features list like the tested CLIs, minus the flag
// named in LEEWAY_FAKE_DROP (to test the preflight refusing an older CLI).
func cliInfo(mode, args string) (string, bool) {
	keep := func(lines ...string) (string, bool) {
		if drop := os.Getenv("LEEWAY_FAKE_DROP"); drop != "" {
			lines = slices.DeleteFunc(lines, func(l string) bool { return strings.Contains(l, drop) })
		}
		return strings.Join(lines, "\n"), true
	}
	is := func(m, command string) bool { return mode == m && strings.Contains(args, command) }
	switch {
	case is("agy-cli", "--version"):
		v := cmp.Or(os.Getenv("LEEWAY_FAKE_AGY_VERSION"), "1.5.19")
		if p := os.Getenv("LEEWAY_FAKE_AGY_VFILE"); p != "" { // the version after the first --version (an update mid-run)
			if _, err := os.Stat(p); err == nil {
				v = "1.5.20"
			}
			_ = os.WriteFile(p, []byte("x"), 0o600)
		}
		return v, true
	case is("claude-cli", "--version"):
		return "2.1.329 (Claude Code)", true
	case is("codex-cli", "--version"):
		return cmp.Or(os.Getenv("LEEWAY_FAKE_CODEX_VERSION"), "codex-cli 0.171.0"), true
	case is("agy-cli", "--help"):
		return keep("  --input-format", "  --output-format", "  --model", "  --agent", "  --disable-slash-commands", "  --settings", "  --print-timeout")
	case is("claude-cli", "--help"):
		return keep("  -p, --print", "  --model <model>", "  --output-format <format>", "  --tools <tools...>", "  --restricted", "  --safe-mode",
			"  --strict-mcp-config", "  --disable-slash-commands", "  --permission-prompts <target>", "  --no-session-persistence",
			"  --system-prompt-file <file>")
	case is("codex-cli", "exec --help"):
		return keep("  -m, --model <MODEL>", "  -c, --config <key=value>", "      --disable <FEATURE>", "      --ephemeral", "      --skip-git-repo-check",
			"      --ignore-user-config", "      --ignore-rules", "  -s, --sandbox <SANDBOX_MODE>", "      --json", "  -C, --cd <DIR>")
	case is("codex-cli", "features list"):
		return keep("shell_tool   stable   true", "unified_exec   stable   true", "view_image   stable   true", "apps   stable   true",
			"plugins   stable   true", "remote_plugin   stable   true", "hooks   stable   true", "memories   stable   true", "multi_agent   stable   true",
			"image_generation   stable   true", "browser_use   stable   true", "computer_use   stable   true", "skill_search   stable   true",
			"tool_suggest   stable   true", "goals   stable   true")
	case is("codex-cli", "debug models"):
		// the shape of `codex debug models` (codex-cli 0.171.0, 2026-11-23), cut to the fields read
		sol, astra := `{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list","priority":1}`, `,{"slug":"gpt-6.2-astra","display_name":"GPT-6.2-Astra","visibility":"list","priority":2}`
		switch os.Getenv("LEEWAY_FAKE_CATALOG") {
		case "offline":
			if !strings.Contains(args, "--bundled") {
				return "Error: could not refresh the model list", true
			}
			return `{"models":[{"slug":"gpt-6.1-terra","display_name":"GPT-6.1 Terra","visibility":"list","priority":1}]}`, true
		case "no-astra": // an account without access
			astra = ""
		}
		return `{"models":[` + sol + astra + `,{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide","priority":4}]}`, true
	}
	return "", false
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

// QuickExit makes the processes a test starts (copies of the test binary) end without the race detector's one-second
// pause at exit (GORACE atexit_sleep_ms), in which a race run of the cli and drift tests spent most of its time.
func QuickExit() {
	if g := os.Getenv("GORACE"); !strings.Contains(g, "atexit_sleep_ms") {
		os.Setenv("GORACE", strings.TrimSpace(g+" atexit_sleep_ms=0"))
	}
}

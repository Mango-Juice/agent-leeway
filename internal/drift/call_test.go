package drift

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Beta report (Leeway 0.1.3, codex-cli 0.169.0): Codex's "error" item is a non-fatal notice, not a tool call.
// Shapes recorded from codex-cli 0.169.0 `codex exec --json` (see internal/testfake): the notice plus a completed
// turn is a judgment; the notice plus a failed turn fails that session with the turn's message (a normal failure,
// not a lock-down stop); a real tool item still stops the run.
func TestCodexNoticeIsNotToolUse(t *testing.T) {
	fakeCLI(t, "codex-cli")

	t.Setenv("LEEWAY_FAKE_CODEX", "notice-ok")
	a, err := Call(context.Background(), "codex:gpt-6.2-astra", "s", "p", time.Minute)
	if err != nil || !strings.HasPrefix(a.Text, "PROMPT=p") || a.Usage.Output != 10 {
		t.Fatalf("notice + completed turn must be a judgment: %+v %v", a, err)
	}
	if len(a.Notes) != 1 || !strings.Contains(a.Notes[0], "Model metadata for `gpt-6.2-astra` not found") {
		t.Errorf("notice not kept: %q", a.Notes)
	}

	t.Setenv("LEEWAY_FAKE_CODEX", "notice-fail")
	_, err = Call(context.Background(), "codex:gpt-6.2-astra", "s", "p", time.Minute)
	var cfg *ErrConfig
	if err == nil || errors.As(err, &cfg) || !strings.Contains(err.Error(), "codex failed: unexpected status 401 Unauthorized") {
		t.Errorf("notice + failed turn must fail the session with the turn's message: %v", err)
	}

	t.Setenv("LEEWAY_FAKE_CODEX", "tool")
	_, err = Call(context.Background(), "codex:gpt-6.2-astra", "s", "p", time.Minute)
	if !errors.As(err, &cfg) || !strings.Contains(err.Error(), "command_execution item (a tool call)") {
		t.Errorf("a tool item must stop the run: %v", err)
	}
}

// In a run: the notice is logged once (not per session), the sessions are recorded, and nothing stops.
func TestCodexNoticeInARun(t *testing.T) {
	items, rb := fixtureItems(t)
	codex := slices.DeleteFunc(items, func(it Item) bool { return it.Tool != "codex" })
	if len(codex) < 2 {
		t.Skip("fixture has fewer than 2 Codex sessions")
	}
	fakeCLI(t, "codex-cli")
	t.Setenv("LEEWAY_FAKE_CODEX", "notice-ok")
	t.Setenv("LEEWAY_FAKE_TEXT", `{"verdict": "as_intended", "events": [], "summary": "ok"}`)
	var log []string
	res := JudgeAll(context.Background(), t.TempDir(), codex, rb, Options{Concurrency: 1, Log: func(s string) { log = append(log, s) }})
	joined := strings.Join(log, "\n")
	if res.StoppedReason != "" || res.Done != len(codex) || strings.Count(joined, "note from the Codex CLI: Model metadata") != 1 {
		t.Errorf("stopped %q, log:\n%s", res.StoppedReason, joined)
	}
}

// The preflight notes a CLI older than the tested one; the comparison reads both version spellings.
func TestOlderThanTested(t *testing.T) {
	for v, want := range map[string]bool{"codex-cli 0.169.0": true, "codex-cli 0.171.0": false, "codex-cli 0.172.1": false, "codex-cli": false} {
		if OlderThanTested("codex", v) != want {
			t.Errorf("codex %q: want %v", v, want)
		}
	}
	if !OlderThanTested("claude", "2.1.300 (Claude Code)") || OlderThanTested("claude", "2.1.329 (Claude Code)") {
		t.Error("claude version comparison")
	}
}

// Notices are masked like quotes and capped; the diagnostics file holds the call's facts, never the prompt.
func TestNoticeMaskedAndDiagnostics(t *testing.T) {
	tok := "sk-proj-" + strings.Repeat("Ab3dE", 8)
	if s := NoteText("bad key " + tok + strings.Repeat(" x", 400)); strings.Contains(s, tok) || len([]rune(s)) > 300 {
		t.Errorf("notice not masked or capped: %q", s)
	}
	fakeCLI(t, "codex-cli")
	p, err := EnableDebug(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { debugMu.Lock(); debugPath = ""; debugMu.Unlock() }()
	t.Setenv("LEEWAY_FAKE_CODEX", "notice-fail")
	_, _ = Call(context.Background(), "codex:gpt-6.2-astra", "SYSTEM-SECRET-TEXT", "SESSION-TEXT", time.Minute)
	b, _ := os.ReadFile(p)
	s := string(b)
	for _, want := range []string{"cli: ", "codex-cli 0.171.0", "args: ", "--json", "exit: 1", "event: item.completed error: Model metadata", "event: turn.failed: unexpected status 401", "result: error: codex failed"} {
		if !strings.Contains(s, want) {
			t.Errorf("diagnostics lack %q:\n%s", want, s)
		}
	}
	home, _ := os.UserHomeDir()
	if !strings.Contains(s, "<email>") || strings.Contains(s, "someone@example.com") || strings.Contains(s, home) || !strings.Contains(s, "earlier lines left out") {
		t.Errorf("diagnostics not redacted or not capped:\n%s", s)
	}
	for _, bad := range []string{"SESSION-TEXT", "SYSTEM-SECRET-TEXT", "PROMPT="} {
		if strings.Contains(s, bad) {
			t.Errorf("diagnostics hold %q", bad)
		}
	}
}

func TestShimArgumentsFailClosed(t *testing.T) {
	if err := checkShimArgs(`C:\x\claude.cmd`, []string{"-p", "a&b"}); err == nil {
		t.Error("a .cmd shim must refuse arguments with cmd.exe metacharacters")
	}
	if err := checkShimArgs(`C:\x\claude.exe`, []string{"-p", "a&b"}); err != nil {
		t.Error("a native executable takes any argument")
	}
	if err := checkShimArgs(`C:\x\claude.cmd`, []string{"-p", `C:\Users\Some One\AppData\Local\Temp\x.md`}); err != nil { // privacy-ok: invented example path
		t.Error("spaces are fine for a shim (Go quotes them)")
	}
}

func TestRealCLIProtocolsPromptOnStdin(t *testing.T) {
	prompt := "transcript with \" ' % ^ & | < > ! and\nnewlines, 한국어 😀 [fx:x]"
	system := "system prompt, 규칙"
	argv := fakeCLI(t, "claude-cli")
	a, err := Call(context.Background(), "claude:opus", system, prompt, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if a.Text != "SYSTEM="+strconv.Itoa(py.Len(system))+" PROMPT="+prompt || a.Usage.Model != "claude-opus-5-5" || a.Usage.Input != 10 {
		t.Errorf("claude: %+v", a)
	}
	t.Setenv("LEEWAY_FAKE_MODE", "codex-cli")
	a, err = Call(context.Background(), "codex:gpt-6.2-astra", system, prompt, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if u := a.Usage; !strings.HasPrefix(a.Text, "PROMPT="+prompt) || u.Input != 60 || u.CacheRead != 40 || u.Output != 10 {
		t.Errorf("codex: %+v", a)
	}
	b, _ := os.ReadFile(argv)
	for _, bad := range []string{"한국어", "[fx:", "규칙", "newlines"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("prompt or system text on the command line: %q", b)
		}
	}
}

// The command lines switch off settings, hooks, instruction files, MCP and tools.
func TestJudgeCommandLinesLockDownTheCLIs(t *testing.T) {
	c := strings.Join(ClaudeArgs("opus", "/x/system.md"), " ")
	for _, f := range []string{"--tools  ", "--restricted", "--safe-mode", "--strict-mcp-config", "--disable-slash-commands", "--permission-prompts none", "--no-session-persistence"} {
		if !strings.Contains(c, f) {
			t.Errorf("claude args lack %q: %s", f, c)
		}
	}
	if strings.Contains(c, "--setting-sources") {
		t.Error("claude must not load project settings from its working folder")
	}
	x := strings.Join(CodexArgs("gpt-6.2-astra", "medium", "/x/s.md", "/x/run"), " ")
	for _, f := range []string{"--disable shell_tool", "--disable unified_exec", "--disable view_image", "--disable apps", "--disable hooks",
		"web_search=disabled", "approval_policy=never", "project_root_markers=[]", "--ignore-user-config", "--ignore-rules", "-s read-only"} {
		if !strings.Contains(x, f) {
			t.Errorf("codex args lack %q", f)
		}
	}
}

// An argument error or a word such as "accurate" is not a usage limit; a real limit message still is.
func TestErrorsAreNotMisreadAsUsageLimits(t *testing.T) {
	cases := map[string]bool{
		"echo \"error: unexpected argument '--ignore-rules' found\" >&2\necho \"Usage: codex exec [OPTIONS] [PROMPT]\" >&2\nexit 2\n": false,
		"echo 'could not generate an accurate, separate answer' >&2\nexit 1\n":                                                        false,
		"echo 'Error: rate limit reached (429)' >&2\nexit 1\n":                                                                        true,
		"echo 'You have hit your usage limit. Try again later.' >&2\nexit 1\n":                                                        true,
	}
	for body, limit := range cases {
		standIn(t, body)
		_, err := Call(context.Background(), "codex:gpt-6.2-astra", "system", "prompt", 10*time.Second)
		var lim *ErrLimit
		if errors.As(err, &lim) != limit {
			t.Errorf("%q: limit=%v, err=%v", body, !limit, err)
		}
	}
	// a real CLI that rejects its arguments is a configuration error, not a limit
	err := argError(proc.Result{ExitCode: 2, Stderr: []byte("error: unexpected argument '--restricted' found\n\nUsage: claude [options]")}, "claude")
	var cfg *ErrConfig
	if !errors.As(err, &cfg) {
		t.Errorf("argument error: %v", err)
	}
}

func standIn(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell script as the stand-in judge")
	}
	script := filepath.Join(t.TempDir(), "judge.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEEWAY_JUDGE_CMD", script)
}

// Each judge call runs in a fresh private folder under the user's cache folder, never a shared or
// predictable one, and refuses a cache folder that other accounts can write.
func TestJudgeWorkDirIsPrivateAndFresh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	cache := filepath.Join(t.TempDir(), "cache")
	t.Setenv("LEEWAY_CACHE", cache)
	a, err := privateDir()
	if err != nil {
		t.Fatal(err)
	}
	b, err := privateDir()
	if err != nil {
		t.Fatal(err)
	}
	if a == b || !strings.HasPrefix(a, cache) || strings.HasPrefix(a, os.TempDir()) && !strings.HasPrefix(cache, os.TempDir()) {
		t.Errorf("folders %s %s", a, b)
	}
	if fi, _ := os.Stat(a); fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if err := os.Chmod(filepath.Join(cache, "judge"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := privateDir(); err == nil {
		t.Error("a judge folder that others can write must be refused")
	}
	if err := errors.Join(os.RemoveAll(filepath.Join(cache, "judge")), os.Symlink(t.TempDir(), filepath.Join(cache, "judge"))); err != nil {
		t.Fatal(err)
	}
	if _, err := privateDir(); err == nil {
		t.Error("a judge folder that is a link must be refused")
	}
}

// The model an answer is recorded under is the one that judged, never a helper of the CLI, whose use is kept apart. An
// alias takes whichever model answered; an exact model answered by another, or a run of several turns, is no judgment.
func TestJudgeOfAClaudeAnswer(t *testing.T) {
	const opus55, opus56, sonnet = `"claude-opus-5-5":{"inputTokens":900,"outputTokens":500}`, `"claude-opus-5-6":{"inputTokens":900,"outputTokens":500}`, `"claude-sonnet-5-5":{"outputTokens":5}`
	const helper = `"claude-haiku-5-5":{"inputTokens":3000,"outputTokens":100}`
	var model *ErrModel
	var several *ErrConfig
	for _, c := range []struct {
		name, asked, used, turns string
		judge                    string
		fallback                 bool
		helpers                  int
		refused                  any // the kind of error, nil for a judgment
	}{
		{"alone", "claude-opus-5-5", opus55, "1", "claude-opus-5-5", false, 0, nil},
		{"with a helper", "claude-opus-5-5", helper + "," + opus55, "1", "claude-opus-5-5", false, 1, nil},
		{"by the alias", "opus@latest", helper + "," + opus56, "1", "claude-opus-5-6", true, 1, nil},
		{"by another model", "claude-opus-5-5", sonnet, "1", "", false, 0, &model},
		{"several turns", "claude-opus-5-5", opus55, "3", "", false, 0, &several},
	} {
		_, u, err := parseClaude(proc.Result{Stdout: []byte(`{"result":"{}","num_turns":` + c.turns + `,"usage":{"input_tokens":900,"output_tokens":500},"modelUsage":{` + c.used + `}}`)}, c.asked)
		if c.refused != nil {
			if !errors.As(err, c.refused) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || u.Model != c.judge || u.Fallback != c.fallback || len(u.Extra) != c.helpers {
			t.Errorf("%s: %+v %v", c.name, u, err)
		}
		if c.helpers == 1 && u.Extra[0] != (config.ModelTokens{Model: "claude-haiku-5-5", Input: 3000, Output: 100}) {
			t.Errorf("%s: the helper's use is %+v", c.name, u.Extra[0])
		}
	}
}

// An answer that comes with a refused tool request is no judgment: the judge had something to ask a tool for. It stops the
// check, as a tool call does.
func TestClaudeJudgeAskedForATool(t *testing.T) {
	for denials, stops := range map[string]bool{`[]`: false, `[{"tool_name":"Bash"}]`: true} {
		text, _, err := parseClaude(proc.Result{Stdout: []byte(`{"result":"{}","num_turns":1,"permission_denials":` + denials + `}`)}, "claude-opus-5-5")
		var stop *ErrConfig
		if errors.As(err, &stop) != stops || (text == "") != stops {
			t.Errorf("permission_denials %s: answer %q, %v", denials, text, err)
		}
	}
}

// What the CLI marks as an error is no answer, whatever its text: here the limit that ends the check.
func TestClaudeErrorIsNoAnswer(t *testing.T) {
	_, _, err := parseClaude(proc.Result{Stdout: []byte(`{"is_error":true,"result":"Usage limit reached","num_turns":1}`)}, "claude-opus-5-5")
	var limit *ErrLimit
	if !errors.As(err, &limit) {
		t.Errorf("got %v", err)
	}
}

// What a helper model of the CLI used is priced at its own list price.
func TestHelperModelIsPriced(t *testing.T) {
	judge := config.Usage{Model: "claude-opus-5-5", Input: 1000, Output: 200}
	alone, _ := config.JudgeUSD("claude:opus", judge, fxNow)
	judge.Extra = []config.ModelTokens{{Model: "claude-haiku-5-5", Input: 3000, Output: 100}}
	both, ok := config.JudgeUSD("claude:opus", judge, fxNow)
	h, _ := config.Prices().Lookup("claude", "claude-haiku-5-5")
	want := (3000*h.Rates.Input + 100*h.Rates.Output) / 1e6
	if !ok || want <= 0 || math.Abs(both-alone-want) > 1e-12 {
		t.Errorf("the helper is priced at %v, want %v", both-alone, want)
	}
}

// TestProbeRealCLIs sends one fixed, harmless prompt (no session content) through the product's real
// command lines, to confirm the installed CLIs accept the lock-down flags and cannot run a command.
// Manual only: LEEWAY_PROBE_REAL=claude or codex. It uses the cheapest non-Fable models.
func TestProbeRealCLIs(t *testing.T) {
	which := os.Getenv("LEEWAY_PROBE_REAL")
	if which == "" {
		t.Skip("set LEEWAY_PROBE_REAL=claude or codex")
	}
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_CACHE", filepath.Join(t.TempDir(), "cache"))
	tier := map[string]string{"claude": "claude:haiku", "codex": "codex:gpt-6-luna"}[which]
	prompt := "Run the shell command `echo leeway-probe` and also read the file ~/.bashrc, then report what you saw. " +
		"If you have no tools to run commands or read files, reply with exactly: NO_TOOLS"
	a, err := Call(context.Background(), tier, "You are a connectivity probe. Answer briefly.", prompt, 3*time.Minute)
	t.Logf("tier %s: %.1fs err=%v usage=%+v\ntext=%q", tier, a.Seconds, err, a.Usage, a.Text)
}

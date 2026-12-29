package drift

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// ClaudeArgs is the `claude -p` command line (no prompt text). Enforced by the CLI:
//   - --tools "": no built-in tools (no shell, file, web or edit tools);
//   - --restricted: user, project and local settings files are ignored (no hooks or permissions from them),
//     command-running tools and WebFetch are removed, file tools are confined to the working folder;
//   - --safe-mode: CLAUDE.md files, skills, plugins, hooks, MCP servers and custom agents are not loaded;
//   - --strict-mcp-config with no --mcp-config: no MCP servers;
//   - --disable-slash-commands; --permission-prompts none: anything that would ask is denied;
//   - --no-session-persistence: the judge session is not saved.
//
// No --fallback-model: the CLI would switch models silently mid-run, and a judge model is only changed with the
// user's consent (judges.go).
//
// Requires Claude Code 2.1.259 or later (--permission-prompts); an older CLI rejects the flags and the run stops.
func ClaudeArgs(model, systemFile string) []string {
	return []string{"-p", "--model", model, "--output-format", "json", "--tools", "", "--restricted", "--safe-mode",
		"--strict-mcp-config", "--disable-slash-commands", "--permission-prompts", "none", "--no-session-persistence", "--system-prompt-file", systemFile}
}

// aliasModel says whether a judge model name is an alias the CLI resolves itself ("opus@latest", "default",
// a bare family name), not an exact model id.
func aliasModel(m string) bool {
	return strings.HasSuffix(m, "@latest") || m == "default" || !strings.Contains(m, "-")
}

// parseClaude reads `claude -p --output-format json`. judgeModel is the price-table id of the chosen judge (e.g.
// claude-opus-5-5): the record names that model, and any other model in modelUsage (the CLI's own helper calls)
// is kept as Extra usage and priced separately, so the "judged by" line never names a helper model.
func parseClaude(r proc.Result, judgeModel string) (string, config.Usage, error) {
	var none config.Usage
	d, _ := py.Loads(py.DecodeBytes(r.Stdout))
	if d.K != py.Obj {
		if e := argError(r, "claude"); e != nil {
			return "", none, e
		}
		return "", none, classify("claude error: " + py.Head(trimmed(r.Stderr), 200))
	}
	if d.Get("is_error").Truthy() || !d.Get("result").Truthy() {
		msg := d.Get("result").Or(d.Get("subtype")).Or(py.String(trimmed(r.Stderr)))
		return "", none, classify("claude error: " + py.Head(py.PyStr(msg), 200))
	}
	// with no tools the judge answers in one turn; anything else means a tool was used or asked for
	if n := num(d.Get("num_turns")); n > 1 {
		return "", none, &ErrConfig{Msg: fmt.Sprintf("the Claude judge took %v turns although tools are off; stopped", n)}
	}
	if len(listOf(d.Get("permission_denials"))) > 0 {
		return "", none, &ErrConfig{Msg: "the Claude judge asked to use a tool although tools are off; stopped"}
	}
	model, helpers, fallback, err := judgeAndHelpers(d.Get("modelUsage"), judgeModel)
	if err != nil {
		return "", none, err
	}
	u, cc := d.Get("usage"), d.Get("usage").Get("cache_creation")
	return py.PyStr(d.Get("result")), config.Usage{Input: num(u.Get("input_tokens")), CacheRead: num(u.Get("cache_read_input_tokens")),
		CacheWrite: num(u.Get("cache_creation_input_tokens")), CacheWrite5m: num(cc.Get("ephemeral_5m_input_tokens")),
		CacheWrite1h: num(cc.Get("ephemeral_1h_input_tokens")), Output: num(u.Get("output_tokens")), Model: model, Extra: helpers, Fallback: fallback}, nil
}

// judgeAndHelpers tells the model that judged from the CLI's helper models in an answer's modelUsage. fallback says
// that asked is an alias and model is what it stood for: of the models reported, the one with the most output.
func judgeAndHelpers(modelUsage py.Value, asked string) (model string, helpers []config.ModelTokens, fallback bool, err error) {
	if modelUsage.K != py.Obj {
		return "", nil, false, nil
	}
	var judge, others []string // names; the judge's model can be reported under several
	main := 0
	for i, name := range modelUsage.O.Keys {
		if asked != "" && strings.HasPrefix(name, asked) {
			judge = append(judge, name)
			continue
		}
		e := modelUsage.O.Vals[i]
		helpers = append(helpers, config.ModelTokens{Model: name, Input: num(e.Get("inputTokens")), CacheRead: num(e.Get("cacheReadInputTokens")),
			CacheWrite: num(e.Get("cacheCreationInputTokens")), Output: num(e.Get("outputTokens"))})
		others = append(others, name)
		if n := len(helpers) - 1; helpers[n].Output > helpers[main].Output {
			main = n
		}
	}
	switch {
	case len(judge) > 0 || len(helpers) == 0:
		return strings.Join(judge, ","), helpers, false, nil
	case !aliasModel(asked): // an exact model was asked for and another answered: a model change
		return "", nil, false, &ErrModel{Msg: "the Claude CLI answered with " + strings.Join(others, ",") + " instead of " + asked}
	}
	model = helpers[main].Model
	return model, slices.Delete(helpers, main, main+1), true, nil
}

// claudeEvents is the non-content part of `claude -p --output-format json` for the diagnostics file.
func claudeEvents(r proc.Result) []string {
	d, _ := py.Loads(py.DecodeBytes(r.Stdout))
	if d.K != py.Obj {
		return []string{"no JSON on stdout"}
	}
	e := fmt.Sprintf("type=%s subtype=%s is_error=%v num_turns=%s", d.Get("type").S, d.Get("subtype").S, d.Get("is_error").Truthy(), py.PyStr(d.Get("num_turns")))
	if pd := d.Get("permission_denials"); pd.K == py.Arr {
		e += fmt.Sprintf(" permission_denials=%d", len(pd.A))
	}
	if mu := d.Get("modelUsage"); mu.K == py.Obj {
		e += " models=" + strings.Join(mu.O.Keys, ",")
	}
	out := []string{e}
	if d.Get("is_error").Truthy() {
		out = append(out, "error: "+NoteText(py.PyStr(d.Get("result"))))
	}
	return out
}

// codexDisabled are Codex features that give the model a tool or load outside configuration
// (`codex features list`; docs: learn.chatgpt.com config reference, read 2026-11-22).
var codexDisabled = []string{"shell_tool", "unified_exec", "view_image", "apps", "plugins", "remote_plugin", "hooks", "memories",
	"multi_agent", "image_generation", "browser_use", "computer_use", "skill_search", "tool_suggest", "goals"}

// CodexArgs is the `codex exec` command line (no prompt text). Enforced by the CLI: the features above are off
// (no shell or exec tool, no image viewing, apps, plugins, hooks, memories or sub-agents), web search is
// disabled, user config, rules and project config are not loaded (an empty folder that is not a trusted
// project is the working root, and it is its own project root so no AGENTS.md is found above it), the sandbox
// is read-only and approvals are never asked. parseCodex also fails the call if any tool item appears anyway.
func CodexArgs(model, effort, systemFile, dir string) []string {
	args := []string{"exec"}
	if model != "" { // "" = the CLI's own default model
		args = append(args, "-m", model)
	}
	args = append(args, "-c", "model_reasoning_effort="+effort, "-c", "model_instructions_file="+systemFile,
		"-c", "web_search=disabled", "-c", "approval_policy=never", "-c", "project_root_markers=[]")
	for _, f := range codexDisabled {
		args = append(args, "--disable", f)
	}
	return append(args, "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules", "-s", "read-only", "--json", "-C", dir, "-")
}

// codexSuffix is appended to the Codex judge's input. It is a part of what the judge reads (TaskRevision).
const codexSuffix = "\n\nDo not use tools; answer with the JSON directly."

// codexAllowedItems are the only items a judge without tools may produce. An "error" item is the CLI's own
// non-fatal notice (codex-rs exec_events.rs: config warnings, deprecation notices, model reroutes, transport
// fallbacks): not a tool call, so it is kept as a note and the turn decides the outcome. Every other item
// (command_execution, file_change, mcp_tool_call, web_search, todo_list, or anything new) stops the run.
var codexAllowedItems = map[string]bool{"agent_message": true, "reasoning": true, "error": true}

// codexEvent is one line of `codex exec --json`.
type codexEvent struct {
	py.Value
	typ, item, text string // the event's type, its item's type, and an error's message as shown
}

func codexStream(r proc.Result) []codexEvent {
	var out []codexEvent
	for _, line := range strings.Split(py.DecodeBytes(r.Stdout), "\n") {
		v, _ := py.Loads(strings.TrimSuffix(line, "\r"))
		if v.K != py.Obj {
			continue
		}
		e := codexEvent{Value: v, typ: v.Get("type").S}
		if strings.HasPrefix(e.typ, "item.") {
			e.item = v.Get("item").Get("type").S
		}
		switch {
		case e.item == "error":
			e.text = NoteText(v.Get("item").Get("message").S)
		case e.failed():
			e.text = NoteText(py.PyStr(v.Get("message").Or(v.Get("error").Get("message")).Or(v.Get("error"))))
		}
		out = append(out, e)
	}
	return out
}

func (e codexEvent) failed() bool { return e.typ == "error" || e.typ == "turn.failed" }

// parseCodex reads `codex exec --json`: the answer, the usage, and the CLI's notices (error items).
func parseCodex(r proc.Result, model string) (text string, usage config.Usage, notes []string, err error) {
	done, problem := false, ""
	for _, e := range codexStream(r) {
		if strings.HasPrefix(e.typ, "item.") && !codexAllowedItems[e.item] {
			return "", config.Usage{}, notes, &ErrConfig{Msg: "the Codex judge produced a " + e.item + " item (a tool call) although tools are off; stopped, nothing recorded"}
		}
		switch {
		case e.typ == "item.completed" && e.item == "error":
			notes = append(notes, e.text)
		case e.typ == "item.completed" && e.item == "agent_message":
			text = e.Get("item").Get("text").S
		case e.failed():
			problem = e.text
		case e.typ == "turn.completed":
			u := e.Get("usage")
			done = true
			usage = config.Usage{Input: num(u.Get("input_tokens")) - num(u.Get("cached_input_tokens")), CacheRead: num(u.Get("cached_input_tokens")),
				CacheWrite: num(u.Get("cache_write_input_tokens")), Output: num(u.Get("output_tokens")) + num(u.Get("reasoning_output_tokens")), Model: model}
		}
	}
	if done {
		return text, usage, notes, nil
	}
	if err := argError(r, "codex"); err != nil {
		return "", usage, notes, err
	}
	switch stderr := trimmed(r.Stderr); {
	case problem != "":
		err = classify("codex failed: " + problem)
	case len(notes) > 0: // no turn result: the CLI's own last notice is the best explanation
		err = classify("codex failed: " + notes[len(notes)-1])
	case stderr != "":
		err = errors.New("codex failed: " + NoteText(py.Tail(stderr, 300)))
	default:
		err = fmt.Errorf("codex failed: exit status %d, no message", r.ExitCode)
	}
	return "", usage, notes, err
}

// codexEvents lists the output's event types for the diagnostics file, with the messages of errors and
// error items; never the answer or reasoning text.
func codexEvents(r proc.Result) []string {
	var out []string
	for _, e := range codexStream(r) {
		s := e.typ
		if strings.HasPrefix(e.typ, "item.") {
			s += " " + e.item
		}
		if e.item == "error" || e.failed() {
			s += ": " + e.text
		}
		out = append(out, s)
	}
	return out
}

// TestedCLIs are the judge CLI versions the lock-down flags were checked against (one real probe call each).
var TestedCLIs = map[string]string{"claude": "2.1.329 (Claude Code)", "codex": "codex-cli 0.171.0", "agy": AgyTested}

// claudeNeeds are the flags ClaudeArgs relies on, as `claude --help` spells them.
var claudeNeeds = [][]string{{"--print"}, {"--model"}, {"--output-format"}, {"--tools"}, {"--restricted"}, {"--safe-mode"},
	{"--strict-mcp-config"}, {"--disable-slash-commands"}, {"--permission-prompts"}, {"--no-session-persistence"},
	{"--system-prompt-file", "--system-prompt[-file]"}}

// codexNeeds are the flags CodexArgs relies on, as `codex exec --help` spells them.
var codexNeeds = [][]string{{"--model"}, {"--config"}, {"--disable"}, {"--ephemeral"}, {"--skip-git-repo-check"}, {"--ignore-user-config"},
	{"--ignore-rules"}, {"--sandbox"}, {"--json"}, {"--cd"}}

var (
	preflightMu   sync.Mutex
	preflightDone = map[string]preflightResult{}
)

type preflightResult struct {
	version string
	err     error
}

// Preflight checks, without any model call, that a judge CLI is installed and supports every flag the
// lock-down needs (from its --help output, and for Codex `codex features list`), and returns its version.
// A missing flag is an error naming it: the judge is never run with a weaker command line.
func Preflight(provider string) (string, error) {
	if c := JudgeCmd(); c != "" {
		return "LEEWAY_JUDGE_CMD", nil
	}
	preflightMu.Lock()
	defer preflightMu.Unlock()
	if r, ok := preflightDone[provider]; ok {
		return r.version, r.err
	}
	v, err := preflight(provider)
	preflightDone[provider] = preflightResult{v, err}
	return v, err
}

func runText(exe string, args ...string) (string, error) {
	dir, err := privateDir()
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	r, err := proc.Run(context.Background(), exe, args, dir, nil, nil, 30*time.Second)
	if err != nil {
		return "", err
	}
	return py.DecodeBytes(r.Stdout) + "\n" + py.DecodeBytes(r.Stderr), nil
}

func preflight(provider string) (string, error) {
	exe, err := Resolve(provider)
	if err != nil {
		return "", &ErrConfig{Msg: fmt.Sprintf("the %s CLI was not found", provider)}
	}
	vtext, err := runText(exe, "--version")
	if err != nil {
		return "", &ErrConfig{Msg: fmt.Sprintf("%s --version failed: %v", provider, err)}
	}
	version := firstLine(vtext)
	helpArgs, needs := []string{"--help"}, claudeNeeds
	switch provider {
	case "codex":
		helpArgs, needs = []string{"exec", "--help"}, codexNeeds
	case "agy":
		needs = agyNeeds
	}
	help, err := runText(exe, helpArgs...)
	if err != nil {
		return version, &ErrConfig{Msg: fmt.Sprintf("%s %s failed: %v", provider, strings.Join(helpArgs, " "), err)}
	}
	for _, spellings := range needs {
		if !slices.ContainsFunc(spellings, func(s string) bool { return strings.Contains(help, s) }) {
			return version, &ErrConfig{Msg: fmt.Sprintf("%s %s does not support %s, which the judge lock-down needs; update it (tested with %s)", provider, version, spellings[0], TestedCLIs[provider])}
		}
	}
	if provider == "codex" {
		return version, checkCodexFeatures(exe, version)
	}
	return version, nil
}

// checkCodexFeatures fails when this Codex does not know a feature the lock-down switches off.
func checkCodexFeatures(exe, version string) error {
	feats, err := runText(exe, "features", "list")
	if err != nil {
		return &ErrConfig{Msg: "codex features list failed: " + err.Error()}
	}
	known := map[string]bool{}
	for _, line := range strings.Split(feats, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			known[f[0]] = true
		}
	}
	for _, f := range codexDisabled {
		if !known[f] {
			return &ErrConfig{Msg: fmt.Sprintf("codex %s does not list the feature %q, which the judge lock-down switches off; update it (tested with %s)", version, f, TestedCLIs["codex"])}
		}
	}
	return nil
}

// OlderThanTested says whether a CLI version ("codex-cli 0.169.0", "2.1.329 (Claude Code)") is older than the
// tested one; false when either cannot be read.
func OlderThanTested(provider, version string) bool {
	a, b := versionRe.FindString(version), versionRe.FindString(TestedCLIs[provider])
	return a != "" && b != "" && compareVersions(a, b) < 0
}

// BareVersion is the version number alone ("codex-cli 0.169.0" -> "0.169.0").
func BareVersion(s string) string { return cmp.Or(versionRe.FindString(s), s) }

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)

// ResetPreflight forgets earlier checks: tests of several CLI versions in one process (also the cli package's,
// so it is exported).
func ResetPreflight() {
	preflightMu.Lock()
	preflightDone = map[string]preflightResult{}
	preflightMu.Unlock()
}

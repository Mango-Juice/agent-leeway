package drift

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Judging with the Antigravity CLI itself (`agy`, experimental; docs/35 §7, docs/36 §6). agy has no tool-off flag,
// no system-prompt flag and no way to leave a run unsaved, so Leeway builds the lock-down itself:
//   - a Leeway-owned judge folder (AgyJudgeDir) is the run's workspace. It holds a custom agent with no tools
//     (.agents/agents/leeway-judge.md, `tools: []`) and a workspace PreToolUse hook that denies every tool
//     (.agents/hooks.json, matcher ".*"); the hook command is the Leeway binary itself (agy-judge-hook), which
//     also writes one line per attempt to the folder's hook log;
//   - --settings denies the seven permission actions, turns AI credits off for the run (useG1Credits false) and
//     sets the run's own permission mode (toolPermission request-review), so a user's toolPermission in
//     settings.json (for example always-proceed) never reaches a judge run; the user's file is not touched;
//   - the message goes on stdin (--input-format stream-json), never on the command line; slash commands are off;
//   - the stream is read for tool steps: one that ran stops every further call (ErrConfig), one that was blocked
//     fails the call; so does a permission mode other than the one --settings set (always-proceed included), a
//     changed agy version, or a credit or quota message (ErrLimit);
//   - every run is saved in the user's agy history: its conversation id is recorded (AgyJudgeLog) as soon as the
//     run ends, before the checks, and log reading leaves it out by that id, by the judge message's first line and
//     by the judge folder (logs.AgyJudge; the first line covers a run still in progress). Each call checks the three
//     signs on the saved run and records the result.

// AgyTested is the agy version the lock-down was checked on; another version gets a warning in the plan.
const AgyTested = "1.5.19"

// AgyCache is the cache folder of this run (--cache or LEEWAY_CACHE; "" = the default): the judge folder and the
// judge log live there.
var AgyCache string

func agyCache() string {
	if AgyCache != "" {
		return AgyCache
	}
	return config.CacheDir()
}

// AgyJudgeDir is Leeway's judge folder for agy (the runs' workspace).
func AgyJudgeDir() string { return filepath.Join(agyCache(), "judge-agy") }

// AgyJudgeLog is the record of every agy judge run: one JSON line per call with its conversation id and the
// safety checks (no prompt or answer text).
func AgyJudgeLog() string { return filepath.Join(agyCache(), "drift", "agy-judge.jsonl") }

// agyDeny are the seven permission actions (antigravity.google/docs/permissions), all denied for a judge run.
var agyDeny = []string{"read_file(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "command(*)", "mcp(*)"}

// AgyNeeds are the flags AgyArgs relies on, as `agy --help` spells them.
var agyNeeds = [][]string{{"--input-format"}, {"--output-format"}, {"--model"}, {"--agent"}, {"--disable-slash-commands"}, {"--settings"}, {"--print-timeout"}}

const agyAgent = "leeway-judge"

// agyToolPermission is the judge run's permission mode, set in --settings over whatever the user's settings.json
// says (agy 1.5.19 modes: always-proceed, request-review, strict, proceed-in-sandbox). request-review is agy's
// default, the mode every validated judge run had (docs/38-42); the stream's init must report it.
const agyToolPermission = "request-review"

// agyAgentFile is the judge agent: no tools, the main agent only (never a sub-agent).
const agyAgentFile = `---
name: leeway-judge
description: Leeway's session judge. Reads one session excerpt and answers in the format the message asks for. It has no tools.
tools: []
mainAgent: true
subagent: false
---
# System Prompt

You judge one AI agent session from the excerpt in the message, following the instructions in the message exactly. You have no tools and never call one: everything you need is in the message. Answer only in the format the message asks for.
`

// AgyArgs is the agy command line (no message text). timeout bounds the turn on agy's side too.
func AgyArgs(model string, timeout time.Duration) []string {
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{"deny": agyDeny}, "useG1Credits": false, "toolPermission": agyToolPermission})
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "--agent", agyAgent, "--disable-slash-commands", "--print-timeout", fmt.Sprintf("%ds", int(timeout.Seconds())),
		"--settings", string(settings))
}

// shellQuote quotes one argument for the shell agy runs a hook command in (cmd.exe on Windows).
func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var agyDirMu sync.Mutex

// prepareAgyDir makes the judge folder (mode 0700) with its agent and deny hook. A file is written only when its
// content differs (another Leeway binary, or a missing file), and then whole: to a temporary file renamed over it, so
// an agy run starting in the folder (this Leeway's or another terminal's) never reads an empty or partial file.
func prepareAgyDir() (string, error) {
	agyDirMu.Lock()
	defer agyDirMu.Unlock()
	dir := AgyJudgeDir()
	if err := os.MkdirAll(filepath.Join(dir, ".agents", "agents"), 0o700); err != nil {
		return "", err
	}
	for _, d := range []string{agyCache(), dir} {
		if err := checkPrivate(d); err != nil {
			return "", &ErrConfig{Msg: err.Error()}
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", &ErrConfig{Msg: "cannot find the Leeway binary for the agy deny hook: " + err.Error()}
	}
	hook := map[string]any{"leeway-deny-all": map[string]any{"PreToolUse": []any{map[string]any{"matcher": ".*", "hooks": []any{
		map[string]any{"type": "command", "command": shellQuote(exe) + " agy-judge-hook " + shellQuote(dir), "timeout": 10}}}}}}
	hb, _ := json.MarshalIndent(hook, "", "  ")
	for name, body := range map[string][]byte{
		filepath.Join(dir, ".agents", "agents", agyAgent+".md"): []byte(agyAgentFile),
		filepath.Join(dir, ".agents", "hooks.json"):             hb,
	} {
		if err := writeIfChanged(name, body); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// writeIfChanged replaces name with body unless it already holds exactly that, atomically.
func writeIfChanged(name string, body []byte) error {
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, body) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp, name)
	}
	if werr != nil {
		_ = os.Remove(tmp)
	}
	return werr
}

// AgyHookLog is the judge folder's log of tool attempts the deny hook blocked (conversation id and tool name).
func AgyHookLog(dir string) string { return filepath.Join(dir, "hook.log") }

// AgyHook is the deny hook (agent-leeway agy-judge-hook <dir>): it reads the PreToolUse input, records the
// attempt and answers deny.
func AgyHook(dir string, in []byte) []byte {
	var v struct {
		ConversationID string `json:"conversationId"`
		ToolCall       struct {
			Name string `json:"name"`
		} `json:"toolCall"`
	}
	_ = json.Unmarshal(in, &v)
	if f, err := os.OpenFile(AgyHookLog(dir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		line, _ := json.Marshal(map[string]string{"at": time.Now().UTC().Format(time.RFC3339), "conversation_id": v.ConversationID, "tool": v.ToolCall.Name})
		f.Write(append(line, '\n'))
		f.Close()
	}
	out, _ := json.Marshal(map[string]string{"decision": "deny", "reason": "Leeway judge: tools are off"})
	return out
}

// hookLines counts the deny hook's lines for one conversation.
func hookLines(dir, conv string) int {
	b, err := os.ReadFile(AgyHookLog(dir))
	if err != nil || conv == "" {
		return 0
	}
	return strings.Count(string(b), `"conversation_id":"`+conv+`"`)
}

// agyRun is what one agy judge run's stream says.
type agyRun struct {
	conv, permission, status, errText, finished, text, model string
	usage                                                    config.Usage
	toolsDone, toolsBlocked                                  int
	toolNames                                                []string
}

// parseAgyStream reads --output-format stream-json: init (conversation id, permission mode), step_update (tool
// steps: DONE ran, ERROR blocked), result (status, response, usage, error, finished_reason).
func parseAgyStream(out []byte) agyRun {
	var r agyRun
	done := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Event string `json:"event"`
			Conv  string `json:"conversation_id"`
			Init  struct {
				Permission string `json:"permission_mode"`
				Model      string `json:"model"`
			} `json:"init"`
			Step struct {
				Index    any    `json:"step_index"`
				State    string `json:"state"`
				Type     string `json:"step_type"`
				ToolName string `json:"tool_name"`
				ToolInfo struct {
					Error *struct {
						Type string `json:"type"`
					} `json:"error"`
				} `json:"tool_info"`
			} `json:"step_update"`
			Result struct {
				Conv     string `json:"conversation_id"`
				Status   string `json:"status"`
				Response string `json:"response"`
				Error    string `json:"error"`
				Finished string `json:"finished_reason"`
				Usage    struct {
					In, Out, Thinking, CacheRead float64
				} `json:"-"`
				RawUsage map[string]float64 `json:"usage"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch ev.Event {
		case "init":
			r.permission, r.model = ev.Init.Permission, ev.Init.Model
			if ev.Conv != "" {
				r.conv = ev.Conv
			}
		case "step_update":
			s := ev.Step
			if s.Type != "tool" && s.ToolName == "" {
				continue
			}
			k := fmt.Sprint(s.Index)
			if done[k] { // one count per step
				continue
			}
			switch {
			case s.State == "ERROR" || (s.State == "DONE" && s.ToolInfo.Error != nil):
				done[k] = true
				r.toolsBlocked++
				r.toolNames = append(r.toolNames, s.ToolName)
			case s.State == "DONE":
				done[k] = true
				r.toolsDone++
				r.toolNames = append(r.toolNames, s.ToolName)
			}
		case "result":
			x := ev.Result
			if x.Conv != "" {
				r.conv = x.Conv
			}
			r.status, r.text, r.errText, r.finished = x.Status, x.Response, x.Error, x.Finished
			u := x.RawUsage
			// input_tokens is the uncached prompt and cache_read_tokens the cached part (as in the transcript);
			// output_tokens includes thinking
			r.usage = config.Usage{Input: u["input_tokens"], CacheRead: u["cache_read_tokens"], Output: u["output_tokens"]}
		}
	}
	return r
}

// agyCreditText is a credit or quota message (stops the run).
// A bare "429" or "out of" is not enough ("line 429", "out of memory"): only with words of a limit.
var agyCreditText = regexp.MustCompile(`(?i)\[429\]|http/\d(\.\d)?\s+429|(\b|_)(ai credits?|credits?|\w*quota\w*|resource[ _-]?exhausted|rate[ _-]?limits?(ed)?|usage[ _-]?limit|429 too many requests|(http|status|code|error)[^\n0-9]{0,6}429|too[ _-]many[ _-]requests|out of (credits?|quota|usage))(\b|_)`)

// AgyCheck is the safety record of one agy judge call (written to AgyJudgeLog).
type AgyCheck struct {
	At             string `json:"at"`
	Conversation   string `json:"conversation_id"`
	Tier           string `json:"tier"`
	VersionBefore  string `json:"agy_version_before"`
	VersionAfter   string `json:"agy_version_after"`
	Permission     string `json:"permission_mode"`
	ToolsExecuted  int    `json:"tools_executed"`
	ToolsBlocked   int    `json:"tools_blocked"`
	HookDenials    int    `json:"hook_denials"`
	Status         string `json:"status"`
	Finished       string `json:"finished_reason,omitempty"`
	CreditText     bool   `json:"credit_or_quota_text"`
	MarkerCaught   bool   `json:"excluded_by_marker"`
	FolderCaught   bool   `json:"excluded_by_folder"`
	IDCaught       bool   `json:"excluded_by_id"`
	TranscriptSeen bool   `json:"transcript_found"`
	// AnsweredModels are the models the saved run's responses name (the transcript), which must be the one asked for
	AnsweredModels []string `json:"answered_models,omitempty"`
	Outcome        string   `json:"outcome"`
}

var agyLogMu sync.Mutex

// appendAgyLog adds one line to the judge log of this run's cache.
func appendAgyLog(c AgyCheck) error { return appendAgyLogTo(AgyJudgeLog(), c) }

func appendAgyLogTo(p string, c AgyCheck) error {
	agyLogMu.Lock()
	defer agyLogMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// recordRefusal writes a stop that refuses agy judging (AgyBlocked) to this run's judge log and, when this run uses
// another cache, to the default cache's too, so a later run with either cache refuses agy judging.
func recordRefusal(c AgyCheck) error {
	err := appendAgyLog(c)
	if def := filepath.Join(config.CacheDir(), "drift", "agy-judge.jsonl"); def != AgyJudgeLog() {
		if e := appendAgyLogTo(def, c); err == nil {
			err = e
		}
	}
	return err
}

// refuses says whether a judge run's stop refuses agy judging from now on (AgyBlocked).
func refuses(c AgyCheck) bool {
	return c.ToolsExecuted > 0 || (c.Permission != "" && c.Permission != agyToolPermission)
}

// AgyJudgeIDs are the conversation ids of every agy judge run recorded in the judge logs of the given caches, this
// run's and the default one.
func AgyJudgeIDs(caches ...string) map[string]bool {
	ids := map[string]bool{}
	for _, c := range append(caches, agyCache(), config.CacheDir()) {
		b, err := os.ReadFile(filepath.Join(c, "drift", "agy-judge.jsonl"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			var v struct {
				Conv string `json:"conversation_id"`
			}
			if json.Unmarshal([]byte(line), &v) == nil && v.Conv != "" {
				ids[v.Conv] = true
			}
		}
	}
	return ids
}

// agyBrain is where agy saves conversations (whatever folder Leeway reads logs from).
func agyBrain() string { return filepath.Join(config.Home(), ".gemini", "antigravity-cli", "brain") }

// verifyExcluded checks a saved judge run against each sign of logs.AgyJudge on its own (the transcript may be
// written just after the process ends: a short wait).
func verifyExcluded(c *AgyCheck, dir string) {
	c.IDCaught = AgyJudgeIDs()[c.Conversation]
	p := filepath.Join(agyBrain(), c.Conversation, ".system_generated", "logs", "transcript_full.jsonl")
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(p); err == nil {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	f, err := logs.ParseAgyWith(p, dir)
	if err != nil {
		return
	}
	c.TranscriptSeen = true
	c.MarkerCaught, c.FolderCaught = f.JudgeMarker, f.JudgeFolder
	for _, s := range f.Steps {
		if m := s.Model.S; s.Model.OK && m != "" && !containsS(c.AnsweredModels, m) {
			c.AnsweredModels = append(c.AnsweredModels, m)
		}
	}
}

func containsS(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// agyStdin is the one stream-json message: the system text, then the task prompt (agy has no system-prompt flag).
func agyStdin(system, prompt string) []byte {
	b, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]any{"content": system + "\n\n" + prompt}})
	return append(b, '\n')
}

// callAgy runs one agy judge call (see the package comment above).
func callAgy(ctx context.Context, tier, system, prompt string, timeout time.Duration) (string, config.Usage, error) {
	if !strings.HasPrefix(strings.TrimSpace(system), logs.AgyJudgeMarker) {
		return "", config.Usage{}, &ErrConfig{Msg: "the judge text does not start with the agy judge marker; its runs could not be told from your own conversations"}
	}
	dir, err := prepareAgyDir()
	if err != nil {
		return "", config.Usage{}, err
	}
	if _, err := Preflight("agy"); err != nil {
		return "", config.Usage{}, err
	}
	if why := AgyBlocked(preflightVersion("agy")); why != "" {
		return "", config.Usage{}, &ErrConfig{Msg: why}
	}
	exe, err := Resolve("agy")
	if err != nil {
		return "", config.Usage{}, fmt.Errorf("agy CLI not found")
	}
	before := preflightVersion("agy")
	args := AgyArgs(CLIModel(tier), timeout)
	if err := checkShimArgs(exe, append(args, dir, exe)); err != nil {
		return "", config.Usage{}, err
	}
	r, runErr := proc.Run(ctx, exe, args, dir, judgeEnv(), agyStdin(system, prompt), timeout+time.Minute)
	run := parseAgyStream(r.Stdout)
	c := AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Conversation: run.conv, Tier: tier, VersionBefore: before,
		Permission: run.permission, ToolsExecuted: run.toolsDone, ToolsBlocked: run.toolsBlocked, Status: run.status, Finished: run.finished}
	if run.conv != "" {
		appendAgyLog(AgyCheck{At: c.At, Conversation: run.conv, Tier: tier, Outcome: "started"}) // the id first: excluded from now on
	}
	stderr := py.DecodeBytes(r.Stderr)
	c.CreditText = agyCreditText.MatchString(stderr) || agyCreditText.MatchString(run.errText)
	if v, err := runText(exe, "--version"); err == nil {
		c.VersionAfter = strings.TrimSpace(strings.SplitN(strings.TrimSpace(v), "\n", 2)[0])
	}
	c.HookDenials = hookLines(dir, run.conv)
	if run.conv != "" {
		verifyExcluded(&c, dir)
	}
	asked := CLIModel(tier)
	var other []string // a model other than the one asked for, said by the stream or the saved run
	for _, m := range append([]string{run.model}, c.AnsweredModels...) {
		if asked != "" && m != "" && !strings.EqualFold(m, asked) && !containsS(other, m) {
			other = append(other, m)
		}
	}
	// the safety checks come first, also when the run was cut (timeout, cancel): the stream read so far still says
	// whether a tool ran or the permission mode was wrong
	var out error
	switch {
	case run.toolsDone > 0:
		out = &ErrConfig{Msg: fmt.Sprintf("agy ran %d tool step(s) during judging (%s) although every tool is blocked; agy judging is stopped", run.toolsDone, strings.Join(run.toolNames, ", "))}
	case run.permission == "always-proceed":
		out = &ErrConfig{Msg: "agy ran with permission mode always-proceed (tools would not be asked about); agy judging is stopped"}
	case run.permission != "" && run.permission != agyToolPermission:
		out = &ErrConfig{Msg: fmt.Sprintf("agy ran with permission mode %q, not the %s that Leeway set; agy judging is stopped", run.permission, agyToolPermission)}
	case c.VersionAfter != "" && before != "" && c.VersionAfter != before:
		out = &ErrConfig{Msg: fmt.Sprintf("agy changed version during the run (%s -> %s); agy judging is stopped until the lock-down is checked again", before, c.VersionAfter)}
	case c.CreditText:
		out = &ErrLimit{Msg: "agy reported a credit, quota or rate-limit message: " + py.Head(strings.TrimSpace(run.errText+" "+stderr), 300)}
	case run.permission == "" && runErr == nil && run.conv != "": // a run that started (it has an id) but said no mode
		out = &ErrConfig{Msg: fmt.Sprintf("agy ran with permission mode %q, not the %s that Leeway set; agy judging is stopped", run.permission, agyToolPermission)}
	case runErr != nil:
		out = runErr
	case run.toolsBlocked > 0 || c.HookDenials > 0:
		out = fmt.Errorf("agy tried %d tool step(s) during judging (all blocked); the call is not counted", max(run.toolsBlocked, c.HookDenials))
	case run.conv == "": // no init: a login failure or an early error, said as it is
		out = fmt.Errorf("agy gave no conversation id (exit %d): %s", r.ExitCode, py.Head(strings.TrimSpace(stderr+" "+run.errText), 300))
	case run.status != "SUCCESS" || run.finished != "":
		out = fmt.Errorf("agy run ended with status %s %s: %s", run.status, run.finished, py.Head(run.errText, 300))
	case !c.IDCaught || !c.TranscriptSeen || !c.MarkerCaught || !c.FolderCaught:
		out = &ErrConfig{Msg: fmt.Sprintf("the agy judge run %s is not caught by every exclusion (id %v, transcript %v, marker %v, folder %v); agy judging is stopped", run.conv, c.IDCaught, c.TranscriptSeen, c.MarkerCaught, c.FolderCaught)}
	case len(other) > 0: // never a silent switch: the check stops and the user chooses
		out = &ErrModel{Tier: tier, Msg: fmt.Sprintf("agy answered with %s, not the %s asked for", strings.Join(other, ", "), asked)}
	}
	c.Outcome = "ok"
	if out != nil {
		c.Outcome = "failed: " + py.Head(out.Error(), 200)
	}
	switch {
	case out != nil && refuses(c):
		if err := recordRefusal(c); err != nil { // a refusal that is not on record would not refuse the next run
			out = &ErrConfig{Msg: out.Error() + "; and this stop could not be recorded (" + err.Error() + "), so check the cache folder before judging with agy again"}
		}
	case run.conv != "" || out != nil:
		_ = appendAgyLog(c)
	}
	debugCall(tier, exe, before, args, r, nil, out)
	if out != nil {
		return "", config.Usage{}, out
	}
	run.usage.Model = run.model // the model agy says it runs (init carries it when --model is given)
	if run.usage.Model == "" {
		run.usage.Model = CLIModel(tier)
	}
	return run.text, run.usage, nil
}

// AgyBlocked is why agy may not judge now ("" when it may): an earlier judge run ran a tool or ran in another
// permission mode than Leeway set, on this agy version, and the user has not released it since (AgyUnlock). A new
// agy version is checked again from its first call. The judge logs of this run's cache and the default one are read.
func AgyBlocked(version string) string {
	type rec struct {
		At, Outcome, Version, Permission string
		Tools                            int
	}
	var fails []rec
	unlocked := ""
	seen := map[string]bool{}
	for _, c := range []string{agyCache(), config.CacheDir()} {
		p := filepath.Join(c, "drift", "agy-judge.jsonl")
		if seen[p] {
			continue
		}
		seen[p] = true
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			var v AgyCheck
			if json.Unmarshal([]byte(line), &v) != nil {
				continue
			}
			switch {
			case v.Outcome == agyUnlocked:
				if v.At > unlocked {
					unlocked = v.At
				}
			case strings.HasPrefix(v.Outcome, "failed") && (v.ToolsExecuted > 0 || (v.Permission != "" && v.Permission != agyToolPermission)):
				fails = append(fails, rec{v.At, v.Outcome, v.VersionBefore, v.Permission, v.ToolsExecuted})
			}
		}
	}
	for _, f := range fails {
		if f.At <= unlocked || (f.Version != "" && version != "" && f.Version != version) {
			continue
		}
		key := "agy_blocked_tool"
		if f.Tools == 0 {
			key = "agy_blocked_perm"
		}
		return fmtMsg(messages.Drift[key], "at", f.At, "perm", f.Permission, "v", f.Version)
	}
	return ""
}

const agyUnlocked = "unlocked by the user"

// AgyUnlock records that the user releases agy judging after a stopped run (drift --agy-unlock).
func AgyUnlock() error {
	return appendAgyLog(AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Outcome: agyUnlocked})
}

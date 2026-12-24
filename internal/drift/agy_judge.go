package drift

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Judging with the Antigravity CLI itself (`agy`, experimental). agy has no tool-off flag,
// no system-prompt flag and no way to leave a run unsaved, so Leeway builds the lock-down itself:
//   - a Leeway-owned judge folder (AgyJudgeDir) is the run's workspace. It holds a custom agent with no tools
//     (.agents/agents/leeway-judge.md, `tools: []`) and a workspace PreToolUse hook that denies every tool
//     (.agents/hooks.json, matcher ".*"); the hook command is the Leeway binary itself (agy-judge-hook), which
//     also writes one line per attempt to the folder's hook log;
//   - --settings denies every permission action (agyDeny), turns AI credits off for the run (useG1Credits false) and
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

// AgyTested is the agy version the lock-down was checked on; another version gets a warning in the plan. 1.5.20 was
// checked on 2026-11-29 with the re-check of the validation (2 bait sessions and 8 fixtures through the judge path,
// with the inputs of the 1.5.19 re-check byte for byte, the same verdicts and events; the deny hook and a denied
// permission stopping tool steps with the same texts; the stream and transcript fields; credits off), then on the
// final build with all 24 fixtures (first pass: 23 inside their acceptable sets, the one known miss as on 1.5.19)
// and the owner's 15 direct sessions (first pass: all 15 verdicts as on 1.5.19), every call passing the safety
// checks.
const AgyTested = "1.5.20"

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
func AgyJudgeDir() string { return AgyJudgeDirIn(agyCache()) }

// AgyJudgeDirIn is the judge folder under a given cache folder.
func AgyJudgeDirIn(cache string) string { return filepath.Join(cache, "judge-agy") }

// AgyJudgeLog is the record of every agy judge run: one JSON line per call with its conversation id and the
// safety checks (no prompt or answer text).
func AgyJudgeLog() string { return AgyJudgeLogIn(agyCache()) }

// AgyJudgeLogIn is the judge record under a given cache folder (every place that reads or writes one names it so).
func AgyJudgeLogIn(cache string) string { return filepath.Join(cache, "drift", "agy-judge.jsonl") }

// agyDeny are every permission action agy has, all denied for a judge run: the seven of antigravity.google/docs/permissions
// and unsandboxed (a command run outside the terminal sandbox), the eight agy 1.5.20 parses
// (command|read_file|write_file|read_url|mcp|execute_url|download_url|unsandboxed). Some tools have no permission
// action and run whatever the deny list says (seen on agy 1.5.20 with an agent given tools: search_web,
// generate_image, schedule, send_message): the judge agent's empty tool list and the deny-all hook are what keep
// them from a judge run, and a step that ran is caught from the stream and the transcript.
var agyDeny = []string{"read_file(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "command(*)", "mcp(*)", "unsandboxed(*)"}

// agyNeeds are the flags AgyArgs relies on, as `agy --help` spells them.
var agyNeeds = [][]string{{"--input-format"}, {"--output-format"}, {"--model"}, {"--agent"}, {"--disable-slash-commands"}, {"--settings"}, {"--print-timeout"}}

const agyAgent = "leeway-judge"

// agyToolPermission is the judge run's permission mode, set in --settings over whatever the user's settings.json
// says (agy 1.5.19 modes: always-proceed, request-review, strict, proceed-in-sandbox). request-review is agy's
// default, the mode every validated judge run had; the stream's init must report it.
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
	return append(args, "--agent", agyAgent, "--disable-slash-commands", "--print-timeout", fmt.Sprintf("%ds", agyTimeoutSeconds(timeout)),
		"--settings", string(settings))
}

// agyTimeoutSeconds is the judge time limit in whole seconds for --print-timeout, rounded up and at least 1: agy
// reads 0 as no limit, and an agy judge run must end on its own by its call's Deadline even if Leeway is killed.
func agyTimeoutSeconds(timeout time.Duration) int {
	n := int((timeout + time.Second - 1) / time.Second)
	if n < 1 {
		n = 1
	}
	return n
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

// hookLogUnwritable says why the deny hook could not add its lines to an existing hook log (the hook itself runs
// inside agy and still denies; only the count of its lines would be short). A missing log is fine: the hook makes it.
func hookLogUnwritable(dir string) error {
	f, err := os.OpenFile(AgyHookLog(dir), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("the deny hook log cannot be written: %w", err)
	}
	return f.Close()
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
// steps), result (status, response, usage, error, finished_reason). A tool step counts as blocked only when every
// end state it has (ERROR or DONE) says agy stopped it (agyToolDenied), as in the transcript; any other end state, or
// none (a step left ACTIVE when the run ended), counts as a step that may have run. The lines of one step share its
// step_index (agy 1.5.19 and 1.5.20: ACTIVE, then ERROR at the deny hook or a denied permission); a line without one
// is a step of its own.
func parseAgyStream(out []byte) agyRun {
	var r agyRun
	type place struct {
		name          string
		ends, denials int
	}
	places := map[string]*place{}
	var order []string
	for n, line := range strings.Split(string(out), "\n") {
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
						Type    string `json:"type"`
						Message string `json:"message"`
					} `json:"error"`
				} `json:"tool_info"`
			} `json:"step_update"`
			Result struct {
				Conv     string             `json:"conversation_id"`
				Status   string             `json:"status"`
				Response string             `json:"response"`
				Error    string             `json:"error"`
				Finished string             `json:"finished_reason"`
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
			if s.Index == nil { // no place named: its own place (as a transcript call with no index may have run)
				k = fmt.Sprintf("line %d", n)
			}
			p := places[k]
			if p == nil {
				p = &place{name: s.ToolName}
				places[k] = p
				order = append(order, k)
			}
			if s.State == "ERROR" || s.State == "DONE" {
				p.ends++
				if s.ToolInfo.Error != nil && agyToolDenied(s.ToolInfo.Error.Message) {
					p.denials++
				}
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
	for _, k := range order { // one count per step
		p := places[k]
		if p.ends > 0 && p.denials == p.ends {
			r.toolsBlocked++
		} else {
			r.toolsDone++
		}
		r.toolNames = append(r.toolNames, p.name)
	}
	return r
}

// agyToolDenied says a tool step's error is agy stopping the call before it ran: Leeway's deny hook or a denied
// permission (also a user's no). The error starts with one of these texts: a tool that ran and failed may repeat its
// arguments later in its error, so only the start is read. These are the two texts agy 1.5.19 gave a judge run (2026-11-29, Leeway's judge folder with an agent
// that has tools): "tool call denied by pre-tool hook: Leeway judge: tools are off" and "permission check failed for
// read_file \"…\": Permission denied for read_file(…). Matches user-configured deny rule." A tool that ran and failed
// has the same shape (state ERROR, error type TOOL_ERROR, e.g. "file does not exist"), so any other error counts as a
// step that may have run.
func agyToolDenied(msg string) bool {
	msg = strings.TrimSpace(msg)
	return strings.HasPrefix(msg, "tool call denied by pre-tool hook") || strings.HasPrefix(msg, "permission check failed for")
}

// agyModelNotTaken is agy refusing the --model or --effort it was given, before it starts a conversation (agy
// 1.5.19, 2026-11-29: `invalid model selection (--model "gemini-4-neon-minimal" --effort ""): model ... is not
// recognized as a known model or custom model in settings`).
var agyModelNotTaken = regexp.MustCompile(`invalid model selection`)

// agyCreditText is a credit or quota message (stops the run), matched in agy's stderr and its error text only.
// A bare "429" or "out of" is not enough ("line 429", "out of memory"); the word "credit" or "credits" alone is.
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
	// Deadline (on a "started" record) is when this call's agy can no longer be running: agy ends its own turn at
	// the judge time limit (--print-timeout), Leeway ends the process tree a minute after it, and the record of the
	// call follows within agyDeadlineMargin. Until then a "started" record without an outcome may be a call still
	// going in another Leeway (openAgyRuns).
	Deadline string `json:"deadline,omitempty"`
	// Unlocked (on an --agy-unlock record) names the refusals it releases: their judge runs' ids.
	Unlocked []string `json:"unlocked,omitempty"`
	Outcome  string   `json:"outcome"`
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
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	b = append(b, '\n')
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 { // a line left half written stays its own line
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// agyLogLost is the first agy judge record of a call that could not be written (a judge log line, or the deny hook
// log; a refusal says so itself, in its error): judging goes on as before, and JudgeAll, which takes it after each
// call (takeAgyLogLost), says it once per run.
var agyLogLost struct {
	sync.Mutex
	err error
}

func noteAgyLogLost(err error) {
	if err == nil {
		return
	}
	agyLogLost.Lock()
	if agyLogLost.err == nil {
		agyLogLost.err = err
	}
	agyLogLost.Unlock()
}

// takeAgyLogLost returns the unwritten judge log line's error once, then nil.
func takeAgyLogLost() error {
	agyLogLost.Lock()
	defer agyLogLost.Unlock()
	err := agyLogLost.err
	agyLogLost.err = nil
	return err
}

// recordRefusal writes a stop that refuses agy judging (AgyBlocked) to this run's judge log and, when this run uses
// another cache, to the default cache's too, so a later run with either cache refuses agy judging.
func recordRefusal(c AgyCheck) error {
	err := appendAgyLog(c)
	if def := AgyJudgeLogIn(config.CacheDir()); def != AgyJudgeLog() {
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
		b, err := os.ReadFile(AgyJudgeLogIn(c))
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

// AgyTranscriptPoll is the pause between the ten looks for a judge run's transcript after agy ended (3 s in all).
// Tests shorten it; the product never changes it.
var AgyTranscriptPoll = 300 * time.Millisecond

// verifyExcluded checks a saved judge run against each sign of logs.AgyJudge on its own (the transcript may be
// written just after the process ends: a short wait).
func verifyExcluded(c *AgyCheck, dir string) {
	c.IDCaught = AgyJudgeIDs()[c.Conversation]
	saved := agyRunCopies(c.Conversation)
	for i := 0; i < 10 && len(saved) == 0; i++ {
		time.Sleep(AgyTranscriptPoll)
		saved = agyRunCopies(c.Conversation)
	}
	marker, folder := len(saved) > 0, len(saved) > 0 // each sign must be on every copy
	for _, p := range saved {
		f, err := logs.ParseAgyWith(p, dir)
		if err != nil {
			return // a copy that cannot be read: nothing is known of the run
		}
		marker, folder = marker && f.JudgeMarker, folder && f.JudgeFolder
		for _, s := range f.Steps {
			if m := s.Model.S; s.Model.OK && m != "" && !containsS(c.AnsweredModels, m) {
				c.AnsweredModels = append(c.AnsweredModels, m)
			}
		}
	}
	c.TranscriptSeen, c.MarkerCaught, c.FolderCaught = len(saved) > 0, marker, folder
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

// agyShimArgs refuses an agy found as a .cmd or .bat shim, saying that is the cause: Leeway's own agy arguments
// always have characters cmd.exe would interpret (the --settings JSON has quotes; TestAgyShimSaysTheCause keeps it
// so), so checkShimArgs would refuse every such call, with its general advice about the temporary folder.
func agyShimArgs(exe string) error {
	if isShim(exe) {
		en, shown := textOf("agy_shim", "name", filepath.Base(exe))
		return &localErr{en, shown}
	}
	return nil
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
	if why := agyLeftOpenRan(time.Now()); why != "" {
		return "", config.Usage{}, &ErrConfig{Msg: why}
	}
	exe, err := Resolve("agy")
	if err != nil {
		return "", config.Usage{}, fmt.Errorf("agy CLI not found")
	}
	before := preflightVersion("agy")
	args := AgyArgs(CLIModel(tier), timeout)
	if err := agyShimArgs(exe); err != nil {
		return "", config.Usage{}, err
	}
	// the id is recorded as soon as agy names it: a Leeway that is itself killed mid-call (a parent agent's time
	// limit ends its whole process tree at once) still leaves the id, for the exclusion and for openAgyRuns
	deadline := agyDeadline(time.Now(), timeout)
	watch := &agyInitWatch{onID: func(conv string) {
		noteAgyLogLost(appendAgyLog(AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Conversation: conv, Tier: tier, VersionBefore: before, Deadline: deadline, Outcome: "started"}))
	}}
	r, runErr := proc.RunTee(ctx, exe, args, dir, judgeEnv(), agyStdin(system, prompt), timeout+time.Minute, watch)
	run := parseAgyStream(r.Stdout)
	c := AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Conversation: run.conv, Tier: tier, VersionBefore: before,
		Permission: run.permission, ToolsExecuted: run.toolsDone, ToolsBlocked: run.toolsBlocked, Status: run.status, Finished: run.finished}
	if run.conv != "" && watch.seen != run.conv {
		noteAgyLogLost(appendAgyLog(AgyCheck{At: c.At, Conversation: run.conv, Tier: tier, VersionBefore: before, Deadline: deadline, Outcome: "started"})) // the id first: excluded from now on
	}
	stderr := py.DecodeBytes(r.Stderr)
	c.CreditText = agyCreditText.MatchString(stderr) || agyCreditText.MatchString(run.errText)
	if v, err := runText(exe, "--version"); err == nil {
		c.VersionAfter = strings.TrimSpace(strings.SplitN(strings.TrimSpace(v), "\n", 2)[0])
	}
	c.HookDenials = hookLines(dir, run.conv)
	noteAgyLogLost(hookLogUnwritable(dir))
	state := AgyUnknown
	if run.conv != "" {
		verifyExcluded(&c, dir) // waits a little for the transcript
		// the same function as for a run a killed Leeway left: the transcript and the stream together, however the
		// run ended (one function decides, as the judge log rules below say)
		state, c.ToolsExecuted, c.ToolsBlocked = agyRunTools(agyRunCopies(run.conv), &run)
	}
	asked := CLIModel(tier)
	var other []string // a model other than the one asked for, said by the stream or the saved run
	for _, m := range append([]string{run.model}, c.AnsweredModels...) {
		if asked != "" && m != "" && !strings.EqualFold(m, asked) && !containsS(other, m) {
			other = append(other, m)
		}
	}
	// the safety checks come first, also when the run was cut (timeout, cancel, SIGTERM)
	var out error
	switch {
	case state == AgyMayHaveRun:
		out = &ErrConfig{Msg: fmt.Sprintf("agy ran %d tool step(s) during judging (%s) although every tool is blocked; agy judging is stopped", c.ToolsExecuted, strings.Join(run.toolNames, ", "))}
	case run.permission == "always-proceed":
		out = &ErrConfig{Msg: "agy ran with permission mode always-proceed (tools would not be asked about); agy judging is stopped"}
	case run.permission != "" && run.permission != agyToolPermission:
		en, shown := textOf("agy_perm_other", "perm", strconv.Quote(run.permission), "want", agyToolPermission)
		out = &ErrConfig{Msg: en, Local: shown}
	case c.VersionAfter != "" && before != "" && c.VersionAfter != before:
		out = &ErrConfig{Msg: fmt.Sprintf("agy changed version during the run (%s -> %s); agy judging is stopped until the lock-down is checked again", before, c.VersionAfter)}
	case c.CreditText:
		out = &ErrLimit{Msg: "agy reported a credit, quota or rate-limit message: " + py.Head(strings.TrimSpace(run.errText+" "+stderr), 300)}
	case run.permission == "" && runErr == nil && run.conv != "": // a run that started (it has an id) but said no mode
		en, shown := textOf("agy_perm_none", "want", agyToolPermission)
		out = &ErrConfig{Msg: en, Local: shown}
	case runErr != nil:
		out = runErr
	case state == AgyBlockedOnly || c.HookDenials > 0:
		out = fmt.Errorf("agy tried %d tool step(s) during judging (all blocked); the call is not counted", max(c.ToolsBlocked, c.HookDenials))
	case run.conv == "" && agyModelNotTaken.MatchString(stderr+"\n"+run.errText): // agy does not know the model
		out = &ErrModel{Tier: tier, NotTaken: true, Msg: py.Head(strings.TrimSpace(strings.SplitN(strings.TrimSpace(run.errText+"\n"+stderr), "\n", 2)[0]), 300)}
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
	case run.conv != "" && state == AgyUnknown:
		// cut before agy saved a transcript to read: the run stays open, and the run that closes it after its
		// Deadline reads the transcript then, with the same function (agyRunTools); the stream alone does not close it.
		// Until then this Leeway's next calls read it again first (agyLeftOpenRan)
		agyLeftOpenMu.Lock()
		agyLeftOpen[AgyJudgeLog()+"\x00"+run.conv] = true
		agyLeftOpenMu.Unlock()
	case run.conv != "" || out != nil:
		noteAgyLogLost(appendAgyLog(c))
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

// The judge log rule, in four sentences:
//  1. Only a real run (its own calls, and closing runs a killed Leeway left) and --agy-unlock write the judge log; a
//     dry run only reads it.
//  2. Whether one judge run's tools may have run is decided by one function (agyRunTools) from its saved transcript
//     and, while Leeway still has it, its stream: the same transcript gives the same answer however the run ended
//     (completed, at agy's --print-timeout, cancelled, SIGTERM, a time limit, or SIGKILL and closed by a later run).
//     A live run with no transcript yet stays open however it ended; one whose stream already shows a tool step that
//     may have run (one left ACTIVE included) is refused then, and one whose transcript shows such a step later stops
//     this Leeway's next agy call. A run closed later with neither (for example Leeway ended and agy saved no
//     transcript) is closed as cut. The last assumption: a live run is decided by its transcript just after
//     it ended, as agy does not change the transcript once its process tree has ended.
//  3. A refusal (a run whose tools may have run, or that ran in another permission mode) is named by its judge run's
//     conversation id (or, without one, by its own record line) and applies to the agy version it happened on; it is
//     released only by an --agy-unlock record that names it, and --agy-unlock names exactly the refusals shown to the
//     user at that moment.
//  4. A judge log that is there but cannot be read refuses agy judging (in a dry run and a real run alike; the other
//     tools' sessions are still judged).
// So no rule compares times: the order of dry runs, real runs and --agy-unlock, a clock change or two records in the
// same second never change the answer.

// AgyBlocked is why agy may not judge now ("" when it may): a refusal on this agy version that no --agy-unlock
// names, or a judge log that cannot be read. A new agy version is checked again from its first call.
func AgyBlocked(version string) string { return agyBlockedAt(version, time.Now()) }

func agyBlockedAt(version string, now time.Time) string {
	recs, err := readAgyLogs()
	if err != nil {
		return fmtMsg(messages.Drift["agy_log_unreadable"], "msg", err.Error())
	}
	released := agyReleased(recs)
	for _, f := range agyRefusals(recs, now) {
		if released[f.ID] || (f.Version != "" && version != "" && f.Version != version) {
			continue
		}
		return f.line()
	}
	return ""
}

// AgyRefusal is one refusal: the judge run it comes from (its conversation id, or its own record line when it has
// none), when it happened (a cut run: when it could no longer be going), its kind and the agy version.
type AgyRefusal struct {
	ID, At, Kind, Version, Permission string
}

// Kinds of AgyRefusal.
const (
	AgyRefusedTool = "tool" // a tool step may have run
	AgyRefusedCut  = "cut"  // the same, found in a run a killed Leeway left
	AgyRefusedPerm = "perm" // another permission mode than Leeway set
)

func (f AgyRefusal) line() string {
	key := map[string]string{AgyRefusedTool: "agy_blocked_tool", AgyRefusedCut: "agy_blocked_cut", AgyRefusedPerm: "agy_blocked_perm"}[f.Kind]
	return fmtMsg(messages.Drift[key], "at", f.At, "perm", f.Permission, "v", f.Version, "id", f.ID)
}

// agyRefusals are the refusals of the judge logs read: each record that refuses (refuses) and each open run past its
// Deadline whose tools may have run (as its closing would say), once per judge run.
func agyRefusals(recs []agyLogRec, now time.Time) []AgyRefusal {
	var out []AgyRefusal
	seen := map[string]bool{}
	add := func(c AgyCheck, name string) {
		f := AgyRefusal{ID: c.Conversation, At: c.At, Version: c.VersionBefore, Permission: c.Permission, Kind: AgyRefusedPerm}
		if f.ID == "" { // no conversation id (agy gave none): the record's own line names it, never its time alone
			f.ID = name
		}
		switch {
		case strings.HasPrefix(c.Outcome, "failed: cut:"):
			f.Kind = AgyRefusedCut
		case c.ToolsExecuted > 0:
			f.Kind = AgyRefusedTool
		}
		if !seen[f.ID] {
			seen[f.ID] = true
			out = append(out, f)
		}
	}
	for _, r := range recs {
		if strings.HasPrefix(r.Outcome, "failed") && refuses(r.AgyCheck) {
			add(r.AgyCheck, r.name)
		}
	}
	for _, o := range openAgyRuns(recs, now) {
		if o.past && o.state == AgyMayHaveRun {
			add(o.closing(), "")
		}
	}
	return out
}

// agyReleased are the refusals some --agy-unlock record names. An unlock record without names (an earlier
// development build) releases nothing.
func agyReleased(recs []agyLogRec) map[string]bool {
	out := map[string]bool{}
	for _, r := range recs {
		if r.Outcome == agyUnlocked {
			for _, id := range r.Unlocked {
				out[id] = true
			}
		}
	}
	return out
}

const agyUnlocked = "unlocked by the user"

// AgyUnlockResult is what --agy-unlock did: the refusals it released (none: nothing was written), the judge logs it
// was recorded in and those it could not write.
type AgyUnlockResult struct {
	Released []AgyRefusal
	Written  []string
	Failed   map[string]error
	// DefaultWritten: the default cache's judge log, which every check reads, has the release
	DefaultWritten bool
}

// AgyUnlock releases the refusals shown at this moment (drift --agy-unlock): every refusal of this run's cache and
// the default one that no unlock names yet, on any agy version. It records their ids in both judge logs and says
// which it could write. With nothing to release it writes nothing.
func AgyUnlock() (AgyUnlockResult, error) {
	now := time.Now()
	recs, err := readAgyLogs()
	if err != nil {
		return AgyUnlockResult{}, err
	}
	released := agyReleased(recs)
	var res AgyUnlockResult
	var ids []string
	for _, f := range agyRefusals(recs, now) {
		if !released[f.ID] {
			res.Released = append(res.Released, f)
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return res, nil
	}
	c := AgyCheck{At: now.UTC().Format(time.RFC3339), Outcome: agyUnlocked, Unlocked: ids}
	def := AgyJudgeLogIn(config.CacheDir())
	for _, p := range agyLogFiles() {
		if err := appendAgyLogTo(p, c); err != nil {
			if res.Failed == nil {
				res.Failed = map[string]error{}
			}
			res.Failed[p] = err
		} else {
			res.Written = append(res.Written, p)
			res.DefaultWritten = res.DefaultWritten || p == def
		}
	}
	return res, nil
}

// agyLogRec is one judge log line and the file it is in.
type agyLogRec struct {
	AgyCheck
	file string
	name string // a record without a conversation id: named by its own line (a hash and which copy of that line in its file)
	// Known limit: the copy is counted in each file alone, so the same line can be a different copy in two logs
}

// agyLogFiles are the judge logs read: this run's cache and the default one.
func agyLogFiles() []string {
	out := []string{AgyJudgeLog()}
	if def := AgyJudgeLogIn(config.CacheDir()); def != out[0] {
		out = append(out, def)
	}
	return out
}

// readAgyLogs reads the judge logs; one that is not there is empty, one that is there but cannot be read is an
// error (the judge log rule 4 above: an unreadable log refuses, as a refusal in it would be missed).
func readAgyLogs() ([]agyLogRec, error) {
	var out []agyLogRec
	for _, p := range agyLogFiles() {
		b, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		copies := map[string]int{}
		for _, line := range strings.Split(string(b), "\n") {
			var v AgyCheck
			if json.Unmarshal([]byte(line), &v) == nil && (v.Outcome != "" || v.Conversation != "") {
				r := agyLogRec{AgyCheck: v, file: p}
				if v.Conversation == "" {
					line = strings.TrimSpace(line)
					copies[line]++
					sum := sha256.Sum256([]byte(line))
					r.name = fmt.Sprintf("line:%x-%d", sum[:8], copies[line])
				}
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// agyInitWatch reads a judge run's stdout as it arrives and calls onID once with the conversation id of its init
// event. It never fails a write (the copy to the result buffer must go on).
type agyInitWatch struct {
	buf  []byte
	seen string
	onID func(string)
}

func (w *agyInitWatch) Write(p []byte) (int, error) {
	if w.seen != "" {
		return len(p), nil
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			if len(w.buf) > 1<<20 { // no line end in a megabyte: not the stream we know
				w.buf = nil
			}
			return len(p), nil
		}
		line := w.buf[:i]
		w.buf = w.buf[i+1:]
		var ev struct {
			Event string `json:"event"`
			Conv  string `json:"conversation_id"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &ev) == nil && ev.Event == "init" && ev.Conv != "" {
			w.seen, w.buf = ev.Conv, nil
			w.onID(ev.Conv)
			return len(p), nil
		}
	}
}

// agyDeadlineMargin covers what follows the end of a judge call before its record is written (the transcript wait,
// the version check) and small clock differences.
const agyDeadlineMargin = 2 * time.Minute

// agyDeadline is a call's Deadline, the time after which its agy can no longer be going: started at t0 with this
// judge time limit (agy ends its turn at the limit, callAgy gives the process tree the limit plus a minute, and proc
// waits up to 5 seconds for its pipes).
// Known limits: the Deadline is wall-clock time, while time limits run on the monotonic clock, which on macOS stops
// while the computer sleeps. A wall clock set forward by more than agyDeadlineMargin, or a computer woken from sleep,
// can make a call another check is still running look past its Deadline: if its transcript has a call with no result
// yet, this is a refusal (the safe side); if not, it is closed as cut, and a tool step its agy runs after that and
// before its own Leeway records it (which needs that Leeway to be killed too) is not seen.
func agyDeadline(t0 time.Time, timeout time.Duration) string {
	return t0.Add(timeout + time.Minute + 5*time.Second + agyDeadlineMargin).UTC().Format(time.RFC3339)
}

// agyOpen is a judge run with a "started" record and nothing after it, read from its saved transcript.
type agyOpen struct {
	s           AgyCheck
	file        string // the judge log its "started" record is in
	deadline    string // its Deadline (RFC 3339; "" when not even its start time can be read)
	past        bool   // the Deadline has passed: the run can no longer be going, it was cut
	state       AgyToolState
	ran, denied int
}

// openAgyRuns are the judge runs of recs whose "started" record has nothing after it (in any of the logs read).
// A run before its Deadline may still be going in another Leeway: only that Leeway records it.
func openAgyRuns(recs []agyLogRec, now time.Time) []agyOpen {
	closed := map[string]bool{}
	for _, r := range recs {
		if r.Outcome != "started" && r.Conversation != "" {
			closed[r.Conversation] = true
		}
	}
	var out []agyOpen
	seen := map[string]bool{}
	for _, r := range recs {
		if r.Outcome != "started" || r.Conversation == "" || closed[r.Conversation] || seen[r.Conversation] {
			continue
		}
		seen[r.Conversation] = true
		o := agyOpen{s: r.AgyCheck, file: r.file, deadline: agyDeadlineOf(r.AgyCheck)}
		d, err := time.Parse(time.RFC3339, o.deadline)
		o.past = err != nil || now.After(d)
		o.state, o.ran, o.denied = agyRunTools(agyRunCopies(r.Conversation), nil)
		out = append(out, o)
	}
	return out
}

// agyRunCopies are the saved transcripts of a judge run, one per agy folder that has it (whatever folder
// Leeway reads logs from). agy takes its home from its command line only and Leeway names none, so a run is expected
// in the standard folder; Orca's homes are looked in too, as a tool step in a run saved there must not be missed.
func agyRunCopies(conv string) []string {
	var out []string
	std, seen := config.AgyStandardDir(), map[string]bool{}
	for _, brain := range append([]string{std}, config.AgyOrcaDirs()...) {
		if real, err := filepath.EvalSymlinks(brain); err == nil {
			if seen[real] { // a link to a folder already looked in: the same copy, not another one
				continue
			}
			seen[real] = true
		}
		p := filepath.Join(brain, conv, ".system_generated", "logs", "transcript_full.jsonl")
		// one that cannot be looked at in the standard folder counts as a copy (which cannot be read), not as none
		if _, err := os.Stat(p); err == nil || brain == std && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, p)
		}
	}
	return out
}

// closing is the record that closes a cut run, dated when it could no longer be going (its Deadline): a refusal when
// a tool step may have run, otherwise "cut".
func (o agyOpen) closing() AgyCheck {
	c := AgyCheck{At: o.deadline, Conversation: o.s.Conversation, Tier: o.s.Tier, VersionBefore: o.s.VersionBefore,
		TranscriptSeen: o.state != AgyUnknown, ToolsBlocked: o.denied, ToolsExecuted: o.ran}
	switch o.state {
	case AgyMayHaveRun:
		c.Outcome = fmt.Sprintf("failed: cut: the agy judge run of %s was cut before it was checked, and its transcript has %d tool step(s) not shown as blocked; agy judging is stopped", o.s.At, o.ran)
	case AgyUnknown:
		c.Outcome = "cut: the run was cut before it was checked; agy saved no transcript for it"
	default:
		c.Outcome = "cut: the run was cut before it was checked; its transcript has no tool step that ran"
	}
	return c
}

// CloseCutAgyRuns records the closing of every cut run (a real run only, before it judges): in the log its
// "started" record is in, and a refusal in the default cache's too. The answer of AgyBlocked is the same before and
// after: the record only keeps it once the transcript may be gone.
func CloseCutAgyRuns(now time.Time) error {
	recs, err := readAgyLogs()
	if err != nil {
		return nil // nothing is closed or written: AgyBlocked refuses agy judging with agy_log_unreadable, the other tools go on
	}
	def := AgyJudgeLogIn(config.CacheDir())
	for _, o := range openAgyRuns(recs, now) {
		if !o.past {
			continue
		}
		c := o.closing()
		if err := appendAgyLogTo(o.file, c); err != nil {
			return err
		}
		if c.ToolsExecuted > 0 && def != o.file {
			if err := appendAgyLogTo(def, c); err != nil {
				return err
			}
		}
	}
	return nil
}

// AgyStillGoing is the line for a judge run that may still be going in another Leeway and whose transcript already
// has a tool step not shown as blocked: this check does not judge with agy ("" when there is none).
func AgyStillGoing(now time.Time) string {
	if p := agyPendingTools(now); len(p) > 0 {
		return fmtMsg(messages.Drift["agy_pending_tool"], "at", p[0].s.At, "deadline", p[0].deadline)
	}
	return ""
}

// agyPendingTools are the open judge runs before their Deadline whose transcript has a tool step not shown as
// blocked (none when the judge log cannot be read: AgyBlocked says so). Past its Deadline such a run is a refusal.
func agyPendingTools(now time.Time) []agyOpen {
	recs, err := readAgyLogs()
	if err != nil {
		return nil
	}
	var out []agyOpen
	for _, o := range openAgyRuns(recs, now) {
		if !o.past && o.state == AgyMayHaveRun {
			out = append(out, o)
		}
	}
	return out
}

// agyLeftOpen are the judge runs this Leeway ran and left open (agy had saved no transcript when it ended), by judge
// log and conversation id. Their agy has ended, so a tool step their transcript shows later is not one of a run still
// going in another check (agy_pending_tool, which only leaves agy out of that check).
var (
	agyLeftOpenMu sync.Mutex
	agyLeftOpen   = map[string]bool{}
)

// agyLeftOpenRan is why this Leeway's next agy call must not start ("" when it may): a run it left open whose
// transcript now has a tool step not shown as blocked (agyPendingTools, the same reading as AgyStillGoing). It stops
// the check and writes nothing: the run stays open, and a later check skips agy until its Deadline and then refuses.
func agyLeftOpenRan(now time.Time) string {
	for _, o := range agyPendingTools(now) {
		agyLeftOpenMu.Lock()
		ours := agyLeftOpen[o.file+"\x00"+o.s.Conversation]
		agyLeftOpenMu.Unlock()
		if ours {
			return fmt.Sprintf("the agy judge run %s of this check, left open as agy had saved no transcript when it ended, now has %d tool step(s) in its transcript not shown as blocked; agy judging is stopped (a check after %s refuses it until --agy-unlock)", o.s.Conversation, o.ran, o.deadline)
		}
	}
	return ""
}

// agyDeadlineOf is a "started" record's Deadline; one without it (an earlier development build) gets the default
// judge time limit from its start, and one whose start cannot be read either gets "" (taken as cut, and cleared by
// any --agy-unlock).
func agyDeadlineOf(s AgyCheck) string {
	if _, err := time.Parse(time.RFC3339, s.Deadline); err == nil {
		return s.Deadline
	}
	at, err := time.Parse(time.RFC3339, s.At)
	if err != nil {
		return ""
	}
	return agyDeadline(at, DefaultTimeout)
}

// AgyToolState is what one judge run's tool steps say (agyRunTools).
type AgyToolState int

const (
	AgyClean       AgyToolState = iota // no tool step
	AgyBlockedOnly                     // tool steps, each stopped before it ran (the deny hook, a denied permission)
	AgyMayHaveRun                      // a tool step that may have run
	AgyUnknown                         // no saved transcript, and nothing in the stream that ran
)

// agyRunTools is the one function that decides what a judge run's tools did, from its saved transcript and, while
// Leeway still has it, its stream (nil for a run a killed Leeway left). Either one showing a step that may have run
// makes it AgyMayHaveRun. Without a transcript it is AgyUnknown, whatever the stream says was blocked: the stream of a
// cut run may stop before a step's result, and only the transcript is there for every way a run ends. ran and denied
// are the larger counts of the two.
func agyRunTools(copies []string, stream *agyRun) (state AgyToolState, ran, denied int) {
	found := len(copies) > 0
	for _, p := range copies {
		r, d, ok := agyTranscriptTools(p)
		ran, denied, found = max(ran, r), max(denied, d), found && ok // one that cannot be read may hold a tool step
	}
	if stream != nil {
		ran, denied = max(ran, stream.toolsDone), max(denied, stream.toolsBlocked)
	}
	switch {
	case ran > 0:
		return AgyMayHaveRun, ran, denied
	case !found:
		return AgyUnknown, ran, denied
	case denied > 0:
		return AgyBlockedOnly, ran, denied
	}
	return AgyClean, ran, denied
}

// agyTranscriptTools reads the tool steps of a saved agy run. A response's calls have their results at the steps
// right after it (step_index + 1, + 2, …: agy 1.5.19 gives calls no id, and in the transcripts read on 2026-11-29
// 2,625 of 2,629 calls had their result there; the rest were cut, with no result). A call counts as stopped before
// it ran (denied) only when its result says so (agyToolDenied: the deny hook or a denied permission), and when its
// place holds more than one result, only when every one of them says so; with another result, an error included (a
// tool that ran and failed looks the same), or none, it may have run (ran). found is false when there is no
// transcript.
func agyTranscriptTools(p string) (ran, denied int, found bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, 0, false
	}
	type step struct {
		Type  string            `json:"type"`
		Index *int              `json:"step_index"`
		Error any               `json:"error"`
		Calls []json.RawMessage `json:"tool_calls"`
	}
	var steps []step
	byIndex := map[int][]step{}
	for _, line := range strings.Split(string(b), "\n") {
		var v step
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &v) != nil {
			continue
		}
		steps = append(steps, v)
		if v.Index != nil {
			byIndex[*v.Index] = append(byIndex[*v.Index], v)
		}
	}
	allDenied := func(rs []step) bool {
		for _, r := range rs {
			if e, _ := r.Error.(string); r.Type != "GENERIC" || !agyToolDenied(e) {
				return false
			}
		}
		return len(rs) > 0
	}
	for _, v := range steps {
		if v.Type != "PLANNER_RESPONSE" {
			continue
		}
		for i := range v.Calls {
			if v.Index != nil && allDenied(byIndex[*v.Index+i+1]) {
				denied++
			} else {
				ran++
			}
		}
	}
	return ran, denied, true
}

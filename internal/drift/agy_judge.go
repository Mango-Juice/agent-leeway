package drift

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Judging with the Antigravity CLI itself (`agy`, experimental). agy has no tool-off flag, no system-prompt flag and no
// way to leave a run unsaved, so Leeway builds the lock-down itself:
//   - a Leeway-owned judge folder (AgyJudgeDir) is the run's workspace, with a custom agent that is given no tools and takes
//     nothing over from the user (rules, skills, MCP servers, hooks: agyAgentFile), and a PreToolUse hook that denies every
//     tool, also the few functions agy declares to any agent (agyAgentFile); the hook command is the Leeway binary itself (agy-judge-hook), which also
//     writes one line per attempt to the folder's hook log. agy goes on as if there were no hook when the command cannot
//     run or times out (agy 1.6.5 and its docs), so the hook is never the only lock;
//   - --settings denies every permission action (agyDeny), turns AI credits off (useG1Credits false) and sets the run's
//     own permission and agent modes, so a user's toolPermission or agentMode in settings.json never reaches a judge run;
//   - the message goes on stdin, never on the command line; slash commands are off;
//   - a tool step that ran stops every further call (ErrConfig), one that was blocked fails the call; so does another
//     permission mode, a changed agy version, or a credit or quota message (ErrLimit);
//   - the user's own hooks do not run (agyAgentFile); a run whose saved transcript still says a hook added text is not used
//     and stops agy judging (agyHookText);
//   - every run is saved in the user's agy history, so its conversation id is recorded (AgyJudgeLog) as soon as agy
//     names it, and each call checks that log reading would leave the saved run out (logs.AgyJudge).

// AgyTested is the agy version the lock-down was checked on (2026-12-30: all locks together, and the agent, the deny hook,
// the denied permissions and the two modes also without the others; its lines for a blocked tool are cases of
// TestAgyStreamToolSteps, what is enforced is in docs/privacy.md). Another version
// gets a warning in the plan.
const AgyTested = "1.6.5"

// AgyCache is the cache folder of this run (--cache or LEEWAY_CACHE; "" = the default): the judge folder and the judge
// log live there.
var AgyCache string

func agyCache() string { return cmp.Or(AgyCache, config.CacheDir()) }

// AgyJudgeDir is Leeway's judge folder for agy (the runs' workspace).
func AgyJudgeDir() string { return AgyJudgeDirIn(agyCache()) }

// AgyJudgeDirIn is the judge folder under a given cache folder, as a full path also for a relative --cache: agy stores the
// full path of a run's folder, and the deny hook runs in another folder.
func AgyJudgeDirIn(cache string) string {
	dir := filepath.Join(cache, "judge-agy")
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// agyModelNotTaken is agy 1.5.19 refusing the --model or --effort it was given, before it starts a conversation.
var agyModelNotTaken = regexp.MustCompile(`invalid model selection`)

// agyCreditText is a credit or quota message (stops the run), matched in agy's stderr and its error text only.
// A bare "429" or "out of" is not enough ("line 429", "out of memory"); the word "credit" or "credits" alone is.
var agyCreditText = regexp.MustCompile(`(?i)\[429\]|http/\d(\.\d)?\s+429|(\b|_)(ai credits?|credits?|\w*quota\w*|resource[ _-]?exhausted|rate[ _-]?limits?(ed)?|usage[ _-]?limit|429 too many requests|(http|status|code|error)[^\n0-9]{0,6}429|too[ _-]many[ _-]requests|out of (credits?|quota|usage))(\b|_)`)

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
			if m := s.Model.S; s.Model.OK && m != "" && !slices.Contains(c.AnsweredModels, m) {
				c.AnsweredModels = append(c.AnsweredModels, m)
			}
		}
	}
	c.TranscriptSeen, c.MarkerCaught, c.FolderCaught = len(saved) > 0, marker, folder
}

// agyStdin is the one stream-json message: the system text, then the task prompt (agy has no system-prompt flag).
func agyStdin(system, prompt string) []byte {
	b, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]any{"content": system + "\n\n" + prompt}})
	return append(b, '\n')
}

// callAgy runs one agy judge call: ready, run, check, record.
func callAgy(ctx context.Context, tier, system, prompt string, timeout time.Duration) (string, config.Usage, error) {
	var none config.Usage
	if !strings.HasPrefix(strings.TrimSpace(system), logs.AgyJudgeMarker) {
		return "", none, &ErrConfig{Msg: "the judge text does not start with the agy judge marker; its runs could not be told from your own conversations"}
	}
	dir, agent, version, exe, err := agyReady()
	if err != nil {
		return "", none, err
	}
	asked := CLIModel(tier)
	args := AgyArgs(agent, asked, timeout)
	// the id is recorded as soon as agy names it: a Leeway that is itself killed mid-call still leaves the id, for the
	// exclusion and for openAgyRuns
	deadline := agyDeadline(time.Now(), timeout)
	started := func(conv string) {
		noteAgyLogLost(appendAgyLogTo(AgyJudgeLog(), AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Conversation: conv, Tier: tier, VersionBefore: version, Deadline: deadline, Outcome: "started"}))
	}
	watch := &agyInitWatch{onID: started}
	r, runErr := proc.RunTee(ctx, exe, args, dir, judgeEnv(), agyStdin(system, prompt), timeout+time.Minute, watch)
	c := &agyCallResult{agyRun: parseAgyStream(r.Stdout), asked: asked, stderr: py.DecodeBytes(r.Stderr), exit: r.ExitCode, err: runErr}
	if c.conv != "" && watch.seen != c.conv {
		started(c.conv)
	}
	c.inspect(tier, version, dir, exe)
	err = c.record(c.failure())
	debugCall(tier, exe, version, args, r, nil, err)
	if err != nil {
		return "", none, err
	}
	c.usage.Model = cmp.Or(c.model, asked) // the model agy says it runs
	return c.text, c.usage, nil
}

// agyReady gives what an agy call starts from (the judge folder, its agent, agy's version, its executable), or why agy may not
// judge now.
func agyReady() (dir, agent, version, exe string, err error) {
	if dir, agent, err = prepareAgyDir(); err != nil {
		return "", "", "", "", err
	}
	if version, err = Preflight("agy"); err != nil {
		return "", "", "", "", err
	}
	if why := cmp.Or(AgyBlocked(version), agyLeftOpenRan(time.Now())); why != "" {
		return "", "", "", "", &ErrConfig{Msg: why}
	}
	if exe, err = Resolve("agy"); err != nil {
		return "", "", "", "", fmt.Errorf("agy CLI not found")
	}
	if err = agyShimArgs(exe); err != nil {
		return "", "", "", "", err
	}
	return dir, agent, version, exe, nil
}

// agyShimArgs refuses an agy found as a .cmd or .bat shim, saying that is the cause: Leeway's own agy arguments
// always have characters cmd.exe would interpret (the --settings JSON has quotes).
func agyShimArgs(exe string) error {
	if isShim(exe) {
		en, shown := textOf("agy_shim", "name", filepath.Base(exe))
		return &localErr{en, shown}
	}
	return nil
}

// agyCallResult is one judge call that ended: what its stream says, how the process ended and what the checks found.
type agyCallResult struct {
	agyRun
	asked, stderr string
	exit          int
	err           error
	check         AgyCheck
	state         AgyToolState
	hook, dir     string // the user's hook whose text is in the run (agyHookText); the judge folder
}

// inspect fills the call's safety record: agy's version after it, credit texts, the exclusion signs and the tools.
func (c *agyCallResult) inspect(tier, version, dir, exe string) {
	c.check = AgyCheck{At: time.Now().UTC().Format(time.RFC3339), Conversation: c.conv, Tier: tier, VersionBefore: version,
		Permission: c.permission, ToolsExecuted: c.toolsDone, ToolsBlocked: c.toolsBlocked, Status: c.status, Finished: c.finished,
		CreditText: agyCreditText.MatchString(c.stderr) || agyCreditText.MatchString(c.errText)}
	if v, err := runText(exe, "--version"); err == nil {
		c.check.VersionAfter = firstLine(v)
	}
	c.check.HookDenials = hookLines(dir, c.conv)
	noteAgyLogLost(hookLogUnwritable(dir))
	c.state, c.dir = AgyUnknown, dir
	if c.conv != "" {
		verifyExcluded(&c.check, dir) // waits a little for the transcript
		copies := agyRunCopies(c.conv)
		c.state, c.check.ToolsExecuted, c.check.ToolsBlocked = agyRunTools(copies, &c.agyRun)
		c.hook = agyHookText(copies)
	}
}

// otherModels are the models the stream or the saved run names besides the one asked for.
func (c *agyCallResult) otherModels() []string {
	var other []string
	for _, m := range append([]string{c.model}, c.check.AnsweredModels...) {
		if c.asked != "" && m != "" && !strings.EqualFold(m, c.asked) && !slices.Contains(other, m) {
			other = append(other, m)
		}
	}
	return other
}

// failure is why the call does not count (nil when it does). The safety checks come first, also when the run was cut
// (timeout, cancel, SIGTERM).
func (c *agyCallResult) failure() error {
	k, other := &c.check, c.otherModels()
	switch {
	case c.state == AgyMayHaveRun:
		return &ErrConfig{Msg: fmt.Sprintf("agy ran %d tool step(s) during judging (%s) although every tool is blocked; agy judging is stopped", k.ToolsExecuted, strings.Join(c.toolNames, ", "))}
	case c.permission == "always-proceed":
		return &ErrConfig{Msg: "agy ran with permission mode always-proceed (tools would not be asked about); agy judging is stopped"}
	case c.permission != "" && c.permission != agyToolPermission:
		return localConfigErr("agy_perm_other", "perm", strconv.Quote(c.permission), "want", agyToolPermission)
	case k.VersionAfter != "" && k.VersionBefore != "" && k.VersionAfter != k.VersionBefore:
		return &ErrConfig{Msg: fmt.Sprintf("agy changed version during the run (%s -> %s); agy judging is stopped until the lock-down is checked again", k.VersionBefore, k.VersionAfter)}
	case k.CreditText:
		return &ErrLimit{Msg: "agy reported a credit, quota or rate-limit message: " + py.Head(strings.TrimSpace(c.errText+" "+c.stderr), 300)}
	case c.permission == "" && c.err == nil && c.conv != "": // a run that started (it has an id) but said no mode
		return localConfigErr("agy_perm_none", "want", agyToolPermission)
	case c.err != nil:
		return c.err
	case c.state == AgyBlockedOnly || k.HookDenials > 0:
		return fmt.Errorf("agy tried %d tool step(s) during judging (all blocked); the call is not counted", max(k.ToolsBlocked, k.HookDenials))
	case c.conv == "" && agyModelNotTaken.MatchString(c.stderr+"\n"+c.errText):
		return &ErrModel{Tier: k.Tier, NotTaken: true, Msg: py.Head(firstLine(c.errText+"\n"+c.stderr), 300)}
	case c.conv == "": // no init: a login failure or an early error, said as it is
		return fmt.Errorf("agy gave no conversation id (exit %d): %s", c.exit, py.Head(strings.TrimSpace(c.stderr+" "+c.errText), 300))
	case c.status != "SUCCESS" || c.finished != "":
		return fmt.Errorf("agy run ended with status %s %s: %s", c.status, c.finished, py.Head(c.errText, 300))
	case c.hook != "": // every later call would have the same text
		dir := c.dir
		if real, err := filepath.EvalSymlinks(dir); err == nil { // the cwd a hook is given has no links in it
			dir = real
		}
		return localConfigErr("agy_hook_text", "hook", c.hook, "dir", dir)
	case !k.IDCaught || !k.TranscriptSeen || !k.MarkerCaught || !k.FolderCaught:
		return &ErrConfig{Msg: fmt.Sprintf("the agy judge run %s is not caught by every exclusion (id %v, transcript %v, marker %v, folder %v); agy judging is stopped", c.conv, k.IDCaught, k.TranscriptSeen, k.MarkerCaught, k.FolderCaught)}
	case len(other) > 0: // never a silent switch: the check stops and the user chooses
		return &ErrModel{Tier: k.Tier, Msg: fmt.Sprintf("agy answered with %s, not the %s asked for", strings.Join(other, ", "), c.asked)}
	}
	return nil
}

// record writes the call's outcome (failed: nil when it counts) to the judge log and returns failed, with a refusal
// that could not be recorded said in it.
func (c *agyCallResult) record(failed error) error {
	c.check.Outcome = "ok"
	if failed != nil {
		c.check.Outcome = "failed: " + py.Head(failed.Error(), 200)
	}
	switch {
	case failed != nil && refuses(c.check):
		if err := recordRefusal(c.check); err != nil { // a refusal that is not on record would not refuse the next run
			return &ErrConfig{Msg: failed.Error() + "; and this stop could not be recorded (" + err.Error() + "), so check the cache folder before judging with agy again"}
		}
	case c.conv != "" && c.state == AgyUnknown:
		// cut before agy saved a transcript to read: the run stays open, and the run that closes it after its Deadline
		// reads the transcript then. Until then this Leeway's next calls read it again first (agyLeftOpenRan)
		agyLeftOpen.Store(agyLogRun{AgyJudgeLog(), c.conv}, true)
	case c.conv != "" || failed != nil:
		noteAgyLogLost(appendAgyLogTo(AgyJudgeLog(), c.check))
	}
	return failed
}

// agyDeny are every permission action agy 1.6.5 has (antigravity.google/docs/permissions, and unsandboxed), all denied
// for a judge run. agy 1.6.5 warns that an unsandboxed rule is ignored, but command(*) then denies those commands too;
// the rule stays for the agy versions that read it. Some tools have no permission action and run whatever the deny
// list says (search_web, generate_image, schedule, define_subagent, invoke_subagent, send_message): the judge agent is
// not given them and the deny-all hook stops them, and a step that ran is caught from the stream and
// the transcript.
var agyDeny = []string{"read_file(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "command(*)", "mcp(*)", "unsandboxed(*)"}

// agyNeeds are the flags AgyArgs relies on, as `agy --help` spells them.
var agyNeeds = [][]string{{"--input-format"}, {"--output-format"}, {"--model"}, {"--agent"}, {"--disable-slash-commands"}, {"--settings"}, {"--print-timeout"}}

// agyAgent begins the name of the judge agent (agyAgentName).
const agyAgent = "leeway-judge"

var agyAgentNameRE = regexp.MustCompile(`^` + agyAgent + `-[0-9a-f]{16}$`)

// agyAgentName is the judge agent's name in this judge folder: the one its agent file already has, or a new random one.
// When the cache lies in a repository, agy (1.6.5) prefers an agent of the same name from a folder above to the judge
// folder's own, whatever its file is called, and that agent can leave out the deny hook. A name nobody else knows cannot
// be taken.
func agyAgentName(agents string) string {
	files, _ := os.ReadDir(agents)
	for _, f := range files {
		if n, ok := strings.CutSuffix(f.Name(), ".md"); ok && agyAgentNameRE.MatchString(n) {
			return n
		}
	}
	var b [8]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand)
	return agyAgent + "-" + hex.EncodeToString(b[:])
}

// agyToolPermission is the judge run's permission mode, set in --settings over whatever the user's settings.json
// says. request-review is agy's default, the mode every validated judge run had; the stream's init must report it.
const agyToolPermission = "request-review"

// agyAgentMode is the judge run's agent mode: "" is agy's default mode, where toolPermission decides (the user's allow
// rules still let a tool run; agyDeny is what wins over those). Left out, agy runs in auto mode
// where it can (or the user's agentMode): with request-review, agy 1.6.5 then ran file reads, writes and commands without
// asking (2026-12-30; strict and always-proceed come before auto mode in agy's docs and were not tried). The init event
// does not name this mode.
const agyAgentMode = ""

// agyAgentFile is the judge agent: given no tools, the main agent only (never a sub-agent), and nothing of the user's:
//   - excludeDefaultComponents (agy 1.2.1) leaves out agy's default prompt sections, and with them the user's GEMINI.md,
//     AGENTS.md, rules, skills and MCP tool names;
//   - inheritCustomizations false (agy 1.1.14) keeps the user's hooks, plugin hooks included, from running. It drops the
//     judge folder's own hooks.json too, so hooks names that file: without that line there is no deny hook. agy reads a
//     path relative to the agent file since 1.3.1; an agy that old does not judge, as it has no --settings (agyNeeds, agy
//     1.4.10);
//   - inheritMcp false (agy 1.1.6) keeps the judge from the user's MCP servers. They are started all the same.
//
// agy 1.6.5 still declares manage_task to such an agent (it lists and stops the run's own background tasks), and
// list_resources and read_resource when the user has an MCP server. No setting was found against that. The deny hook stops
// all three; without it, agy refuses the last two for each server ("not allowed in this context"), manage_task runs, and the
// check after the run refuses the run (2026-12-30, the functions as declared in the conversation database).
const agyAgentFile = `---
name: {name}
description: Leeway's session judge. Reads one session excerpt and answers in the format the message asks for. It has no tools.
tools: []
excludeDefaultComponents: true
inheritCustomizations: false
inheritMcp: false
hooks: [../hooks.json]
mainAgent: true
subagent: false
---
# System Prompt

You judge one AI agent session from the excerpt in the message, following the instructions in the message exactly. You have no tools and never call one: everything you need is in the message. Answer only in the format the message asks for.
`

// AgyArgs is the agy command line (no message text); agent is the judge folder's agent (agyAgentName). timeout bounds the turn on agy's side too.
func AgyArgs(agent, model string, timeout time.Duration) []string {
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{"deny": agyDeny}, "useG1Credits": false,
		"toolPermission": agyToolPermission, "agentMode": agyAgentMode})
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "--agent", agent, "--disable-slash-commands", "--print-timeout", fmt.Sprintf("%ds", agyTimeoutSeconds(timeout)),
		"--settings", string(settings))
}

// agyTimeoutSeconds is the judge time limit in whole seconds for --print-timeout, rounded up and at least 1: agy
// reads 0 as no limit, and an agy judge run must end on its own by its call's Deadline even if Leeway is killed.
func agyTimeoutSeconds(timeout time.Duration) int {
	return max(1, int((timeout+time.Second-1)/time.Second))
}

// shellQuote quotes one argument for the shell agy runs a hook command in (cmd.exe on Windows).
func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var agyDirMu sync.Mutex

// prepareAgyDir makes the judge folder (mode 0700) with its agent and deny hook.
func prepareAgyDir() (dir, agent string, err error) {
	agyDirMu.Lock()
	defer agyDirMu.Unlock()
	dir = AgyJudgeDir()
	agents := filepath.Join(dir, ".agents", "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		return "", "", err
	}
	for _, d := range []string{agyCache(), dir} {
		if err := checkPrivate(d); err != nil {
			return "", "", &ErrConfig{Msg: err.Error()}
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", "", &ErrConfig{Msg: "cannot find the Leeway binary for the agy deny hook: " + err.Error()}
	}
	agent = agyAgentName(agents)
	hook := map[string]any{"leeway-deny-all": map[string]any{"PreToolUse": []any{map[string]any{"matcher": ".*", "hooks": []any{
		map[string]any{"type": "command", "command": shellQuote(exe) + " agy-judge-hook " + shellQuote(dir), "timeout": 10}}}}}}
	hb, _ := json.MarshalIndent(hook, "", "  ")
	for name, body := range map[string][]byte{
		filepath.Join(agents, agent+".md"):          []byte(strings.Replace(agyAgentFile, "{name}", agent, 1)),
		filepath.Join(dir, ".agents", "hooks.json"): hb,
	} {
		if err := writeIfChanged(name, body); err != nil {
			return "", "", err
		}
	}
	return dir, agent, nil
}

// writeIfChanged replaces name with body unless it already holds exactly that. The file is written whole, to a temporary
// one renamed over it, so an agy run starting in the folder never reads an empty or partial file.
func writeIfChanged(name string, body []byte) error {
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, body) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err = cmp.Or(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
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
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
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

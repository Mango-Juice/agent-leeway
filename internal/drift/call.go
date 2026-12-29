package drift

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/proc"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/secrets"
)

// Judges run through the user's own official CLIs: `claude -p` for Claude Code sessions, `codex exec` for Codex
// sessions, `agy` for Antigravity CLI ones (agy_judge.go). This is the only place where session text leaves the machine.
// The prompt and the transcript go on stdin, never on the command line; the system prompt goes in a temporary file.
// LEEWAY_JUDGE_CMD replaces the CLIs with a local program (tests, dry runs): it gets {"tier","system","prompt"} as JSON
// on stdin and prints {"text": ..., "usage": {...}}.

// DefaultTimeout per judge call.
const DefaultTimeout = 30 * time.Minute

// Answer is what one judge call gave.
type Answer struct {
	Text    string
	Usage   config.Usage
	Seconds float64
	Notes   []string // the CLI's own notices (NoteText), also of a call that failed
}

// Call runs one judge call.
func Call(ctx context.Context, tier, system, prompt string, timeout time.Duration) (Answer, error) {
	t0 := time.Now()
	a, err := call(ctx, tier, system, prompt, timeout)
	a.Seconds = time.Since(t0).Seconds()
	return a, err
}

func call(ctx context.Context, tier, system, prompt string, timeout time.Duration) (Answer, error) {
	prov, model, _ := strings.Cut(tier, ":")
	wd, err := privateDir()
	if err != nil {
		return Answer{}, err
	}
	defer os.RemoveAll(wd) // runs on success, error, timeout and cancel (SIGTERM and SIGHUP cancel too)
	if fake := JudgeCmd(); fake != "" {
		text, u, err := callFake(ctx, fake, tier, model, system, prompt, wd, timeout)
		return Answer{Text: text, Usage: u}, asModelErr(tier, err, proc.Result{})
	}
	if prov == "agy" { // its own folder, lock-down and safety record (agy_judge.go)
		text, u, err := callAgy(ctx, tier, system, prompt, timeout)
		return Answer{Text: text, Usage: u}, err
	}
	sys := filepath.Join(wd, "system.md")
	if err := os.WriteFile(sys, []byte(system), 0o600); err != nil {
		return Answer{}, err
	}
	version, err := Preflight(prov) // never run a CLI that lacks a lock-down flag
	if err != nil {
		return Answer{}, err
	}
	exe, err := Resolve(prov)
	if err != nil {
		return Answer{}, fmt.Errorf("%s CLI not found", prov)
	}
	model = CLIModel(tier)
	args := ClaudeArgs(model, sys)
	if prov == "codex" {
		args = CodexArgs(model, cmp.Or(config.CodexEffort[model], "low"), sys, wd)
	}
	if err := checkShimArgs(exe, slices.Concat(args, []string{wd, exe})); err != nil {
		return Answer{}, err
	}
	r, err := proc.Run(ctx, exe, args, wd, judgeEnv(), []byte(Stdin(tier, prompt)), timeout)
	if err != nil {
		debugCall(tier, exe, version, args, r, nil, err)
		return Answer{}, err
	}
	if prov == "claude" {
		text, u, err := parseClaude(r, config.JudgeModel(tier))
		err = asModelErr(tier, err, r)
		debugCall(tier, exe, version, args, r, claudeEvents(r), err)
		return Answer{Text: text, Usage: u}, err
	}
	text, u, notes, err := parseCodex(r, model)
	err = asModelErr(tier, err, r)
	for _, n := range notes {
		if err == nil && strings.HasPrefix(strings.ToLower(n), "model rerouted") { // a model change, never recorded
			err = &ErrModel{Tier: tier, Msg: n}
		}
	}
	debugCall(tier, exe, version, args, r, codexEvents(r), err)
	return Answer{Text: text, Usage: u, Notes: notes}, err
}

// privateDir makes a fresh, empty folder for one judge call: under the user's own cache folder (never a shared
// temporary folder), mode 0700, with an unpredictable name. The caller removes it.
func privateDir() (string, error) {
	base := filepath.Join(config.CacheDir(), "judge")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	for _, d := range []string{config.CacheDir(), base} {
		if err := checkPrivate(d); err != nil {
			return "", &ErrConfig{Msg: err.Error()}
		}
	}
	return os.MkdirTemp(base, "run-")
}

// checkPrivate refuses a judge folder that is a link, that another account owns or that one can write to.
func checkPrivate(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("%s is not a plain folder; refusing to run the judge there", dir)
	}
	return checkOwner(dir, fi)
}

// Stdin is exactly what a judge CLI reads on stdin for a session.
func Stdin(tier, prompt string) string {
	if strings.HasPrefix(tier, "codex:") {
		return prompt + codexSuffix
	}
	return prompt
}

// verboseEnv are variables that make the judge CLIs log verbosely to stderr (and into the diagnostics file);
// they are cleared for judge calls.
var verboseEnv = []string{"RUST_LOG", "RUST_BACKTRACE", "RUST_LIB_BACKTRACE", "ANTHROPIC_LOG", "DEBUG", "CLAUDE_CODE_DEBUG_LOGS_DIR"}

// judgeEnv is the environment of a judge call: the user's, without verbose-logging variables and without the
// variables that name the conversation running Leeway (CallerVars): a judge run is a conversation of its own.
func judgeEnv() []string {
	drop := slices.Clone(verboseEnv)
	for _, v := range CallerVars {
		drop = append(drop, v.Var)
	}
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(drop, func(v string) bool { return strings.EqualFold(k, v) })
	})
}

// JudgeCmd is LEEWAY_JUDGE_CMD, the fake judge of tests and dry runs; a value of only spaces counts as unset.
func JudgeCmd() string { return strings.TrimSpace(os.Getenv("LEEWAY_JUDGE_CMD")) }

// callFake runs LEEWAY_JUDGE_CMD (split on spaces; no shell).
func callFake(ctx context.Context, fake, tier, model, system, prompt, wd string, timeout time.Duration) (string, config.Usage, error) {
	parts := strings.Fields(fake)
	r, err := proc.Run(ctx, parts[0], parts[1:], wd, nil, []byte(py.Dumps(py.NewObject("tier", tier, "system", system, "prompt", prompt))), min(timeout, 10*time.Minute))
	if err != nil {
		return "", config.Usage{}, err
	}
	if r.ExitCode != 0 {
		return "", config.Usage{}, classify("judge command failed: " + py.Tail(trimmed(r.Stderr), 300))
	}
	d, _ := py.Loads(py.DecodeBytes(r.Stdout))
	if d.K != py.Obj {
		return "", config.Usage{}, fmt.Errorf("judge command printed no JSON")
	}
	u := d.Get("usage")
	return py.PyStr(d.Get("text").Or(py.String(""))), config.Usage{Input: num(u.Get("input")), CacheRead: num(u.Get("cache_read")), CacheWrite: num(u.Get("cache_write")),
		Output: num(u.Get("output")), Model: u.Get("model").StrOr(model)}, nil
}

// Resolve finds a provider's CLI. On Windows a native .exe (the native installer's, then any on PATH) is preferred over a
// .cmd/.bat shim.
func Resolve(provider string) (string, error) {
	if runtime.GOOS == "windows" {
		if provider == "claude" {
			p := filepath.Join(config.Home(), ".local", "bin", "claude.exe")
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				return p, nil
			}
		}
		if p, err := exec.LookPath(provider + ".exe"); err == nil {
			return p, nil
		}
	}
	return exec.LookPath(provider)
}

// Available reports whether sessions of this provider can be judged here.
func Available(provider string) bool {
	if JudgeCmd() != "" {
		return true
	}
	_, err := Resolve(provider)
	return err == nil
}

// cmdMeta are characters cmd.exe interprets even inside quotes; with a .cmd/.bat shim we refuse to pass them.
const cmdMeta = "&|<>^%!\"\r\n"

func isShim(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".cmd" || ext == ".bat"
}

// checkShimArgs fails closed when a batch shim would receive characters cmd.exe could interpret.
func checkShimArgs(path string, args []string) error {
	if isShim(path) && strings.ContainsAny(strings.Join(args, ""), cmdMeta) {
		return fmt.Errorf("%s is a batch shim and an argument contains characters cmd.exe would interpret; install the native executable or set a temporary folder without such characters", filepath.Base(path))
	}
	return nil
}

func trimmed(b []byte) string { return strings.TrimSpace(py.DecodeBytes(b)) }

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// ErrLimit marks a usage-limit / rate-limit answer: no further calls should start.
type ErrLimit struct{ Msg string }

func (e *ErrLimit) Error() string { return e.Msg }

// ErrConfig marks a judge CLI that rejected its arguments, is too old, or acted (used a tool) although
// tools are switched off: no further calls should start, and nothing is recorded.
type ErrConfig struct {
	Msg   string // as stored (English)
	Local string // as shown, in the user's language ("": Msg)
}

func (e *ErrConfig) Error() string { return e.Msg }

// Shown is the text in the user's language.
func (e *ErrConfig) Shown() string {
	if e.Local != "" {
		return e.Local
	}
	return e.Msg
}

// localConfigErr is an ErrConfig with a text in the user's language.
func localConfigErr(key string, kv ...any) error {
	stored, shown := textOf(key, kv...)
	return &ErrConfig{Msg: stored, Local: shown}
}

// localErr is a plain judge call error with a stored (English) text and a shown one.
type localErr struct{ msg, local string }

func (e *localErr) Error() string { return e.msg }

func (e *localErr) Shown() string { return e.local }

// textOf is a drift message as stored (English, the rule of messages.SetLang) and as shown.
func textOf(key string, kv ...any) (stored, shown string) {
	return py.Fill(messages.DriftEN(key), kv...), py.Fill(messages.Drift[key], kv...)
}

// shownText is an error's text in the user's language when it has one, else its (stored) text.
func shownText(err error) string {
	var l interface{ Shown() string }
	if errors.As(err, &l) {
		return l.Shown()
	}
	return err.Error()
}

// limitPhrase matches a usage-limit or rate-limit message. It is applied only to the provider's structured
// error (Claude's result on is_error, Codex's error events), never to arbitrary output.
var limitPhrase = regexp.MustCompile(`(?i)\b(rate[ _-]?limit(s|ed)?|usage[ _-]?limit(s)?|quota|too many requests|overloaded|status 429|429 too many|credit balance is too low|out of (extra )?usage)\b`)

func classify(msg string) error {
	msg = strings.TrimSpace(msg)
	if limitPhrase.MatchString(msg) {
		return &ErrLimit{Msg: py.Head(msg, 300)}
	}
	return errors.New(py.Head(msg, 300))
}

// usageBanner is how argument parsers (clap, commander) start an argument error.
var usageBanner = regexp.MustCompile(`(?m)^(Usage:|error: (unexpected|unknown|invalid)|error: unrecognized)`)

// argError recognizes a CLI that rejected its command line (unknown flag, too old).
func argError(r proc.Result, name string) error {
	if r.ExitCode != 0 && usageBanner.MatchString(trimmed(r.Stderr)) {
		return &ErrConfig{Msg: name + " rejected its arguments (is it too old?): " + py.Head(trimmed(r.Stderr), 300)}
	}
	return nil
}

// ErrModel is a judge call refused because the model is unknown or not allowed for the account. The run stops
// (nothing is recorded for it) and the user is asked before another model judges.
type ErrModel struct {
	Tier, Msg string
	// NotTaken: the CLI did not take the model at all (agy: not a model it knows), rather than answering with another
	NotTaken bool
}

func (e *ErrModel) Error() string { return e.Msg }

// IsErrModel reports whether err is an ErrModel, and returns it.
func IsErrModel(err error) (*ErrModel, bool) {
	var m *ErrModel
	ok := errors.As(err, &m)
	return m, ok
}

// modelRefused matches only the refusal texts verified with each CLI (2026-11-23):
//   - claude -p: "There's an issue with the selected model (X). It may not exist or you may not have access to
//     it." (is_error, api_error_status 404; stderr marker [claude-code:unrecognized_model]);
//   - codex exec: turn.failed "The 'X' model is not supported when using Codex with a ChatGPT account."
var modelRefused = regexp.MustCompile(`There's an issue with the selected model|\[claude-code:unrecognized_model\]|model is not supported when using Codex`)

// asModelErr turns a refusal of the model itself (unknown, or not allowed for the account) into ErrModel. The
// Codex notice "Model metadata for X not found" is not a refusal: the call goes on with that model.
func asModelErr(tier string, err error, r proc.Result) error {
	if me, ok := IsErrModel(err); ok {
		me.Tier = cmp.Or(me.Tier, tier)
		return me
	}
	if err == nil || endsCheck(err) || !modelRefused.MatchString(err.Error()+"\n"+trimmed(r.Stderr)) {
		return err
	}
	return &ErrModel{Tier: tier, Msg: NoteText(err.Error())}
}

// NoteText is a CLI's own notice (Codex "error" items: config warnings, deprecation notices, model reroutes, transport
// fallbacks) as shown to people: secrets masked, one line, at most 300 characters.
func NoteText(s string) string {
	return py.Head(strings.Join(strings.Fields(secrets.Mask(s)), " "), 300)
}

// ---------------------------------------------------------------- diagnostics (--debug-log, LEEWAY_DEBUG)

var (
	debugMu   sync.Mutex
	debugPath string
)

// EnableDebug starts the diagnostics file of this run under dir and returns its path. It records, per judge
// call, the CLI and its version, the arguments (they hold no prompt or session text: those go on stdin), the
// exit status, stderr (secrets masked, capped) and the event types and error messages of the output; never the
// answer text, the prompt or the session.
func EnableDebug(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "judge-"+time.Now().Format("20060102-150405")+".log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}
	f.Close()
	debugMu.Lock()
	debugPath = p
	debugMu.Unlock()
	return p, nil
}

// DebugPath is the diagnostics file of this run ("" when off).
func DebugPath() string { debugMu.Lock(); defer debugMu.Unlock(); return debugPath }

// debugCall writes one judge call to the diagnostics file: no prompt, no session, no answer text.
func debugCall(tier, exe, version string, args []string, r proc.Result, events []string, err error) {
	debugMu.Lock()
	defer debugMu.Unlock()
	if debugPath == "" {
		return
	}
	f, ferr := os.OpenFile(debugPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s %s\n", time.Now().Format(time.RFC3339), tier)
	fmt.Fprintf(&b, "cli: %s (%s)\n", redact(exe), version)
	shown := make([]string, len(args))
	for i, a := range args {
		shown[i] = redact(a)
	}
	fmt.Fprintf(&b, "args: %q\n", shown)
	fmt.Fprintf(&b, "exit: %d\n", r.ExitCode)
	if s := strings.TrimSpace(redact(py.DecodeBytes(r.Stderr))); s != "" {
		lines := strings.Split(s, "\n")
		if len(lines) > 12 { // the last lines carry the error; verbose logs are cut
			lines = append([]string{fmt.Sprintf("(%d earlier lines left out)", len(lines)-12)}, lines[len(lines)-12:]...)
		}
		b.WriteString("stderr:\n")
		for _, l := range lines {
			b.WriteString(py.Head(l, 300) + "\n")
		}
	}
	for _, e := range events {
		fmt.Fprintf(&b, "event: %s\n", redact(e))
	}
	if err != nil {
		fmt.Fprintf(&b, "result: error: %s\n", NoteText(err.Error()))
	} else {
		b.WriteString("result: ok\n")
	}
	fmt.Fprintln(f, b.String())
}

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)

// redact makes diagnostics safe to attach to a public issue: secrets masked, the home folder shown as ~ and
// anything that looks like an e-mail address replaced.
func redact(s string) string {
	s = secrets.Mask(s)
	if h := config.Home(); h != "" {
		s = strings.ReplaceAll(s, h, "~")
	}
	return emailRe.ReplaceAllString(s, "<email>")
}

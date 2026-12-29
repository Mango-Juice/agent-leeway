package drift

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// One agy judge call end to end on the fake CLI: the message goes on stdin (never on the command line), the
// lock-down flags and the judge folder are in place, the answer and usage come from the stream, and the call's
// safety record says: no tool ran, permission mode, versions, and each exclusion sign caught the saved run.
func TestAgyJudgeCall(t *testing.T) {
	_, argv := fakeAgy(t, "")
	secret := "session text 한국어 \" ' $HOME [fx:x]"
	a, err := Call(t.Context(), "agy:gemini-4-neon-high", Task+"\nrubric", secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	text, u := a.Text, a.Usage
	if !strings.Contains(text, secret) || !strings.HasPrefix(strings.TrimPrefix(text, "PROMPT="), logs.AgyJudgeMarker) {
		t.Errorf("answer: %q", text)
	}
	if u.Input != 900 || u.CacheRead != 100 || u.Output != 50 || u.Model != "gemini-4-neon-high" {
		t.Errorf("usage: %+v", u)
	}
	args := readText(argv)
	if strings.Contains(args, "session text") || strings.Contains(args, "rubric") {
		t.Error("the message reached the command line")
	}
	for _, want := range []string{"--input-format\x00stream-json", "--agent\x00leeway-judge", "--disable-slash-commands", `"useG1Credits":false`, `"toolPermission":"request-review"`, "--model\x00gemini-4-neon-high",
		// every permission action agy 1.5.20 parses is denied (the eight of command|read_file|write_file|read_url|mcp|execute_url|download_url|unsandboxed)
		`"deny":["read_file(*)","write_file(*)","read_url(*)","execute_url(*)","download_url(*)","command(*)","mcp(*)","unsandboxed(*)"]`} {
		if !strings.Contains(args, want) {
			t.Errorf("command line lacks %q", want)
		}
	}
	agents := filepath.Join(AgyJudgeDir(), ".agents")
	if agent := readText(filepath.Join(agents, "agents", "leeway-judge.md")); !strings.Contains(agent, "tools: []") || !strings.Contains(agent, "subagent: false") {
		t.Errorf("agent file: %s", agent)
	}
	var h map[string]map[string][]struct {
		Matcher string                     `json:"matcher"`
		Hooks   []struct{ Command string } `json:"hooks"`
	}
	hooks := readText(filepath.Join(agents, "hooks.json"))
	if err := json.Unmarshal([]byte(hooks), &h); err != nil || h["leeway-deny-all"]["PreToolUse"][0].Matcher != ".*" ||
		!strings.Contains(h["leeway-deny-all"]["PreToolUse"][0].Hooks[0].Command, "agy-judge-hook") {
		t.Errorf("hooks.json: %s %v", hooks, err)
	}
	cs := closedAgyRuns()
	if len(cs) != 1 {
		t.Fatalf("checks: %+v", cs)
	}
	c := cs[0]
	if c.Outcome != "ok" || c.ToolsExecuted != 0 || c.ToolsBlocked != 0 || c.Permission != "request-review" || c.VersionBefore != "1.5.19" ||
		c.VersionAfter != "1.5.19" || !c.IDCaught || !c.MarkerCaught || !c.FolderCaught || !c.TranscriptSeen || c.CreditText ||
		!slices.Equal(c.AnsweredModels, []string{"gemini-4-neon-high"}) {
		t.Errorf("check: %+v", c)
	}
	if !AgyJudgeIDs()[c.Conversation] {
		t.Error("conversation id not recorded")
	}
	if err := takeAgyLogLost(); err != nil {
		t.Errorf("a missing deny hook log, which the hook makes, is said to be lost: %v", err)
	}
}

// What each run that is not as Leeway set it up means for the check: "config" stops agy judging, "limit" and "model"
// stop the check, "plain" fails this call only. Each has its safety record, but a run without a transcript stays open.
func TestAgyCallSafety(t *testing.T) {
	for _, c := range []struct {
		name, behave string
		env          []string
		kind         string
		says, not    string // in the error
	}{
		{"a tool ran", "tool-done", nil, "config", "agy ran 1 tool step(s)", ""},
		{"the hook stopped a tool", "tool-blocked", nil, "plain", "all blocked", ""},
		{"only the hook's log tells of a stopped tool", "hook-log", nil, "plain", "agy tried 1 tool step(s)", ""},
		{"a denied permission stopped a tool", "tool-denied", nil, "plain", "all blocked", ""},
		{"a tool that ran and failed, or stopped in a way agy does not say", "tool-error", nil, "config", "agy ran 1 tool step(s)", ""},
		{"a credit message", "credit", nil, "limit", "out of quota", ""},
		{"no question before a tool", "always-proceed", nil, "config", "tools would not be asked about", ""},
		{"another permission mode", "strict", nil, "config", `permission mode "strict"`, ""},
		{"no permission mode said", "no-perm", nil, "config", "did not say which permission mode", `""`},
		{"agy updated during the run", "", []string{"VFILE", filepath.Join(t.TempDir(), "v")}, "config", "changed version", ""},
		{"no transcript", "no-save", nil, "config", "not caught by every exclusion", ""},
		{"no transcript and another model", "no-save", []string{"MODEL", "gemini-3-flash"}, "config", "not caught by every exclusion", ""},
		{"another model answered", "", []string{"MODEL", "gemini-3-flash"}, "model", "gemini-3-flash", ""},
		{"the run is named at its end only", "late-id", nil, "ok", "", ""},
		{"the model's name in another case", "", []string{"MODEL", "Gemini-4-Neon-High"}, "ok", "", ""},
		{"a model agy does not know", "bad-model", nil, "model", "invalid model selection", ""},
		{"no run at all", "no-init", nil, "plain", "Please sign in", "permission mode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeAgy(t, c.behave, c.env...)
			err := askAgy(t.Context())
			if errKind(err) != c.kind {
				t.Fatalf("%s, want %s: %v", errKind(err), c.kind, err)
			}
			if err != nil && (!strings.Contains(err.Error(), c.says) || c.not != "" && strings.Contains(err.Error(), c.not)) {
				t.Errorf("says %v", err)
			}
			if me, ok := IsErrModel(err); ok && (me.Tier != "agy:gemini-4-neon-high" || me.NotTaken != (c.behave == "bad-model")) {
				t.Errorf("model error %+v", me)
			}
			cs := closedAgyRuns()
			if c.behave == "no-save" { // the run that closes it reads the transcript then (judge log rule 2)
				if strings.Count(readText(AgyJudgeLog()), `"outcome":"started"`) != 1 || len(cs) != 0 {
					t.Errorf("closed without its transcript: %+v", cs)
				}
			} else if len(cs) != 1 || strings.HasPrefix(cs[0].Outcome, "failed") != (err != nil) {
				t.Errorf("safety record %+v", cs)
			}
		})
	}
	fakeAgy(t, "")
	if _, err := Call(t.Context(), "agy:x", "no marker", "x", time.Minute); errKind(err) != "config" {
		t.Errorf("a judge text without the marker: %v", err)
	}
}

// The judge run's permission mode is the one Leeway sets in --settings, whatever the user's settings.json says
// (none, always-proceed, strict): the call passes the gate with request-review, and the user's file is left as it was.
func TestAgyJudgePermissionOverride(t *testing.T) {
	for _, user := range []string{"", `{"toolPermission":"always-proceed","colorScheme":"dark"}`, `{"toolPermission":"strict"}`} {
		home, argv := fakeAgy(t, "")
		settings := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
		if user != "" {
			writeText(t, settings, user)
		}
		err := askAgy(t.Context())
		if cs := closedAgyRuns(); err != nil || len(cs) != 1 || cs[0].Permission != "request-review" || cs[0].Outcome != "ok" {
			t.Errorf("user settings %q: %v %+v", user, err, cs)
		}
		if !strings.Contains(readText(argv), `"toolPermission":"request-review"`) || readText(settings) != user {
			t.Errorf("user settings %q: not overridden, or changed to %q", user, readText(settings))
		}
	}
}

// The deny hook answers deny for any tool and logs the attempt (id and tool name only).
func TestAgyHook(t *testing.T) {
	dir := t.TempDir()
	out := AgyHook(dir, []byte(`{"conversationId":"c1","toolCall":{"name":"run_command","args":{"CommandLine":"secret"}}}`))
	var v map[string]string
	if json.Unmarshal(out, &v) != nil || v["decision"] != "deny" {
		t.Errorf("hook output %s", out)
	}
	if log := readText(AgyHookLog(dir)); strings.Contains(log, "secret") || hookLines(dir, "c1") != 1 {
		t.Errorf("hook log %s", log)
	}
}

// An agy found as a .cmd shim can never judge (Leeway's own --settings JSON has quotes): the line says so, and does
// not send the user to the temporary folder. A native agy passes as before.
func TestAgyShimSaysTheCause(t *testing.T) {
	if checkShimArgs(`C:/x/agy.cmd`, AgyArgs("gemini-4-neon-high", time.Minute)) == nil {
		t.Fatal("the agy arguments pass a batch shim; the shim refusal says the wrong cause")
	}
	err := agyShimArgs(`C:/Users/x/AppData/Roaming/npm/agy.cmd`)
	if err == nil || !strings.Contains(err.Error(), "batch shim (agy.cmd)") || strings.Contains(err.Error(), "temporary folder") {
		t.Errorf("shim: %v", err)
	}
	if err := agyShimArgs(`C:/x/agy.exe`); err != nil {
		t.Errorf("native: %v", err)
	}
}

// The judge folder's files are written only when their content differs, and then whole (temporary file and
// rename): a reader never sees an empty or partial hooks.json while others prepare the folder. A file naming
// another (or a missing) Leeway binary is rewritten with this one.
func TestAgyJudgeFolderWrites(t *testing.T) {
	fakeAgy(t, "")
	prepare := func() string {
		dir, err := prepareAgyDir()
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	agents := filepath.Join(prepare(), ".agents")
	hooks := filepath.Join(agents, "hooks.json")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				_ = writeIfChanged(hooks, []byte(`{"stale": true}`)) // another Leeway binary preparing the folder: rewritten each time
				_, _ = prepareAgyDir()
			}
		}
	})
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if b, err := os.ReadFile(hooks); err == nil && !json.Valid(b) {
			t.Errorf("a partial hooks.json: %q", b)
			break
		}
	}
	close(stop)
	wg.Wait()
	prepare()
	exe, _ := os.Executable()
	if s := readText(hooks); !strings.Contains(s, filepath.Base(exe)) || strings.Contains(s, "stale") {
		t.Errorf("hooks.json not rewritten for this binary: %s", s)
	}
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // a rewrite would give it the current time
	if err := os.Chtimes(hooks, old, old); err != nil {
		t.Fatal(err)
	}
	prepare()
	if st, _ := os.Stat(hooks); !st.ModTime().Equal(old) {
		t.Error("an unchanged hooks.json was written again")
	}
	if left, _ := filepath.Glob(filepath.Join(agents, ".*.tmp-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// Judge calls running at the same time (the default concurrency) share no state when they check their saved
// runs. Run with -race.
func TestAgyConcurrentCalls(t *testing.T) {
	fakeAgy(t, "", "CONV", "own")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if err := askAgy(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// The credit / quota text: a limit message, not any "429" or "out of".
func TestAgyCreditText(t *testing.T) {
	for s, want := range map[string]bool{
		"You are out of quota; AI credits are off.": true, "429 Too Many Requests": true, "error: status 429": true,
		"rate limit exceeded": true, "out of credits": true, "RESOURCE_EXHAUSTED": true,
		"panic at line 429": false, "fatal: out of memory": false, "checked 429 files": false,
		"HTTP 429": true, "HTTP/1.1 429": true, "[429] Resource has been exhausted": true, "code=429": true, "statusCode 429": true,
		"Rate limits exceeded": true, "rate_limit_exceeded": true, "too_many_requests": true, "TerminalQuotaError": true,
	} {
		if got := agyCreditText.MatchString(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

// The init watch finds the conversation id however the stream is split, once, and never fails a write.
func TestAgyInitWatch(t *testing.T) {
	var got []string
	w := &agyInitWatch{onID: func(s string) { got = append(got, s) }}
	stream := "not json\n{\"event\":\"init\",\"conversation_id\":\"c-1\",\"init\":{}}\n{\"event\":\"init\",\"conversation_id\":\"c-2\"}\n"
	for chunk := range slices.Chunk([]byte(stream), 7) {
		if n, err := w.Write(chunk); err != nil || n != len(chunk) {
			t.Fatalf("write: %d %v", n, err)
		}
	}
	if !slices.Equal(got, []string{"c-1"}) {
		t.Errorf("ids: %v", got)
	}
}

// A judge call records its conversation id while agy is still running, before the call returns: a Leeway killed
// mid-call (no chance to write anything after) still leaves it, with the call's Deadline.
func TestAgyStartedRecordedEarly(t *testing.T) {
	fakeAgy(t, "tool-done-sleep")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = askAgy(ctx)
	}()
	log := ""
	testfake.WaitFor(func() bool { log = readText(AgyJudgeLog()); return log != "" })
	select {
	case <-done:
		t.Error("the call returned before the started record was seen")
	default:
	}
	if !strings.Contains(log, `"outcome":"started"`) || !strings.Contains(log, fakeRun) || !strings.Contains(log, `"deadline":"20`) {
		t.Errorf("the record of a run still going:\n%s", log)
	}
	cancel()
	<-done
	if n := strings.Count(readText(AgyJudgeLog()), `"outcome":"started"`); n != 1 {
		t.Errorf("started records: %d", n)
	}
}

// Log reading leaves a judge run out by any one sign: its recorded id, its first request's marker, or its
// database naming the judge folder.
func TestDropAgyJudge(t *testing.T) {
	old := logs.AgyJudge
	t.Cleanup(func() { logs.AgyJudge = old })
	logs.AgyJudge.IDs = map[string]bool{"id-run": true}
	mk := func(id string, marker, folder bool) *logs.File {
		return &logs.File{Thread: logs.Thread{Tool: "agy", ThreadID: id}, JudgeMarker: marker, JudgeFolder: folder}
	}
	kept := logs.DropAgyJudge([]*logs.File{mk("id-run", false, false), mk("a", true, false), mk("b", false, true), mk("mine", false, false)})
	if len(kept) != 1 || kept[0].Thread.ThreadID != "mine" {
		t.Errorf("kept %d of 4, want only the user's", len(kept))
	}
}

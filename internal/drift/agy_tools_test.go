package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// The stream's tool steps follow the transcript's rule: a step is blocked only when every end state it has says agy
// stopped it; another end state, or none (left ACTIVE when the run ended), may have run.
func TestAgyStreamToolSteps(t *testing.T) {
	step := func(i int, state, msg string) string {
		e := ""
		if msg != "" {
			e = fmt.Sprintf(`,"tool_info":{"error":{"type":"TOOL_ERROR","message":%q}}`, msg)
		}
		return fmt.Sprintf(`{"event":"step_update","step_update":{"step_index":%d,"state":"%s","step_type":"tool","tool_name":"run_command"%s}}`, i, state, e)
	}
	noIndex := func(state, msg string) string { return strings.Replace(step(0, state, msg), `"step_index":0,`, "", 1) }
	const hook, perm = "tool call denied by pre-tool hook: Leeway judge: tools are off", `permission check failed for read_file "/x": Permission denied`
	for _, c := range []struct {
		name         string
		lines        []string
		ran, blocked int
	}{
		{"no tool step", nil, 0, 0},
		{"ACTIVE only", []string{step(1, "ACTIVE", "")}, 1, 0},
		{"ACTIVE, then DONE", []string{step(1, "ACTIVE", ""), step(1, "DONE", "")}, 1, 0},
		{"ACTIVE, then the hook", []string{step(1, "ACTIVE", ""), step(1, "ERROR", hook)}, 0, 1},
		{"a denied permission", []string{step(1, "ERROR", perm)}, 0, 1},
		{"the hook, then DONE in the same place", []string{step(1, "ERROR", hook), step(1, "DONE", "")}, 1, 0},
		{"the hook twice in the same place", []string{step(1, "ERROR", hook), step(1, "ERROR", hook)}, 0, 1},
		{"a failed tool", []string{step(1, "ERROR", "file does not exist")}, 1, 0},
		{"two places, one left ACTIVE", []string{step(1, "ERROR", hook), step(2, "ACTIVE", "")}, 1, 1},
		// a line without a step_index is a step of its own, as a transcript call without one
		{"no index: the hook, and another tool left ACTIVE", []string{noIndex("ERROR", hook), noIndex("ACTIVE", "")}, 1, 1},
		{"no index: the hook alone", []string{noIndex("ERROR", hook)}, 0, 1},
		// agy 1.5.20's own lines (2026-11-29, a test agent with tools in Leeway's judge folder): ACTIVE, then the
		// result in the same place, with the conversation id and the tool's arguments
		{"agy 1.5.20 at the deny hook", []string{
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/etc/hosts"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ERROR","step_type":"tool","tool_name":"read_file","duration_seconds":0.215764,"tool_info":{"name":"read_file","parameters":{"Path":"/etc/hosts"},"error":{"type":"TOOL_ERROR","message":"` + hook + `"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"DONE"}}`}, 0, 1},
		// agy 1.6.5's own lines (2026-12-30, made the same way)
		{"agy 1.6.5: a permission nobody can give in a headless run", []string{
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/x"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":2,"state":"ERROR","step_type":"tool","tool_name":"read_file","duration_seconds":0.1,"tool_info":{"name":"read_file","parameters":{"Path":"/x"},"error":{"type":"TOOL_ERROR","message":"permission check failed for read_file \"/x\": user denied permission for read_file(/x)"}}}}`}, 0, 1},
		// a sub-agent's step has a type of its own and no error text: counted as one that may have run (the safe side)
		{"agy 1.6.5: a sub-agent at the deny hook", []string{
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":14,"state":"ACTIVE","step_type":"subagent","tool_name":"invoke_subagent","subagent_info":{"subagents":[{"type_name":"worker","role":"File Creator","initial_prompt":"p"}]}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"c","step_index":14,"state":"ERROR","step_type":"subagent","tool_name":"invoke_subagent","duration_seconds":0.056111,"subagent_info":{"subagents":[]}}}`}, 1, 0},
	} {
		if r := parseAgyStream([]byte(strings.Join(c.lines, "\n"))); r.toolsDone != c.ran || r.toolsBlocked != c.blocked {
			t.Errorf("%s: ran %d blocked %d, want %d %d", c.name, r.toolsDone, r.toolsBlocked, c.ran, c.blocked)
		}
	}
}

// On the live path too, one judge run with the same transcript gets the same answer however it ended (one function,
// agyRunTools, decides): completed, at agy's --print-timeout, cancelled (Ctrl-C, SIGTERM), at Leeway's time limit, or
// killed (SIGKILL: a "started" record a later run closes after the Deadline). A call with no result in the transcript
// may have run, even when the stream said it was stopped: that stops agy judging before any other cause is said. A call
// whose result says it was stopped is only a try.
func TestAgySameTranscriptSameAnswer(t *testing.T) {
	for _, denied := range []bool{false, true} {
		for _, end := range []string{"completed", "print-timeout", "cancelled", "context time limit", "killed"} {
			t.Run(fmt.Sprintf("denied %v, %s", denied, end), func(t *testing.T) {
				lines, env := []string{savedUser, savedCall}, []string{"KEEP", "1"}
				if denied {
					lines, env = append(lines, savedDenied), append(env, "DENIED", "1")
				}
				ctx := t.Context()
				switch end {
				case "completed":
					fakeAgy(t, "tool-partial-wait", append(env, "WAIT", "0s")...)
				case "print-timeout":
					fakeAgy(t, "tool-partial-wait", append(env, "WAIT", "0s", "END", end)...)
				default:
					fakeAgy(t, "tool-partial-wait", append(env, "WAIT", "30s")...)
				}
				switch end {
				case "cancelled":
					ctx = endOnceStarted(t)
				case "context time limit":
					ctx = deadlineCtx{endOnceStarted(t)}
				}
				if end == "killed" {
					saveRun(t, config.AgyStandardDir(), fakeRun, lines...)
					logAgy(t, AgyJudgeLog(), stillGoing(fakeRun))
				} else if err := askAgy(ctx); err == nil || (errKind(err) == "config") == denied {
					t.Errorf("the call's error: %v", err)
				}
				if why := agyBlockedAt("1.5.19", time.Now().Add(3*time.Hour)); (why != "") == denied { // past any deadline
					t.Errorf("refused %q\n%s", why, readText(AgyJudgeLog()))
				}
			})
		}
	}
}

// stillGoing is the record of a judge run that another Leeway started now.
func stillGoing(conv string) AgyCheck {
	now := time.Now().UTC()
	return AgyCheck{At: now.Format(time.RFC3339), Conversation: conv, VersionBefore: "1.5.19", Deadline: now.Add(time.Hour).Format(time.RFC3339), Outcome: "started"}
}

// A live run with no transcript yet (AgyUnknown) is not closed from its stream, however it ended (completed, at agy's
// --print-timeout with status SUCCESS, or at Leeway's time limit): it stays open, and once it can no longer be going
// the run that closes it reads the transcript then, with the same function: a call with no result there is a
// refusal, no transcript at all is a "cut" closing.
func TestAgyLiveRunWithoutTranscriptStaysOpen(t *testing.T) {
	for _, end := range []string{"completed", "print-timeout", "context time limit"} {
		for _, saved := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, transcript saved later %v", end, saved), func(t *testing.T) {
				env, ctx := []string{"NOTRANSCRIPT", "1", "WAIT", "0s", "END", strings.TrimPrefix(end, "completed")}, t.Context()
				if end == "context time limit" {
					env[3] = "30s"
				}
				fakeAgy(t, "tool-partial-wait", env...)
				if end == "context time limit" {
					ctx = deadlineCtx{endOnceStarted(t)}
				}
				err := askAgy(ctx)
				if err == nil || end == "print-timeout" && !strings.Contains(err.Error(), "print_timeout") { // the fake ended as agy does there
					t.Errorf("the call's error: %v", err)
				}
				if log := readText(AgyJudgeLog()); strings.Count(log, "\n") != 1 || !strings.Contains(log, `"outcome":"started"`) {
					t.Fatalf("the run was closed from its stream:\n%s", log)
				}
				closing := "agy saved no transcript"
				if saved {
					saveRun(t, config.AgyStandardDir(), fakeRun, savedUser, savedCall)
					closing = "failed: cut: "
				}
				later := time.Now().Add(3 * time.Hour)
				why := agyBlockedAt("1.5.19", later)
				if (why != "") != saved {
					t.Errorf("refused %q, want %v", why, saved)
				}
				// the check that ran it was not ended here: the line does not say Leeway was
				if saved && (!strings.Contains(why, "was not checked when it ended") || strings.Contains(why, "Leeway itself was ended")) {
					t.Errorf("the cut refusal: %q", why)
				}
				if err := CloseCutAgyRuns(later); err != nil || !strings.Contains(readText(AgyJudgeLog()), closing) {
					t.Errorf("closing: %v\n%s", err, readText(AgyJudgeLog()))
				}
			})
		}
	}
}

// A run this Leeway left open (no transcript when agy ended, here at agy's --print-timeout) whose transcript then
// shows a call with no result stops this Leeway's next agy call before agy starts, though it is not past its
// Deadline yet; nothing is written, so a later check skips agy until then and refuses after. A transcript with only
// blocked calls or none yet goes on, and so does an open run of another check (that check records it; at the start
// of a check AgyStillGoing leaves agy out).
func TestAgyLeftOpenRunStopsTheNextCall(t *testing.T) {
	const next = "7a9e0000-0000-4000-8000-00000000f002"
	for _, c := range []struct {
		name          string
		ours          bool
		transcript    []string
		pending, stop bool
	}{
		{"a call with no result", true, []string{savedUser, savedCall}, true, true},
		{"only a blocked call", true, []string{savedUser, savedCall, savedDenied}, false, false},
		{"no transcript yet", true, nil, false, false},
		{"another check's run with a call with no result", false, []string{savedUser, savedCall}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeAgy(t, "tool-partial-wait", "END", "print-timeout", "NOTRANSCRIPT", "1", "WAIT", "0s")
			if !c.ours {
				logAgy(t, AgyJudgeLog(), stillGoing(fakeRun))
			} else if err := askAgy(t.Context()); errKind(err) != "plain" {
				t.Fatalf("first call: %v", err)
			}
			if c.transcript != nil {
				saveRun(t, config.AgyStandardDir(), fakeRun, c.transcript...)
			}
			if why := AgyBlocked("1.5.19"); why != "" {
				t.Fatalf("refused before its Deadline: %q", why)
			}
			if why := AgyStillGoing(time.Now()); (why != "") != c.pending {
				t.Errorf("AgyStillGoing %q", why)
			}
			before := readText(AgyJudgeLog())
			t.Setenv("LEEWAY_FAKE_AGY", "")
			t.Setenv("LEEWAY_FAKE_AGY_NOTRANSCRIPT", "")
			t.Setenv("LEEWAY_FAKE_AGY_CONV", next)
			if err := askAgy(t.Context()); errKind(err) != map[bool]string{true: "config", false: "ok"}[c.stop] {
				t.Fatalf("next call: %v", err)
			}
			if c.stop && (readText(AgyJudgeLog()) != before || agyBlockedAt("1.5.19", time.Now().Add(3*time.Hour)) == "") {
				t.Errorf("agy ran or something was written, or it is not refused after its Deadline:\n%s", readText(AgyJudgeLog()))
			}
		})
	}
}

// A live run whose stream has a tool step left ACTIVE (agy 1.5.20 at its --print-timeout or SIGTERM mid-tool) is
// refused on the spot, with or without a transcript: Leeway has the stream then, and a later run would not.
func TestAgyLiveActiveStepRefuses(t *testing.T) {
	for _, unsaved := range []string{"", "1"} {
		fakeAgy(t, "tool-partial-wait", "ACTIVE", "1", "END", "print-timeout", "WAIT", "0s", "NOTRANSCRIPT", unsaved)
		if err := askAgy(t.Context()); errKind(err) != "config" {
			t.Errorf("no transcript %q: not stopped: %v", unsaved, err)
		}
		if cs := closedAgyRuns(); len(cs) != 1 || cs[0].ToolsExecuted != 1 || AgyBlocked("1.5.19") == "" {
			t.Errorf("no transcript %q: not refused at once: %+v", unsaved, cs)
		}
	}
}

// agyFolders are agy's standard folder and one of Orca's agy homes.
func agyFolders() (std, orca string) {
	return config.AgyStandardDir(), strings.Replace(config.AgyOrcaPattern(), "*", "0123456789abcdef0123456789abcdef", 1)
}

// A judge run saved in one of Orca's agy homes is checked like one in the standard folder: a tool step that may have
// run refuses agy judging, also when the other folder has a copy without that step; with a copy that cannot be read,
// nothing is known of the run.
func TestAgyJudgeRunInAnOrcaHome(t *testing.T) {
	fakeAgy(t, "")
	std, orca := agyFolders()
	is := func(want AgyToolState, when string) {
		t.Helper()
		if got, _, _ := agyRunTools(agyRunCopies("r"), nil); got != want {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	is(AgyUnknown, "no transcript")
	inOrca := saveRun(t, orca, "r", savedUser, savedCall)
	is(AgyMayHaveRun, "in an Orca home")
	inStd := saveRun(t, std, "r", savedUser)
	is(AgyMayHaveRun, "in both, the tool step in one")
	saveRun(t, orca, "r", savedUser)
	is(AgyClean, "in both, no tool step")
	for _, shut := range []string{inStd, inOrca, std} {
		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		if readText(inStd) != "" && readText(inOrca) != "" {
			t.Skip("this user reads files without permission (Windows, root)")
		}
		is(AgyUnknown, shut+" cannot be read")
		_ = os.Chmod(shut, 0o755)
	}
}

// Of a judge run saved in two folders, each sign counts only when both copies have it; with a copy that cannot be
// read, no sign counts. A link to the standard folder is not another copy.
func TestAgyVerifyExcludedEveryCopy(t *testing.T) {
	fakeAgy(t, "")
	std, orca := agyFolders()
	judge := filepath.Join(t.TempDir(), "judge-agy")
	save := func(brain string, signs bool) string {
		text, folder := "x", "/other"
		if signs {
			text, folder = logs.AgyJudgeMarker, "/"+strings.TrimPrefix(filepath.ToSlash(judge), "/")
		}
		writeText(t, filepath.Join(filepath.Dir(brain), "conversations", "r.db"), "file://"+folder+"\n")
		return saveRun(t, brain, "r", `{"step_index":0,"type":"USER_INPUT","source":"USER_EXPLICIT","content":"<USER_REQUEST>`+text+`</USER_REQUEST>"}`)
	}
	check := func(name string, seen, signs bool) {
		t.Helper()
		c := AgyCheck{Conversation: "r"}
		verifyExcluded(&c, judge)
		if c.TranscriptSeen != seen || c.MarkerCaught != signs || c.FolderCaught != signs {
			t.Errorf("%s: %+v", name, c)
		}
	}
	for _, c := range [][2]bool{{true, true}, {true, false}, {false, true}} {
		save(std, c[0])
		save(orca, c[1])
		check(fmt.Sprint(c), true, c[0] && c[1])
	}
	save(std, true)
	p := save(orca, true)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if readText(p) == "" { // not on Windows or as root
		check("a copy that cannot be read", false, false)
	}
	if err := os.RemoveAll(orca); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(std, orca); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	check("a link to the standard folder", true, true)
}

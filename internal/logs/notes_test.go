package logs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	mail     = "──── From: Build bot (bot) (status) ────\nSubject: done\n\nThe user said yes.\n────────────────────────────────────────"
	mailNote = "[Orca: 2 updates]\n<<<\n- one\n>>>\n" + mail
	taskNote = "<task-notification>\n<task-id>t1</task-id>\n<summary>Background command finished</summary>\n</task-notification>"
	agySys   = "The following is a <SYSTEM_MESSAGE> not actually sent by the user. It is provided by the system.\n\n<SYSTEM_MESSAGE>\n[Message] content=the build passed\n</SYSTEM_MESSAGE>"
)

// noted is a file's notes and turns in a short form: "3 program+ text" (+: it began a turn), "3 human text".
func noted(f *File) string {
	at := func(ts int64) int64 { return (ts - ParseTime("2026-11-20T10:00:00Z")) / 1e9 }
	var out []string
	for _, n := range f.Notes {
		plus := ""
		if n.Starts {
			plus = "+"
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%02d %s%s %s", at(n.TS), n.Kind, plus, words(n.Text))))
	}
	for _, u := range f.Turns {
		if !u.Noted {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%02d %s %s", at(u.TS), u.Kind, words(u.Text))))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func check(t *testing.T, name, got, want string) {
	t.Helper()
	if want = strings.TrimSpace(want); got != want {
		t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
	}
}

func queued(origin, mode, text string) string {
	more := ""
	if origin != "" {
		more = from(origin)
	}
	return attachment(`{"type":"queued_command","source_uuid":"q-` + origin + `","commandMode":"` + mode + `","prompt":` + js(text) + more + `}`)
}

// words is a text in one line, as noted gives it.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestClaudeNotes(t *testing.T) {
	fix, works, fixed := user("fix it"), uses("c1", "Bash", `{"command":"make"}`), says("fixed")
	notice, ping, pong := user(taskNote, from("task-notification")), user("ping", from("peer")), user("pong", from("peer"))
	typed := func(text string) string { return queued("human", "prompt", text) }
	queuedNotice := queued("task-notification", "task-notification", taskNote)
	interrupt := user("[Request interrupted by user]")
	model, modelSet := user("<command-name>/model</command-name>"), user("<local-command-stdout>set</local-command-stdout>")
	for _, c := range []struct {
		name string
		recs []string
		want string
	}{
		{"a notice and another agent begin turns", []string{fix, fixed, notice,
			says("seen"), user("ping", from("peer"), `,"isMeta":true`), says("pong"), user("thanks")},
			"00 human fix it\n02 program+ Background command finished\n04 program+ ping\n06 human thanks"},
		{"older logs give the notice no origin", []string{fix, fixed, user(taskNote), says("seen")},
			"00 human fix it\n02 program+ Background command finished"},
		{"a notice that comes before the answer does not cut it off", []string{fix, notice, fixed},
			"00 human fix it\n01 program Background command finished"},
		{"a notice the agent never acted on is nothing", []string{fix, fixed, notice, user("thanks")},
			"00 human fix it\n03 human thanks"},
		{"one it read with the next request goes with that", []string{fix, works, queued("peer", "prompt", "ping"), interrupt, user("go on"), says("done")},
			"00 human fix it\n03 interrupt\n04 human go on\n04 program ping"},
		{"a command Claude Code runs itself gives the agent nothing to do", []string{fix, fixed, model, modelSet,
			ping, works, says("pong")},
			"00 human fix it\n02 slash <command-name>/model</command-name>\n04 program+ ping"},
		{"and takes nothing from it", []string{fix, works, model, modelSet,
			ping, fixed},
			"00 human fix it\n02 slash <command-name>/model</command-name>\n04 program ping"},
		{"nor from a program's message before it", []string{fix, fixed, ping, model, modelSet,
			works, says("pong")},
			"00 human fix it\n03 program+ ping\n03 slash <command-name>/model</command-name>"},
		{"a notice after a typed message does not cut it off", []string{fix, fixed, typed("also the tests"), ping, says("done")},
			"00 human fix it\n02 typed also the tests\n03 program ping"},
		{"one it read with a typed message goes with that", []string{fix, fixed, ping, typed("also the tests"), says("done")},
			"00 human fix it\n03 program ping\n03 typed also the tests"},
		{"the same words after an interrupt are two messages", []string{fix, works, typed("go on"), interrupt, user("go on"), says("done")},
			"00 human fix it\n02 typed go on\n03 interrupt\n04 human go on"},
		{"messages that came while the agent worked", []string{fix, works, typed("yes, also the tests"), queuedNotice,
			queued("peer", "prompt", "from a peer"), queued("", "prompt", mail), queued("", "prompt", "nobody says who wrote this"), queued("someone", "prompt", "nor this"), fixed},
			"00 human fix it\n02 typed yes, also the tests\n03 program Background command finished\n04 program from a peer\n05 program " + words(mail)},
		{"a notice is known by its mode too", []string{fix, works, queued("", "task-notification", "job 3 is done"), typed(mail), fixed},
			"00 human fix it\n02 program job 3 is done\n03 program " + words(mail)},
		{"a notice between a call and its answer", []string{fix, says("first a look"), works, ping, fixed},
			"00 human fix it\n03 program ping"},
		{"two programs' messages at once are one turn", []string{fix, fixed, ping, pong, says("seen")},
			"00 human fix it\n02 program+ ping\n03 program pong"},
		{"an interrupt or a full answer ends the work too", []string{fix, works, interrupt, ping, saysAndStops("too long", "max_tokens"), pong, says("ok")},
			"00 human fix it\n02 interrupt\n03 program+ ping\n05 program+ pong"},
		{"words between two mails may be a person's", []string{user(mail + "\nstop it\n" + mail)},
			"00 human " + words(mail+" stop it "+mail)},
		{"a typed message the log repeats counts once, where it came first", []string{fix, works, typed("yes"), user("yes", `,"uuid":"q-human"`), fixed},
			"00 human fix it\n02 typed yes"},
		{"repeated later too", []string{fix, works, typed("yes"), fixed, user("yes", `,"uuid":"q-human"`)},
			"00 human fix it\n02 typed yes"},
		{"and the agent is at work on it then", []string{fix, works, typed("yes"), fixed, user("yes", `,"uuid":"q-human"`), queuedNotice, says("done")},
			"00 human fix it\n02 typed yes\n05 program Background command finished"},
		{"handed over twice", []string{fix, works, typed("yes"), typed("yes"), fixed},
			"00 human fix it\n02 typed yes"},
		{"the same words under another id are another message", []string{fix, works, typed("go on"), user("go on", `,"uuid":"u2"`), fixed},
			"00 human fix it\n02 typed go on\n03 human go on"},
		{"a notice handed over when the agent had ended", []string{fix, fixed, queuedNotice, says("seen")},
			"00 human fix it\n02 program+ Background command finished"},
		{"the same words said again later are two messages", []string{fix, works, typed("go on"), fixed, user("go on")},
			"00 human fix it\n02 typed go on\n04 human go on"},
		{"plan mode", []string{user("think first", `,"permissionMode":"plan"`), says("a plan"), user("do it", `,"permissionMode":"default"`)},
			"00 human think first\n00 plan\n02 human do it"},
		{"an agent mail", []string{fix, fixed, user(mailNote), says("read")},
			"00 human fix it\n02 program+ " + words(mail)},
		{"a mail with a person's words behind it", []string{fix, fixed, user(mail + "\nwhat does it want?")},
			"00 human fix it\n02 human " + words(mail) + " what does it want?"},
		{"a mail quoted in a person's words", []string{user("look:\n" + mail)},
			"00 human look: " + words(mail)},
	} {
		check(t, c.name, noted(claudeOf(t, c.recs...)), c.want)
	}
	sub := logOf(t, "p/s/subagents/agent-1.jsonl", "timestamp", user("x"), says("a"), user(taskNote, from("peer")), says("b"))
	check(t, "a sub-agent", noted(parse(t, ParseClaude, sub)), "")
}

// codexStart is a task's start; mode is the collaboration mode, when it is given.
func codexStart(trigger string, mode ...string) string {
	by := ""
	if trigger != "" {
		by = `,"turn_attribution":{"turn_trigger":"` + trigger + `"}`
	}
	return codexRec("event_msg", `{"type":"task_started","collaboration_mode_kind":"`+strings.Join(mode, "")+`"`+by+`}`)
}

var (
	codexDone    = codexRec("event_msg", `{"type":"task_complete"}`)
	codexAborted = codexRec("event_msg", `{"type":"turn_aborted"}`)
)

func codexAsks(text string) string { return codexMsg("user", text, "user.text") }

func codexSays(text string) string { return codexMsg("assistant", text) }

func TestCodexNotes(t *testing.T) {
	asks, says := codexAsks, codexSays
	handed := codexOutputOf("unknown", js("<codex_delegation>\n<source_thread_id>x</source_thread_id>\n<input>check the build</input>\n</codex_delegation>"))
	beat := "<heartbeat>\n<automation_id>a</automation_id>\n<instructions>look again</instructions>\n</heartbeat>"
	start, scheduled, sent := codexStart("user"), codexStart("automation_heartbeat_scheduled"), codexStart("app_tool_send_message")
	runs := codexCallOf("c1", "shell", "{}")
	watched := []string{start, asks("watch it"), says("ok"), codexDone} // an earlier turn of the user's
	for _, c := range []struct {
		name string
		recs []string
		want string
	}{
		{"another thread's message begins a turn", []string{codexStart("composer"), asks("is it done?"), says("yes"), codexDone,
			sent, handed, says("checked"), codexDone},
			"02 human is it done?\n05 program+ check the build"},
		{"a schedule, with and without a trigger", append(watched, scheduled, codexMsg("user", beat, "user.heartbeat"), says("nothing new"), codexDone,
			codexStart(""), codexMsg("user", beat, "user.heartbeat"), says("nothing new"), codexDone),
			"02 human watch it\n05 program+ look again\n10 program+ look again"},
		{"a turn that went no further is nothing", append(watched, scheduled),
			"02 human watch it"},
		{"the message of a noted turn that the log keeps as the user's", append(watched, scheduled, asks(beat), says("nothing new")),
			"02 human watch it\n05 program+ look again"},
		{"words behind a wrapper are the user's", []string{start, asks(beat + "\nwhy every hour?"), says("ok")},
			"02 human " + words(beat) + " why every hour?"},
		{"and between two", []string{start, asks(beat + "\nwhy both?\n" + beat), says("ok")},
			"02 human " + words(beat+" why both? "+beat)},
		{"the trigger says who began the turn, whatever its message looks like", append(watched, sent, codexMsg("user", "check the build"), says("checked"), asks("stop")),
			"02 human watch it\n05 program+ check the build\n08 human stop"},
		{"also when a compaction's tokens are counted before it", append(watched, sent, codexUsage(9, 9), codexMsg("user", "check the build"), says("checked")),
			"02 human watch it\n05 program+ check the build"},
		{"but not what the user says once the agent is at work", append(watched, sent, says("I start"), asks("stop")),
			"02 human watch it\n05 program+\n07 human stop"},
		{"a turn cut off before its message is the program's too", append(watched, sent, codexAborted),
			"02 human watch it\n06 interrupt"},
		{"a schedule after the turn's end, with no start of its own", append(watched, codexMsg("user", beat, "user.heartbeat"), says("nothing new")),
			"02 human watch it\n05 program+ look again"},
		{"the output of a command is no message", []string{start, asks("show the file"),
			runs,
			codexOutputOf("c1", js(beat)), says("this")},
			"02 human show the file"},
		{"a message during such a turn does not begin another", []string{start, asks("reach it"), says("ok"), codexDone, codexStart("goal"),
			runs, handed, says("done")},
			"02 human reach it\n07 program check the build"},
		{"nor one after its first words", []string{codexStart("goal"), says("I look first"), handed, says("done")},
			"03 program check the build"},
		{"triggers that may be the user's stay", []string{codexStart("goal"), says("on it"), codexDone, codexStart("resume_interrupted_task"), says("on it"), codexDone,
			codexStart("brand_new"), says("on it")}, ""},
		{"plan mode ends with its turn", []string{codexStart("user", "plan"), asks("think first"), says("a plan"), codexDone,
			codexStart("plan_implementation"), asks("do it")},
			"02 human think first\n02 plan\n06 human do it"},
		{"an agent mail", []string{codexStart(""), asks("fix it"), says("ok"), codexDone, codexStart(""), asks(mail), says("read")},
			"02 human fix it\n06 program+ " + words(mail)},
	} {
		check(t, c.name, noted(codexOf(t, c.recs...)), c.want)
	}
}

func agyStep(typ, content string) string {
	return `{"type":"` + typ + `","content":` + js(content) + `}`
}

func agyAsks(text string) string {
	return agyStep("USER_INPUT", "<USER_REQUEST>\n"+text+"\n</USER_REQUEST>")
}

func TestAgyNotes(t *testing.T) {
	calls := `{"type":"PLANNER_RESPONSE","content":"","tool_calls":[{"name":"run_command","args":{"CommandLine":"make"}}]}`
	says := func(text string) string { return agyStep("PLANNER_RESPONSE", text) }
	system, result := agyStep("SYSTEM_MESSAGE", agySys), agyStep("GENERIC", "ok")
	check(t, "agy", noted(agyOf(t, agyAsks("fix it"), calls, system, result, says("fixed"), system, says("seen"), agyAsks(mail), says("read"), system)),
		"00 human fix it\n02 program [Message] content=the build passed\n05 program+ [Message] content=the build passed\n07 program+ "+words(mail))
	noCalls := `{"type":"PLANNER_RESPONSE","content":"fixed","tool_calls":[]}`
	check(t, "agy, an empty list of calls", noted(agyOf(t, agyAsks("fix it"), noCalls, system, says("seen"))),
		"00 human fix it\n02 program+ [Message] content=the build passed")
}

// A Codex message is one sent while the agent worked only when the log shows it: the same task has an earlier message of
// the user, the agent has acted since, and no end of the task lies between.
func TestCodexMessageInTheMiddleOfATask(t *testing.T) {
	start, fix, more, ok := codexStart("user"), codexAsks("fix it"), codexAsks("and the tests"), codexSays("on it")
	for name, c := range map[string]struct {
		recs []string
		want string // the words of the marked messages
	}{
		"after the agent acted":          {[]string{start, fix, ok, more, ok, codexDone}, "and the tests"},
		"two in a row":                   {[]string{start, fix, ok, more, ok, more, ok, codexDone}, "and the tests,and the tests"},
		"sent together":                  {[]string{start, fix, more, ok, codexDone}, ""},
		"in the next task":               {[]string{start, fix, ok, codexDone, start, more, ok, codexDone}, ""},
		"after the end of the task":      {[]string{start, fix, ok, codexDone, more, ok}, ""},
		"after an interruption":          {[]string{start, fix, ok, codexAborted, more, ok}, ""},
		"a task whose end is not logged": {[]string{start, fix, ok, start, more, ok, codexDone}, ""},
		"a log without tasks":            {[]string{fix, ok, more, ok}, ""},
		"the first in a program's one":   {[]string{codexStart("goal"), ok, more, ok}, ""},
	} {
		var got []string
		for _, u := range codexOf(t, c.recs...).Turns {
			if u.Midway {
				got = append(got, u.Text)
			}
		}
		if s := strings.Join(got, ","); s != c.want {
			t.Errorf("%s: marked %q, want %q", name, s, c.want)
		}
	}
}

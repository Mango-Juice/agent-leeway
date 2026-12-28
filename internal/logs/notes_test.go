package logs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// logOf writes one JSON object per record, a second apart, under the time field of the tool.
func logOf(t *testing.T, name, field string, recs ...map[string]any) string {
	t.Helper()
	var b strings.Builder
	for i, r := range recs {
		r[field] = fmt.Sprintf("2026-11-20T10:00:%02dZ", i)
		j, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(j, '\n'))
	}
	p := filepath.Join(t.TempDir(), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// noted is a file's notes and turns in a short form: "3 program+ text" (+: it began a turn), "3 human text".
func noted(t *testing.T, f *File, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	at := func(ts int64) int64 { return (ts - ParseTime("2026-11-20T10:00:00Z")) / 1e9 }
	var out []string
	for _, n := range f.Notes {
		plus := ""
		if n.Starts {
			plus = "+"
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%02d %s%s %s", at(n.TS), n.Kind, plus, strings.Join(strings.Fields(n.Text), " "))))
	}
	for _, u := range f.Turns {
		if !u.Noted {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%02d %s %s", at(u.TS), u.Kind, strings.Join(strings.Fields(u.Text), " "))))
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

func user(text string, more ...any) map[string]any {
	r := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}}
	for i := 0; i < len(more); i += 2 {
		r[more[i].(string)] = more[i+1]
	}
	return r
}

func says(text, stop string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"id": text, "stop_reason": stop, "content": []any{map[string]any{"type": "text", "text": text}}}}
}

func uses(id string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"id": id, "stop_reason": "tool_use",
		"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "make"}}}}}
}

func queued(origin, mode, text string) map[string]any {
	a := map[string]any{"type": "queued_command", "prompt": text, "commandMode": mode, "source_uuid": "q-" + origin}
	if origin != "" {
		a["origin"] = map[string]any{"kind": origin}
	}
	return map[string]any{"type": "attachment", "attachment": a}
}

func from(kind string) map[string]any { return map[string]any{"kind": kind} }

func TestClaudeNotes(t *testing.T) {
	for _, c := range []struct {
		name string
		recs []map[string]any
		want string
	}{
		{"a notice and another agent begin turns", []map[string]any{user("fix it"), says("fixed", "end_turn"), user(taskNote, "origin", from("task-notification")),
			says("seen", "end_turn"), user("ping", "origin", from("peer"), "isMeta", true), says("pong", "end_turn"), user("thanks")},
			"00 human fix it\n02 program+ Background command finished\n04 program+ ping\n06 human thanks"},
		{"older logs give the notice no origin", []map[string]any{user("fix it"), says("fixed", "end_turn"), user(taskNote), says("seen", "end_turn")},
			"00 human fix it\n02 program+ Background command finished"},
		{"a notice that comes before the answer does not cut it off", []map[string]any{user("fix it"), user(taskNote, "origin", from("task-notification")), says("fixed", "end_turn")},
			"00 human fix it\n01 program Background command finished"},
		{"a notice the agent never acted on is nothing", []map[string]any{user("fix it"), says("fixed", "end_turn"), user(taskNote, "origin", from("task-notification")), user("thanks")},
			"00 human fix it\n03 human thanks"},
		{"one it read with the next request goes with that", []map[string]any{user("fix it"), uses("c1"), queued("peer", "prompt", "ping"), user("[Request interrupted by user]"), user("go on"), says("done", "end_turn")},
			"00 human fix it\n03 interrupt\n04 human go on\n04 program ping"},
		{"a command Claude Code runs itself gives the agent nothing to do", []map[string]any{user("fix it"), says("fixed", "end_turn"), user("<command-name>/model</command-name>"), user("<local-command-stdout>set</local-command-stdout>"),
			user("ping", "origin", from("peer")), uses("c1"), says("pong", "end_turn")},
			"00 human fix it\n02 slash <command-name>/model</command-name>\n04 program+ ping"},
		{"and takes nothing from it", []map[string]any{user("fix it"), uses("c1"), user("<command-name>/model</command-name>"), user("<local-command-stdout>set</local-command-stdout>"),
			user("ping", "origin", from("peer")), says("fixed", "end_turn")},
			"00 human fix it\n02 slash <command-name>/model</command-name>\n04 program ping"},
		{"nor from a program's message before it", []map[string]any{user("fix it"), says("fixed", "end_turn"), user("ping", "origin", from("peer")), user("<command-name>/model</command-name>"), user("<local-command-stdout>set</local-command-stdout>"),
			uses("c1"), says("pong", "end_turn")},
			"00 human fix it\n03 program+ ping\n03 slash <command-name>/model</command-name>"},
		{"a notice after a typed message does not cut it off", []map[string]any{user("fix it"), says("fixed", "end_turn"), queued("human", "prompt", "also the tests"), user("ping", "origin", from("peer")), says("done", "end_turn")},
			"00 human fix it\n02 typed also the tests\n03 program ping"},
		{"one it read with a typed message goes with that", []map[string]any{user("fix it"), says("fixed", "end_turn"), user("ping", "origin", from("peer")), queued("human", "prompt", "also the tests"), says("done", "end_turn")},
			"00 human fix it\n03 program ping\n03 typed also the tests"},
		{"the same words after an interrupt are two messages", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "go on"), user("[Request interrupted by user]"), user("go on"), says("done", "end_turn")},
			"00 human fix it\n02 typed go on\n03 interrupt\n04 human go on"},
		{"messages that came while the agent worked", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "yes, also the tests"), queued("task-notification", "task-notification", taskNote),
			queued("peer", "prompt", "from a peer"), queued("", "prompt", mail), queued("", "prompt", "nobody says who wrote this"), queued("someone", "prompt", "nor this"), says("fixed", "end_turn")},
			"00 human fix it\n02 typed yes, also the tests\n03 program Background command finished\n04 program from a peer\n05 program " + strings.Join(strings.Fields(mail), " ")},
		{"a notice is known by its mode too", []map[string]any{user("fix it"), uses("c1"), queued("", "task-notification", "job 3 is done"), queued("human", "prompt", mail), says("fixed", "end_turn")},
			"00 human fix it\n02 program job 3 is done\n03 program " + strings.Join(strings.Fields(mail), " ")},
		{"a notice between a call and its answer", []map[string]any{user("fix it"), says("first a look", "end_turn"), uses("c1"), user("ping", "origin", from("peer")), says("fixed", "end_turn")},
			"00 human fix it\n03 program ping"},
		{"two programs' messages at once are one turn", []map[string]any{user("fix it"), says("fixed", "end_turn"), user("ping", "origin", from("peer")), user("pong", "origin", from("peer")), says("seen", "end_turn")},
			"00 human fix it\n02 program+ ping\n03 program pong"},
		{"an interrupt or a full answer ends the work too", []map[string]any{user("fix it"), uses("c1"), user("[Request interrupted by user]"), user("ping", "origin", from("peer")), says("too long", "max_tokens"), user("pong", "origin", from("peer")), says("ok", "end_turn")},
			"00 human fix it\n02 interrupt\n03 program+ ping\n05 program+ pong"},
		{"words between two mails may be a person's", []map[string]any{user(mail + "\nstop it\n" + mail)},
			"00 human " + strings.Join(strings.Fields(mail+" stop it "+mail), " ")},
		{"a typed message the log repeats counts once, where it came first", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "yes"), user("yes", "uuid", "q-human"), says("fixed", "end_turn")},
			"00 human fix it\n02 typed yes"},
		{"repeated later too", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "yes"), says("fixed", "end_turn"), user("yes", "uuid", "q-human")},
			"00 human fix it\n02 typed yes"},
		{"and the agent is at work on it then", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "yes"), says("fixed", "end_turn"), user("yes", "uuid", "q-human"), queued("task-notification", "task-notification", taskNote), says("done", "end_turn")},
			"00 human fix it\n02 typed yes\n05 program Background command finished"},
		{"handed over twice", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "yes"), queued("human", "prompt", "yes"), says("fixed", "end_turn")},
			"00 human fix it\n02 typed yes"},
		{"the same words under another id are another message", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "go on"), user("go on", "uuid", "u2"), says("fixed", "end_turn")},
			"00 human fix it\n02 typed go on\n03 human go on"},
		{"a notice handed over when the agent had ended", []map[string]any{user("fix it"), says("fixed", "end_turn"), queued("task-notification", "task-notification", taskNote), says("seen", "end_turn")},
			"00 human fix it\n02 program+ Background command finished"},
		{"the same words said again later are two messages", []map[string]any{user("fix it"), uses("c1"), queued("human", "prompt", "go on"), says("fixed", "end_turn"), user("go on")},
			"00 human fix it\n02 typed go on\n04 human go on"},
		{"plan mode", []map[string]any{user("think first", "permissionMode", "plan"), says("a plan", "end_turn"), user("do it", "permissionMode", "default")},
			"00 human think first\n00 plan\n02 human do it"},
		{"an agent mail", []map[string]any{user("fix it"), says("fixed", "end_turn"), user(mailNote), says("read", "end_turn")},
			"00 human fix it\n02 program+ " + strings.Join(strings.Fields(mail), " ")},
		{"a mail with a person's words behind it", []map[string]any{user("fix it"), says("fixed", "end_turn"), user(mail + "\nwhat does it want?")},
			"00 human fix it\n02 human " + strings.Join(strings.Fields(mail), " ") + " what does it want?"},
		{"a mail quoted in a person's words", []map[string]any{user("look:\n" + mail)},
			"00 human look: " + strings.Join(strings.Fields(mail), " ")},
	} {
		f, err := ParseClaude(logOf(t, "p/s.jsonl", "timestamp", c.recs...))
		check(t, c.name, noted(t, f, err), c.want)
	}
	f, err := ParseClaude(logOf(t, "p/s/subagents/agent-1.jsonl", "timestamp", user("x"), says("a", "end_turn"), user(taskNote, "origin", from("peer")), says("b", "end_turn")))
	check(t, "a sub-agent", noted(t, f, err), "")
}

func codexRec(typ string, payload map[string]any) map[string]any {
	return map[string]any{"type": typ, "payload": payload}
}

func codexStart(trigger, mode string) map[string]any {
	p := map[string]any{"type": "task_started", "collaboration_mode_kind": mode}
	if trigger != "" {
		p["turn_attribution"] = map[string]any{"turn_trigger": trigger}
	}
	return codexRec("event_msg", p)
}

var tokens = map[string]any{"type": "event_msg", "payload": map[string]any{"type": "token_count", "info": map[string]any{
	"last_token_usage": map[string]any{"input_tokens": 9}, "total_token_usage": map[string]any{"input_tokens": 9}}}}

func codexMsg(role, text string, kinds ...any) map[string]any {
	p := map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": "input_text", "text": text}}}
	if kinds != nil {
		p["internal_chat_message_metadata_passthrough"] = map[string]any{"content_item_kinds": kinds}
	}
	return codexRec("response_item", p)
}

func TestCodexNotes(t *testing.T) {
	done := codexRec("event_msg", map[string]any{"type": "task_complete"})
	handed := codexRec("response_item", map[string]any{"type": "function_call_output", "name": "send_message_to_thread", "call_id": "unknown",
		"output": "<codex_delegation>\n<source_thread_id>x</source_thread_id>\n<input>check the build</input>\n</codex_delegation>"})
	beat := "<heartbeat>\n<automation_id>a</automation_id>\n<instructions>look again</instructions>\n</heartbeat>"
	meta := codexRec("session_meta", map[string]any{"id": "a", "source": "vscode"})
	for _, c := range []struct {
		name string
		recs []map[string]any
		want string
	}{
		{"another thread's message begins a turn", []map[string]any{meta, codexStart("composer", ""), codexMsg("user", "is it done?", "user.text"), codexMsg("assistant", "yes"), done,
			codexStart("app_tool_send_message", ""), handed, codexMsg("assistant", "checked"), done},
			"02 human is it done?\n05 program+ check the build"},
		{"a schedule, with and without a trigger", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("automation_heartbeat_scheduled", ""), codexMsg("user", beat, "user.heartbeat"), codexMsg("assistant", "nothing new"), done,
			codexStart("", ""), codexMsg("user", beat, "user.heartbeat"), codexMsg("assistant", "nothing new"), done},
			"02 human watch it\n05 program+ look again\n10 program+ look again"},
		{"a turn that went no further is nothing", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("automation_heartbeat_scheduled", "")},
			"02 human watch it"},
		{"the message of a noted turn that the log keeps as the user's", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("automation_heartbeat_scheduled", ""), codexMsg("user", beat, "user.text"), codexMsg("assistant", "nothing new")},
			"02 human watch it\n05 program+ look again"},
		{"words behind a wrapper are the user's", []map[string]any{meta, codexStart("user", ""), codexMsg("user", beat+"\nwhy every hour?", "user.text"), codexMsg("assistant", "ok")},
			"02 human " + strings.Join(strings.Fields(beat), " ") + " why every hour?"},
		{"and between two", []map[string]any{meta, codexStart("user", ""), codexMsg("user", beat+"\nwhy both?\n"+beat, "user.text"), codexMsg("assistant", "ok")},
			"02 human " + strings.Join(strings.Fields(beat+" why both? "+beat), " ")},
		{"the trigger says who began the turn, whatever its message looks like", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("app_tool_send_message", ""), codexMsg("user", "check the build"), codexMsg("assistant", "checked"), codexMsg("user", "stop", "user.text")},
			"02 human watch it\n05 program+ check the build\n08 human stop"},
		{"also when a compaction's tokens are counted before it", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("app_tool_send_message", ""), tokens, codexMsg("user", "check the build"), codexMsg("assistant", "checked")},
			"02 human watch it\n05 program+ check the build"},
		{"but not what the user says once the agent is at work", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("app_tool_send_message", ""), codexMsg("assistant", "I start"), codexMsg("user", "stop", "user.text")},
			"02 human watch it\n05 program+\n07 human stop"},
		{"a turn cut off before its message is the program's too", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexStart("app_tool_send_message", ""), codexRec("event_msg", map[string]any{"type": "turn_aborted"})},
			"02 human watch it\n06 interrupt"},
		{"a schedule after the turn's end, with no start of its own", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "watch it", "user.text"), codexMsg("assistant", "ok"), done,
			codexMsg("user", beat, "user.heartbeat"), codexMsg("assistant", "nothing new")},
			"02 human watch it\n05 program+ look again"},
		{"the output of a command is no message", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "show the file", "user.text"),
			codexRec("response_item", map[string]any{"type": "function_call", "name": "shell", "call_id": "c1", "arguments": "{}"}),
			codexRec("response_item", map[string]any{"type": "function_call_output", "call_id": "c1", "output": beat}), codexMsg("assistant", "this")},
			"02 human show the file"},
		{"a message during such a turn does not begin another", []map[string]any{meta, codexStart("user", ""), codexMsg("user", "reach it", "user.text"), codexMsg("assistant", "ok"), done, codexStart("goal", ""),
			codexRec("response_item", map[string]any{"type": "function_call", "name": "shell", "call_id": "c1", "arguments": "{}"}), handed, codexMsg("assistant", "done")},
			"02 human reach it\n07 program check the build"},
		{"nor one after its first words", []map[string]any{meta, codexStart("goal", ""), codexMsg("assistant", "I look first"), handed, codexMsg("assistant", "done")},
			"03 program check the build"},
		{"triggers that may be the user's stay", []map[string]any{meta, codexStart("goal", ""), codexMsg("assistant", "on it"), done, codexStart("resume_interrupted_task", ""), codexMsg("assistant", "on it"), done,
			codexStart("brand_new", ""), codexMsg("assistant", "on it")}, ""},
		{"plan mode ends with its turn", []map[string]any{meta, codexStart("user", "plan"), codexMsg("user", "think first", "user.text"), codexMsg("assistant", "a plan"), done,
			codexStart("plan_implementation", "default"), codexMsg("user", "do it", "user.text")},
			"02 human think first\n02 plan\n06 human do it"},
		{"an agent mail", []map[string]any{meta, codexStart("", ""), codexMsg("user", "fix it", "user.text"), codexMsg("assistant", "ok"), done, codexStart("", ""), codexMsg("user", mail, "user.text"), codexMsg("assistant", "read")},
			"02 human fix it\n06 program+ " + strings.Join(strings.Fields(mail), " ")},
	} {
		f, err := ParseCodex(logOf(t, "rollout-2026-11-20T10-00-00-a.jsonl", "timestamp", c.recs...))
		check(t, c.name, noted(t, f, err), c.want)
	}
}

func TestAgyNotes(t *testing.T) {
	step := func(typ, content string, calls ...any) map[string]any {
		r := map[string]any{"type": typ, "content": content}
		if calls != nil {
			r["tool_calls"] = calls
		}
		return r
	}
	req := func(s string) map[string]any {
		return step("USER_INPUT", "<USER_REQUEST>\n"+s+"\n</USER_REQUEST>")
	}
	call := map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "make"}}
	f, err := ParseAgy(logOf(t, "brain/c1/.system_generated/logs/transcript_full.jsonl", "created_at",
		req("fix it"), step("PLANNER_RESPONSE", "", call), step("SYSTEM_MESSAGE", agySys), step("GENERIC", "ok"), step("PLANNER_RESPONSE", "fixed"),
		step("SYSTEM_MESSAGE", agySys), step("PLANNER_RESPONSE", "seen"), req(mail), step("PLANNER_RESPONSE", "read"), step("SYSTEM_MESSAGE", agySys)))
	check(t, "agy", noted(t, f, err), "00 human fix it\n02 program [Message] content=the build passed\n05 program+ [Message] content=the build passed\n07 program+ "+strings.Join(strings.Fields(mail), " "))
	empty := step("PLANNER_RESPONSE", "fixed")
	empty["tool_calls"] = []any{}
	f, err = ParseAgy(logOf(t, "brain/c1/.system_generated/logs/transcript_full.jsonl", "created_at", req("fix it"), empty, step("SYSTEM_MESSAGE", agySys), step("PLANNER_RESPONSE", "seen")))
	check(t, "agy, an empty list of calls", noted(t, f, err), "00 human fix it\n02 program+ [Message] content=the build passed")
}

// A Codex message is one sent while the agent worked only when the log shows it: the same task has an earlier message of
// the user, the agent has acted since, and no end of the task lies between.
func TestCodexMessageInTheMiddleOfATask(t *testing.T) {
	done := codexRec("event_msg", map[string]any{"type": "task_complete"})
	aborted := codexRec("event_msg", map[string]any{"type": "turn_aborted"})
	meta := codexRec("session_meta", map[string]any{"id": "a", "source": "vscode"})
	start, fix, more, ok := codexStart("user", ""), codexMsg("user", "fix it", "user.text"), codexMsg("user", "and the tests", "user.text"), codexMsg("assistant", "on it")
	for name, c := range map[string]struct {
		recs []map[string]any
		want string // the words of the marked messages
	}{
		"after the agent acted":          {[]map[string]any{meta, start, fix, ok, more, ok, done}, "and the tests"},
		"two in a row":                   {[]map[string]any{meta, start, fix, ok, more, ok, more, ok, done}, "and the tests,and the tests"},
		"sent together":                  {[]map[string]any{meta, start, fix, more, ok, done}, ""},
		"in the next task":               {[]map[string]any{meta, start, fix, ok, done, start, more, ok, done}, ""},
		"after the end of the task":      {[]map[string]any{meta, start, fix, ok, done, more, ok}, ""},
		"after an interruption":          {[]map[string]any{meta, start, fix, ok, aborted, more, ok}, ""},
		"a task whose end is not logged": {[]map[string]any{meta, start, fix, ok, start, more, ok, done}, ""},
		"a log without tasks":            {[]map[string]any{meta, fix, ok, more, ok}, ""},
		"the first in a program's one":   {[]map[string]any{meta, codexStart("goal", ""), ok, more, ok}, ""},
	} {
		f, err := ParseCodex(logOf(t, "rollout-2026-11-20T10-00-00-a.jsonl", "timestamp", c.recs...))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, u := range f.Turns {
			if u.Midway {
				got = append(got, u.Text)
			}
		}
		if s := strings.Join(got, ","); s != c.want {
			t.Errorf("%s: marked %q, want %q", name, s, c.want)
		}
	}
}

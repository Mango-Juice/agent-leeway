package logs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// at gives a record its ordinal.
func at(ordinal int, record string) string {
	return fmt.Sprintf(`{"ordinal":%d,%s`, ordinal, record[1:])
}

func eventsOf(f *File, kind string) (n int) {
	for _, e := range f.Events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// A sub-agent's rollout begins with its own session_meta and a copy of the parent's records; its
// subagent_history_start_ordinal is the first ordinal of its own (codex-rs/rollout/src/ordinal.rs). The file's own
// session_meta is found by the thread id in the file name (36 characters; a reverted thread's name adds
// "_<rollout id>"), else by the first session_meta. The inherited records' cache events stay out of the child and
// stay in the parent; the thread key (fileID, unique per file) does not change.
func TestCodexOwnSessionMeta(t *testing.T) {
	const parent, child, rollout = "019f0000-0000-7000-8000-00000000aaaa", "019f0000-0000-7000-8000-00000000bbbb", "019f0000-0000-7000-8000-00000000cccc"
	inherited := []string{at(1, codexModel("a")), at(2, codexMsg("developer", "x")), at(3, codexModel("b"))}
	childOf := func(id string) []string {
		meta := codexMeta(id, `,"subagent_history_start_ordinal":4,"parent_thread_id":"`+parent+`"`)
		return append(append([]string{at(0, meta)}, inherited...), at(4, codexModel("c")), at(5, codexModel("d")))
	}
	for _, c := range []struct {
		name               string
		records            []string
		threadID           string // in the name
		models, developers int
	}{
		{"rollout-2026-11-20T10-00-00-" + parent, append([]string{at(0, codexMeta(parent, ""))}, inherited...), parent, 1, 1},
		{"rollout-2026-11-20T10-00-00-" + child, childOf(child), child, 1, 0}, // only c->d is its own
		{"rollout-2026-11-20T11-00-00-" + child + "_" + rollout, childOf(child), child, 1, 0},
		{"rollout-odd-name", childOf(child), "", 1, 0},
		{"rollout-odd-empty", childOf(""), "", 3, 1}, // no usable id: nothing is left out
	} {
		p := logOf(t, c.name+".jsonl", "timestamp", c.records...)
		f := parse(t, ParseCodex, p)
		if m, d := eventsOf(f, "model_change"), eventsOf(f, "developer_msg"); m != c.models || d != c.developers {
			t.Errorf("%s: %d model changes and %d developer messages, want %d and %d", c.name, m, d, c.models, c.developers)
		}
		if f.Thread.ThreadID != fileID(p) || !strings.HasSuffix(c.name, f.Thread.ThreadID) {
			t.Errorf("%s: thread key %q", c.name, f.Thread.ThreadID)
		}
		if a, b := CodexThreadID(p), CodexThreadID(p+".zst"); a != c.threadID || b != c.threadID {
			t.Errorf("%s: thread ids from the name: %q %q", c.name, a, b)
		}
	}
	if fileID(child+".jsonl") == fileID(child+"_"+rollout+".jsonl") {
		t.Error("a reverted rollout shares its thread key with the original: their responses would be merged")
	}
}

// A session_meta without a folder gets the first turn's; a record of a type nobody knows is counted under its name.
func TestCodexFolderOfTheTurnAndUnknownRecords(t *testing.T) {
	f := parse(t, ParseCodex, logOf(t, codexName, "timestamp", codexRec("session_meta", `{"id":"`+codexID+`"}`),
		codexRec("turn_context", `{"cwd":"/w"}`), codexRec("turn_context", `{"cwd":"/other"}`), codexRec("mystery_record", `{}`)))
	if f.Thread.Cwd.S != "/w" || f.Stats.Unknown["codex:mystery_record"] != 1 {
		t.Errorf("folder %q, unknown %v", f.Thread.Cwd.S, f.Stats.Unknown)
	}
}

// The thread's facts: the first session_meta sets them even when a later one carries the
// file's own id; only the cache events go by that. A fractional start ordinal is rounded up in both (ordinal 3 is
// inherited when the start is 3.5).
func TestCodexFirstMetaAndFractionalStart(t *testing.T) {
	const own, other = "019f0000-0000-7000-8000-00000000dddd", "019f0000-0000-7000-8000-00000000eeee"
	f := parse(t, ParseCodex, logOf(t, "rollout-2026-11-20T10-00-00-"+own+".jsonl", "timestamp",
		at(0, codexRec("session_meta", `{"id":"`+other+`","cwd":"/first","cli_version":"1"}`)),
		at(1, codexRec("session_meta", `{"id":"`+own+`","cwd":"/own","cli_version":"2","subagent_history_start_ordinal":3.5}`)),
		at(2, codexModel("a")), at(3, codexModel("b")), at(4, codexModel("c")), at(5, codexModel("d"))))
	if f.Thread.Cwd.S != "/first" || f.Thread.SessionID.S != other || f.Thread.Version.S != "1" {
		t.Errorf("another session_meta was taken: %+v", f.Thread)
	}
	if n := eventsOf(f, "model_change"); n != 1 {
		t.Errorf("model changes %d, want only c->d", n)
	}
}

// The kinds of a message name its parts by their place among all parts, pictures included: the text kept is
// what the person typed, not what the app added, nor the tag after the picture.
func TestCodexTextBesideAPicture(t *testing.T) {
	f := codexOf(t, codexRec("response_item", `{"type":"message","role":"user","content":[`+
		`{"type":"input_text","text":"<image name=[Image #1]>"},{"type":"input_image","image_url":"data:image/png;base64,x"},{"type":"input_text","text":"</image>"},`+
		`{"type":"input_text","text":"Explain this picture."},{"type":"input_text","text":"[added by the app]"}],`+
		`"internal_chat_message_metadata_passthrough":{"content_item_kinds":["user.text","user.image","user.text","user.text","context"]}}`))
	if len(f.Turns) != 1 || f.Turns[0].Text != "<image name=[Image #1]>\nExplain this picture." {
		t.Errorf("%+v", f.Turns)
	}
}

func TestCodexModelPerResponse(t *testing.T) {
	f := codexOf(t, codexModel("gpt-6.2-sol"), codexUsage(5, 5), codexModel("gpt-6-astra"), codexUsage(11, 6))
	if len(f.Steps) != 2 || f.Steps[0].Model.S != "gpt-6.2-sol" || f.Steps[1].Model.S != "gpt-6-astra" || f.Thread.Model.S != "gpt-6.2-sol" {
		t.Errorf("%+v", f.Steps)
	}
}

// Codex repeats a token_count without a new response; the same total written as 5 and as 5.0 is one response.
func TestCodexRepeatedTotalInAnotherForm(t *testing.T) {
	again := strings.ReplaceAll(codexUsage(5, 5), ":5}", ":5.0}")
	if f := codexOf(t, codexUsage(5, 5), again, codexUsage(11, 6)); len(f.Steps) != 2 {
		t.Errorf("%d responses, want 2", len(f.Steps))
	}
}

// Without a start of its own history, a rollout has no inherited records, whatever their ordinals.
func TestCodexNegativeOrdinals(t *testing.T) {
	for _, records := range [][]string{
		{at(-9, codexMeta(codexID, "")), at(-8, codexModel("a")), at(-7, codexModel("b")), at(-6, codexUsage(5, 5))},
		{at(-9, codexModel("a")), at(-8, codexModel("b")), at(-7, codexUsage(5, 5)), at(-6, codexMeta(codexID, ""))},
	} {
		f := parse(t, ParseCodex, logOf(t, codexName, "timestamp", records...))
		if len(f.Steps) != 1 || eventsOf(f, "model_change") != 1 {
			t.Errorf("%d responses, %d model changes, want 1 and 1", len(f.Steps), eventsOf(f, "model_change"))
		}
	}
}

// What Codex did is read from its calls, else, when commands have records of their own, from those: the call is then
// only a wrapper. Every call keeps its time and id.
func TestCodexCalls(t *testing.T) {
	const patch = "*** Begin Patch\n*** Update File: a.go\n"
	item := func(body string) string {
		return codexRec("event_msg", `{"type":"item_completed","item":{"id":"i",`+body+`}}`)
	}
	ran := func(command, kind string, exit int) string {
		return item(fmt.Sprintf(`"type":"CommandExecution","command":["%s"],"parsed_cmd":[{"type":"%s","path":"a.go"}],"exit_code":%d,"aggregated_output":"four"`, command, kind, exit))
	}
	mcp := func(result string) string {
		return item(`"type":"McpToolCall","server":"s","tool":"t","arguments":{},"result":` + result)
	}
	for _, c := range []struct {
		name    string
		records []string
		want    []string // kind, target, failed, characters of output
	}{
		{"a tool of any name", []string{codexCallOf("c", "update_plan", `{}`), codexOutputOf("c", `"ok"`)}, []string{"tool update_plan no 2"}},
		{"a patch", []string{codexCallOf("c", "apply_patch", patch), codexOutputOf("c", `"Process exited with code 1"`)}, []string{"edit edit:a.go yes 26"}},
		{"a patch in code mode", []string{codexCallOf("c", "exec", patch)}, []string{"edit edit:a.go unknown 0"}},
		{"code mode without a patch", []string{codexCallOf("c", "exec", "ls")}, []string{"wrapper exec unknown 0"}},
		{"a command", []string{codexCallOf("c", "shell", `{"command":"go test"}`), codexOutputOf("c", `"Script failed"`)}, []string{"exec cmd:" + H("go test") + " yes 13"}},
		{"a commit", []string{codexCallOf("c", "shell", `{"command":"git commit -m x"}`)}, []string{"commit cmd:" + H("git commit -m x") + " unknown 0"}},
		{"a command with a record", []string{codexCallOf("c", "shell", `{"command":"go test"}`), codexOutputOf("c", `"ok"`), ran("go test", "unknown", 1)},
			[]string{"wrapper shell unknown 2", "exec cmd:" + H("go test") + " yes 4"}},
		{"a read", []string{ran("cat a.go", "read", 0)}, []string{"read read:" + H("cat a.go") + " no 4"}},
		{"a recorded commit", []string{ran("git commit", "unknown", 0)}, []string{"commit cmd:" + H("git commit") + " no 4"}},
		{"file changes", []string{item(`"type":"FileChange","status":"completed","changes":{"a.go":{},"b.go":{}}`)}, []string{"edit_record edit:a.go no 0", "edit_record edit:b.go no 0"}},
		{"file changes as a list", []string{item(`"type":"FileChange","status":"failed","changes":["a.go"]`)}, []string{"edit_record edit:a.go yes 0"}},
		{"an MCP call", []string{mcp(`{"isError":true,"content":[{"type":"text","text":"four"}]}`)}, []string{"mcp mcp:" + H("{}") + " yes 4"}},
		{"an MCP call without a result", []string{mcp(`null`)}, []string{"mcp mcp:" + H("{}") + " no 0"}},
		{"an MCP call whose result cannot be read", []string{mcp(`"four"`)}, []string{"mcp mcp:" + H("{}") + " unknown 0"}},
	} {
		f := codexOf(t, append([]string{codexUsage(5, 5)}, c.records...)...)
		var got []string
		for _, x := range f.Calls {
			got = append(got, fmt.Sprintf("%s %s %s %d", x.Kind, x.Target.S, map[Tri]string{TriNone: "unknown", TriFalse: "no", TriTrue: "yes"}[x.Failed], x.OutChars))
			if x.TS <= 0 || x.CallID.S != "c" && x.CallID.S != "i" || !x.Name.OK {
				t.Errorf("%s: %+v", c.name, x)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// What can explain a cache reset, in the order of the log. The first model and effort are no change, nor is one named
// again.
func TestCodexEvents(t *testing.T) {
	turn := func(model, effort string) string {
		return codexRec("turn_context", `{"model":"`+model+`","effort":`+effort+`}`)
	}
	item := func(kind string) string {
		return codexRec("event_msg", `{"type":"item_completed","item":{"type":"`+kind+`"}}`)
	}
	f := codexOf(t, item("AgentMessage"), turn("a", "null"), turn("a", `"low"`), turn("a", `"low"`), turn("a", `"high"`), turn("b", `"high"`),
		item("SubAgentActivity"), codexRec("event_msg", `{"type":"task_started"}`))
	var got []string
	for _, e := range f.Events {
		got = append(got, e.Kind)
	}
	if want := []string{"effort_change", "model_change", "subagent_activity", "new_user_turn"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// In a log that does not say who wrote a message, one that begins like the app's own text is not the person's.
func TestCodexMessageWithoutItsKind(t *testing.T) {
	f := codexOf(t, codexMsg("user", "<environment_context>x"), codexMsg("user", "# AGENTS.md instructions"), codexMsg("user", ""), codexMsg("user", "Fix it."))
	if len(f.Turns) != 1 || f.Turns[0].Text != "Fix it." {
		t.Errorf("%+v", f.Turns)
	}
}

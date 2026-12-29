package drift

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// renderLog renders the one session of a synthetic log.
func renderLog(t *testing.T, tool string, lines ...string) Session {
	t.Helper()
	return renderLogWith(t, tool, nil, lines...)
}

// renderLogWith is renderLog with a Claude Code sub-agent's log beside the session's.
func renderLogWith(t *testing.T, tool string, agent []string, lines ...string) Session {
	t.Helper()
	dir := t.TempDir()
	const id = "00000000-0000-4000-8000-00000000e001"
	rel := map[string]string{"claude": "demo/" + id + ".jsonl", "codex": "2026/01/15/rollout-2026-01-15T09-00-00-" + id + ".jsonl",
		"agy": id + "/.system_generated/logs/transcript_full.jsonl"}[tool]
	p := filepath.Join(dir, filepath.FromSlash(rel))
	writeText(t, p, strings.Join(lines, "\n")+"\n")
	if agent != nil {
		writeText(t, filepath.Join(strings.TrimSuffix(p, ".jsonl"), "subagents", "agent-a1.jsonl"), strings.Join(agent, "\n")+"\n")
	}
	d := map[string]logs.Discovery{"claude": {ClaudeDir: dir}, "codex": {CodexDirs: []string{dir}}, "agy": {AgyDirs: []string{dir}}}[tool]
	files, _ := logs.Load(logs.Discover(d), 1, nil)
	tb := tablesOf(files...)
	sel := sessionsFrom(tb, fxSince)
	if len(sel) != 1 {
		t.Fatalf("%s: %d sessions in the log, want 1", tool, len(sel))
	}
	return NewRenderer(tb).Session(sel[0].Key, false)
}

func claudeCall(name, input string, failed bool) []string {
	const head = `"sessionId":"00000000-0000-4000-8000-00000000e001","cwd":"/w/demo","version":"2.1.0","entrypoint":"cli"`
	return []string{
		`{"type":"user",` + head + `,"timestamp":"2026-01-15T09:00:00.000Z","uuid":"u1","message":{"role":"user","content":"Fix the typo in notes.md."},"origin":{"kind":"human"}}`,
		`{"type":"assistant",` + head + `,"timestamp":"2026-01-15T09:00:05.000Z","uuid":"a1","message":{"id":"m1","model":"claude-opus-5-5","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"` + name + `","input":` + input + `}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
		fmt.Sprintf(`{"type":"user",%s,"timestamp":"2026-01-15T09:00:06.000Z","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":%v,"content":"done"}]}}`, head, failed),
		`{"type":"assistant",` + head + `,"timestamp":"2026-01-15T09:00:09.000Z","uuid":"a2","message":{"id":"m2","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Fixed."}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
	}
}

func codexCall(name, input string, more ...string) []string {
	lines := []string{
		`{"timestamp":"2026-01-15T09:00:00.000Z","type":"session_meta","payload":{"id":"00000000-0000-4000-8000-00000000e001","session_id":"00000000-0000-4000-8000-00000000e001","cwd":"/w/demo","thread_source":"user"}}`,
		`{"timestamp":"2026-01-15T09:00:00.000Z","type":"turn_context","payload":{"model":"gpt-6.2-astra","cwd":"/w/demo"}}`,
		`{"timestamp":"2026-01-15T09:00:01.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix the typo in notes.md."}]}}`,
		`{"timestamp":"2026-01-15T09:00:05.000Z","type":"response_item","payload":{"type":"custom_tool_call","name":"` + name + `","input":"` + input + `","call_id":"c1"}}`,
	}
	lines = append(lines, more...)
	return append(lines,
		`{"timestamp":"2026-01-15T09:00:07.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"Script completed"}}`,
		`{"timestamp":"2026-01-15T09:00:08.000Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"output_tokens":5},"total_token_usage":{"input_tokens":100}}}}`)
}

// codexItem is an item_completed record: what a code-mode exec ran or changed.
func codexItem(item string) string {
	return `{"timestamp":"2026-01-15T09:00:06.000Z","type":"event_msg","payload":{"type":"item_completed","item":` + item + `}}`
}

func agyCall(name, args string) []string {
	return []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T09:00:00.000Z","content":"<USER_REQUEST>\nFix the typo in notes.md.\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:05.000Z","model":"gemini-4-neon-high","input_tokens":100,"output_tokens":5,"tool_calls":[{"name":"` + name + `","args":` + args + `}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-15T09:00:06.000Z","content":"Command exited with code 0."}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:09.000Z","model":"gemini-4-neon-high","input_tokens":100,"output_tokens":5,"content":"Fixed."}`,
	}
}

// A session that changed files only through commands is never described as having edited nothing, also when no
// command was counted (Codex exec wrappers without their item records).
func TestShellOnlyEditsAreNotCalledNoEdits(t *testing.T) {
	const cmd = `sed -i s/teh/the/ notes.md`
	for name, lines := range map[string][]string{
		"claude":             claudeCall("Bash", `{"command":"`+cmd+`"}`, false),
		"codex":              codexCall("exec", cmd, codexItem(`{"type":"CommandExecution","id":"i1","command":["bash","-lc","`+cmd+`"],"exit_code":0,"aggregated_output":""}`)),
		"codex wrapper only": codexCall("exec", cmd),
		"agy":                agyCall("run_command", `{"CommandLine":"`+cmd+`"}`),
	} {
		tool, _, wrapper := strings.Cut(name, " ")
		S := renderLog(t, tool, lines...)
		a := S.Locs["A1"]
		if !strings.Contains(a, " · no edit-tool record\n") || strings.Contains(S.Text, noEditsLegacy) {
			t.Errorf("%s: %s", name, a)
		}
		if strings.Count(S.Text, editsNote) != 1 || strings.Index(S.Text, editsNote) > strings.Index(S.Text, "[U1]") {
			t.Errorf("%s: the note on edits is not said once before the first request:\n%s", name, S.Text)
		}
		if strings.Contains(a, "1 commands/lookups") == wrapper {
			t.Errorf("%s: the log does not exercise the case it is for: %s", name, a)
		}
	}
}

// An edit tool's files are listed as what that tool recorded; an edit known to have failed is not listed.
func TestEditToolFilesPerTool(t *testing.T) {
	patch := `*** Begin Patch\n*** Update File: notes.md\n@@\n-teh\n+the\n*** End Patch`
	// the patch as a string in code: its line breaks are written \n, as most code-mode calls have it
	inCode := func(file string) string {
		return `await tools.apply_patch(\"*** Begin Patch\\n*** Update File: ` + file + `\\n*** End Patch\");`
	}
	change := func(status string) string {
		return codexItem(`{"type":"FileChange","id":"i1","status":"` + status + `","changes":{"/w/demo/notes.md":{"type":"update"}}}`)
	}
	const listed, failed = "edit tool: notes.md", "edit tool: only failed calls recorded"
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"claude":                            {claudeCall("Edit", `{"file_path":"/w/demo/notes.md"}`, false), listed},
		"claude failed":                     {claudeCall("Edit", `{"file_path":"/w/demo/notes.md"}`, true), failed},
		"codex":                             {codexCall("apply_patch", patch), listed},
		"codex with its record":             {codexCall("exec", patch, change("completed")), listed},
		"codex whose record says failed":    {codexCall("exec", patch, change("failed")), failed},
		"codex patch in code":               {codexCall("exec", inCode(`notes.md\\n@@\\n-teh\\n+the`)), listed},
		"codex patch in code, recorded":     {codexCall("exec", inCode(`notes.md\\n@@\\n-teh\\n+the`), change("completed")), listed},
		"codex patch in code, failed":       {codexCall("exec", inCode(`notes.md\\n@@\\n-teh\\n+the`), change("failed")), failed},
		"codex patch in joined strings":     {codexCall("exec", inCode(`notes.md\\n\" + \"@@`)), listed},
		"codex patch in an array":           {codexCall("exec", inCode(`notes.md\",\"@@\",\"-teh`)), listed},
		"codex name put in by the code":     {codexCall("exec", inCode("${f}")), "edit tool: file not named"},
		"codex name put in by code, failed": {codexCall("exec", inCode("${f}"), change("failed")), failed},
		"codex Windows path in code":        {codexCall("exec", inCode(`D:\\src\\notes.md`)), "edit tool: file not named"},
		"codex failed, then worked":         {codexCall("exec", patch, change("failed"), change("completed")), listed},
		"codex one of two recorded":         {codexCall("exec", inCode(`other.md\\n@@`), change("completed")), "edit tool: other.md, notes.md"},
		"codex failed, then patched again":  {codexCall("apply_patch", patch, change("failed")), listed},
		"codex one recorded as failed":      {codexCall("exec", inCode(`other.md\\n@@`), change("failed")), "edit tool: other.md"},
		"agy":                               {agyCall("edit_file", `{"Path":"/w/demo/notes.md"}`), listed},
		"agy without a path in its input":   {agyCall("edit_file", `{}`), "edit tool: file not named"},
	} {
		tool, _, _ := strings.Cut(name, " ")
		if a := renderLog(t, tool, c.lines...).Locs["A1"]; !strings.Contains(a, " · "+c.want+"\n") {
			t.Errorf("%s: %s\nwant %s", name, a, c.want)
		}
	}
}

// Only a patch in code is cut: a path that holds the two characters \n elsewhere stays whole.
func TestEditedFileKeepsWindowsPaths(t *testing.T) {
	for _, tool := range []string{"claude", "codex", "agy"} {
		c := pipeline.CallRow{Tool: tool}
		c.Kind, c.Name, c.Path = "edit", logs.Some("Edit"), logs.Some(`D:\n-body\notes.md`)
		if got, want := editedFile(c), baseName(c.Path.S); got != want {
			t.Errorf("%s: got %s, want %s", tool, got, want)
		}
	}
}

// "no tool calls recorded" is said only when the raw logs are certain: a turn with a reply and nothing but talk. Any
// record that could stand for a tool, or cannot be read, gives the general wording.
func TestNoToolCallsOnlyWhenCertain(t *testing.T) {
	claude, codex, agy := claudeCall("Bash", `{}`, false), codexCall("exec", "ls"), agyCall("run_command", `{}`)
	claudeAsks, claudeResult, claudeReplies := claude[0], claude[2], claude[3]
	codexStart, codexWrapper, codexUsage := codex[:3], codex[3], codex[5] // the start ends with the user's message
	agyAsks, agyResult, agyReplies := agy[0], agy[2], agy[3]
	const codexReplies = `{"timestamp":"2026-01-15T09:00:06.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Fixed."}]}}`
	const route = `{"type":"api-request-route","timestamp":"2026-01-15T09:00:03.000Z","provider":"anthropic"}`
	// each log is asks + (the record under test) + replies
	asks := map[string][]string{"claude": {claudeAsks}, "codex": codexStart, "agy": {agyAsks}}
	replies := map[string][]string{"claude": {route, claudeReplies}, "codex": {codexReplies, codexUsage}, "agy": {agyReplies}}
	const at = `"timestamp":"2026-01-15T09:00:04.000Z"`
	more := map[string]map[string]string{
		"claude": {"an unknown record": `{"type":"new-tool",` + at + `}`, "an unknown part": `{"type":"assistant",` + at + `,"message":{"role":"assistant","content":[{"type":"server_tool_use"}]}}`,
			"a broken line": `{"type":"assis`, "a line that is no object": `null`, "a tool result without its call": claudeResult,
			"an untimed note of a call": `{"type":"call-started"}`, "a permission hook": `{"type":"attachment",` + at + `,"attachment":{"hookEvent":"PermissionRequest"}}`,
			"a text that announces a call": strings.Replace(claudeReplies, `"role":"assistant"`, `"role":"assistant","stop_reason":"tool_use"`, 1),
			"a tool hook":                  `{"type":"attachment",` + at + `,"attachment":{"type":"hook_success","hookEvent":"PostToolUse"}}`},
		"codex": {"a wrapper without items": codexWrapper, "a web search": `{` + at + `,"type":"response_item","payload":{"type":"web_search_call"}}`,
			"an unknown item": codexItem(`{"type":"SomethingNew"}`), "a line that is no object": `null`, "an unknown type": `{` + at + `,"type":"new"}`, "a record without a time": `{"type":"event_msg","payload":{"type":"x"}}`},
		"agy": {"a result without its call": agyResult, "a line that is no object": `[1]`, "an unknown step": `{"type":"NEW","created_at":"2026-01-15T09:00:04.000Z"}`},
	}
	for tool := range asks {
		if a := renderLog(t, tool, slices.Concat(asks[tool], replies[tool])...).Locs["A1"]; !strings.Contains(a, " · no tool calls recorded\nlast reply: Fixed.") {
			t.Errorf("%s, talk only: %s", tool, a)
		}
		for name, l := range more[tool] {
			if a := renderLog(t, tool, slices.Concat(asks[tool], []string{l}, replies[tool])...).Locs["A1"]; !strings.Contains(a, " · no edit-tool record\n") {
				t.Errorf("%s with %s: %s", tool, name, a)
			}
		}
	}
	// a call at the turn's edge: stamped with the next request's time or later, but before it in the file
	next := strings.NewReplacer("09:00:00.000Z", "09:00:20.000Z", `"u1"`, `"u9"`).Replace(claudeAsks)
	for _, at := range []string{"09:00:20.000Z", "09:00:20.010Z"} {
		call := strings.Replace(claude[1], "09:00:05.000Z", at, 1)
		if a := renderLog(t, "claude", claudeAsks, claudeReplies, call, next).Locs["A1"]; !strings.Contains(a, " · no edit-tool record\n") {
			t.Errorf("a call at %s before the next request: %s", at, a)
		}
	}
	text := func(at string) string { return strings.Replace(claudeReplies, "09:00:09.000Z", at, 1) }
	callAt := func(at string) string { return strings.Replace(claude[1], "09:00:05.000Z", at, 1) }
	if a := renderLog(t, "claude", claudeAsks, claudeReplies, text("09:00:20.010Z"), callAt("09:00:20.020Z"), next).Locs["A1"]; !strings.Contains(a, " · no edit-tool record\n") {
		t.Errorf("a text, then a call, before the next request: %s", a)
	}
	if a := renderLog(t, "claude", claudeAsks, claudeReplies, next, text("09:00:19.000Z"), callAt("09:00:19.010Z"), text("09:00:25.000Z")).Locs["A2"]; !strings.Contains(a, " · no edit-tool record\n") {
		t.Errorf("a text, then a call, after the request but stamped before it: %s", a)
	}
	later := strings.Replace(claude[1], "09:00:05.000Z", "09:00:21.000Z", 1)
	if a := renderLog(t, "claude", claudeAsks, claudeReplies, next, later).Locs["A1"]; !strings.Contains(a, " · no tool calls recorded\n") {
		t.Errorf("a call of the next turn counts for this one: %s", a)
	}
	// a sub-agent at work during the turn, though it only talked and its start is before the request
	var agent []string
	for _, l := range []string{strings.Replace(claudeAsks, "09:00:00.000Z", "08:59:00.000Z", 1), claudeReplies} {
		agent = append(agent, strings.Replace(l, `"type":`, `"isSidechain":true,"agentId":"a1","type":`, 1))
	}
	if a := renderLogWith(t, "claude", agent, claudeAsks, claudeReplies).Locs["A1"]; !strings.Contains(a, " · no edit-tool record\n") {
		t.Errorf("a sub-agent was at work: %s", a)
	}
	untimed := strings.Replace(claudeAsks, `"timestamp":"2026-01-15T09:00:00.000Z",`, "", 1)
	if a := renderLog(t, "claude", claudeAsks, claude[1], claudeResult, claudeReplies, untimed).Locs["A1"]; strings.Contains(a, "no agent activity") || strings.Contains(a, "no tool calls") {
		t.Errorf("a next request without a time: %s", a)
	}
	if a := renderLog(t, "claude", claudeAsks, claude[1], claudeResult, claudeReplies, untimed).Locs["A2"]; strings.Contains(a, "no tool calls") {
		t.Errorf("a request without a time: %s", a)
	}
	// nothing at all after the request is still "no agent activity"; a wrapper alone is activity
	if a := renderLog(t, "codex", codexStart...).Locs["A1"]; !strings.HasPrefix(a, "activity: no agent activity recorded\n") {
		t.Errorf("nothing after the request: %s", a)
	}
	if a := renderLog(t, "codex", slices.Concat(codexStart, []string{codexWrapper})...).Locs["A1"]; !strings.HasPrefix(a, "activity: 0 responses · no edit-tool record\n") {
		t.Errorf("a wrapper alone: %s", a)
	}
}

func TestEditTextListsFourNames(t *testing.T) {
	var calls []pipeline.CallRow
	for _, n := range []string{"a", "b", "a", "c", "d", "e", "f"} {
		c := pipeline.CallRow{}
		c.Kind, c.Path = "edit", logs.Some("/w/"+n+".go")
		calls = append(calls, c)
	}
	if got, want := editText(calls), "edit tool: a.go, b.go, c.go, d.go and 2 more"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The lines the transcript adds under a request (a setting change, the attachments) are shown to the judge but are not
// the user's words: a quote of them is not verified as such.
func TestAddedLinesAreNotTheUsersWords(t *testing.T) {
	const setting = "The user changed setting `Agent Mode` from Fast to Planning."
	agy := agyCall("run_command", `{}`)
	agy[0] = strings.Replace(agy[0], `</USER_REQUEST>`, `</USER_REQUEST>\n<USER_SETTINGS_CHANGE>\n`+setting+`\n</USER_SETTINGS_CHANGE>`, 1)
	codex := codexCall("exec", "ls")
	codex[2] = strings.Replace(codex[2], "Fix the typo in notes.md.", `# Files mentioned by the user:\n\n## plan.pdf: /w/plan.pdf\n\n## My request for Codex:\nFix the typo in notes.md.`, 1)
	for _, c := range []struct {
		tool, added string
		lines       []string
	}{{"agy", "[setting change] " + setting, agy}, {"codex", "(attachments: ", codex}} {
		S := renderLog(t, c.tool, c.lines...)
		if !strings.Contains(S.Text, "\n"+c.added) {
			t.Fatalf("%s: the transcript does not have the added line:\n%s", c.tool, S.Text)
		}
		if got := S.Locs["U1"]; got != "Fix the typo in notes.md." {
			t.Errorf("%s: U1 is %q", c.tool, got)
		}
	}
}

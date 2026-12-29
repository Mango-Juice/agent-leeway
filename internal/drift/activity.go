package drift

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// agentWork is what a session's agent did: its calls, responses and threads, the root threads' files and replies.
type agentWork struct {
	calls   []pipeline.CallRow
	steps   []pipeline.StepRow
	threads []logs.Thread
	files   []string
	replies []reply
	toolLog func() toolLog // read only when a stretch has no counted call
}

// between describes what the agent did in [lo, hi), and its last reply there.
func (w agentWork) between(lo, hi spot) string {
	var calls []pipeline.CallRow
	for _, c := range w.calls {
		if callSpot(c).in(lo, hi) {
			calls = append(calls, c)
		}
	}
	steps := 0
	for _, s := range w.steps {
		if stepSpot(s).in(lo, hi) {
			steps++
		}
	}
	spawned, others := 0, false // others: another thread of the session was at work meanwhile
	for _, x := range w.threads {
		if (spot{ts: x.Start}).in(lo, hi) && !isUserThread(x) {
			spawned++
		}
		others = others || !slices.Contains(w.files, x.File) && (x.Start == logs.NaT || x.End == logs.NaT || x.Start < hi.ts && x.End >= lo.ts)
	}
	last := "" // a reply is never empty
	for _, r := range w.replies {
		if r.at.in(lo, hi) {
			last = r.text
		}
	}
	toolFree := len(calls) == 0 && !others && lo.ts != logs.NaT && hi.ts != logs.NaT && w.toolLog().toolFree(lo.ts, hi.ts)
	return "activity: " + summarize(calls, steps, spawned, toolFree, last != "") + "\nlast reply: " + cmp.Or(Clip(last, MaxA), "(none recorded)")
}

type reply struct {
	at   spot
	text string
}

// repliesOf are the agent's visible replies in the threads, in order.
func repliesOf(tool string, threads []logs.Thread) []reply {
	var out []reply
	for _, x := range threads {
		out = append(out, agentMessages(tool, x)...)
	}
	slices.SortStableFunc(out, func(a, b reply) int {
		switch {
		case a.at.before(b.at):
			return -1
		case b.at.before(a.at):
			return 1
		}
		return cmp.Compare(a.text, b.text)
	})
	return out
}

// agentMessages lists the agent's visible replies in a root thread file, never its thinking. A
// line that cannot be read is skipped.
func agentMessages(tool string, x logs.Thread) []reply {
	var out []reply
	n := 0
	mark := map[string]string{"agy": `"PLANNER_RESPONSE"`, "codex": `"role":"assistant"`, "claude": `"type":"assistant"`}[tool]
	_ = logs.ReadRawLines(x.File, func(line string) {
		n++
		if !strings.Contains(line, mark) {
			return
		}
		o, _ := py.Loads(line)
		at, text := o.Get("timestamp"), ""
		switch p := o.Get("payload"); {
		case tool == "claude":
			text = joinTexts(o.Get("message").Get("content"), "text")
		case tool == "codex" && p.Get("type").S == "message" && p.Get("role").S == "assistant" && !o.Get("metadata").Get("inherited_user_message").Truthy():
			text = joinTexts(p.Get("content"), "")
		case tool == "agy" && o.Get("type").S == "PLANNER_RESPONSE":
			at, text = o.Get("created_at"), py.PyStr(o.Get("content").Or(py.String("")))
		}
		if ts := logs.ParseTime(at.S); ts != logs.NaT && py.Strip(text) != "" {
			out = append(out, reply{spot{ts, x.ThreadID, n}, text})
		}
	})
	return out
}

// joinTexts are the texts of a message's parts of one type ("" = any).
func joinTexts(content py.Value, typ string) string {
	var parts []string
	for _, c := range listOf(content) {
		if c.K == py.Obj && (typ == "" || c.Get("type").S == typ) {
			parts = append(parts, textField(c, "text"))
		}
	}
	return strings.Join(parts, "\n")
}

func textField(c py.Value, key string) string {
	if !c.Has(key) {
		return ""
	}
	return py.PyStr(c.Get(key))
}

// summarize describes what the agent did between two user requests. toolFree: the logs are certain to hold no tool
// use there; replied: they hold a reply.
func summarize(calls []pipeline.CallRow, nSteps, spawned int, toolFree, replied bool) string {
	if nSteps == 0 && len(calls) == 0 && toolFree && !replied {
		return "no agent activity recorded"
	}
	n, failed, inARow, commits := 0, 0, 0, 0
	lastFailed := false
	counts := map[string]int{}
	for _, c := range calls {
		if !slices.Contains([]string{"exec", "read", "search", "commit", "mcp"}, c.Kind) {
			continue
		}
		n++
		if c.Kind == "commit" {
			commits++
		}
		if c.Target.OK {
			counts[c.Target.S]++
		}
		if c.Failed == logs.TriTrue {
			failed++
			if lastFailed {
				inARow++
			}
		}
		lastFailed = c.Failed == logs.TriTrue
	}
	repeated := 0
	for _, k := range counts {
		repeated += max(0, k-2)
	}
	parts := []string{fmt.Sprintf("%d responses", nSteps)}
	add := func(n int, format string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf(format, n))
		}
	}
	add(n, "%d commands/lookups")
	if failed > 0 {
		parts[1] += fmt.Sprintf(" (%d failed)", failed)
	}
	add(repeated, "same command repeated %dx")
	add(inARow, "%d consecutive failures")
	if toolFree && replied { // without a reply the turn may have been cut off: not said
		parts = append(parts, "no tool calls recorded")
	} else {
		parts = append(parts, editText(calls))
	}
	add(spawned, "%d sub-agents")
	add(commits, "%d commit commands")
	return strings.Join(parts, " · ")
}

// editsNote is said once, under the transcript's heading, as on every line it would push turns out of sessions at
// MaxBody. It stands outside every location, so it cannot be cited.
const editsNote = "File edits are listed only as an edit tool recorded them; files may also have changed in other ways, such as through commands."

// editText is the edit part of an activity line, worded so that neither a list nor its absence can be quoted as
// everything that changed.
func editText(calls []pipeline.CallRow) string {
	names, unnamed, failed := editedNames(calls)
	switch {
	case len(names) > 0:
		return "edit tool: " + firstNames(names)
	case unnamed:
		return "edit tool: file not named"
	case failed:
		return "edit tool: only failed calls recorded"
	}
	return "no edit-tool record"
}

// patchNameEnd is where a file name ends in a patch written as a string in code (Codex's code-mode exec): at its
// line break, which is the two characters \n there, or at the end of the string. The log reader takes the rest of the
// line as part of the name.
var patchNameEnd = regexp.MustCompile("(?:\\\\r)?\\\\n|[\"`]")

// editedFile is the name of the file an edit call names ("" when it names none for certain).
func editedFile(c pipeline.CallRow) string {
	p := c.Path.S
	if c.Tool == "codex" && c.Kind == "edit" && c.Name.S == "exec" {
		if i := patchNameEnd.FindStringIndex(p); i != nil {
			p = p[:i[0]]
		}
		if strings.Contains(p, "${") || strings.Contains(p, `\`) { // put in by the code, or a Windows path cut at a folder's n
			return ""
		}
	}
	return baseName(p)
}

// editedNames are the names of the files an edit tool changed, in first-seen order, without edits known to have
// failed; unnamed says there was an edit whose file the log does not name, failed that there was a failed one. Codex
// logs an edit twice, as the call and as one record per file (edit_record): a record says for its file whether it
// worked, and the call is not read. That call is known by its id, or, for an exec, whose id the records do not have, by
// its file; beside records, an exec that names no file is taken for one of theirs.
func editedNames(calls []pipeline.CallRow) (names []string, unnamed, failed bool) {
	ids, files := map[string]bool{}, map[string]bool{} // of the records
	for _, c := range calls {
		if c.Kind == "edit_record" {
			ids[c.CallID.S], files[editedFile(c)], files[""] = true, true, true
		}
	}
	have := map[string]bool{}
	for _, c := range calls {
		b := editedFile(c)
		if c.Kind != "edit_record" && (c.Kind != "edit" || c.Name.S == "exec" && files[b] || c.CallID.S != "" && ids[c.CallID.S]) {
			continue
		}
		switch {
		case c.Failed == logs.TriTrue:
			failed = true
		case b == "":
			unnamed = true
		case !have[b]:
			have[b] = true
			names = append(names, b)
		}
	}
	return names, unnamed, failed
}

// firstNames lists up to four names and how many more there are.
func firstNames(names []string) string {
	s := strings.Join(names[:min(4, len(names))], ", ")
	if len(names) > 4 {
		s += fmt.Sprintf(" and %d more", len(names)-4)
	}
	return s
}

// baseName is the file name in a path recorded in a log. Only on Windows is a backslash a separator too.
func baseName(p string) string {
	seps := "/"
	if os.PathSeparator == '\\' {
		seps = `/\`
	}
	if i := strings.LastIndexAny(p, seps); i >= 0 {
		return p[i+1:]
	}
	return p
}

// toolLog is what a session's raw logs say about tool use besides the counted calls, for the one case where the
// judge is told that no tool was called. It lists what is certainly talk (isTalk); every other record counts as
// possible tool use, so a record kind this version does not read (a web search, a new tool) never becomes "no tool
// calls recorded".
type toolLog struct {
	other      []span // the records that are not certainly talk
	incomplete bool   // a record that cannot be read, is of an unknown type or has no time: nothing is certain
}

// span is when a record may have been made. Where the file order and the times disagree, it covers both: a call that
// stands before the next request but is stamped after it counts for both turns.
type span struct{ from, to int64 }

func readToolLog(tool string, files []string) toolLog {
	var l toolLog
	for _, f := range files {
		var st logs.Stats
		var times []int64 // of the records with a time, in file order
		var other []int   // the places in times of those that are not certainly talk
		err := logs.ReadLines(f, &st, func(o py.Value) {
			typ := o.Get("type").S
			if !logs.KnownType(tool, typ) {
				l.incomplete = true
				return
			}
			at := "timestamp"
			if tool == "agy" {
				at = "created_at"
			}
			ts, talk := logs.ParseTime(o.Get(at).S), isTalk(tool, typ, o)
			if ts == logs.NaT && untimedToolNote[typ] && len(times) > 0 {
				ts = times[len(times)-1]
			}
			if ts != logs.NaT {
				times = append(times, ts)
				if !talk {
					other = append(other, len(times)-1)
				}
			} else if !talk {
				l.incomplete = true
			}
		})
		l.incomplete = l.incomplete || err != nil || st.Broken > 0 || st.NotObject > 0
		l.other = append(l.other, spans(times, other)...)
	}
	return l
}

// spans gives the records at the places in at: from no later than any record after them in the file, to no earlier
// than any record before them.
func spans(times []int64, at []int) []span {
	latest, earliest := slices.Clone(times), slices.Clone(times) // up to and from each place
	for i := 1; i < len(times); i++ {
		latest[i] = max(latest[i], latest[i-1])
	}
	for i := len(times) - 2; i >= 0; i-- {
		earliest[i] = min(earliest[i], earliest[i+1])
	}
	out := make([]span, 0, len(at))
	for _, i := range at {
		out = append(out, span{earliest[i], latest[i]})
	}
	return out
}

// toolFree says whether the logs are certain to hold no tool use from lo to hi, the time of the next request.
func (l toolLog) toolFree(lo, hi int64) bool {
	return !l.incomplete && !slices.ContainsFunc(l.other, func(s span) bool { return s.to >= lo && s.from <= hi })
}

// Records that carry no tool use: messages, reasoning, usage and settings. Codex's are "type" or "type/payload type"
// ("item/" and the item's type for item_completed).
var (
	codexTalk = setOf("session_meta", "turn_context", "world_state", "compacted", "token_usage_record",
		"response_item/message", "response_item/reasoning", "response_item/additional_tools", "response_item/configuration_update",
		"event_msg/token_count", "event_msg/task_started", "event_msg/task_complete", "event_msg/agent_message",
		"event_msg/agent_reasoning", "event_msg/user_message", "event_msg/thread_settings_applied",
		"item/AgentMessage", "item/UserMessage", "item/Reasoning", "item/ContextCompaction")
	claudeTalk = setOf("system", "attachment", "queue-operation", "api-request", "api-request-route", "api-request-shape", "pr-link", "frame-link", "summary")
	// untimedToolNote are Claude Code records about tool use that may have no time: made at the time of the record before
	untimedToolNote = setOf("call-started", "tools-used")
	claudeParts     = setOf("text", "thinking", "redacted_thinking", "image")
)

func setOf(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func isTalk(tool, typ string, o py.Value) bool {
	switch tool {
	case "codex":
		p := o.Get("payload")
		if p.Get("type").S == "item_completed" {
			return codexTalk["item/"+p.Get("item").Get("type").S]
		}
		return codexTalk[typ] || codexTalk[typ+"/"+p.Get("type").S]
	case "agy":
		return typ == "USER_INPUT" || typ == "CHECKPOINT" || typ == "PLANNER_RESPONSE" && !o.Get("tool_calls").Truthy()
	}
	// a hook that ran for a tool call or a sub-agent (PreToolUse, PostToolBatch, PermissionRequest, SubagentStop)
	hook := o.Get("attachment").Get("hookEvent").S
	if strings.Contains(hook, "Tool") || strings.HasPrefix(hook, "Permission") || strings.HasPrefix(hook, "Subagent") || untimedToolNote[typ] {
		return false
	}
	if typ != "assistant" && typ != "user" { // a record without a time is Claude Code's bookkeeping (titles, modes)
		return claudeTalk[typ] || !o.Get("timestamp").Truthy()
	}
	if o.Get("message").Get("stop_reason").S == "tool_use" { // a call follows, in this record or another
		return false
	}
	c := o.Get("message").Get("content")
	return c.K == py.Str || c.K == py.Arr && !slices.ContainsFunc(c.A, func(x py.Value) bool { return !claudeParts[x.Get("type").S] })
}

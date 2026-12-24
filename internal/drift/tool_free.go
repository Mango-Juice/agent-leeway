package drift

import (
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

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
			if o.K != py.Obj || !logs.KnownType(tool, typ) {
				l.incomplete = true
				return
			}
			at := "timestamp"
			if tool == "agy" {
				at = "created_at"
			}
			ts, talk := tsOfV(o.Get(at)), isTalk(tool, typ, o)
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
		l.incomplete = l.incomplete || err != nil || st.Broken > 0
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
		if isStrV(p.Get("type"), "item_completed") {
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
	if isStrV(o.Get("message").Get("stop_reason"), "tool_use") { // a call follows, in this record or another
		return false
	}
	c := o.Get("message").Get("content")
	return c.K == py.Str || c.K == py.Arr && !slices.ContainsFunc(c.A, func(x py.Value) bool { return !claudeParts[x.Get("type").S] })
}

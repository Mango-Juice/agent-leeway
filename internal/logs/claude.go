package logs

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

var (
	claudeReadTools   = map[string]bool{"Read": true, "NotebookRead": true}
	claudeEditTools   = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}
	claudeSearchTools = map[string]bool{"Grep": true, "Glob": true, "LS": true, "ToolSearch": true, "WebSearch": true, "WebFetch": true}
	claudeTypes       = map[string]bool{"user": true, "assistant": true, "system": true, "summary": true, "cost-state": true,
		"api-request-shape": true, "file-history-snapshot": true, "queue-operation": true, "attachment": true, "progress": true,
		"custom-title": true, "agent-name": true, "tag": true, "pr-link": true, "last-prompt": true, "mode": true,
		"session-owner": true, "tools-used": true, "permission-mode": true, "ai-title": true, "artifact-autoreact-ledger": true,
		"result": true, "continued-in": true, "atis-latch": true, "api-request-blob": true, "relocated": true, "started": true,
		"api-request": true, "bridge-session": true, "file-history-delta": true, "launched": true, "artifact-comment-monitor": true,
		// session metadata Claude Code 2.1.332 writes: a response's data sources, a session's origin, an artifact frame
		// link; no usage, no message, nothing a request or response points to
		"data-flow-records": true, "data-flow-incomplete": true, "derived-from": true, "frame-link": true,
		// written by Claude Code 2.1.335 and later (api-request-route: the provider and kind of login a request went
		// through) and 2.1.351 and later (call-started: a tool call as it starts, which the assistant message
		// already holds as tool_use); no usage, nothing priced
		"api-request-route": true, "call-started": true}
)

// IsSubagentPath reports whether a Claude transcript is a sub-agent thread (…/subagents/…).
func IsSubagentPath(path string) bool {
	return strings.Contains(filepath.ToSlash(path), "/subagents/")
}

// claudeReader reads the records of one transcript in order.
type claudeReader struct {
	*builder
	sub        bool // a sub-agent's transcript
	setup      *Setup
	stepOf     map[string]int // message id -> step: one response is logged as a record per content block
	callByID   map[string]int
	compaction bool // the next response starts from a summary
	events     []Event
	lastModel  py.Value
	lastShape  py.Value
	otherSID   py.Value // the first session id a record that is no turn names
}

// ParseClaude reads one Claude Code transcript.
func ParseClaude(path string) (*File, error) {
	sub := IsSubagentPath(path)
	r := &claudeReader{builder: &builder{tool: "claude", path: path}, sub: sub, setup: newSetup(),
		stepOf: map[string]int{}, callByID: map[string]int{}}
	var st Stats
	err := ReadLines(path, &st, func(o py.Value) {
		r.line = st.line
		if typ := o.Get("type"); typ.K == py.Str && !claudeTypes[typ.S] {
			st.unknown("claude:" + typ.S)
		}
		r.record(o)
	})
	if err != nil {
		return nil, err
	}
	if !r.th.SessionID.OK {
		r.th.SessionID = FromValue(r.otherSID)
	}
	r.th.Source = Some("user")
	if sub {
		r.th.Source, r.th.ParentID = Some("subagent"), r.th.SessionID
	}
	f := r.finish()
	f.Events = r.events
	f.Stats = st
	f.setSetup(r.setup, sub)
	return f, nil
}

func (r *claudeReader) record(o py.Value) {
	typ, ts := o.Get("type"), tsOf(o.Get("timestamp"))
	isTurn := inStrs(typ, "user", "assistant")
	if o.Get("timestamp").Truthy() {
		r.cacheEvent(o, ts)
	}
	r.sessionID(o.Get("sessionId"), isTurn)
	switch typ.S {
	case "system":
		if o.Get("subtype").S == "compact_boundary" {
			r.compaction = true
		}
	case "attachment":
		r.setup.claudeAttachment(o.Get("attachment"), ts)
		if !r.sub {
			r.claudeQueued(o.Get("attachment"), ts)
		}
	}
	if !isTurn {
		return
	}
	if o.Get("cwd").Truthy() {
		r.th.Cwd.fill(o.Get("cwd"))
	}
	r.th.Version.fill(o.Get("version"))
	r.th.Entrypoint.fill(o.Get("entrypoint"))
	r.span(o.Get("timestamp"))
	if typ.S == "assistant" {
		r.assistant(o, ts)
		return
	}
	content := o.Get("message").Get("content")
	if !r.toolResults(o, content, ts) && (content.K == py.Str || content.K == py.Arr) {
		r.userMessage(o, content, ts)
	}
}

// cacheEvent notes what can precede a cache rewrite.
func (r *claudeReader) cacheEvent(o py.Value, ts int64) {
	switch o.Get("type").S {
	case "api-request-shape": // of the system prompt and the tool list
		h := o.Get("shapeHash")
		if !r.lastShape.IsNull() && !equal(h, r.lastShape) {
			r.events = append(r.events, Event{ts, "shape_change"})
		}
		r.lastShape = h
	case "assistant":
		m := o.Get("message").Get("model")
		if !m.Truthy() || m.S == "<synthetic>" {
			return
		}
		if !r.lastModel.IsNull() && !equal(m, r.lastModel) {
			r.events = append(r.events, Event{ts, "model_change"})
		}
		r.lastModel = m
	case "user":
		if o.Get("origin").Get("kind").S == "human" {
			r.events = append(r.events, Event{ts, "new_user_turn"})
		}
	}
}

// sessionID takes the session's id from its first turn: a metadata record may name another session (derived-from names
// its origin). A file whose turns name none takes the first one any record names, so it is not left out.
func (r *claudeReader) sessionID(id py.Value, isTurn bool) {
	if !id.Truthy() {
		return
	}
	if !isTurn {
		r.otherSID = r.otherSID.Or(id)
	} else if !r.th.SessionID.OK {
		r.th.SessionID = FromValue(id)
	}
}

// assistant reads one record of a response: its usage, its text and the tool calls in it.
func (r *claudeReader) assistant(o py.Value, ts int64) {
	m := o.Get("message")
	r.acted()
	if why := m.Get("stop_reason"); why.Truthy() && !inStrs(why, "tool_use", "pause_turn") {
		r.working = false
	}
	r.th.Model.fill(m.Get("model"))
	step := r.response(m, py.Repr(m.Get("id").Or(o.Get("uuid"))), ts)
	for _, c := range m.Get("content").A {
		if c.Get("type").S == "tool_use" {
			r.callByID[py.Repr(c.Get("id"))] = r.addCall(claudeCall(c, ts), step)
			if c.Get("name").S == "Skill" {
				r.setup.skillUse(c.Get("input"))
			}
		}
	}
}

// response is the step of the response with this id, added when its first record is read; -1 for a message Claude
// Code wrote itself.
func (r *claudeReader) response(m py.Value, id string, ts int64) int {
	if step, seen := r.stepOf[id]; seen {
		return step
	}
	if m.Get("model").S == "<synthetic>" {
		return -1
	}
	u := m.Get("usage")
	written := u.Get("cache_creation")
	r.addStep(Step{
		TS: ts, Model: FromValue(m.Get("model")), MsgID: m.Get("id").S, AfterCompaction: r.compaction,
		Uncached:   tokenCount(u.Get("input_tokens")),
		Cached:     tokenCount(u.Get("cache_read_input_tokens")),
		CacheWrite: tokenCount(u.Get("cache_creation_input_tokens")),
		CW5m:       tokenCount(written.Get("ephemeral_5m_input_tokens")),
		CW1h:       tokenCount(written.Get("ephemeral_1h_input_tokens")),
		Output:     tokenCount(u.Get("output_tokens")),
	})
	r.compaction = false
	r.stepOf[id] = r.lastStep()
	return r.lastStep()
}

// toolResults gives the results in a user record to their calls and says whether there were any.
func (r *claudeReader) toolResults(o, content py.Value, ts int64) bool {
	found := false
	for _, c := range content.A {
		if c.Get("type").S != "tool_result" {
			continue
		}
		found = true
		ci, ok := r.callByID[py.Repr(c.Get("tool_use_id"))]
		if !ok {
			r.claudeImages(c.Get("content"), r.lastStep())
			continue
		}
		call := &r.calls[ci]
		step := call.Step
		if step < 0 {
			step = r.lastStep()
		}
		r.claudeImages(c.Get("content"), step)
		text := outText(c.Get("content"))
		call.OutChars = py.Len(text)
		call.Failed = TriOf(c.Get("is_error").Truthy())
	}
	return found
}

// userMessage reads a user record without tool results: the user's words, a program's message, or what Claude Code
// put in itself.
func (r *claudeReader) userMessage(o, content py.Value, ts int64) {
	text := claudeText(content)
	s := py.LStrip(text)
	summary := o.Get("isCompactSummary").Truthy()
	if !summary {
		r.claudeImages(content, r.lastStep()) // pasted into the message
		r.typedSkills(content)
	}
	origin := o.Get("origin").Get("kind")
	if !r.sub && s != "" && claudeProgram(origin, s) {
		r.program(ts, text)
		return
	}
	if o.Get("isMeta").Truthy() || r.sub || summary {
		return
	}
	if inStrs(o.Get("promptSource"), "typed", "suggestion_accepted", "queued") {
		r.th.TypedPrompts++
	}
	if origin.Truthy() && origin.S != "human" {
		return
	}
	starts := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
	}
	if starts("[Request interrupted by user") {
		r.turn(Turn{TS: ts, Kind: "interrupt"})
		return
	}
	if starts("<local-command-stdout>", "<local-command-stderr>") {
		r.localCommand()
	}
	if s == "" || starts("<local-command", "<system-reminder>", "<task-notification", "Caveat:", "<command-stdout") {
		return
	}
	t := Turn{TS: ts, Kind: "human", Text: text, Line: r.line}
	if starts("<command-name>") {
		t.Kind = "slash"
	}
	if r.queued[o.Get("uuid").S] { // it counts where it came first
		t.Noted = true
		r.turns = append(r.turns, t)
		r.working = true // it is handed over now
		return
	}
	r.turn(t)
	if o.Get("permissionMode").S == "plan" {
		r.note(Note{TS: ts, Kind: NotePlan})
	}
}

// typedSkills counts a typed skill wherever it is logged: a meta record (Claude desktop), a sub-agent, a scheduled
// prompt, in any text block (an opened-file note may come first).
func (r *claudeReader) typedSkills(content py.Value) {
	r.setup.typedUse(content.S)
	for _, c := range content.A {
		if c.Get("type").S == "text" {
			r.setup.typedUse(textOf(c.Get("text")))
		}
	}
}

// claudeCall reads one tool_use block.
func claudeCall(c py.Value, ts int64) Call {
	name, inp := c.Get("name"), c.Get("input").Or(emptyObj)
	call := Call{TS: ts, CallID: FromValue(c.Get("id")), Name: FromValue(name), Kind: "tool", Target: FromValue(name)}
	file := inp.Get("file_path").Or(inp.Get("notebook_path"))
	switch n := name.S; {
	case claudeReadTools[n]:
		call.Kind, call.Path = "read", FromValue(file)
		call.Target = Some("read:" + py.PyStr(file) + ":" + py.PyStr(inp.Get("offset")) + ":" + py.PyStr(inp.Get("limit")))
	case claudeEditTools[n]:
		call.Kind, call.Path, call.Target = "edit", FromValue(file), Some("edit:"+py.PyStr(file))
	case n == "Bash":
		cmd := textOf(inp.Get("command"))
		call.Kind, call.Target = "exec", Some("cmd:"+H(cmd))
		if strings.Contains(cmd, "git commit") {
			call.Kind = "commit"
		}
		if m := claudeRead.FindStringSubmatch(cmd); m != nil {
			call.Kind, call.Path, call.Target = "read", Some(m[1]), Some("read:"+H(cmd))
		}
	case claudeSearchTools[n]:
		call.Kind, call.Target = "search", Some("search:"+callKey(inp))
	case inStrs(name, "Agent", "Task", "SendMessage"):
		call.Kind = "agent"
	case strings.HasPrefix(n, "mcp__"):
		call.Kind, call.Target = "mcp", Some("mcp:"+callKey(inp))
	}
	return call
}

func (b *builder) claudeImages(blocks py.Value, step int) {
	for _, x := range blocks.A {
		if im, ok := claudeImage(x, step); ok {
			b.images = append(b.images, im)
		}
	}
}

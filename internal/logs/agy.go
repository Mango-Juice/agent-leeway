package logs

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Antigravity CLI (agy), experimental. One conversation per folder:
// <brain>/<conversation id>/.system_generated/logs/transcript_full.jsonl, one JSON object per step. The format is
// not documented; it is read by which fields are present, and a step of an unknown type is counted and skipped.
//
//   - USER_INPUT (source USER_EXPLICIT): the user's message; the request is inside <USER_REQUEST>…</USER_REQUEST>.
//   - PLANNER_RESPONSE (source MODEL): a model response. With token fields it is one priced response: input_tokens
//     is the uncached prompt, cache_read_tokens the cached prompt, output_tokens the output (thinking included).
//     tool_calls lists the calls it made, each {name, args}; there is no call id.
//   - GENERIC: one tool result, in the order of the calls (the n-th result answers the n-th pending call). A
//     command's result ends with "Command exited with code N.".
//   - CHECKPOINT: a compaction; it carries the tokens of the summarizing call.
//   - SYSTEM_MESSAGE: a message of a program, as it says itself; a Note, not a turn.
//   - ERROR_MESSAGE: kept out of the turns.
//
// A sub-agent (invoke_subagent) runs as a conversation of its own; the parent learns its id only from the call's
// result text. LinkAgy, run after loading, marks those conversations as the parent's sub-agents.

// agyTypes are the step types this version knows.
var agyTypes = map[string]bool{"USER_INPUT": true, "PLANNER_RESPONSE": true, "GENERIC": true, "CHECKPOINT": true,
	"SYSTEM_MESSAGE": true, "ERROR_MESSAGE": true}

var (
	agyExitRE     = py.Re(`Command exited with code (-?\d+)`)
	agyOrcaHomeRE = regexp.MustCompile(`/orca/agy-sessions/[0-9a-f]{32}(/|$)`)
	agyUUIDRE     = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
)

// AgyConversation is the conversation id of a transcript path (the folder under brain/).
func AgyConversation(path string) string {
	p := filepath.ToSlash(path)
	if i := strings.Index(p, "/.system_generated/"); i >= 0 {
		return filepath.Base(p[:i])
	}
	return strings.TrimSuffix(filepath.Base(p), ".jsonl")
}

// ParseAgy reads one Antigravity CLI transcript (the judge folder of AgyJudge tells Leeway's own runs).
func ParseAgy(path string) (*File, error) { return ParseAgyWith(path, AgyJudge.Dir) }

// ParseAgyWith is ParseAgy with the judge folder given (no shared state: judge calls running at the same time check
// their own runs with it).
func ParseAgyWith(path, judgeDir string) (*File, error) {
	conv := AgyConversation(path)
	r := &agyReader{builder: &builder{tool: "agy", path: path}, conv: conv}
	r.th.SessionID, r.th.Source, r.th.Originator = Some(conv), Some("user"), Some("agy")
	var st Stats
	err := ReadLines(path, &st, func(o py.Value) {
		r.line = st.line
		switch typ := o.Get("type"); {
		case typ.K != py.Str:
			st.unknown("agy:(no type)")
		case !agyTypes[typ.S]:
			st.unknown("agy:" + typ.S)
		default:
			r.record(typ.S, o)
		}
	})
	if err != nil {
		return nil, err
	}
	f := r.finish()
	f.Thread.ThreadID = conv
	f.JudgeMarker = r.judgeMarker
	if r.inputs == 1 { // a judge run sends one message: other conversations' databases (up to tens of MB) are not read
		f.JudgeFolder = agyJudgeFolder(path, conv, judgeDir)
	}
	if !f.Thread.Cwd.OK { // the transcript does not record the workspace: the folder most commands ran in
		f.Thread.Cwd = agyCwd(f.Calls)
	}
	if !f.Thread.Cwd.OK { // nothing to go by in the transcript: the workspace agy stored, for the project name only
		f.Thread.Workspace = agyWorkspace(path, conv)
	}
	f.Stats = st
	f.Children = r.children
	return f, nil
}

// agyReader reads the steps of one conversation in order.
type agyReader struct {
	*builder
	conv        string
	waiting     []int    // calls without a result yet, in order
	compaction  bool     // the next response starts from a summary
	children    []string // conversations it started
	inputs      int      // the user's messages
	judgeMarker bool     // the first one is Leeway's judge message
}

func (r *agyReader) record(typ string, o py.Value) {
	r.span(o.Get("created_at"))
	ts, content := tsOf(o.Get("created_at")), textOf(o.Get("content"))
	switch typ {
	case "USER_INPUT":
		if r.inputs++; r.inputs == 1 {
			r.judgeMarker = agyIsJudgeRequest(content)
		}
		if text, kind := AgyTurn(content); text != "" {
			r.th.TypedPrompts++
			r.turn(Turn{TS: ts, Kind: kind, Text: text})
		}
	case "SYSTEM_MESSAGE":
		if strings.TrimSpace(content) != "" {
			r.program(ts, content)
		}
	case "CHECKPOINT":
		r.acted()
		// the summarizing call itself re-reads the context: not a cache miss either
		r.response(o, ts, true)
		r.compaction = true
	case "PLANNER_RESPONSE":
		r.acted()
		r.response(o, ts, r.compaction)
		r.toolCalls(o, ts)
	case "GENERIC":
		if len(r.waiting) > 0 {
			call := &r.calls[r.waiting[0]]
			r.waiting = r.waiting[1:]
			r.result(call, content, o.Get("error").Truthy())
		}
	}
}

// response adds a step when the record has token fields.
func (r *agyReader) response(o py.Value, ts int64, afterCompaction bool) {
	if !agyPriced(o) && !o.Has("cache_read_tokens") {
		return
	}
	r.addStep(Step{TS: ts, Uncached: tokenCount(o.Get("input_tokens")), Cached: tokenCount(o.Get("cache_read_tokens")),
		Output: tokenCount(o.Get("output_tokens")), AfterCompaction: afterCompaction, Model: FromValue(o.Get("model"))})
	r.compaction = false
	if o.Get("model").Truthy() {
		r.th.Model.fill(o.Get("model"))
	}
}

func agyPriced(o py.Value) bool { return o.Has("input_tokens") || o.Has("output_tokens") }

func (r *agyReader) toolCalls(o py.Value, ts int64) {
	calls := o.Get("tool_calls").A
	if len(calls) == 0 {
		r.working = false
		return
	}
	step := r.lastStep()
	if !agyPriced(o) {
		step = -1 // the next priced response takes the calls
	}
	for _, c := range calls {
		if c.K != py.Obj { // no call: it takes no result
			continue
		}
		r.waiting = append(r.waiting, r.addCall(agyCall(c, ts), step))
	}
}

func (r *agyReader) result(c *Call, text string, failed bool) {
	c.OutChars = py.Len(text)
	switch {
	case failed:
		c.Failed = TriTrue
	case c.Name.S == "run_command":
		if m := agyExitRE.FindStringSubmatch(text); m != nil {
			c.Failed = TriOf(m[1] != "0")
		}
	default:
		c.Failed = TriFalse
	}
	if c.Name.S == "invoke_subagent" {
		for _, id := range agyUUIDRE.FindAllString(text, -1) {
			if id != r.conv && !slices.Contains(r.children, id) {
				r.children = append(r.children, id)
			}
		}
	}
}

// agyCall reads one tool call: its kind and target follow the Claude Code reader's (read, edit, exec, search,
// agent, tool).
func agyCall(c py.Value, ts int64) Call {
	nameV := c.Get("name")
	name := py.PyStr(nameV)
	a := c.Get("args")
	call := Call{TS: ts, Name: FromValue(nameV), Kind: "tool", Target: FromValue(nameV)}
	str := func(k string) string { return py.PyStr(a.Get(k).Or(py.String(""))) }
	switch name {
	case "read_file", "view_file":
		p := str("Path")
		if p == "" {
			p = str("AbsolutePath")
		}
		call.Kind, call.Path = "read", Some(p)
		call.Target = Some("read:" + p + ":" + py.PyStr(a.Get("StartLine")) + ":" + py.PyStr(a.Get("EndLine")))
	case "edit_file", "write_file":
		p := str("Path")
		call.Kind, call.Path, call.Target = "edit", Some(p), Some("edit:"+p)
	case "run_command":
		cmd := str("CommandLine")
		call.Kind, call.Target = "exec", Some("cmd:"+H(cmd))
		if strings.Contains(cmd, "git commit") {
			call.Kind = "commit"
		}
		if cwd := str("Cwd"); cwd != "" {
			call.Cwd, call.HasCwd = Some(cwd), true
		}
	case "search_web":
		call.Kind, call.Target = "search", Some("search:"+callKey(a))
	case "invoke_subagent", "send_message":
		call.Kind = "agent"
	}
	return call
}

// agyCwd stands for the workspace the transcript does not record: the working folder most of a conversation's
// commands ran in (the first on a tie), else the deepest folder holding every file it edited, else every file it
// read (Antigravity's own folders, Orca's agy homes and temporary ones left out; none at the filesystem root or at home).
func agyCwd(calls []Call) NS {
	n := map[string]int{}
	best := ""
	var edited, read []string
	for _, c := range calls {
		if c.HasCwd && c.Cwd.OK && c.Cwd.S != "" {
			n[c.Cwd.S]++
			if best == "" || n[c.Cwd.S] > n[best] {
				best = c.Cwd.S
			}
		}
		if !c.Path.OK || !strings.HasPrefix(c.Path.S, "/") && !(len(c.Path.S) > 2 && c.Path.S[1] == ':') {
			continue
		}
		d := path.Dir(filepath.ToSlash(c.Path.S))
		if strings.Contains(d, "/.gemini/") || agyOrcaHomeRE.MatchString(d) || strings.HasPrefix(d, "/tmp") || strings.HasPrefix(d, "/private/") || strings.HasPrefix(d, "/var/folders/") {
			continue
		}
		switch c.Kind {
		case "edit":
			edited = append(edited, d)
		case "read":
			read = append(read, d)
		}
	}
	if best != "" {
		return Some(best)
	}
	for _, ds := range [][]string{edited, read} {
		if c := commonDir(ds); c != "" {
			return Some(c)
		}
	}
	return NS{}
}

// commonDir is the deepest folder holding every given folder ("" when that is the root or the home folder).
func commonDir(ds []string) string {
	if len(ds) == 0 {
		return ""
	}
	c := ds[0]
	for _, d := range ds[1:] {
		for c != "/" && c != "." && d != c && !strings.HasPrefix(d, c+"/") {
			c = path.Dir(c)
		}
	}
	home, _ := os.UserHomeDir()
	if c == "/" || c == "." || strings.Count(c, "/") < 2 || (home != "" && c == strings.TrimRight(filepath.ToSlash(home), "/")) {
		return ""
	}
	return c
}

// LinkAgy marks the conversations a parent started with invoke_subagent as its sub-agents: they join the parent's
// session, their first message (the parent's prompt) is not a person's, and they are not sessions of their own.
func LinkAgy(files []*File) {
	byID := map[string]*File{}
	for _, f := range files {
		if f.Thread.Tool == "agy" {
			byID[f.Thread.ThreadID] = f
		}
	}
	root := func(f *File) *File { // follow parents up, at most a few levels
		for i := 0; i < 8 && f.Thread.ParentID.OK; i++ {
			p := byID[f.Thread.ParentID.S]
			if p == nil {
				break
			}
			f = p
		}
		return f
	}
	for _, f := range files {
		if f.Thread.Tool != "agy" {
			continue
		}
		for _, id := range f.Children {
			if c := byID[id]; c != nil && c != f {
				c.Thread.ParentID = Some(f.Thread.ThreadID)
			}
		}
	}
	for _, f := range files {
		if f.Thread.Tool != "agy" || !f.Thread.ParentID.OK {
			continue
		}
		f.Thread.Source = Some("subagent")
		f.Thread.SessionID = Some(root(f).Thread.ThreadID)
		f.Thread.TypedPrompts = 0
		for i := range f.Turns {
			if f.Turns[i].Kind == "human" {
				f.Turns[i].Kind = "subagent_prompt"
			}
		}
	}
}

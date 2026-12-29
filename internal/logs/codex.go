package logs

import (
	"cmp"
	"errors"
	"io"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// codexTypes are record types this version knows (token_usage_record repeats token_count's usage in
// newer CLIs and is not needed while token_count is present; see UsageOnlyNew).
var codexTypes = map[string]bool{"session_meta": true, "turn_context": true, "response_item": true, "event_msg": true,
	"compacted": true, "world_state": true, "token_usage_record": true, "inter_agent_communication_metadata": true,
	"retained_context": true}

// ParseCodex reads one Codex rollout file in two streaming passes, so a rollout of hundreds of MB is never held
// decoded in memory. The first pass collects what the second must know before the record that says it (codexFacts:
// whether commands have records of their own, and where the file's own records start); the second reads the records in
// order. It reads exactly the bytes the first one did: a session being written can grow in between. A file replaced in
// between (another checksum) is read again once.
func ParseCodex(path string) (*File, error) {
	f, err := parseCodex(path)
	if errors.Is(err, errChanged) {
		f, err = parseCodex(path)
	}
	return f, err
}

// betweenPasses runs between the two passes of parseCodex (tests: a file that grows or is replaced meanwhile).
var betweenPasses func(path string)

// errChanged is a file whose content changed between the two passes (not only grown at its end).
var errChanged = errors.New("the log file changed while it was read; run again")

// historyStart is the ordinal a file's own records start at, by its session_meta's subagent_history_start_ordinal
// (what is before it is the parent's); noHistory when there is none, or none within the file.
func historyStart(v py.Value, maxOrd int64) int64 {
	if f, ok := v.Num(); ok && v.K != py.Bool && f <= float64(maxOrd) {
		return int64(math.Ceil(f))
	}
	return noHistory
}

// noHistory is before every ordinal, also a negative one: no record is the parent's.
const noHistory = math.MinInt64

// inherited says a record is copied from the parent thread.
func inherited(o py.Value, ownStart int64) bool {
	ord := o.Get("ordinal")
	return ord.K == py.Int && ord.Big == "" && ord.I < ownStart || o.Get("metadata").Get("inherited_user_message").Truthy()
}

// codexFacts are what the first pass learns for the second.
type codexFacts struct {
	stats    Stats
	size     int64  // bytes read
	sum      uint32 // their checksum
	hasItems bool   // commands have records of their own (item_completed)
	maxOrd   int64  // the highest record ordinal, -1 for none
	ownStart int64  // the ordinal this file's own records start at, by the last session_meta of its own thread
}

func parseCodex(path string) (*File, error) {
	// both passes read the same open file: a rollout moved, archived or replaced by name in between does not
	// change what the second pass reads
	fh, err := os.Open(path) // read-only; Go opens with read/write share flags on Windows
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	facts, err := codexFirstPass(fh, path)
	if err != nil {
		return nil, err
	}
	if betweenPasses != nil {
		betweenPasses(path)
	}
	if _, err := fh.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	r := &codexReader{builder: &builder{tool: "codex", path: path}, setup: newSetup(), facts: facts, ownStart: noHistory, callByID: map[string]int{}}
	ev := &codexEv{ownStart: facts.ownStart}
	var again Stats // the first pass counted the unusable lines
	size, sum, err := scanUpTo(fh, path, facts.size, true, func(line []byte) {
		handle(line, &again, py.LoadsOwned, func(o py.Value) {
			r.line = again.line
			r.record(o)
			ev.add(o)
		})
	})
	if err != nil || size != facts.size || sum != facts.sum { // rewritten in place between the passes (it read fine the first time)
		return nil, errChanged
	}
	f := r.finish()
	for i, call := range r.imageCall {
		if f.Calls[call].Step >= 0 {
			f.Images[i].Step = f.Calls[call].Step
		}
	}
	f.Events = ev.out
	f.Stats = facts.stats
	r.setup.codexResolve()
	f.setSetup(r.setup, r.th.Source.S == "subagent")
	return f, nil
}

func codexFirstPass(fh *os.File, path string) (facts codexFacts, err error) {
	facts.maxOrd = -1
	st := &facts.stats
	hasUsage, hasTokenCount := false, false
	id := CodexThreadID(path) // the id of the file's own session_meta: in its name, else its first session_meta's
	var ownStart py.Value     // in the last session_meta of this file's own thread
	facts.size, facts.sum, err = scanUpTo(fh, path, -1, true, func(line []byte) {
		handle(line, st, py.Loads, func(o py.Value) {
			typ, p := o.Get("type"), o.Get("payload")
			pt := p.Get("type").S
			if ord := o.Get("ordinal"); ord.K == py.Int && ord.Big == "" {
				facts.maxOrd = max(facts.maxOrd, ord.I)
			}
			if typ.K == py.Str && !codexTypes[typ.S] {
				st.unknown("codex:" + typ.S)
			}
			switch {
			case typ.S == "token_usage_record":
				hasUsage = true
			case pt == "token_count":
				hasTokenCount = true
			case typ.S == "event_msg" && pt == "item_completed" && p.Get("item").Get("type").S == "CommandExecution":
				facts.hasItems = true
			case typ.S == "session_meta" && p.K == py.Obj:
				metaID := p.Get("id").S
				if id == "" {
					id = cmp.Or(strings.Clone(metaID), fileID(path))
				}
				if metaID == id {
					ownStart = p.Get("subagent_history_start_ordinal")
				}
			}
		})
	})
	if hasUsage && !hasTokenCount {
		st.UsageOnlyNew++ // usage only in the newer record kind: this file's responses are not counted
	}
	facts.ownStart = historyStart(ownStart, facts.maxOrd)
	return facts, err
}

// codexReader reads the records of one rollout in order (the second pass).
type codexReader struct {
	*builder
	setup      *Setup
	facts      codexFacts
	metaRead   bool
	ownStart   int64 // as facts.ownStart, but by the session_meta the thread's facts come from (sessionMeta)
	compaction bool  // the next response starts from a summary
	lastTotal  py.Value
	model      NS // of the turn under way
	callByID   map[string]int
}

func (r *codexReader) record(o py.Value) {
	typ, p, ts := o.Get("type").S, o.Get("payload"), tsOf(o.Get("timestamp"))
	if typ == "session_meta" {
		r.sessionMeta(p)
		return
	}
	if inherited(o, r.ownStart) {
		return
	}
	r.span(o.Get("timestamp"))
	pt := p.Get("type").S
	switch {
	case typ == "world_state":
		r.setup.codexWorldState(p, ts)
		r.setup.codexHostSkills(p, ts)
	case typ == "turn_context":
		r.th.Model.fill(p.Get("model"))
		if p.Get("model").Truthy() {
			r.model = FromValue(p.Get("model"))
		}
		if p.Get("cwd").Truthy() {
			r.th.Cwd.fill(p.Get("cwd"))
		}
	case typ == "compacted" || pt == "item_completed" && p.Get("item").Get("type").S == "ContextCompaction":
		r.compaction = true
	case pt == "token_count":
		r.usage(p.Get("info"), ts)
	case pt == "task_started":
		r.trigger = p.Get("turn_attribution").Get("turn_trigger").Or(py.String("unattributed"))
		r.codexTurn(p, ts)
	case pt == "turn_aborted":
		r.task = noTask // a message after it is not one sent while the agent worked
		r.turn(Turn{TS: ts, Kind: "interrupt"})
	case pt == "task_complete":
		r.working, r.task = false, noTask
	case pt == "item_completed":
		r.item(p.Get("item"), ts)
	case typ == "response_item":
		r.responseItem(p, ts)
	}
}

// sessionMeta takes the thread's facts from the first session_meta, and from later ones only while no id was read or
// under the file's key (fileID), which no real id equals. The cache events go by the file's own id instead (ownStart).
func (r *codexReader) sessionMeta(p py.Value) {
	id := p.Get("id")
	if r.metaRead && id.S != fileID(r.path) {
		return
	}
	r.metaRead = !id.IsNull()
	r.th.SessionID = FromValue(p.Get("session_id").Or(id))
	r.th.ParentID = FromValue(p.Get("parent_thread_id").Or(p.Get("forked_from_id")))
	launch := p.Get("source")
	switch src := p.Get("thread_source"); {
	case src.Truthy():
		r.th.Source = FromValue(src)
	case launch.K == py.Obj:
		r.th.Source = Some("subagent")
	default:
		r.th.Source = Some("user")
	}
	if launch.K != py.Str {
		launch = py.Value{}
	}
	r.th.LaunchSource = FromValue(launch)
	r.th.Cwd = FromValue(p.Get("cwd"))
	r.th.Version = FromValue(p.Get("cli_version"))
	r.th.Originator = FromValue(p.Get("originator"))
	r.ownStart = historyStart(p.Get("subagent_history_start_ordinal"), r.facts.maxOrd)
}

// usage adds a response from a token_count record. Codex repeats the record without a new response: then the total
// is the last one's.
func (r *codexReader) usage(info py.Value, ts int64) {
	total, last := info.Get("total_token_usage"), info.Get("last_token_usage")
	if !last.Truthy() || equal(total, r.lastTotal) {
		return
	}
	r.lastTotal = total
	cached, written := tokenCount(last.Get("cached_input_tokens")), tokenCount(last.Get("cache_write_input_tokens"))
	model := r.model
	if !model.Truthy() {
		model = r.th.Model
	}
	r.addStep(Step{
		TS: ts, Model: model, AfterCompaction: r.compaction,
		Uncached:   max(tokenCount(last.Get("input_tokens"))-cached-written, 0),
		Cached:     cached,
		CacheWrite: written,
		Output:     tokenCount(last.Get("output_tokens")),
	})
	r.compaction = false
}

// responseItem reads what went to or came from the model: messages, calls and their outputs.
func (r *codexReader) responseItem(p py.Value, ts int64) {
	switch p.Get("type").S {
	case "local_shell_call":
		r.setup.mentions(argText(p.Get("action")), runDirs(p.Get("action"))...)
	case "message":
		r.message(p, ts)
	case "function_call", "custom_tool_call", "tool_search_call":
		r.callByID[py.Repr(p.Get("call_id"))] = r.call(p, ts)
	case "function_call_output", "custom_tool_call_output", "tool_search_output":
		text := outText(p.Get("output"))
		if ci, ok := r.callByID[py.Repr(p.Get("call_id"))]; ok {
			r.pictures(p.Get("output"), ci)
			r.output(&r.calls[ci], text)
			return
		}
		r.pictures(p.Get("output"), -1)
		if codexWrapped(text) { // the output of a call this thread did not make: how Codex hands in a message
			r.program(ts, text)
		}
	}
}

func (r *codexReader) message(p py.Value, ts int64) {
	switch p.Get("role").S {
	case "assistant":
		r.acted()
		r.working = true // until the next task_started
	case "developer":
		for _, x := range p.Get("content").A {
			if t := textOf(x.Get("text")); strings.Contains(t, "<skills_instructions>") {
				r.setup.codexSkillList(t, ts)
			}
		}
	case "user":
		call := -1
		if n := len(r.pending); n > 0 { // after a call whose response's usage is not logged yet: that response comes first
			call = r.pending[n-1]
		}
		r.pictures(p.Get("content"), call)
		r.userMessage(p, ts)
	}
}

// pictures adds the pictures of a message's content or a call's output. With call (not -1), the response that issued
// that call reads them next: its step is set when its usage arrives.
func (r *codexReader) pictures(v py.Value, call int) {
	for _, im := range codexImages(v, r.lastStep()) {
		if call >= 0 {
			if r.imageCall == nil {
				r.imageCall = map[int]int{}
			}
			r.imageCall[len(r.images)] = call
		}
		r.images = append(r.images, im)
	}
}

// userMessage reads a message of the user role: the user's words, a program's message, or what the app put in.
func (r *codexReader) userMessage(p py.Value, ts int64) {
	kinds := p.Get("internal_chat_message_metadata_passthrough").Get("content_item_kinds")
	// typed: the parts whose kind, by their place in the message, is the user's text, without the tag Codex puts
	// after a picture and gives that kind too (the one before it is taken off where the text is read)
	var texts, typed []string
	for i, x := range p.Get("content").A {
		if !inStrs(x.Get("type"), "input_text", "text") {
			continue
		}
		t := textOf(x.Get("text"))
		if t != "" {
			texts = append(texts, t)
		}
		if i < len(kinds.A) && kinds.A[i].S == "user.text" && py.Strip(t) != "</image>" {
			typed = append(typed, t)
		}
	}
	text := strings.Join(texts, "\n")
	if strings.Contains(text, "<skill>") {
		r.setup.codexPick(text)
	}
	has := func(kind string) bool {
		return slices.ContainsFunc(kinds.A, func(k py.Value) bool { return k.S == kind })
	}
	human := has("user.text")
	if human {
		text = cmp.Or(strings.Join(typed, "\n"), text)
	}
	s := py.LStrip(text)
	if kinds.IsNull() {
		human = s != "" && !strings.HasPrefix(s, "<") && !strings.HasPrefix(s, "# AGENTS.md")
	}
	if has("user.heartbeat") || strings.HasPrefix(s, "<heartbeat") {
		r.trigger = py.String("automation_heartbeat_scheduled")
	}
	if human {
		r.turn(Turn{TS: ts, Kind: "human", Text: text})
		if r.plan {
			r.note(Note{TS: ts, Kind: NotePlan})
		}
	} else if codexWrapped(text) {
		r.program(ts, text)
	}
}

// codexEv lists what can precede a cache rewrite in one Codex file (own records only), one record at a time.
type codexEv struct {
	ownStart              int64
	lastModel, lastEffort py.Value
	out                   []Event
}

func (e *codexEv) add(o py.Value) {
	if inherited(o, e.ownStart) {
		return
	}
	typ, p := o.Get("type").S, o.Get("payload")
	add := func(k string) { e.out = append(e.out, Event{TS: tsOf(o.Get("timestamp")), Kind: k}) }
	switch typ {
	case "turn_context":
		model := p.Get("model")
		effort := p.Get("effort").Or(p.Get("collaboration_mode").Get("settings").Get("reasoning_effort"))
		if !e.lastModel.IsNull() && !equal(model, e.lastModel) {
			add("model_change")
		}
		if !e.lastEffort.IsNull() && !equal(effort, e.lastEffort) {
			add("effort_change")
		}
		e.lastModel, e.lastEffort = model, effort
		return
	case "world_state":
		if p.Get("full").Truthy() {
			add("world_state_full")
			return
		}
	}
	switch p.Get("type").S {
	case "configuration_update":
		add("config_update")
	case "additional_tools", "tool_search_output":
		add("tools_change")
	case "thread_settings_applied":
		add("settings_applied")
	case "message":
		if p.Get("role").S == "developer" {
			add("developer_msg")
		}
	case "task_started":
		add("new_user_turn")
	case "item_completed":
		if p.Get("item").Get("type").S == "SubAgentActivity" {
			add("subagent_activity")
		}
	}
}

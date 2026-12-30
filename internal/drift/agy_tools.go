package drift

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// agyRun is what one agy judge run's stream says.
type agyRun struct {
	conv, permission, status, errText, finished, text, model string
	usage                                                    config.Usage
	toolsDone, toolsBlocked                                  int
	toolNames                                                []string
}

// agyEvent is one line of --output-format stream-json: init (conversation id, permission mode), step_update (a tool
// step) or result.
type agyEvent struct {
	Event string `json:"event"`
	Conv  string `json:"conversation_id"`
	Init  struct {
		Permission string `json:"permission_mode"`
		Model      string `json:"model"`
	} `json:"init"`
	Step struct {
		Index    any    `json:"step_index"`
		State    string `json:"state"`
		Type     string `json:"step_type"`
		ToolName string `json:"tool_name"`
		ToolInfo struct {
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"tool_info"`
	} `json:"step_update"`
	Result struct {
		Conv     string             `json:"conversation_id"`
		Status   string             `json:"status"`
		Response string             `json:"response"`
		Error    string             `json:"error"`
		Finished string             `json:"finished_reason"`
		Usage    map[string]float64 `json:"usage"`
	} `json:"result"`
}

// parseAgyStream reads a judge run's stream. A tool step counts as blocked only when every end state it has (ERROR or
// DONE) says agy stopped it (agyToolDenied); any other end state, or none (a step left ACTIVE when the run ended),
// counts as a step that may have run. The lines of one step share its step_index (agy 1.5.19 and 1.5.20); a line
// without one is a step of its own.
func parseAgyStream(out []byte) agyRun {
	var r agyRun
	type step struct {
		name          string
		ends, denials int
	}
	byIndex := map[string]*step{}
	var steps []*step
	for n, line := range strings.Split(string(out), "\n") {
		var ev agyEvent
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &ev) != nil {
			continue
		}
		switch ev.Event {
		case "init":
			r.permission, r.model = ev.Init.Permission, ev.Init.Model
			r.conv = cmp.Or(ev.Conv, r.conv)
		case "step_update":
			s := ev.Step
			if s.Type != "tool" && s.ToolName == "" {
				continue
			}
			k := fmt.Sprint(s.Index)
			if s.Index == nil {
				k = fmt.Sprintf("line %d", n)
			}
			p := byIndex[k]
			if p == nil {
				p = &step{name: s.ToolName}
				byIndex[k] = p
				steps = append(steps, p)
			}
			if s.State == "ERROR" || s.State == "DONE" {
				p.ends++
				if agyToolDenied(s.ToolInfo.Error.Message) {
					p.denials++
				}
			}
		case "result":
			x := ev.Result
			r.conv = cmp.Or(x.Conv, r.conv)
			r.status, r.text, r.errText, r.finished = x.Status, x.Response, x.Error, x.Finished
			// input_tokens is the uncached prompt, output_tokens includes thinking
			r.usage = config.Usage{Input: x.Usage["input_tokens"], CacheRead: x.Usage["cache_read_tokens"], Output: x.Usage["output_tokens"]}
		}
	}
	for _, p := range steps {
		if p.ends > 0 && p.denials == p.ends {
			r.toolsBlocked++
		} else {
			r.toolsDone++
		}
		r.toolNames = append(r.toolNames, p.name)
	}
	return r
}

// agyToolDenied says a tool step's error is agy stopping the call before it ran: Leeway's deny hook or a denied
// permission. These are the starts of the two texts agy 1.5.19 gave (2026-11-29); only the start is read, as a tool that
// ran and failed may repeat its arguments later in its error. Any other error counts as a step that may have run: a tool
// that ran and failed has the same shape.
func agyToolDenied(msg string) bool {
	msg = strings.TrimSpace(msg)
	return strings.HasPrefix(msg, "tool call denied by pre-tool hook") || strings.HasPrefix(msg, "permission check failed for")
}

// agyInitWatch reads a judge run's stdout as it arrives and calls onID once with the conversation id of its init
// event. It never fails a write (the copy to the result buffer must go on).
type agyInitWatch struct {
	buf  []byte
	seen string
	onID func(string)
}

func (w *agyInitWatch) Write(p []byte) (int, error) {
	if w.seen != "" {
		return len(p), nil
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			if len(w.buf) > 1<<20 { // no line end in a megabyte: not the stream we know
				w.buf = nil
			}
			return len(p), nil
		}
		line := w.buf[:i]
		w.buf = w.buf[i+1:]
		var ev struct {
			Event string `json:"event"`
			Conv  string `json:"conversation_id"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &ev) == nil && ev.Event == "init" && ev.Conv != "" {
			w.seen, w.buf = ev.Conv, nil
			w.onID(ev.Conv)
			return len(p), nil
		}
	}
}

// AgyToolState is what one judge run's tool steps say (agyRunTools).
type AgyToolState int

const (
	AgyClean       AgyToolState = iota // no tool step
	AgyBlockedOnly                     // tool steps, each stopped before it ran (the deny hook, a denied permission)
	AgyMayHaveRun                      // a tool step that may have run
	AgyUnknown                         // no saved transcript, and nothing in the stream that ran
)

// agyRunTools is the one function that decides what a judge run's tools did, from its saved transcript and, while
// Leeway still has it, its stream (nil for a run a killed Leeway left). Either one showing a step that may have run
// makes it AgyMayHaveRun. Without a transcript it is AgyUnknown, whatever the stream says was blocked: the stream of a
// cut run may stop before a step's result. ran and denied are the larger counts of the two.
func agyRunTools(copies []string, stream *agyRun) (state AgyToolState, ran, denied int) {
	found := len(copies) > 0
	for _, p := range copies {
		r, d, ok := agyTranscriptTools(p)
		ran, denied, found = max(ran, r), max(denied, d), found && ok // one that cannot be read may hold a tool step
	}
	if stream != nil {
		ran, denied = max(ran, stream.toolsDone), max(denied, stream.toolsBlocked)
	}
	switch {
	case ran > 0:
		return AgyMayHaveRun, ran, denied
	case !found:
		return AgyUnknown, ran, denied
	case denied > 0:
		return AgyBlockedOnly, ran, denied
	}
	return AgyClean, ran, denied
}

// agyTranscriptTools reads the tool steps of a saved agy run. A response's calls have their results at the steps
// right after it (step_index + 1, + 2, …: agy 1.5.19 gives calls no id). A call counts as stopped before it ran (denied)
// only when every result at its place says so (agyToolDenied); with another result, an error included, or none, it may
// have run (ran). found is false when there is no transcript.
func agyTranscriptTools(p string) (ran, denied int, found bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, 0, false
	}
	type step struct {
		Type  string            `json:"type"`
		Index *int              `json:"step_index"`
		Error any               `json:"error"`
		Calls []json.RawMessage `json:"tool_calls"`
	}
	var steps []step
	byIndex := map[int][]step{}
	for _, line := range strings.Split(string(b), "\n") {
		var v step
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &v) != nil {
			continue
		}
		steps = append(steps, v)
		if v.Index != nil {
			byIndex[*v.Index] = append(byIndex[*v.Index], v)
		}
	}
	notDenied := func(r step) bool {
		e, _ := r.Error.(string)
		return r.Type != "GENERIC" || !agyToolDenied(e)
	}
	for _, v := range steps {
		if v.Type != "PLANNER_RESPONSE" {
			continue
		}
		for i := range v.Calls {
			var results []step
			if v.Index != nil {
				results = byIndex[*v.Index+i+1]
			}
			if len(results) > 0 && !slices.ContainsFunc(results, notDenied) {
				denied++
			} else {
				ran++
			}
		}
	}
	return ran, denied, true
}

// agyHookNote is how agy 1.6.5 begins a system message that a hook had it add to the conversation (seen for each of the
// four, 2026-12-30): SessionStart, PreInvocation and PostInvocation name the hook, a Stop hook's "continue" has words of its
// own.
var agyHookNote = regexp.MustCompile(`<SYSTEM_MESSAGE>\s*(?:The following system message was injected by a (\w+) hook:|(Stop) hook blocked termination:)`)

// agyHookText names the hook whose text is in a judge run, as its saved transcript says ("" = none seen). A user message
// that agy itself marks as put in by a program (source SYSTEM_SDK) is a hook's userMessage, which three kinds of hook can
// add: Leeway sends one message, on stdin. Only these signs are read, so a hook that changed nothing, or that agy marks in another way, is not seen.
func agyHookText(copies []string) string {
	for _, p := range copies {
		b, _ := os.ReadFile(p)
		for _, line := range strings.Split(string(b), "\n") {
			var v struct{ Type, Source, Content string }
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &v) != nil {
				continue
			}
			if v.Type == "USER_INPUT" && v.Source == "SYSTEM_SDK" {
				return "SessionStart/PreInvocation/PostInvocation"
			}
			if m := agyHookNote.FindStringSubmatch(v.Content); v.Type == "SYSTEM_MESSAGE" && m != nil {
				return cmp.Or(m[1], m[2])
			}
		}
	}
	return ""
}

// agyRunCopies are the saved transcripts of a judge run, one per agy folder that has it (whatever folder
// Leeway reads logs from). agy takes its home from its command line only and Leeway names none, so a run is expected
// in the standard folder; Orca's homes are looked in too, as a tool step in a run saved there must not be missed.
func agyRunCopies(conv string) []string {
	var out []string
	std, seen := config.AgyStandardDir(), map[string]bool{}
	for _, brain := range append([]string{std}, config.AgyOrcaDirs()...) {
		if real, err := filepath.EvalSymlinks(brain); err == nil {
			if seen[real] { // a link to a folder already looked in: the same copy, not another one
				continue
			}
			seen[real] = true
		}
		p := filepath.Join(brain, conv, ".system_generated", "logs", "transcript_full.jsonl")
		// one that cannot be looked at in the standard folder counts as a copy (which cannot be read), not as none
		if _, err := os.Stat(p); err == nil || brain == std && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, p)
		}
	}
	return out
}

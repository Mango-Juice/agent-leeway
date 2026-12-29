package pipeline

import (
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

var t0 = time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC).UnixNano()

func at(min float64) int64 { return t0 + int64(min*float64(time.Minute)) }

// opus is a response of Claude Opus at that minute.
func opus(min float64, s logs.Step) logs.Step {
	s.TS, s.Model = at(min), logs.Some("claude-opus-5-5")
	return s
}

func thread(tool, id string, steps ...logs.Step) *logs.File {
	for i := range steps {
		steps[i].Seq = i
		steps[i].InputTotal = steps[i].Uncached + steps[i].Cached + steps[i].CacheWrite
	}
	return &logs.File{Thread: logs.Thread{Tool: tool, ThreadID: id, SessionID: logs.Some(id), Source: logs.Some("user"), Start: steps[0].TS, End: steps[len(steps)-1].TS,
		Model: steps[0].Model}, Steps: steps}
}

func tables(files ...*logs.File) *Tables {
	tb := FromFiles(files)
	tb.Build()
	return tb
}

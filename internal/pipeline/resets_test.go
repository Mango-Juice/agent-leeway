package pipeline

import (
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// The cause of a reset is what the log recorded after the response before it, up to its own time; more than 5 minutes
// between the two is a cause of its own, which any recorded event goes before.
func TestCauseOfAResetByHand(t *testing.T) {
	for _, c := range []struct {
		name  string
		at    float64 // the minute of the event
		reset float64 // the minute of the reset; the response before it is at minute 10
		want  string
	}{
		{"between the two", 11, 12, "model_change"},
		{"at the time of the reset", 12, 12, "model_change"},
		{"at the time of the response before", 10, 12, "no_event_found"},
		{"after the reset", 12.5, 12, "no_event_found"},
		{"exactly 5 minutes", 0, 15, "no_event_found"},
		{"over 5 minutes", 0, 15.5, "gap_over_5min"},
		{"an event and over 5 minutes", 11, 15.5, "model_change"},
	} {
		f := thread("claude", "c", opus(10, logs.Step{CacheWrite: mtok, CW1h: mtok}), opus(c.reset, logs.Step{CacheWrite: mtok, CW1h: mtok}))
		f.Events = []logs.Event{{TS: at(c.at), Kind: "model_change"}}
		if ev := wasteOf(f).ResetEv; len(ev) != 1 || ev[0].Cls != "reset" || ev[0].Primary() != c.want {
			t.Errorf("%s: %+v, want %s", c.name, ev, c.want)
		}
	}
}

// Without the time of the response before, the gap is unknown and no cause.
func TestResetAfterAResponseWithoutATime(t *testing.T) {
	first := opus(0, logs.Step{Uncached: mtok})
	first.TS = logs.NaT
	if ev := wasteOf(thread("claude", "c", first, opus(12, logs.Step{Uncached: mtok}))).ResetEv; len(ev) != 1 || ev[0].Primary() != "no_event_found" {
		t.Errorf("%+v", ev)
	}
}

// Of several causes the first in this order is named.
func TestFirstCauseOfAReset(t *testing.T) {
	order := []string{"model_change", "effort_change", "config_update", "tools_change", "shape_change", "developer_msg", "world_state_full",
		"settings_applied", "new_user_turn", "subagent_activity", "gap_over_5min"}
	for i, want := range order {
		flags := map[string]bool{}
		for _, k := range order[i:] {
			flags[k] = true
		}
		if got := (ResetEvent{Flags: flags}).Primary(); got != want {
			t.Errorf("%s and all after it: %s", want, got)
		}
	}
}

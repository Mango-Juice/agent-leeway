package pipeline

import (
	"cmp"
	"maps"
	"slices"
	"sort"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// OriginRow says who started one response: the owner in a live conversation ("human") or an automation ("auto").
type OriginRow struct {
	ThreadID string
	Seq      int
	Origin   logs.NS
	Reason   logs.NS
}

// SessionOrigin is the session-level class.
type SessionOrigin struct {
	Key, Tool                   string
	SessionClass, SessionReason string
	Uncertain                   bool
}

var autoTriggers = map[string]string{"automation_heartbeat_scheduled": "auto:heartbeat", "goal": "auto:goal"}

// BuildOrigin classifies sessions and responses (origin.classify).
func (t *Tables) BuildOrigin() {
	user := t.userThreads()
	class := t.sessionClasses(user)
	t.responseOrigins(user, class)
	t.SessOrigin = nil
	for _, k := range slices.Sorted(maps.Keys(class)) {
		t.SessOrigin = append(t.SessOrigin, *class[k])
	}
}

func (t *Tables) sessionClasses(user map[string]bool) map[string]*SessionOrigin {
	threads := map[string][]*logs.Thread{} // by session
	for i := range t.Threads {
		if x := &t.Threads[i]; x.SessionID.OK {
			k := keyOf(x.Tool, x.SessionID).S
			threads[k] = append(threads[k], x)
		}
	}
	rules := config.Origin()
	opening := t.firstRequests(user)
	class := map[string]*SessionOrigin{}
	for k, all := range threads {
		so := &SessionOrigin{Key: k, Tool: all[0].Tool, SessionClass: "human", SessionReason: "interactive"}
		classifySession(so, rules, opening[k], launchOf(all))
		class[k] = so
	}
	return class
}

// responseOrigins gives each response its session's class. In a person's session, a turn a heartbeat or a goal began
// is an automation's, and a sub-agent thread takes the class of the root turn running when it started.
func (t *Tables) responseOrigins(user map[string]bool, class map[string]*SessionOrigin) {
	t.Origin = make([]OriginRow, len(t.Steps))
	human := make([]bool, len(t.Steps))
	roots := map[string][]int{} // the responses of a human session's user threads, by time
	for i, s := range t.Steps {
		r := &t.Origin[i]
		*r = OriginRow{ThreadID: s.ThreadID, Seq: s.Seq}
		so := class[s.Key.S]
		if so == nil {
			continue
		}
		r.Origin, r.Reason = logs.Some(so.SessionClass), logs.Some(so.SessionReason)
		human[i] = so.SessionClass == "human"
		if !human[i] || !user[s.ThreadID] {
			continue
		}
		if a := autoTriggers[s.Trigger.S]; a != "" {
			r.Origin, r.Reason = logs.Some("auto"), logs.Some(a)
		}
		if s.TS != NaT {
			roots[so.Key] = append(roots[so.Key], i)
		}
	}
	for _, list := range roots {
		slices.SortStableFunc(list, func(a, b int) int { return cmp.Compare(t.Steps[a].TS, t.Steps[b].TS) })
	}
	started := map[string]OriginRow{} // by sub-agent thread, the root response before its start
	for _, x := range t.Threads {
		if !x.SessionID.OK || user[x.ThreadID] || x.Start == NaT {
			continue
		}
		list := roots[keyOf(x.Tool, x.SessionID).S]
		var r OriginRow
		if j := sort.Search(len(list), func(i int) bool { return t.Steps[list[i]].TS > x.Start }); j > 0 {
			r = t.Origin[list[j-1]]
		}
		started[x.ThreadID] = r
	}
	for i, s := range t.Steps {
		if r := started[s.ThreadID]; human[i] && r.Origin.S == "auto" {
			t.Origin[i].Origin, t.Origin[i].Reason = r.Origin, r.Reason
		}
	}
}

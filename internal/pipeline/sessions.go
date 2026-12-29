package pipeline

import (
	"cmp"
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// Session is one user-started conversation with every sub-agent thread it spawned.
type Session struct {
	Key        string
	Tool       string
	Start, End int64
	NSteps     int
	Project    string
	Exclude    bool
}

// userThreads are the ids of the threads a person talks to (no sub-agent's).
func (t *Tables) userThreads() map[string]bool {
	ids := map[string]bool{}
	for _, x := range t.Threads {
		if x.Source.S == "user" {
			ids[x.ThreadID] = true
		}
	}
	return ids
}

// BuildSessions prices every response and rolls threads up into sessions (sessions.build).
func (t *Tables) BuildSessions() {
	user := t.userThreads()
	model := map[string]logs.NS{} // the first model seen per thread id
	var threads []*logs.Thread    // those with a session id, by start
	for i := range t.Threads {
		x := &t.Threads[i]
		if !x.SessionID.OK {
			continue
		}
		threads = append(threads, x)
		if _, ok := model[x.ThreadID]; !ok {
			model[x.ThreadID] = x.Model
		}
	}
	slices.SortStableFunc(threads, func(a, b *logs.Thread) int { return cmpTS(a.Start, b.Start) })
	t.priceResponses(model, user)
	// human turns only count in the user-facing thread, and a message that is a note is none
	t.TurnsHuman = nil
	for _, u := range t.Turns {
		if u.Key.OK && user[u.ThreadID] && !u.Noted {
			t.TurnsHuman = append(t.TurnsHuman, u)
		}
	}
	t.rollUp(threads)
}

// rollUp makes the sessions of the threads (by start). A session is named by its first user thread, else by its first
// thread; the former come first.
func (t *Tables) rollUp(threads []*logs.Thread) {
	byKey := map[string]*Session{}
	var order []*Session
	for _, users := range []bool{true, false} {
		for _, x := range threads {
			key := keyOf(x.Tool, x.SessionID).S
			if users && x.Source.S != "user" || byKey[key] != nil {
				continue
			}
			byKey[key] = &Session{Key: key, Tool: x.Tool, Start: NaT, End: NaT, Project: ProjectOf(projectDir(*x))}
			order = append(order, byKey[key])
		}
	}
	for _, x := range threads {
		s := byKey[keyOf(x.Tool, x.SessionID).S]
		if cmpTS(x.Start, s.Start) < 0 {
			s.Start = x.Start
		}
		s.End = max(s.End, x.End) // NaT is the smallest
	}
	for _, r := range t.Steps {
		if s := byKey[r.Key.S]; s != nil && !r.Copied {
			s.NSteps++
		}
	}
	t.Sessions = nil
	for _, s := range order {
		s.Exclude = s.NSteps == 0
		t.Sessions = append(t.Sessions, *s)
	}
}

// cmpTS orders timestamps, NaT last.
func cmpTS(a, b int64) int {
	if (a == NaT) != (b == NaT) {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// price sets a response's rates (USD per million tokens) and its cost.
func (s *StepRow) price(p config.Price) {
	s.PIn, s.PRead, s.PWrite = p.In, p.Read, p.Write
	s.WCost = p.USD(float64(s.Uncached), float64(s.Cached), float64(s.CacheWrite), float64(s.Output))
}

// priceResponses prices each response by the model recorded on it (the thread's first model when the
// response has none) at the price table's rates, and sets the cache lifetime that applies before it:
// Claude, the lifetime of the thread's latest cache write (5 minutes or 1 hour as the log records it);
// Codex, the model's documented minimum lifetime.
func (t *Tables) priceResponses(threadModel map[string]logs.NS, user map[string]bool) {
	prices := config.Prices()
	lastTTL := map[string]time.Duration{}
	for i := range t.Steps {
		s := &t.Steps[i]
		s.ThreadModel = threadModel[s.ThreadID]
		m := s.Step.Model
		if !m.Truthy() || m.S == "<synthetic>" {
			m = s.ThreadModel
		}
		main := user[s.ThreadID] // Claude Code: 1-hour cache for the main conversation, 5 minutes for sub-agents
		var at time.Time
		if s.TS != NaT {
			at = time.Unix(0, s.TS).UTC()
		}
		p := prices.ResponseAt(s.Tool, m.S, at, s.Uncached, s.Cached, s.CacheWrite, s.CW5m, s.CW1h, main)
		s.price(p.Price)
		if !p.Known {
			s.Assumed = cmp.Or(m.S, "(no model recorded)")
		}
		switch s.Tool {
		case "agy": // Gemini publishes no lifetime for implicit caching: no miss is called an expiry
		case "codex":
			s.TTL = cmp.Or(p.TTL, 10*time.Minute)
		default:
			ttl, ok := lastTTL[s.ThreadID]
			if !ok {
				ttl = 5 * time.Minute
				if main {
					ttl = time.Hour
				}
			}
			s.TTL = ttl
			if s.CW1h > 0 {
				ttl = time.Hour
			} else if s.CW5m > 0 {
				ttl = 5 * time.Minute
			}
			lastTTL[s.ThreadID] = ttl
		}
	}
}

package leak

import (
	"math"
	"slices"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// Event is one leak (one response or one reset).
type Event struct {
	TS     int64
	Key    string
	Tool   string
	Cause  string
	USD    float64
	N      int
	Origin string
	Reason string
	Event  string // reset rows: the primary preceding event
}

// Resp is one response of step_waste with its origin.
type Resp struct {
	*pipeline.WasteRow
	Origin, Reason string
}

// Partial is a small cache shortfall (under 20% of the previous context).
type Partial struct {
	TS     int64
	Mid    float64
	Origin string
	Tool   string
}

// Events is everything compute() needs, loaded once and filtered per window.
type Events struct {
	Ev       []Event
	SW       []Resp
	Partial  []Partial
	Sessions map[string]pipeline.Session
	// Uncertain are sessions whose origin (owner or automation) could not be told from the log.
	Uncertain map[string]bool
}

// LoadEvents collects all leak events from the pipeline tables (tool "" = all).
func LoadEvents(t *pipeline.Tables, tool string) *Events {
	E := &Events{Sessions: map[string]pipeline.Session{}, Uncertain: map[string]bool{}}
	for _, so := range t.SessOrigin {
		if so.Uncertain && so.SessionClass != "auto" {
			E.Uncertain[so.Key] = true
		}
	}
	for _, s := range t.Sessions {
		E.Sessions[s.Key] = s
	}
	E.loadResponses(t, tool)
	E.addWaste()
	if len(t.ResetEv) > 0 {
		E.addResets(t, tool)
	}
	return E
}

// loadResponses joins each response's waste with its origin.
func (E *Events) loadResponses(t *pipeline.Tables, tool string) {
	type response struct {
		thread string
		seq    int
	}
	origins := map[response]pipeline.OriginRow{}
	for _, o := range t.Origin {
		origins[response{o.ThreadID, o.Seq}] = o
	}
	for i := range t.Waste {
		w := &t.Waste[i]
		if tool != "" && w.Tool != tool {
			continue
		}
		r := Resp{WasteRow: w, Origin: "human", Reason: "unclassified"}
		if o := origins[response{w.ThreadID, w.Seq}]; o.Origin.OK {
			r.Origin, r.Reason = o.Origin.S, o.Reason.S
		}
		E.SW = append(E.SW, r)
	}
}

// addWaste adds the leaks the responses themselves hold, cause by cause.
func (E *Events) addWaste() {
	for _, c := range []struct {
		cause string
		of    func(Resp) (float64, int)
	}{
		{"expiry", func(r Resp) (float64, int) { return r.MissExpiry, 1 }},
		{"repeat", func(r Resp) (float64, int) { return r.CRepeat, r.NRepeat }},
		{"fail", func(r Resp) (float64, int) { return r.CFail, r.NFail }},
		{"reread", func(r Resp) (float64, int) { return r.CReread, r.NReread }},
		{"oversize", func(r Resp) (float64, int) { return r.Oversize, r.NOversize }},
		{"image", func(r Resp) (float64, int) { return r.Image, r.NImage }},
	} {
		for _, r := range E.SW {
			if usd, n := c.of(r); usd > 0 {
				E.Ev = append(E.Ev, Event{TS: r.TS, Key: r.Key, Tool: r.Tool, Cause: c.cause, USD: usd, N: n, Origin: r.Origin, Reason: r.Reason})
			}
		}
	}
}

// addResets adds the cache resets and the small shortfalls; the first response of the thread at that time gives the origin.
func (E *Events) addResets(t *pipeline.Tables, tool string) {
	type moment struct {
		thread string
		ts     int64
	}
	first := map[moment]Resp{}
	for _, r := range E.SW {
		if k := (moment{r.ThreadID, r.TS}); first[k].WasteRow == nil {
			first[k] = r
		}
	}
	for _, e := range t.ResetEv {
		if (tool != "" && e.Tool != tool) || e.Cls != "reset" {
			continue
		}
		event, cause := e.Primary(), "reset_unknown"
		if slices.Contains(fixableEvents, event) {
			cause = "reset_known"
		}
		r := first[moment{e.ThreadID, e.TS}]
		E.Ev = append(E.Ev, Event{TS: e.TS, Key: e.Key, Tool: e.Tool, Cause: cause, USD: e.USD, N: 1, Origin: r.Origin, Reason: r.Reason, Event: event})
	}
	for _, s := range t.ResetSteps {
		if (tool == "" || s.Tool == tool) && s.Cls == "partial" {
			E.Partial = append(E.Partial, Partial{TS: s.TS, Mid: s.Mid, Origin: first[moment{s.ThreadID, s.TS}].Origin, Tool: s.Tool})
		}
	}
}

// ForTool is E limited to one tool's events, the same as LoadEvents(t, tool) without reading the tables again.
// The session and origin maps are shared: they are looked up by session key only.
func (E *Events) ForTool(tool string) *Events {
	return &Events{Sessions: E.Sessions, Uncertain: E.Uncertain,
		Ev:      pick(E.Ev, func(e Event) bool { return e.Tool == tool }),
		SW:      pick(E.SW, func(r Resp) bool { return r.Tool == tool }),
		Partial: pick(E.Partial, func(p Partial) bool { return p.Tool == tool })}
}

// within is E limited to since <= ts < until and one origin ("" = all).
func (E *Events) within(since, until int64, origin string) *Events {
	in := func(ts int64, o string) bool {
		return ts != logs.NaT && ts >= since && ts < until && (origin == "" || o == origin)
	}
	return &Events{Sessions: E.Sessions, Uncertain: E.Uncertain,
		Ev:      pick(E.Ev, func(e Event) bool { return in(e.TS, e.Origin) }),
		SW:      pick(E.SW, func(r Resp) bool { return in(r.TS, r.Origin) }),
		Partial: pick(E.Partial, func(p Partial) bool { return in(p.TS, p.Origin) })}
}

// pick copies the rows to keep.
func pick[T any](rows []T, keep func(T) bool) (out []T) {
	for _, r := range rows {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

// capToSpend keeps a session's money lost within what it spent: when its causes in the window add up to more than its
// spend there (causes can count the same tokens twice), each of its events is scaled by spend/sum, so every cause
// keeps its share. It returns each scaled session's sum before the cap and the amount taken off.
func capToSpend(ev []Event, sw []Resp) (map[string]float64, float64) {
	leak, cost := sums{}, sums{}
	for _, e := range ev {
		leak.add(e.Key, e.USD)
	}
	for _, r := range sw {
		cost.add(r.Key, r.WCost)
	}
	before, off := map[string]float64{}, 0.0
	for _, k := range leak.names() { // the amount taken off is a float sum: in a fixed order it is the same on every run
		if leak.of(k) > cost.of(k)+capSlack {
			before[k] = leak.of(k)
			off += leak.of(k) - math.Max(cost.of(k), 0)
		}
	}
	for i := range ev {
		if sum, ok := before[ev[i].Key]; ok {
			ev[i].USD *= math.Max(cost.of(ev[i].Key), 0) / sum
		}
	}
	return before, off
}

// capSlack is how far a session's causes may pass its spend before they are scaled (float noise of the sums).
const capSlack = 1e-9

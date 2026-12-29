package pipeline

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// launch is what a session's threads record about how it was started: the originators and launch sources of its user
// threads (of all when it has none), and the entrypoints and sources of all its threads.
type launch struct {
	originators, launchSources, entrypoints, sources []string
	typed                                            int
	agentOpened                                      bool // it has no user thread, and an agent or Codex's own review opened one
}

func launchOf(threads []*logs.Thread) launch {
	var roots []*logs.Thread
	for _, x := range threads {
		if x.Source.S == "user" {
			roots = append(roots, x)
		}
	}
	values := func(ts []*logs.Thread, of func(*logs.Thread) logs.NS) (out []string) {
		for _, x := range ts {
			if v := of(x); v.OK {
				out = append(out, v.S)
			}
		}
		return out
	}
	l := launch{entrypoints: values(threads, func(x *logs.Thread) logs.NS { return x.Entrypoint }),
		sources: values(threads, func(x *logs.Thread) logs.NS { return x.Source })}
	l.agentOpened = len(roots) == 0 && anyIn(l.sources, []string{"agent_created_thread", "agent_forked_thread", "guardian_review", "subagent"})
	if len(roots) == 0 {
		roots = threads
	}
	l.originators = values(roots, func(x *logs.Thread) logs.NS { return x.Originator })
	l.launchSources = values(roots, func(x *logs.Thread) logs.NS { return x.LaunchSource })
	for _, x := range threads {
		l.typed += x.TypedPrompts
	}
	return l
}

// firstRequests gives, per session, the request it began with: the earliest user turn of its main thread that is not
// an interrupt, without the lines the logs hold before the request itself (logs.Request). A Codex session can go on in
// another file, under a thread id of its own; without its first file, whose thread id is the session's, the request it
// began with is not known, and none is given.
func (t *Tables) firstRequests(user map[string]bool) map[string]string {
	later := map[string]bool{}
	for _, x := range t.Threads {
		if id := logs.CodexThreadID(x.File); x.Tool == "codex" && id != "" && !strings.EqualFold(id, x.SessionID.S) {
			later[x.ThreadID] = true
		}
	}
	first := map[string]TurnRow{}
	for _, u := range t.Turns {
		if !user[u.ThreadID] || later[u.ThreadID] || !u.Key.OK || u.Kind == "interrupt" {
			continue
		}
		if f, ok := first[u.Key.S]; !ok || cmpTS(u.TS, f.TS) < 0 {
			first[u.Key.S] = u
		}
	}
	out := make(map[string]string, len(first))
	for k, u := range first {
		out[k] = logs.Request(u.Tool, u.Text)
	}
	return out
}

// orcaEvent is the start of an event as Orca writes it: a line with its source, name and time, a few lines on where it
// came from, and the <<< before its data.
var orcaEvent = regexp.MustCompile(`(?m)^\[Orca event: .+ · .+ · \d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z\]\n(?:.*\n){0,5}?<<<$`)

// dataEnd is what closes an event's data: the first >>> with no ASCII letter or digit before it on its line, so that a
// copied end with other spaces or a quote mark closes the data too.
var dataEnd = regexp.MustCompile(`(?m)^\W*?>>>`)

// endsWithEvent says whether a request ends with a whole event, as one does below an automation's own instructions. The
// first >>> at the start of a line (dataEnd) closes the data, and it must be the request's end: anything behind it may be a
// person's.
func endsWithEvent(body string) bool {
	at := orcaEvent.FindStringIndex(body)
	if at == nil {
		return false
	}
	data := body[at[1]:]
	end := dataEnd.FindStringIndex(data)
	return end != nil && end[1] == len(data)
}

// startedBy says which program wrote a session's first request, as the reason of its class: an orchestrator that
// dispatched a worker (one of the markers), or the Orca app (an automation run, or an event of another chat); "" when
// none did for certain. Only the start of the request counts, behind the notices Orca puts there, or, behind such a
// notice, a whole event to the request's end (endsWithEvent). The same words elsewhere, or in a later request, may be a
// person quoting them, and count as a person's. A person who copies an event directly behind such a notice, or a whole one
// to the request's end, is taken for the app: the request looks the same.
func startedBy(request string, markers []string) string {
	body := logs.AfterNotices(request)
	switch {
	case slices.ContainsFunc(markers, func(m string) bool { return m != "" && strings.HasPrefix(body, m) }):
		return "auto:worker_marker"
	case strings.HasPrefix(body, "[Orca sent this automation run"),
		body != request && (strings.HasPrefix(body, "[Orca event:") || endsWithEvent(body)):
		return "auto:app_request"
	}
	return ""
}

// classifySession decides from what the log records about how the session was started (first match):
// a first request a program wrote (startedBy); a launcher listed as automation (Claude Code entrypoint, Codex
// originator or session source); a Codex thread opened by an agent; a launcher listed as interactive, or a prompt typed in
// Claude Code's terminal UI. Anything else (an SDK program, an unknown app, no launcher recorded) is counted
// as a person's conversation but marked uncertain.
func classifySession(so *SessionOrigin, r config.OriginRules, request string, l launch) {
	auto, interactive, launchers := startedBy(request, r.WorkerMarkers), false, l.entrypoints
	if so.Tool == "codex" {
		launchers = l.originators
		interactive = onlyIn(launchers, r.InteractiveOriginators)
		i := slices.IndexFunc(r.AutoOriginators, func(v string) bool { return slices.Contains(launchers, v) })
		switch {
		case auto != "":
		case i >= 0 && r.AutoOriginators[i] != "codex_exec":
			auto = "auto:originator"
		case i >= 0 || anyIn(l.launchSources, r.AutoSources):
			auto = "auto:codex_exec"
		case l.agentOpened:
			auto = "auto:agent_opened"
		}
	} else {
		interactive = l.typed > 0 || onlyIn(launchers, r.InteractiveEntrypoints)
		if auto == "" && anyIn(launchers, r.AutoEntrypoints) {
			auto = "auto:headless"
		}
	}
	switch {
	case auto != "":
		so.SessionClass, so.SessionReason = "auto", auto
	case interactive:
	case len(launchers) == 0:
		so.SessionReason, so.Uncertain = "no_launcher", true
	default:
		so.SessionReason, so.Uncertain = "unknown_launcher", true
	}
}

func anyIn(values, list []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return slices.Contains(list, v) })
}

func onlyIn(values, list []string) bool {
	return len(values) > 0 && !slices.ContainsFunc(values, func(v string) bool { return !slices.Contains(list, v) })
}

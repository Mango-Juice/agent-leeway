package drift

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// MaxBody is the longest judge input (code points); a longer session is judged with its middle omitted.
// A variable only so tests can shorten it.
var MaxBody = 160_000

// Judging input limits and estimate constants.
const (
	OutTokensEst     = 2500 // typical judge output (validation runs)
	CharsPerTokenEst = 3.0  // conservative for mixed-script text
)

// Selected is one session chosen for judging.
type Selected struct {
	Key, Tool, Project string
	Last               int64
	From, To           int64 // the window (To is not in it); To 0: none, all of the session counts
	OriginUncertain    bool  // the log does not tell whether a person or a program started the session
}

// Select picks sessions with at least one user request in [since, until), direct conversations unless
// includeAuto, most recent first.
func Select(t *pipeline.Tables, since, until time.Time, tools []string, project string, includeAuto bool, limit int) []Selected {
	lo, hi := since.UnixNano(), until.UnixNano()
	sel := map[string]*Selected{}
	for _, u := range t.TurnsHuman {
		if u.Kind != "human" || !u.Key.OK || u.TS == pipeline.NaT || u.TS < lo || u.TS >= hi {
			continue
		}
		s := sel[u.Key.S]
		if s == nil {
			s = &Selected{Key: u.Key.S, From: lo, To: hi, Last: u.TS}
			sel[u.Key.S] = s
		}
		s.Last = max(s.Last, u.TS)
	}
	for _, x := range slices.Backward(t.Sessions) { // of two with one key the first stands
		if s := sel[x.Key]; s != nil {
			s.Tool, s.Project = x.Tool, x.Project
		}
	}
	for _, o := range t.SessOrigin {
		if o.SessionClass == "auto" && !includeAuto {
			delete(sel, o.Key)
		} else if s := sel[o.Key]; s != nil && o.Uncertain && o.SessionClass != "auto" {
			s.OriginUncertain = true
		}
	}
	var out []Selected
	for _, k := range slices.Sorted(maps.Keys(sel)) {
		s := sel[k]
		if (len(tools) == 0 || slices.Contains(tools, s.Tool)) && strings.Contains(strings.ToUpper(s.Project), strings.ToUpper(project)) {
			out = append(out, *s)
		}
	}
	slices.SortStableFunc(out, func(a, b Selected) int { return cmp.Compare(b.Last, a.Last) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// JudgeTier picks the judging tier for a tool: --model override, then settings.json, then the default; an alias in
// any of them means today's model (ResolveTier).
func JudgeTier(tool string, overrides map[string]string) string {
	return ResolveTier(cmp.Or(overrides[tool], config.UserSettings().Judge[tool], config.JudgeDefault[tool]))
}

// Item is a session ready to judge.
type Item struct {
	Key, Tool, Project, Tier string
	Body                     string
	Locs                     map[string]string
	NUser                    int
	EstUSD                   float64
	Warning                  string
	// OmittedChars is how much of the middle of a long session was left out of the judge input (0 = judged
	// whole); TotalChars is the rendered session's full length (code points).
	OmittedChars, TotalChars int
	OriginUncertain          bool
}

// EstimateUsage is the token usage assumed before a call. It is an upper estimate for the input: nothing is
// assumed to come from the provider's prompt cache, and Claude input is priced as a fresh 1-hour cache write
// (what the Claude Code CLI does on a cold call), so a re-run soon after the same sessions costs less. Output is
// the typical judge output.
func EstimateUsage(tier string, tokIn float64) config.Usage {
	if strings.HasPrefix(tier, "claude:") {
		return config.Usage{CacheWrite: tokIn, CacheWrite1h: tokIn, Output: OutTokensEst}
	}
	return config.Usage{Input: tokIn, Output: OutTokensEst}
}

// Prepare renders every selected session once and estimates its judging cost at the prices of now.
func Prepare(R *Renderer, sel []Selected, rb *Rubric, tiers map[string]string, currentInstr bool, now time.Time) []Item {
	system := BuildSystem(rb.Body, rb.Settings)
	var items []Item
	for _, s := range sel {
		r := R.Session(s.Key, currentInstr && s.Tool != "codex") // Codex logs keep AGENTS.md; the others do not
		it := Item{Key: s.Key, Tool: s.Tool, Project: s.Project, Tier: tiers[s.Tool], Body: r.Text, Locs: r.Locs, NUser: r.NUser,
			TotalChars: py.Len(r.Text), OriginUncertain: s.OriginUncertain}
		if it.TotalChars > MaxBody {
			it.Body = py.Head(r.Text, MaxBody/2) + messages.Drift["truncated"] + py.Tail(r.Text, MaxBody/2)
			it.OmittedChars = it.TotalChars - 2*(MaxBody/2)
		}
		est, _ := config.JudgeUSD(it.Tier, EstimateUsage(it.Tier, float64(py.Len(system)+py.Len(it.Body))/CharsPerTokenEst), now)
		// length alone misses reasoning and cache writes
		it.EstUSD = max(est, config.MeasuredUSDPerSession(RecordTier(it.Tier, "")))
		if r.InstrCurrent {
			it.Warning = messages.Drift["instr_current_warning"]
		}
		items = append(items, it)
	}
	return items
}

// CallerVars are, per tool, the variable the tool gives to the commands it runs that names the conversation
// running them (seen in each tool's command environment: Claude Code's session id, which is its transcript's
// name; Codex's thread id, which is in its rollout file's name; the Antigravity CLI's conversation id, which is its
// brain folder's name). A run started from a terminal has none of them.
var CallerVars = []struct{ Tool, Var string }{
	{"claude", "CLAUDE_CODE_SESSION_ID"}, {"codex", "CODEX_THREAD_ID"}, {"agy", "ANTIGRAVITY_CONVERSATION_ID"},
}

// CallerIDs are the conversation ids the environment names, per tool ("" values left out).
func CallerIDs(getenv func(string) string) map[string]string {
	out := map[string]string{}
	for _, v := range CallerVars {
		if id := strings.TrimSpace(getenv(v.Var)); id != "" {
			out[v.Tool] = id
		}
	}
	return out
}

// CallerKeys are the session keys of the conversations ids names: the session holding the thread whose own id it is
// (a sub-agent's thread gives its parent's session). Nothing is guessed: an id no thread has gives no key.
func CallerKeys(t *pipeline.Tables, ids map[string]string) map[string]bool {
	keys := map[string]bool{}
	for _, x := range t.Threads {
		if ids[x.Tool] == "" || x.SessionID.S == "" {
			continue
		}
		own := x.ThreadID
		switch x.Tool {
		case "claude":
			own = x.SessionID.S
		case "codex":
			own = logs.CodexThreadID(x.File)
		}
		if strings.EqualFold(own, ids[x.Tool]) {
			keys[x.Tool+":"+x.SessionID.S] = true
		}
	}
	return keys
}

// WithoutCaller is sel without the sessions in keys, and the ones left out.
func WithoutCaller(sel []Selected, keys map[string]bool) (kept, left []Selected) {
	for _, s := range sel {
		if keys[s.Key] {
			left = append(left, s)
		} else {
			kept = append(kept, s)
		}
	}
	return kept, left
}

package drift

import (
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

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

// CallerKeys are the session keys of the conversations ids names: the session holding the thread whose own id it
// is (a Claude Code session id, a Codex rollout's thread id, an Antigravity CLI conversation id; a sub-agent's
// thread gives its parent's session). Nothing is guessed: an id no thread has gives no key.
func CallerKeys(t *pipeline.Tables, ids map[string]string) map[string]bool {
	keys := map[string]bool{}
	if len(ids) == 0 {
		return keys
	}
	for _, x := range t.Threads {
		id := ids[x.Tool]
		if id == "" || !x.SessionID.OK || x.SessionID.S == "" {
			continue
		}
		own := ""
		switch x.Tool {
		case "claude":
			own = x.SessionID.S
		case "codex":
			own = logs.CodexThreadIDOf(x.File)
		case "agy":
			own = x.ThreadID
		}
		if own != "" && strings.EqualFold(own, id) {
			keys[x.Tool+":"+x.SessionID.S] = true
		}
	}
	return keys
}

// WithoutCaller is sel without the sessions in keys, and the ones left out.
func WithoutCaller(sel []Selected, keys map[string]bool) ([]Selected, []Selected) {
	if len(keys) == 0 {
		return sel, nil
	}
	var out, left []Selected
	for _, s := range sel {
		if keys[s.Key] {
			left = append(left, s)
			continue
		}
		out = append(out, s)
	}
	return out, left
}

// IsDone says a session already has a result for this rubric (from any model of its judge's tool, as the check
// counts it).
func IsDone(done map[string]bool, key, tier, rubricVer string, st Settings) bool {
	id := RunID(key, tier, rubricVer, st)
	return done[id] || done[anyModelOf(id)]
}

// IsDoneAnyModel says whether a session was checked by any model under this rubric and settings (done as DoneIDs
// gives it, which names every checked session that way too): for a tool no model is chosen for.
func IsDoneAnyModel(done map[string]bool, key, rubricVer string, st Settings) bool {
	return done[AnyModelID(key, rubricVer, settingsHash(st))]
}

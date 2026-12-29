package drift

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// The calling conversation's session from each tool's variable: Claude Code by session id, Codex by the thread id in
// the rollout file's name (a Unix or Windows path, a reverted thread's name), the Antigravity CLI by conversation
// id; a sub-agent's thread gives its parent's session; an id no thread has, another tool's thread or no variable
// gives none.
func TestCallerKeys(t *testing.T) {
	th := func(tool, id, sess, file string) logs.Thread {
		return logs.Thread{Tool: tool, ThreadID: id, SessionID: logs.Some(sess), File: file}
	}
	tb := &pipeline.Tables{Threads: []logs.Thread{
		th("claude", "c1", "11111111-1111-4111-8111-111111111111", "/h/.claude/projects/p/11111111-1111-4111-8111-111111111111.jsonl"),
		th("codex", "x", "019f0000-0000-7000-8000-00000000aaaa", `C:\Users\me\.codex\sessions\2026\01\02\rollout-2026-01-02T10-00-00-019f0000-0000-7000-8000-00000000aaaa.jsonl`), // privacy-ok: made-up path
		th("codex", "y", "019f0000-0000-7000-8000-00000000aaaa", "/h/.codex/sessions/rollout-2026-01-02T10-05-00-019f0000-0000-7000-8000-00000000bbbb.jsonl.zst"),                 // a sub-agent of aaaa
		th("codex", "z", "019f0000-0000-7000-8000-00000000cccc", "/h/.codex/sessions/rollout-2026-01-03T10-00-00-019f0000-0000-7000-8000-00000000cccc_019f0000-0000-7000-8000-00000000dddd.jsonl"),
		th("agy", "7a9e0000-0000-4000-8000-00000000a001", "7a9e0000-0000-4000-8000-00000000a001", "/h/.gemini/antigravity-cli/brain/7a9e0000-0000-4000-8000-00000000a001/x.jsonl"),
		th("agy", "7a9e0000-0000-4000-8000-00000000a002", "7a9e0000-0000-4000-8000-00000000a001", "/h/b/7a9e0000-0000-4000-8000-00000000a002/x.jsonl"), // its sub-agent
		th("codex", "w", "019f0000-0000-7000-8000-00000000eeee", "rollout-x.jsonl"),                                                                    // no id in the name: no variable names it
	}}
	for _, c := range []struct {
		env  map[string]string
		want []string
	}{
		{nil, nil},
		{map[string]string{"CLAUDE_CODE_SESSION_ID": "11111111-1111-4111-8111-111111111111"}, []string{"claude:11111111-1111-4111-8111-111111111111"}},
		{map[string]string{"CLAUDE_CODE_SESSION_ID": " 11111111-1111-4111-8111-111111111111\n"}, []string{"claude:11111111-1111-4111-8111-111111111111"}},
		{map[string]string{"CODEX_THREAD_ID": "019F0000-0000-7000-8000-00000000AAAA"}, []string{"codex:019f0000-0000-7000-8000-00000000aaaa"}},
		{map[string]string{"CODEX_THREAD_ID": "019f0000-0000-7000-8000-00000000bbbb"}, []string{"codex:019f0000-0000-7000-8000-00000000aaaa"}},
		{map[string]string{"CODEX_THREAD_ID": "019f0000-0000-7000-8000-00000000cccc"}, []string{"codex:019f0000-0000-7000-8000-00000000cccc"}},
		{map[string]string{"CODEX_THREAD_ID": "019f0000-0000-7000-8000-00000000dddd"}, nil}, // a rollout id is not a thread id
		{map[string]string{"ANTIGRAVITY_CONVERSATION_ID": "7a9e0000-0000-4000-8000-00000000a002"}, []string{"agy:7a9e0000-0000-4000-8000-00000000a001"}},
		{map[string]string{"CLAUDE_CODE_SESSION_ID": "7a9e0000-0000-4000-8000-00000000a001"}, nil}, // another tool's id
		{map[string]string{"CLAUDE_CODE_SESSION_ID": "00000000-0000-4000-8000-000000000999"}, nil},
	} {
		got := CallerKeys(tb, CallerIDs(func(k string) string { return c.env[k] }))
		if len(got) != len(c.want) {
			t.Errorf("%v: %v, want %v", c.env, got, c.want)
			continue
		}
		for _, k := range c.want {
			if !got[k] {
				t.Errorf("%v: %v, want %v", c.env, got, c.want)
			}
		}
	}
	sel := []Selected{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	if out, left := WithoutCaller(sel, map[string]bool{"b": true}); len(left) != 1 || left[0].Key != "b" || len(out) != 2 || out[0].Key != "a" || out[1].Key != "c" {
		t.Errorf("%v %v", out, left)
	}
	if out, left := WithoutCaller(sel, nil); len(left) != 0 || len(out) != 3 {
		t.Errorf("%v %v", out, left)
	}
}

// The thread id in a rollout file name, whichever separator the path uses.
func TestCodexThreadID(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\me\.codex\sessions\rollout-2026-01-02T10-00-00-019f0000-0000-7000-8000-00000000aaaa.jsonl`: "019f0000-0000-7000-8000-00000000aaaa", // privacy-ok: made-up path
		"/h/rollout-2026-01-02T10-00-00-019f0000-0000-7000-8000-00000000aaaa.jsonl.zst":                      "019f0000-0000-7000-8000-00000000aaaa",
		"rollout-x.jsonl": "",
	} {
		if got := logs.CodexThreadID(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

// A judge call does not get the variables that name the conversation running Leeway (nor the verbose-logging ones):
// a judge run is a conversation of its own, never one the caller's id could attach it to.
func TestJudgeEnvLeavesOutCaller(t *testing.T) {
	for _, v := range CallerVars {
		t.Setenv(v.Var, "7a9e0000-0000-4000-8000-00000000e0e1")
	}
	t.Setenv("RUST_LOG", "debug")
	t.Setenv("LEEWAY_KEEP_ME", "1")
	got := strings.Join(judgeEnv(), "\n")
	for _, v := range append([]string{"RUST_LOG"}, CallerVars[0].Var, CallerVars[1].Var, CallerVars[2].Var) {
		if strings.Contains(got, v+"=") {
			t.Errorf("%s reaches the judge", v)
		}
	}
	if !strings.Contains(got, "LEEWAY_KEEP_ME=1") {
		t.Error("the rest of the environment is not passed")
	}
}

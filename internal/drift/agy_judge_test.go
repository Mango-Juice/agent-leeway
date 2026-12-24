package drift

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// fakeAgy puts a copy of the test binary named agy first on PATH (testfake's agy-cli mode), with a temporary home
// (where the fake saves its runs) and cache.
func fakeAgy(t *testing.T) (home, argv string) {
	t.Helper()
	exe, _ := os.Executable()
	bin := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(bin, 0o755)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	src, _ := os.ReadFile(exe)
	if err := os.WriteFile(filepath.Join(bin, "agy"+ext), src, 0o755); err != nil {
		t.Fatal(err)
	}
	home = t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_MODE", "agy-cli")
	t.Setenv("LEEWAY_FAKE_AGY", "")
	t.Setenv("LEEWAY_FAKE_AGY_VFILE", "")
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "")
	t.Setenv("LEEWAY_CACHE", filepath.Join(t.TempDir(), "cache"))
	argv = filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	ResetPreflight()
	t.Cleanup(ResetPreflight)
	return home, argv
}

func agyChecks(t *testing.T) []AgyCheck {
	t.Helper()
	b, _ := os.ReadFile(AgyJudgeLog())
	var out []AgyCheck
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c AgyCheck
		if json.Unmarshal([]byte(l), &c) == nil && c.Outcome != "started" {
			out = append(out, c)
		}
	}
	return out
}

// One agy judge call end to end on the fake CLI: the message goes on stdin (never on the command line), the
// lock-down flags and the judge folder are in place, the answer and usage come from the stream, and the call's
// safety record says: no tool ran, permission mode, versions, and each exclusion sign caught the saved run.
func TestAgyJudgeCall(t *testing.T) {
	_, argv := fakeAgy(t)
	system := Task + "\nrubric"
	secret := "session text 한국어 \" ' $HOME [fx:x]"
	text, u, _, err := Call(context.Background(), "agy:gemini-4-neon-high", system, secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, secret) || !strings.HasPrefix(strings.TrimPrefix(text, "PROMPT="), logs.AgyJudgeMarker) {
		t.Errorf("answer: %q", text)
	}
	if u.Input != 900 || u.CacheRead != 100 || u.Output != 50 || u.Model != "gemini-4-neon-high" {
		t.Errorf("usage: %+v", u)
	}
	b, _ := os.ReadFile(argv)
	if strings.Contains(string(b), "session text") || strings.Contains(string(b), "rubric") {
		t.Error("the message reached the command line")
	}
	for _, want := range []string{"--input-format\x00stream-json", "--agent\x00leeway-judge", "--disable-slash-commands", `"useG1Credits":false`, `"toolPermission":"request-review"`, "--model\x00gemini-4-neon-high",
		// every permission action agy 1.5.20 parses is denied (the eight of command|read_file|write_file|read_url|mcp|execute_url|download_url|unsandboxed)
		`"deny":["read_file(*)","write_file(*)","read_url(*)","execute_url(*)","download_url(*)","command(*)","mcp(*)","unsandboxed(*)"]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("command line lacks %q", want)
		}
	}
	dir := AgyJudgeDir()
	agent, _ := os.ReadFile(filepath.Join(dir, ".agents", "agents", "leeway-judge.md"))
	hooks, _ := os.ReadFile(filepath.Join(dir, ".agents", "hooks.json"))
	if !strings.Contains(string(agent), "tools: []") || !strings.Contains(string(agent), "subagent: false") {
		t.Errorf("agent file: %s", agent)
	}
	var h map[string]map[string][]struct {
		Matcher string                     `json:"matcher"`
		Hooks   []struct{ Command string } `json:"hooks"`
	}
	if err := json.Unmarshal(hooks, &h); err != nil || h["leeway-deny-all"]["PreToolUse"][0].Matcher != ".*" ||
		!strings.Contains(h["leeway-deny-all"]["PreToolUse"][0].Hooks[0].Command, "agy-judge-hook") {
		t.Errorf("hooks.json: %s %v", hooks, err)
	}
	cs := agyChecks(t)
	if len(cs) != 1 {
		t.Fatalf("checks: %+v", cs)
	}
	c := cs[0]
	if c.Outcome != "ok" || c.ToolsExecuted != 0 || c.ToolsBlocked != 0 || c.Permission != "request-review" || c.VersionBefore != "1.5.19" ||
		c.VersionAfter != "1.5.19" || !c.IDCaught || !c.MarkerCaught || !c.FolderCaught || !c.TranscriptSeen || c.CreditText {
		t.Errorf("check: %+v", c)
	}
	if !AgyJudgeIDs()[c.Conversation] {
		t.Error("conversation id not recorded")
	}
}

// Each safety failure: a tool that ran stops agy judging (ErrConfig), a blocked tool fails the call only, a
// credit or quota message stops the run (ErrLimit), always-proceed and a version change stop agy judging, a run
// that is not saved (so not checkable) stops it too, and a judge text without the marker is never sent.
func TestAgyJudgeSafety(t *testing.T) {
	for _, c := range []struct {
		behave string
		vfile  bool
		want   string // config, limit, plain
	}{
		{"tool-done", false, "config"},
		{"tool-blocked", false, "plain"},
		{"tool-denied", false, "plain"},
		{"tool-error", false, "config"}, // ran and failed, or stopped in a way agy does not say: may have run
		{"credit", false, "limit"},
		{"always-proceed", false, "config"},
		{"strict", false, "config"},
		{"", true, "config"},
		{"no-save", false, "config"},
	} {
		fakeAgy(t)
		t.Setenv("LEEWAY_FAKE_AGY", c.behave)
		if c.vfile {
			t.Setenv("LEEWAY_FAKE_AGY_VFILE", filepath.Join(t.TempDir(), "v"))
		}
		_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute)
		var ec *ErrConfig
		var el *ErrLimit
		got := "plain"
		switch {
		case err == nil:
			got = "ok"
		case errors.As(err, &ec):
			got = "config"
		case errors.As(err, &el):
			got = "limit"
		}
		if got != c.want {
			t.Errorf("%s (version change %v): %s %v", c.behave, c.vfile, got, err)
		}
		if c.behave == "no-save" { // no transcript yet: the run stays open for the run that closes it (judge log rule 2)
			if b, _ := os.ReadFile(AgyJudgeLog()); strings.Count(string(b), `"outcome":"started"`) != 1 || len(agyChecks(t)) != 0 {
				t.Errorf("no-save: the run was closed without its transcript:\n%s", b)
			}
		} else if cs := agyChecks(t); len(cs) != 1 || !strings.HasPrefix(cs[0].Outcome, "failed") {
			t.Errorf("%s: safety record %+v", c.behave, cs)
		}
	}
	fakeAgy(t)
	var ec *ErrConfig
	if _, _, _, err := Call(context.Background(), "agy:x", "no marker", "x", time.Minute); !errors.As(err, &ec) {
		t.Errorf("no marker: %v", err)
	}
}

// The judge run's permission mode is the one Leeway sets in --settings, whatever the user's settings.json says
// (none, always-proceed, strict): the call passes the gate with request-review, and the user's file is left as it was.
func TestAgyJudgePermissionOverride(t *testing.T) {
	for _, user := range []string{"", `{"toolPermission":"always-proceed","colorScheme":"dark"}`, `{"toolPermission":"strict"}`} {
		home, argv := fakeAgy(t)
		sp := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
		if user != "" {
			_ = os.MkdirAll(filepath.Dir(sp), 0o700)
			if err := os.WriteFile(sp, []byte(user), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute); err != nil {
			t.Errorf("user settings %q: %v", user, err)
		}
		cs := agyChecks(t)
		if len(cs) != 1 || cs[0].Permission != "request-review" || cs[0].Outcome != "ok" {
			t.Errorf("user settings %q: %+v", user, cs)
		}
		if b, _ := os.ReadFile(argv); !strings.Contains(string(b), `"toolPermission":"request-review"`) {
			t.Errorf("user settings %q: --settings lacks toolPermission", user)
		}
		b, err := os.ReadFile(sp)
		if user == "" && err == nil || user != "" && string(b) != user {
			t.Errorf("user settings changed: %q %v", b, err)
		}
	}
}

// The deny hook answers deny for any tool and logs the attempt (id and tool name only).
func TestAgyHook(t *testing.T) {
	dir := t.TempDir()
	out := AgyHook(dir, []byte(`{"conversationId":"c1","toolCall":{"name":"run_command","args":{"CommandLine":"secret"}}}`))
	var v map[string]string
	if json.Unmarshal(out, &v) != nil || v["decision"] != "deny" {
		t.Errorf("hook output %s", out)
	}
	b, _ := os.ReadFile(AgyHookLog(dir))
	if strings.Contains(string(b), "secret") || hookLines(dir, "c1") != 1 {
		t.Errorf("hook log %s", b)
	}
}

// Log reading leaves a judge run out by any one sign: its recorded id, its first request's marker, or its
// database naming the judge folder.
func TestDropAgyJudge(t *testing.T) {
	old := logs.AgyJudge
	t.Cleanup(func() { logs.AgyJudge = old })
	logs.AgyJudge.IDs = map[string]bool{"id-run": true}
	mk := func(id string, marker, folder bool) *logs.File {
		f := &logs.File{JudgeMarker: marker, JudgeFolder: folder}
		f.Thread.Tool, f.Thread.ThreadID = "agy", id
		return f
	}
	kept, n := logs.DropAgyJudge([]*logs.File{mk("id-run", false, false), mk("a", true, false), mk("b", false, true), mk("mine", false, false)})
	if n != 3 || len(kept) != 1 || kept[0].Thread.ThreadID != "mine" {
		t.Errorf("kept %d, dropped %d", len(kept), n)
	}
}

// A run that mixes agy-judged sessions with Claude Code or Codex ones gives agy's part on its own: the other part
// keeps the subscription / API key wording with its own amount, agy's part the agy plan wording; the total line
// splits the same way.
func TestPlanLinesMixedAgy(t *testing.T) {
	items := []Item{{Key: "a", Tier: "claude:opus", EstUSD: 1}, {Key: "b", Tier: "codex:gpt-6.2-astra", EstUSD: 2}, {Key: "c", Tier: "agy:gemini-4-neon-medium", EstUSD: 0.5}}
	got := strings.Join(PlanLines(3, 3, 50, items, 0), "\n")
	if !strings.Contains(got, "The 2 checked with Claude Code and Codex: on a subscription this counts against your plan's usage; with an API key it costs about $3.00 at list prices.") ||
		!strings.Contains(got, "The 1 checked by agy use your agy plan's usage; at API list prices that is about $0.50.") {
		t.Errorf("plan line: %s", got)
	}
	lines, _, _ := EstimateLines(items, map[string]bool{}, "v", Settings{}, 0)
	if j := strings.Join(lines, "\n"); !strings.Contains(j, "Estimated total $3.50: the Claude Code and Codex part, $3.00 at API list prices") ||
		!strings.Contains(j, "the agy part, $0.50 converted at API list prices") {
		t.Errorf("total: %s", j)
	}
	if got := PlanLines(2, 2, 50, items[:2], 0)[0]; strings.Contains(got, "agy") || !strings.Contains(got, "about $3.00") {
		t.Errorf("no agy: %s", got)
	}
	if got := PlanLines(2, 2, 50, items[1:], 0)[0]; !strings.Contains(got, "The 1 checked with Codex:") {
		t.Errorf("Codex and agy: %s", got)
	}
}

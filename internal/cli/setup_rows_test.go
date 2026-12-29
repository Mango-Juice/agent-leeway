package cli

import (
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// setupOf is setupItems for the sessions a report with these options is about, over the last 30 days.
func setupOf(t *testing.T, o *driftOpts, files []*logs.File, now time.Time) []report.SetupItem {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	tb := pipeline.FromFiles(files)
	tb.Build()
	var tools []string
	if o.tool != "" {
		tools = []string{o.tool}
	}
	since := now.AddDate(0, 0, -30)
	return setupItems(o, tb, drift.Select(tb, since, now.Add(time.Minute), tools, o.project, o.includeAuto, 0), since, now)
}

// The setup rows follow the report's sessions: --tool, --project, and direct conversations only unless --include-auto.
func TestSetupRowsFollowReportScope(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour).UnixNano()
	bot := setupFile("claude", "bot", "user", at, at, true, logs.Setup{SkillsAt: at, Skills: 70, Bare: []string{"a", "b"}})
	bot.Thread.Entrypoint, bot.Thread.TypedPrompts = logs.Some("sdk-cli"), 0
	bot.Thread.Cwd = logs.Some("/nowhere/nightly") // privacy-ok: made-up path
	codex := setupFile("codex", "x1", "user", at, at, true, logs.Setup{AgentsAt: at, AgentsBytes: 5000, AgentsEndsNL: true})
	codex.Thread.Cwd = logs.Some("/nowhere/invoice-sync") // privacy-ok: made-up path
	files := []*logs.File{setupFile("claude", "p1", "user", at, at, true, logs.Setup{SkillsAt: at, Skills: 40}), bot, codex}
	for _, c := range []struct {
		name string
		o    driftOpts
		want map[string]int // the rows, and how much of each is over
	}{
		{"direct only", driftOpts{}, map[string]int{"claude/skills": 0, "codex/instr": 0}},
		{"--include-auto", driftOpts{includeAuto: true}, map[string]int{"claude/skills": 2, "codex/instr": 0}},
		{"--tool codex", driftOpts{logOpts: logOpts{tool: "codex"}}, map[string]int{"codex/instr": 0}},
		{"--project", driftOpts{project: "invoice"}, map[string]int{"codex/instr": 0}},
	} {
		got := map[string]int{}
		for _, x := range setupOf(t, &c.o, files, now) {
			got[x.Tool+"/"+x.Kind] = x.K
		}
		if !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Skill uses count from every log file of the tool active in the window, whatever the report's session choice: a
// Codex sub-agent thread without a session id, a Claude Code automation without a human turn, a session that began
// before the window. Calling a skill unused when it was used is the costly mistake; the sessions that count toward the
// list stay the report's.
func TestSetupUsesCountEveryFile(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	ago := func(days int) int64 { return now.AddDate(0, 0, -days).UnixNano() }
	list := skillLines("gif-maker", "/x/skills/gif-maker", "notes", "/x/skills/notes", "deploy", "/x/skills/deploy", "maps", "/x/skills/maps")
	files := []*logs.File{
		setupFile("claude", "bot", "user", ago(1), ago(1), false, logs.Setup{SkillUses: map[string]int{"gif-maker": 1}}),
		setupFile("claude", "long", "user", ago(35), ago(29), false, logs.Setup{SkillUses: map[string]int{"maps": 1}}),
		setupFile("codex", "sub", "subagent", ago(1), ago(1), false, logs.Setup{SkillMentions: map[string]int{"skills/notes": 1}}),
		setupFile("codex", "old", "user", ago(60), ago(60), true, logs.Setup{SkillUses: map[string]int{"deploy": 1}}), // before the window
	}
	for i := range 22 {
		at := now.Add(-time.Duration(i+1) * time.Hour).UnixNano()
		for _, tool := range []string{"claude", "codex"} {
			files = append(files, setupFile(tool, tool+strconv.Itoa(i), "user", at, at, true, logs.Setup{SkillsAt: at, Skills: 4, Listed: list, ListLen: 120}))
		}
	}
	if got := unusedSkills(t, files, now); got["claude"] != "deploy,notes" || got["codex"] != "deploy,gif-maker,maps" {
		t.Errorf("unused: %v", got)
	}
}

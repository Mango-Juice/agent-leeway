package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// userHome is an empty home folder, with each tool's settings in their default places.
func userHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": filepath.Join(home, ".codex")} {
		t.Setenv(k, v)
	}
	return home
}

// The rule is looked for in each tool's own user-level files, and only for a tool with repeated or failing commands.
func TestStopRulesReadsUserFiles(t *testing.T) {
	home := userHome(t)
	write := func(text string, p ...string) { writeFile(t, filepath.Join(home, filepath.Join(p...)), text) }
	const rule = "- Stop after two consecutive failures.\n"
	sess := func(tool, cause string) leak.SessionLeak {
		return leak.SessionLeak{Tool: tool, ByCause: map[string]float64{cause: 1}}
	}
	all := &leak.Report{Sessions: []leak.SessionLeak{sess("claude", "repeat"), sess("codex", "fail"), sess("agy", "fail")}}
	check := func(step string, R *leak.Report, claude, codex, agy bool) {
		t.Helper()
		if got := stopRules(R); got["claude"] != claude || got["codex"] != codex || got["agy"] != agy {
			t.Errorf("%s: %v", step, got)
		}
	}
	check("no files", all, false, false, false)
	write(rule, ".claude", "CLAUDE.md")
	check("Claude Code's file", all, true, false, false)
	write(rule, ".codex", "AGENTS.md")
	write(rule, ".gemini", "GEMINI.md")
	check("every file", all, true, true, true)
	write("Be brief.\n", ".codex", "AGENTS.override.md") // Codex reads this one instead
	check("an override without the rule", all, true, false, true)
	write(" \n", ".codex", "AGENTS.override.md")
	check("an empty override", all, true, true, true)
	if got := stopRules(&leak.Report{Sessions: []leak.SessionLeak{sess("claude", "expiry")}}); len(got) != 0 {
		t.Errorf("files read with no repeated command: %v", got)
	}
	if got := stopRules(nil); got != nil {
		t.Errorf("no cost side: %v", got)
	}
}

// End to end: `leak` and `report` ask for the rule until the tool's file has it.
func TestStopRuleReachesTheOutput(t *testing.T) {
	agyEnv(t)
	const ask, there = "Add a standing rule that tells the agent to stop", "already has the rule to stop after two failures"
	check := func(step string, kept bool) {
		t.Helper()
		out, _ := mustRun(t, "leak", "--tool", "agy", "--no-archived")
		if out = flat(out); strings.Contains(out, ask) == kept || strings.Contains(out, there) != kept {
			t.Errorf("%s: leak: %s", step, out)
		}
		if md, html, _ := reportOf(t, "--tool", "agy", "--no-archived", "--lang", "en"); strings.Contains(md, there) != kept || strings.Contains(html, there) != kept {
			t.Errorf("%s: report", step)
		}
	}
	check("no rule", false)
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".gemini", "GEMINI.md"), "- Stop after two failures in a row.\n")
	check("rule in GEMINI.md", true)
}

// A rule cut in mid-sentence is looked up in the same files, and only of a tool with a problem that cites a rule.
func TestRuleFilesOnlyWhenCited(t *testing.T) {
	home := userHome(t)
	writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "- Ask first.\n")
	writeFile(t, filepath.Join(home, ".codex", "AGENTS.md"), "- Ask first.\n")
	at := func(tool, loc string) py.Value {
		return pyValue(t, `{"tool": %q, "out": {"events": [{"instruction": {"loc": %q, "quote": "first."}}]}}`, tool, loc)
	}
	got := ruleFiles([]py.Value{at("claude", "I1"), at("codex", "U2")})
	if len(got["claude"]) != 1 || got["claude"][0] != "- Ask first.\n" || len(got["codex"]) != 0 {
		t.Errorf("%v", got)
	}
}

// Codex's file is read as the judge input's files are: a link only to a file inside home, and regular files only.
func TestCodexFileIsReadGuarded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	home, other := userHome(t), t.TempDir()
	writeFile(t, filepath.Join(home, "dotfiles", "in.md"), "inside home")
	writeFile(t, filepath.Join(other, "out.md"), "outside home")
	writeFile(t, filepath.Join(other, "codex", "real.md"), "inside CODEX_HOME")
	for name, c := range map[string]struct{ dir, override, agents, want string }{
		"a link inside home":                   {filepath.Join(home, ".codex"), "", "../dotfiles/in.md", "inside home"},
		"a link out of home":                   {filepath.Join(home, ".codex"), "", filepath.Join(other, "out.md"), ""},
		"an override that may not be read":     {filepath.Join(home, ".codex2"), filepath.Join(other, "out.md"), "../dotfiles/in.md", ""}, // Codex uses that file, not AGENTS.md
		"an override that is not there":        {filepath.Join(home, ".codex5"), "../dotfiles/none.md", "../dotfiles/in.md", "inside home"},
		"an override first":                    {filepath.Join(home, ".codex3"), "../dotfiles/in.md", filepath.Join(other, "out.md"), "inside home"},
		"a folder":                             {filepath.Join(home, ".codex4"), "", "../dotfiles", ""},
		"CODEX_HOME elsewhere, a link in it":   {filepath.Join(other, "codex"), "", "real.md", "inside CODEX_HOME"},
		"CODEX_HOME elsewhere, a link from it": {filepath.Join(other, "codex2"), "", "../out.md", ""},
		"CODEX_HOME elsewhere, a link to home": {filepath.Join(other, "codex3"), "", filepath.Join(home, "dotfiles", "in.md"), ""},
	} {
		t.Setenv("CODEX_HOME", c.dir)
		if err := os.MkdirAll(c.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for n, to := range map[string]string{"AGENTS.override.md": c.override, "AGENTS.md": c.agents} {
			p := filepath.Join(c.dir, n)
			os.Remove(p)
			if to != "" {
				if err := os.Symlink(to, p); err != nil {
					t.Fatal(err)
				}
			}
		}
		if got := strings.Join(userInstructions("codex"), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	link := filepath.Join(other, "home") // HOME a link, CODEX_HOME its real path, and the other way round
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{link, home}, {home, link}} {
		t.Setenv("HOME", c[0])
		t.Setenv("CODEX_HOME", filepath.Join(c[1], ".codex3"))
		if got := strings.Join(userInstructions("codex"), "|"); got != "inside home" {
			t.Errorf("home %s, CODEX_HOME below %s: %q", c[0], c[1], got)
		}
	}
	writeFile(t, filepath.Join(home, ".codex6", "AGENTS.override.md"), " \n")
	writeFile(t, filepath.Join(home, ".codex6", "AGENTS.md"), "below an empty one")
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex6"))
	if got := strings.Join(userInstructions("codex"), "|"); got != "below an empty one" {
		t.Errorf("an empty override: %q", got)
	}
	t.Setenv("CODEX_HOME", filepath.Join(other, "codex")) // a plain file there
	os.Remove(filepath.Join(other, "codex", "AGENTS.md"))
	writeFile(t, filepath.Join(other, "codex", "AGENTS.md"), "plain")
	if got := userInstructions("codex"); len(got) != 1 || got[0] != "plain" {
		t.Errorf("a plain file outside home: %q", got)
	}
}

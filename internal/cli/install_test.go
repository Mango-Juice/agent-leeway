package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/install"
)

// skillHome points the agents' folders at a temporary home (never the real one).
func skillHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "Hōme with spaces")
	_ = os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	return home
}

func TestInstallAndUninstallSkills(t *testing.T) {
	home := skillHome(t)
	if _, _, rc := run(t, "install-skills"); rc != 1 {
		t.Error("with no agent folder and no flag, nothing should be installed")
	}
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	// a user's own skill of the same name is backed up, never lost
	own := filepath.Join(home, ".agents", "skills", "agent-leeway", "SKILL.md")
	writeFile(t, own, "my own skill")
	if out, _ := mustRun(t, "install-skills", "--dry-run"); !strings.Contains(out, "backed up") {
		t.Errorf("dry run: %s", out)
	}
	if readFile(t, own) != "my own skill" {
		t.Fatal("dry run changed a file")
	}
	mustRun(t, "install-skills")
	folder := filepath.Join(home, ".claude", "skills", "agent-leeway")
	for p, tool := range map[string]string{filepath.Join(folder, "SKILL.md"): "claude", own: "codex"} { // each copy judges its own tool's sessions
		other := map[string]string{"claude": "codex", "codex": "claude"}[tool]
		b := readFile(t, p)
		if !strings.Contains(b, "agent-leeway leak") || strings.Contains(b, "{{") || !strings.Contains(b, "drift --yes --tool "+tool) || strings.Contains(b, "--tool "+other) || !strings.Contains(b, "--tool all") {
			t.Errorf("%s:\n%s", p, b)
		}
	}
	baks, _ := filepath.Glob(own + ".bak-*")
	if len(baks) != 1 {
		t.Errorf("backup: %v", baks)
	}
	if out, _ := mustRun(t, "install-skills"); !strings.Contains(out, "already up to date") {
		t.Errorf("reinstall: %s", out)
	}
	mustRun(t, "uninstall-skills")
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("skill folder left behind")
	}
	if readFile(t, own) != "my own skill" {
		t.Error("uninstall must put the user's own skill back")
	}
}

func TestSkillHasNoShellSpecificSyntax(t *testing.T) {
	s := string(install.SkillForAgent("claude"))
	for _, bad := range []string{"```bash", "```sh", "!`", "$(", "&&", "shell:"} {
		if strings.Contains(s, bad) {
			t.Errorf("SKILL.md contains %q (bash-only constructs fail on Windows without Git Bash)", bad)
		}
	}
	if !strings.HasPrefix(s, "---\nname: agent-leeway\n") {
		t.Error("SKILL.md frontmatter")
	}
}

// The published skill folder (for `npx skills add`) is the rendered template.
func TestRepoSkillIsRendered(t *testing.T) {
	if readFile(t, repo("skills", "agent-leeway", "SKILL.md")) != string(install.SkillFor(install.RepoCopy, "")) {
		t.Error("skills/agent-leeway/SKILL.md is stale: run `go run ./cmd/agent-leeway debug-write-skill`")
	}
}

// install-skills --auto (run by the installers): exit 3 with one line when no agent is found, not combined with
// --claude/--codex.
func TestInstallSkillsAuto(t *testing.T) {
	home := skillHome(t)
	out, _, rc := run(t, "install-skills", "--auto")
	if rc != 3 || !strings.HasPrefix(out, "Skills: not added. No Claude Code, Codex or Antigravity CLI found") || strings.Count(out, "\n") != 1 {
		t.Errorf("no agent: rc %d %q", rc, out)
	}
	if _, _, rc = run(t, "install-skills", "--auto", "--claude"); rc != 2 {
		t.Errorf("--auto with --claude: rc %d", rc)
	}
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	out, _, rc = run(t, "install-skills", "--auto")
	if rc != 0 || !strings.HasPrefix(out, "Codex: added the skill: ") || strings.Contains(out, "Claude Code") || strings.Contains(out, "Ask your agent") {
		t.Errorf("codex only: rc %d %q", rc, out)
	}
}

package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Antigravity CLI reads ~/.agents/skills, the Codex copy: on a computer with only agy that copy is still
// installed (named for agy), and the copy tells agy to check its own sessions (--tool agy), as the Claude Code and
// Codex copies do for theirs.
func TestSkillForAgy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if got := Pick(false, false); len(got) != 0 {
		t.Fatalf("nothing installed, picked %v", got)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := Pick(false, false)
	if len(got) != 1 || got[0].Agent != "codex" || got[0].Dir != filepath.Join(home, ".agents", "skills", "agent-leeway") {
		t.Fatalf("agy only: picked %v", got)
	}
	log, err := Install(got, false)
	if err != nil || len(log) != 1 || !strings.HasPrefix(log[0], "Antigravity CLI: added the skill") {
		t.Fatalf("install: %v %v", log, err)
	}
	b, _ := os.ReadFile(filepath.Join(got[0].Dir, "SKILL.md"))
	if !strings.Contains(string(b), "If you are Antigravity CLI (agy), use `--tool agy` instead of `--tool codex` in these commands.") {
		t.Error("the ~/.agents copy does not tell agy to pass --tool agy")
	}
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	if n := targetName(Pick(false, false)[0]); n != "Codex and Antigravity CLI" {
		t.Errorf("both: %q", n)
	}
	if s := string(SkillFor(RepoCopy, "")); !strings.Contains(s, "if you are Antigravity CLI (agy), use `--tool agy`") {
		t.Error("repository copy: no agy note")
	}
	if s := string(SkillFor("v", "claude")); strings.Contains(s, "If you are Antigravity CLI (agy), use `--tool agy` instead") {
		t.Error("the Claude Code copy should not carry the agy note")
	}
}

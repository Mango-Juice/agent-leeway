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

// The copies agy reads (the ~/.agents copy and the repository copy) say what to do when the in-depth check of
// Antigravity CLI sessions is off by default: ④ is the dry run's line that says so, then the user picks a way (an
// answer that names no way is asked again, never chosen for the user), the dry run of that way is shown (with the
// check sentence, word for word, when agy itself is chosen) and the question comes last, its time sentence after it.
// The Claude Code copy has none of it, and no copy keeps a marker.
func TestSkillAgyOff(t *testing.T) {
	for _, agent := range []string{"codex", ""} {
		s := string(SkillFor("v", agent))
		for _, want := range []string{
			"If you are Antigravity CLI (agy) and the dry run checks nothing because the in-depth check of Antigravity CLI",
			"`agent-leeway drift --dry-run --tool agy --model agy=claude`", "`--model agy=codex`", "`--model agy=agy` (agy itself)",
			"\"확인: Leeway는 설치된 agy를 ...\"", "\"Check: Leeway runs your installed agy ...\"", "word for word, as the last sentence of ④, every time",
			"\"**이 방법으로 정밀 점검을\n   실행할까요?** 기본 리포트보다 시간이 더 걸립니다.\"", "\"**Run the in-depth check this way?** It takes longer than\n   the basic report.\" as the very last line",
			"its sessions are not checked in depth by default",
			"If the\n   answer names no way (such as \"네\" or \"해줘\" / \"yes\" or \"do it\"), ask again which of the three ways below; do not\n   choose one for them.",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%q copy: missing %q", agent, want)
			}
		}
		if strings.Contains(s, "agy judges its own sessions by default") {
			t.Errorf("%q copy still says agy judges by default", agent)
		}
	}
	c := string(SkillFor("v", "claude"))
	if strings.Contains(c, "If you are Antigravity CLI") || strings.Contains(c, "확인: Leeway는 설치된 agy를") || !strings.Contains(c, "its sessions are not checked in depth by default") {
		t.Error("the Claude Code copy carries the agy steps, or misses the default")
	}
	for _, agent := range []string{"claude", "codex", ""} {
		if s := string(SkillFor("v", agent)); strings.Contains(s, "{{AGY}}") || strings.Contains(s, "{{/AGY}}") {
			t.Errorf("%q copy keeps a marker", agent)
		}
	}
}

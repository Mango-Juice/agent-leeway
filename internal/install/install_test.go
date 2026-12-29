package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readSkill is the SKILL.md in a skill folder.
func readSkill(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeSkill(t *testing.T, dir, text string) {
	t.Helper()
	if err := writeWhole(filepath.Join(dir, "SKILL.md"), []byte(text)); err != nil {
		t.Fatal(err)
	}
}

// said runs Install or Uninstall and joins what it says.
func said(t *testing.T, run func([]Target, bool) ([]string, error), targets ...Target) string {
	t.Helper()
	log, err := run(targets, false)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(log, "\n")
}

// A SKILL.md the user edited after install (notes added after our marker line, or a line put before it) is backed
// up (not overwritten) by install-skills and left in place by uninstall-skills; uninstalling an unedited copy
// restores the user's own skill it replaced.
func TestEditedSkillIsKeptAndBackupRestored(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"notes after the marker": func(s string) string { return s + "\n## My own notes\n" },
		"a line before":          func(s string) string { return "# my tweak\n" + s },
	} {
		dir := filepath.Join(t.TempDir(), "skills", "agent-leeway")
		tg := Target{Agent: "claude", Dir: dir, Root: filepath.Dir(dir)}
		said(t, Install, tg)
		orig := readSkill(t, dir)
		edited := edit(orig)
		if !ours([]byte(orig)) || ours([]byte(edited)) {
			t.Errorf("%s: a fresh install must be recognized as ours, an edited copy not", name)
		}
		writeSkill(t, dir, edited)
		if l := said(t, Install, tg); !strings.Contains(l, "was not written by agent-leeway, or was changed after install; backed up to") {
			t.Errorf("%s: install line: %s", name, l) // the same words as uninstall's
		}
		if baks, _ := filepath.Glob(filepath.Join(dir, "SKILL.md.bak-*")); len(baks) != 1 || readSkill(t, dir) != orig {
			t.Errorf("%s: edited copy not backed up: %v", name, baks)
		}
		// uninstall removes our fresh copy and restores the edited one, which it then never deletes
		if l := said(t, Uninstall, tg); !strings.Contains(l, "restored") || readSkill(t, dir) != edited {
			t.Errorf("%s: backup not restored: %s", name, l)
		}
		if l := said(t, Uninstall, tg); readSkill(t, dir) != edited {
			t.Errorf("%s: uninstall removed a file the user changed: %s", name, l)
		}
	}
}

// The skills CLI (npx skills add -g) puts one copy in ~/.agents/skills and links the Claude Code folder to it.
// install-skills gives Claude Code a folder of its own (the link only is removed), so each agent keeps its own
// copy; a link to a skill agent-leeway did not write is left alone.
func TestLinkedSkillFolder(t *testing.T) {
	root := t.TempDir()
	shared, theirs := filepath.Join(root, ".agents", "skills", "agent-leeway"), filepath.Join(root, "theirs")
	writeSkill(t, shared, string(SkillFor(RepoCopy, "")))
	writeSkill(t, theirs, "their skill")
	link, link2 := filepath.Join(root, "agent-leeway"), filepath.Join(root, "agent-leeway-2")
	if err := os.Symlink(shared, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	_ = os.Symlink(theirs, link2)
	l := said(t, Install, Target{Agent: "claude", Dir: link, Root: root}, Target{Agent: "codex", Dir: shared, Root: root})
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Claude Code folder is still a link: %v %s", err, l)
	}
	if readSkill(t, link) != string(SkillForAgent("claude")) || readSkill(t, shared) != string(SkillForAgent("codex")) {
		t.Errorf("each agent should have its own copy: %s", l)
	}
	l = said(t, Install, Target{Agent: "claude", Dir: link2, Root: root})
	if readSkill(t, theirs) != "their skill" || !strings.Contains(l, "which holds a skill that was not written by agent-leeway, or was changed after install; left as is") {
		t.Errorf("foreign linked skill changed: %s", l)
	}
}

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
	if l := said(t, Install, got...); !strings.HasPrefix(l, "Antigravity CLI: added the skill") {
		t.Fatalf("install: %s", l)
	}
	if !strings.Contains(readSkill(t, got[0].Dir), "If you are Antigravity CLI (agy), use `--tool agy` instead of `--tool codex` in these commands.") {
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
		if s := string(SkillFor("v", agent)); strings.Contains(s, "{{") {
			t.Errorf("%q copy keeps a marker", agent)
		}
	}
}

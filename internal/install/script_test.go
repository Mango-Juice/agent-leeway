package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func scriptPath(name string) string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "install", name))
	return p
}

// build compiles a package of this checkout and returns the program.
func build(t *testing.T, pkg string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "agent-leeway")
	if b, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// releaseWith is a local release (the archive for this computer and checksums.txt) whose executable is body.
func releaseWith(t *testing.T, body string) string {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	add := func(name, text string, mode int64) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(text))})
		_, _ = tw.Write([]byte(text))
	}
	add("agent-leeway", body, 0o755)
	for _, n := range []string{"LICENSE", "NOTICE.md", "THIRD_PARTY_LICENSES.txt", "README.md"} {
		add(n, "text of "+n+"\n", 0o644)
	}
	tw.Close()
	gz.Close()
	dir, name := t.TempDir(), fmt.Sprintf("agent-leeway_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	writeChecksums(t, dir, fmt.Sprintf("%x  %s\n", sha256.Sum256(b.Bytes()), name))
	return dir
}

func writeChecksums(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runInstallSh runs install.sh on a local release with this home folder: the program goes to its "bin dir", the
// license files to its share folder.
func runInstallSh(rel, home string, env ...string) (string, error) {
	cmd := exec.Command("sh", scriptPath("install.sh"))
	cmd.Env = append(os.Environ(), "LEEWAY_RELEASE_BASE=file://"+rel, "LEEWAY_INSTALL_DIR="+filepath.Join(home, "bin dir"),
		"XDG_DATA_HOME="+filepath.Join(home, "share"), "HOME="+home, "CLAUDE_CONFIG_DIR=", "CODEX_HOME=", "LEEWAY_NO_SKILLS=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallShFromLocalRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for macOS and Linux")
	}
	rel, home := releaseWith(t, "#!/bin/sh\necho fake agent-leeway\n"), t.TempDir()
	if out, err := runInstallSh(rel, home, "LEEWAY_NO_SKILLS=1"); err != nil {
		t.Fatalf("install failed: %v %s", err, out)
	}
	if run, _ := exec.Command(filepath.Join(home, "bin dir", "agent-leeway")).Output(); !strings.Contains(string(run), "fake agent-leeway") {
		t.Error("installed file does not run")
	}
	for _, n := range []string{"LICENSE", "NOTICE.md", "THIRD_PARTY_LICENSES.txt"} {
		if b, err := os.ReadFile(filepath.Join(home, "share", "agent-leeway", n)); err != nil || string(b) != "text of "+n+"\n" {
			t.Errorf("license file %s not installed: %v", n, err)
		}
	}
	archives, _ := filepath.Glob(filepath.Join(rel, "*.tar.gz"))
	writeChecksums(t, rel, strings.Repeat("0", 64)+"  "+filepath.Base(archives[0])+"\n")
	home = t.TempDir()
	out, err := runInstallSh(rel, home, "LEEWAY_NO_SKILLS=1")
	if _, statErr := os.Stat(filepath.Join(home, "bin dir", "agent-leeway")); err == nil || statErr == nil || !strings.Contains(out, "checksum mismatch") {
		t.Errorf("a bad checksum must fail and install nothing: %v %s", err, out)
	}
}

// The installer finishes by adding the skill (install-skills --auto): written for the agents found, skipped
// with LEEWAY_NO_SKILLS, one line and a working install when no agent is found, safe to run again, and a failing
// skill step never fails the install.
func TestInstallShAddsSkills(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for macOS and Linux")
	}
	good := releaseWith(t, build(t, "../../cmd/agent-leeway"))
	newHome := func(agents ...string) string {
		h := filepath.Join(t.TempDir(), "home")
		for _, a := range agents {
			_ = os.MkdirAll(filepath.Join(h, a), 0o755)
		}
		return h
	}
	claude := func(h string) string { return filepath.Join(h, ".claude", "skills", "agent-leeway", "SKILL.md") }
	codex := func(h string) string { return filepath.Join(h, ".agents", "skills", "agent-leeway", "SKILL.md") }

	t.Run("both agents, then a re-run", func(t *testing.T) {
		h := newHome(".claude", ".codex")
		own := codex(h)
		writeSkill(t, filepath.Dir(own), "my own skill")
		out, err := runInstallSh(good, h)
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		for _, want := range []string{"Claude Code: added the skill: " + claude(h) + " (undo: agent-leeway uninstall-skills --claude)",
			"Codex: " + own + " was not written by agent-leeway, or was changed after install; backed up to ", "Codex: added the skill: " + own,
			`Next: ask Claude Code, Codex or the Antigravity CLI for a "leeway report". In a terminal instead: `} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
		if !strings.Contains(readSkill(t, filepath.Dir(claude(h))), "--tool claude") {
			t.Error("Claude Code skill not written")
		}
		if baks, _ := filepath.Glob(own + ".bak-*"); len(baks) != 1 {
			t.Errorf("the user's own skill must be backed up once: %v", baks)
		}
		out, err = runInstallSh(good, h)
		if err != nil || strings.Count(out, "the skill is already up to date") != 2 {
			t.Errorf("re-run: %v\n%s", err, out)
		}
		if baks, _ := filepath.Glob(own + ".bak-*"); len(baks) != 1 {
			t.Errorf("a re-run must not make another backup: %v", baks)
		}
	})
	t.Run("opt-out", func(t *testing.T) {
		h := newHome(".claude", ".codex")
		out, err := runInstallSh(good, h, "LEEWAY_NO_SKILLS=1")
		if err != nil || !strings.Contains(out, "Skills: not added (LEEWAY_NO_SKILLS is set).") || !strings.Contains(out, "install-skills` once") {
			t.Errorf("%v\n%s", err, out)
		}
		if _, err := os.Stat(claude(h)); err == nil {
			t.Error("opt-out wrote a skill")
		}
	})
	t.Run("no agent", func(t *testing.T) {
		h := newHome()
		out, err := runInstallSh(good, h)
		if err != nil || !strings.Contains(out, "Skills: not added. No Claude Code, Codex or Antigravity CLI found on this computer") || strings.Contains(out, "see the message above") {
			t.Errorf("%v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(h, "bin dir", "agent-leeway")); err != nil {
			t.Error("program not installed")
		}
	})
	t.Run("older release without --auto", func(t *testing.T) {
		old := releaseWith(t, build(t, "./testdata/v010stub")) // v0.1.0: install-skills without --auto
		h := newHome(".claude", ".codex")
		out, err := runInstallSh(old, h)
		if err != nil || strings.Contains(out, "flag provided but not defined") || strings.Contains(out, "see the message above") ||
			!strings.Contains(out, "claude: write "+claude(h)) || !strings.Contains(out, `Next: ask Claude Code, Codex or the Antigravity CLI for a "leeway report"`) {
			t.Errorf("%v\n%s", err, out)
		}
		if _, err := os.Stat(codex(h)); err != nil {
			t.Error("Codex skill not written by the older release")
		}
		out, err = runInstallSh(old, newHome())
		if err != nil || !strings.Contains(out, "Skills: not added. No Claude Code or Codex found on this computer") ||
			strings.Contains(out, "see the message above") || strings.Contains(out, "Neither Claude Code") {
			t.Errorf("no agent, older release: %v\n%s", err, out)
		}
	})
	t.Run("skill step fails", func(t *testing.T) {
		h := newHome(".claude")
		bad := releaseWith(t, "#!/bin/sh\necho boom >&2\nexit 1\n")
		out, err := runInstallSh(bad, h)
		if err != nil || !strings.Contains(out, "Skills: not added (see the message above). The program is installed") {
			t.Errorf("a failing skill step must not fail the install: %v\n%s", err, out)
		}
	})
}

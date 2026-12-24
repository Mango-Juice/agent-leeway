package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// "agy": false wins over a folder named in settings.json or in LEEWAY_AGY_DIR; the command line may ask again.
func TestAgyOffWinsOverANamedFolder(t *testing.T) {
	fixtureEnv(t)
	named := agyBrain(t, 2)
	for _, from := range []string{"settings", "environment"} {
		if from == "settings" {
			t.Setenv("LEEWAY_AGY_DIR", "")
			writeSettings(t, `{"agy": false, "agy_dir": "`+filepath.ToSlash(named)+`"}`)
		} else {
			writeSettings(t, `{"agy": false}`)
			t.Setenv("LEEWAY_AGY_DIR", named)
		}
		for _, cmd := range [][]string{{"leak"}, {"report", "--out", t.TempDir()}, {"drift", "--dry-run"}} {
			if _, errs, rc := run(t, cmd...); rc != 0 || strings.Contains(errs, "Read Antigravity") {
				t.Errorf("%s, %v: rc %d %s", from, cmd, rc, errs)
			}
		}
		if out, _, _ := run(t, "privacy"); strings.Contains(out, named) || strings.Contains(out, filepath.ToSlash(named)) {
			t.Errorf("%s: privacy names the folder as read:\n%s", from, out)
		}
		for _, ask := range [][]string{{"--tool", "agy"}, {"--agy-dir", named}} {
			if _, errs, _ := run(t, append([]string{"leak"}, ask...)...); !strings.Contains(errs, "Read Antigravity CLI logs: ") || !strings.Contains(filepath.ToSlash(errs), filepath.ToSlash(named)) {
				t.Errorf("%s, %v: %s", from, ask, errs)
			}
		}
	}
}

// A transcript in one of Orca's homes that is a symbolic link, or lies behind one, is not read: Leeway found the
// folder by itself, and the link may lead to any file.
func TestAgyOrcaLinkedTranscriptNotRead(t *testing.T) {
	fixtureEnv(t)
	recent := config.Now().Add(-24 * time.Hour)
	orcaConv(t, orcaHome1, "7a9e0000-0000-4000-8000-0000000000b1", recent)
	target := orcaConv(t, orcaHome2, "7a9e0000-0000-4000-8000-0000000000b2", recent)
	outside := filepath.Join(t.TempDir(), "conv")
	if err := os.Rename(filepath.Dir(filepath.Dir(filepath.Dir(target))), outside); err != nil {
		t.Fatal(err)
	}
	link := func(to, at string) {
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Skip("no symbolic links here: ", err)
		}
	}
	link(outside, filepath.Join(orcaBrain(orcaHome2), "7a9e0000-0000-4000-8000-0000000000b2"))
	link(filepath.Join(outside, ".system_generated", "logs", "transcript_full.jsonl"),
		filepath.Join(orcaBrain(orcaHome2), "7a9e0000-0000-4000-8000-0000000000b3", ".system_generated", "logs", "transcript_full.jsonl"))
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files, 1 touched") || !strings.Contains(errs, "2 subfolders could not be read") {
		t.Errorf("rc %d %s", rc, errs)
	}
	// the whole folder of an Orca home behind a link
	brain := orcaBrain(orcaHome1)
	if err := os.Rename(brain, filepath.Join(outside, "brain")); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(outside, "brain"), brain)
	if _, errs, _ := run(t, "leak"); !strings.Contains(errs, config.AgyOrcaPattern()+" (0 session files") {
		t.Errorf("a linked folder: %s", errs)
	}
	// a link that sorts before the real home it leads to does not hide that one
	real := orcaBrain("ffffffffffffffffffffffffffffffff")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(outside, "brain"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(brain); err != nil {
		t.Fatal(err)
	}
	link(real, brain)
	if _, errs, _ := run(t, "leak"); !strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files") {
		t.Errorf("a link beside the real folder: %s", errs)
	}
}

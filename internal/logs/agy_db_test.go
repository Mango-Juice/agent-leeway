package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// The database is looked for beside the brain folder the transcript is in, also for a relative --agy-dir and below
// another folder named brain.
func TestAgyDBBesideItsBrainFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "brain", "agy")
	const conv = "7a9e0000-0000-4000-8000-0000000000c1"
	agyConv(t, filepath.Join(root, "brain"), conv, 1)
	for dir, text := range map[string]string{root: "right", filepath.Dir(filepath.Dir(root)): "wrong"} {
		if err := os.MkdirAll(filepath.Join(dir, "conversations"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "conversations", conv+".db"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ from, dir string }{{root, filepath.Join(root, "brain")}, {root, "brain"}, {filepath.Join(root, "brain"), "."}} {
		t.Chdir(c.from)
		srcs := Discover(Discovery{AgyDirs: []string{c.dir}})
		if len(srcs) != 1 {
			t.Fatalf("%s: %v", c.dir, srcs)
		}
		if got := string(agyDB(srcs[0].Path, conv, 0)); got != "right" {
			t.Errorf("--agy-dir %s: %q", c.dir, got)
		}
	}
}

// In a home of the Orca app a database that is a symbolic link is not read, as a transcript there is not.
func TestAgyOrcaLinkedDBNotRead(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(v, home)
	}
	const conv = "7a9e0000-0000-4000-8000-0000000000c1"
	brain := strings.Replace(config.AgyOrcaPattern(), "*", "0123456789abcdef0123456789abcde1", 1)
	p := agyConv(t, brain, conv, 1)
	db := filepath.Join(filepath.Dir(brain), "conversations", conv+".db")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, []byte("own"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := string(agyDB(p, conv, 0)); got != "own" {
		t.Fatalf("a file: %q", got)
	}
	if err := os.Rename(db, filepath.Join(home, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "x"), db); err != nil {
		t.Skip("no symbolic links here: ", err)
	}
	if got := agyDB(p, conv, 0); got != nil {
		t.Errorf("a link: %q", got)
	}
}

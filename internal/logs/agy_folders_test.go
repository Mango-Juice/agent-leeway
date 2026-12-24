package logs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// agyConv writes a transcript of n lines for a conversation of a brain folder and returns its path.
func agyConv(t *testing.T, brain, conv string, n int) string {
	t.Helper()
	d := filepath.Join(brain, conv, ".system_generated", "logs")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(d, "transcript_full.jsonl")
	if err := os.WriteFile(p, []byte(strings.Repeat("{}\n", n)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func agyPaths(srcs []Source) []string {
	var out []string
	for _, s := range srcs {
		if s.Tool == "agy" {
			out = append(out, s.Path)
		}
	}
	return out
}

// Several brain folders: every conversation is read once. One saved in two folders is read from its larger
// transcript, whichever folder comes first, and from the first folder when both are the same.
func TestAgyFoldersOneCopyOfAConversation(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a", "brain"), filepath.Join(root, "b", "brain")
	onlyA, onlyB := agyConv(t, a, "c1", 1), agyConv(t, b, "c2", 1)
	short, long := agyConv(t, a, "c3", 2), agyConv(t, b, "c3", 5)
	same1, same2 := agyConv(t, a, "c4", 3), agyConv(t, b, "c4", 3)
	for _, c := range []struct {
		dirs   []string
		want   []string
		counts []int
	}{
		{[]string{a}, []string{onlyA, short, same1}, []int{3}},
		{[]string{a, b}, []string{onlyA, same1, onlyB, long}, []int{2, 2}},
		{[]string{b, a}, []string{onlyB, long, same2, onlyA}, []int{3, 1}},
	} {
		srcs, folders := DiscoverReport(Discovery{AgyDirs: c.dirs})
		if got := agyPaths(srcs); !slices.Equal(got, c.want) {
			t.Errorf("%v:\n got %v\nwant %v", c.dirs, got, c.want)
		}
		folders = folders[1:] // the Claude Code folder
		for i, n := range c.counts {
			if folders[i].Dir != c.dirs[i] || folders[i].Files != n {
				t.Errorf("%v: folder %d: %+v", c.dirs, i, folders[i])
			}
		}
	}
}

// A folder reached under two names (a symbolic link to it, or to its home) is read once, under the first one.
func TestAgyFoldersSymlinkedHome(t *testing.T) {
	root := t.TempDir()
	home, link := filepath.Join(root, "home"), filepath.Join(root, "link")
	p := agyConv(t, filepath.Join(home, "brain"), "c1", 1)
	if err := os.Symlink(home, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	srcs, folders := DiscoverReport(Discovery{AgyDirs: []string{filepath.Join(home, "brain"), filepath.Join(link, "brain")}})
	if got := agyPaths(srcs); !slices.Equal(got, []string{p}) || len(folders) != 2 {
		t.Errorf("read %v, folders %+v", got, folders)
	}
}

// A folder that is missing or cannot be read says so and leaves the others as they are.
func TestAgyFoldersMissingOne(t *testing.T) {
	root := t.TempDir()
	brain := filepath.Join(root, "a", "brain")
	p := agyConv(t, brain, "c1", 1)
	srcs, folders := DiscoverReport(Discovery{AgyDirs: []string{filepath.Join(root, "none"), brain}})
	if got := agyPaths(srcs); !slices.Equal(got, []string{p}) || len(folders) != 3 || !os.IsNotExist(folders[1].Err) || folders[2].Err != nil {
		t.Errorf("read %v, folders %+v", got, folders)
	}
}

// Folder.Add keeps the oldest and newest times of both; a folder without files has none to give.
func TestFolderAdd(t *testing.T) {
	var f Folder
	for _, g := range []Folder{{}, {Files: 2, InWindow: 1, Oldest: 50, Newest: 90}, {}, {Files: 1, Unreadable: 1, Oldest: 20, Newest: 60}} {
		f.Add(g)
	}
	if f != (Folder{Files: 3, InWindow: 1, Unreadable: 1, Oldest: 20, Newest: 90}) {
		t.Errorf("%+v", f)
	}
}

// A conversation saved in two folders is in the window when its newest copy is, although the larger one is read; and a
// larger copy that cannot be opened is not chosen over one that can.
func TestAgyFoldersCopyNotLost(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a", "brain"), filepath.Join(root, "b", "brain")
	large, small := agyConv(t, a, "c1", 9), agyConv(t, b, "c1", 2)
	since := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	for p, at := range map[string]time.Time{large: since.AddDate(0, 0, -60), small: since.AddDate(0, 0, 5)} {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	d := Discovery{AgyDirs: []string{a, b}, SinceEpoch: float64(since.Unix())}
	srcs, folders := DiscoverReport(d)
	if got := agyPaths(srcs); !slices.Equal(got, []string{large}) || folders[1].InWindow != 1 {
		t.Errorf("the larger copy is older than the window: %v %+v", got, folders)
	}
	if err := os.Chmod(large, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(large); err == nil {
		f.Close()
		t.Skip("this user reads files without permission (Windows, root)")
	}
	srcs, _ = DiscoverReport(d)
	if got := agyPaths(srcs); !slices.Equal(got, []string{small}) {
		t.Errorf("the larger copy cannot be opened: %v", got)
	}
}

// agy's own files name no project, in one of Orca's agy homes as in the standard folder.
func TestAgyCwdLeavesOrcaHomesOut(t *testing.T) {
	edit := func(p string) Call { return Call{Kind: "edit", Path: Some(p)} }
	own := edit("/Users/u/Library/Application Support/orca/agy-sessions/0123456789abcdef0123456789abcdef/brain/c1/plan.md")
	if got := agyCwd([]Call{own}); got.OK {
		t.Errorf("only agy's own file: %q", got.S)
	}
	if got := agyCwd([]Call{own, edit("/Users/u/w/proj/a.go")}); got.S != "/Users/u/w/proj" {
		t.Errorf("with a project file: %q", got.S)
	}
	if got := agyCwd([]Call{edit("/Users/u/w/orca/agy-sessions/src/a.go")}); got.S != "/Users/u/w/orca/agy-sessions/src" {
		t.Errorf("a project folder that is no agy home: %q", got.S)
	}
}

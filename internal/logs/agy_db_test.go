package logs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

const agyChat = "7a9e0000-0000-4000-8000-0000000000c1"

// agyHome makes an agy folder with one conversation of one request; it returns the transcript and the database's path.
func agyHome(t *testing.T, root string) (transcript, db string) {
	t.Helper()
	transcript = agyConv(t, filepath.Join(root, "brain"), agyChat, 1)
	writeFile(t, transcript, []byte(agyAsks("hi")+"\n"))
	return transcript, filepath.Join(root, "conversations", agyChat+".db")
}

// fileURI is a folder's URI as agy writes it (file:///C:/… on Windows).
func fileURI(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// The database is looked for beside the brain folder the transcript is in, also for a relative --agy-dir and below
// another folder named brain.
func TestAgyDBBesideItsBrainFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "brain", "agy")
	_, db := agyHome(t, root)
	writeFile(t, db, []byte("right"))
	writeFile(t, filepath.Join(root, "..", "..", "conversations", agyChat+".db"), []byte("wrong"))
	for _, c := range []struct{ from, dir string }{{root, filepath.Join(root, "brain")}, {root, "brain"}, {filepath.Join(root, "brain"), "."}} {
		t.Chdir(c.from)
		srcs := Discover(Discovery{AgyDirs: []string{c.dir}})
		if len(srcs) != 1 {
			t.Fatalf("%s: %v", c.dir, srcs)
		}
		if got := string(agyDB(srcs[0].Path, agyChat, 0)); got != "right" {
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
	p, db := agyHome(t, filepath.Dir(strings.Replace(config.AgyOrcaPattern(), "*", "0123456789abcdef0123456789abcde1", 1)))
	writeFile(t, db, []byte("own"))
	if got := string(agyDB(p, agyChat, 0)); got != "own" {
		t.Fatalf("a file: %q", got)
	}
	if err := os.Rename(db, filepath.Join(home, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "x"), db); err != nil {
		t.Skip("no symbolic links here: ", err)
	}
	if got := agyDB(p, agyChat, 0); got != nil {
		t.Errorf("a link: %q", got)
	}
}

// A transcript with nothing to tell the workspace by takes the one agy stored in the conversation's database, as
// Workspace (the project's name only; Cwd stays unset, so no instruction file is looked up from it): a file URI found
// both as the first field of the metadata's first workspace entry and as field 7, decoded, naming a folder that is
// there and is not home. Anything else leaves it unknown, as does a database over the size limit; a transcript that
// tells the folder reads no workspace.
func TestAgyWorkspaceFromDB(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ws, gone := filepath.Join(base, "w", "예시", "trail-planner"), filepath.Join(base, "w", "gone")
	writeFile(t, filepath.Join(ws, "notes.md"), []byte("x"))
	writeFile(t, filepath.Join(home, "x"), nil)
	uri := fileURI(ws) + "/"
	if !strings.Contains(uri, "%EC%98%88%EC%8B%9C") {
		t.Fatalf("fixture: %s", uri)
	}
	p, db := agyHome(t, base)
	str := func(tag byte, s string) string {
		return string(binary.AppendUvarint([]byte{tag}, uint64(len(s)))) + s
	}
	meta := func(ws, seven string) string {
		entry := str(0x0a, ws) + str(0x12, ws)
		return "SQLite format 3\x00…" + str(0x0a, entry) + str(0x1a, "7a9e0000-0000-4000-8000-0000000000bb") + str(0x3a, seven) + "…"
	}
	both := func(u string) string { return meta(u, u) }
	for _, c := range []struct {
		name, db, wal, want string
		big                 bool
	}{
		{"no database", "", "", "", false},
		{"both fields", both(uri), "", ws, false},
		{"field 7 differs", meta(uri, fileURI(home)), "", "", false},
		{"only field 7", "SQLite format 3\x00" + str(0x3a, uri), "", "", false},
		{"another in the wal", both(uri), both(fileURI(gone)), "", false},
		{"same in the wal", both(uri), both(uri), ws, false},
		{"a file", both(fileURI(filepath.Join(ws, "notes.md"))), "", "", false},
		{"a folder no longer there", both(fileURI(gone)), "", "", false},
		{"a query", both(uri + "?x=1"), "", "", false},
		{"a fragment", both(fileURI(ws) + "#1"), "", "", false},
		{"an escaped slash", both(fileURI(filepath.Join(base, "w")) + "/a%2Fb"), "", "", false},
		{"home", both(fileURI(home)), "", "", false},
		{"over the size limit", both(uri), "", "", true},
	} {
		_ = os.Remove(db)
		_ = os.Remove(db + "-wal")
		if c.db != "" {
			writeFile(t, db, []byte(c.db))
		}
		if c.wal != "" {
			writeFile(t, db+"-wal", []byte(c.wal))
		}
		if c.big {
			_ = os.Truncate(db, agyWorkspaceMaxDB+1) // sparse: the record stays at the start
		}
		th := parse(t, ParseAgy, p).Thread
		if got := th.Workspace; (c.want != "" && filepath.Clean(got.S) != c.want) || got.OK != (c.want != "") || th.Cwd.OK {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
	fx, err := os.ReadFile(agyFixture("7a9e0000-0000-4000-8000-00000000a001"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p, fx)
	writeFile(t, db, []byte(both(uri)))
	if th := parse(t, ParseAgy, p).Thread; th.Workspace.OK || !th.Cwd.OK {
		t.Errorf("transcript with a folder: %+v %+v", th.Cwd, th.Workspace)
	}
}

// The workspace URI's path: decoded, a Windows drive kept, and nothing for another scheme, a query, a fragment, an
// opaque URI or an escaped slash.
func TestAgyURIPath(t *testing.T) {
	for in, want := range map[string]string{
		"file:///w/%EC%98%88%EC%8B%9C/p/": "/w/예시/p",
		"file:///C:/Users/me/proj":        "C:/Users/me/proj",
		"file:///":                        "/",
		"file:///w/p?x":                   "",
		"file:///w/p?":                    "",
		"file:///w/p#":                    "",
		"file:///w/a%2Fb":                 "",
		"file:w/p":                        "",
		"http://x/w/p":                    "",
	} {
		if got := agyURIPath(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// The judge folder as agy may write it on any system, compared as paths whatever the machine running the test:
// percent escapes, "c%3A", the drive letter's case, "file://C:/" and, on Windows, any case. A sibling folder whose
// name only starts the same, another folder, and a different case outside Windows are not the judge folder.
func TestAgyNamesFolder(t *testing.T) {
	win := []string{`C:\Users\RUNNER~1\AppData\Local\Temp\x\judge-agy`}
	sp := []string{`C:\Users\Jo Kim\AppData\Local\agent-leeway\judge-agy`}
	ko := []string{"/home/예시/.cache/agent-leeway/judge-agy"}
	nix := []string{"/tmp/x/judge-agy"}
	for _, c := range []struct {
		db   string
		dirs []string
		fold bool
		want bool
	}{
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, true},
		{"file:///c%3A/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy/", win, true, true},
		{"file:///c:/users/runner~1/appdata/local/temp/x/JUDGE-AGY", win, true, true},
		{"file://C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, true},
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy/run1", win, true, true},
		{"file:///c%3A/Users/Jo%20Kim/AppData/Local/agent-leeway/judge-agy", sp, true, true},
		{"file:///home/%EC%98%88%EC%8B%9C/.cache/agent-leeway/judge-agy", ko, false, true},
		{"x file:///tmp/x/judge-agy y", nix, false, true},
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy2", win, true, false},
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x", win, true, false},
		{"file:///D:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, false},
		{"file:///tmp/x/judge-agy2", nix, false, false},
		{"file:///TMP/X/JUDGE-AGY", nix, false, false},
		{"file:///tmp/y/judge-agy", nix, false, false},
		{"no uri here", nix, false, false},
	} {
		if got := agyNamesFolder([]byte(c.db), c.dirs, c.fold); got != c.want {
			t.Errorf("%s in %v (fold %v): %v, want %v", c.db, c.dirs, c.fold, got, c.want)
		}
	}
}

// The judge folder in a conversation database laid out as agy 1.5.19 writes it (the workspace URI followed by a
// protobuf tag byte such as 0x0a or 0x1a, by "/.agents/…", or once by the printable tag 'R'): the folder itself and a
// path inside it count; a sibling, a longer name, a ".." path and a URI followed only by a printable byte do not; a
// folder whose name needs escaping (a space, Korean) is found from its escaped URI alone.
func TestAgyJudgeFolderDB(t *testing.T) {
	p, db := agyHome(t, t.TempDir())
	base := t.TempDir()
	plain, spaced, quoted := filepath.Join(base, "judge-agy"), filepath.Join(base, "agent leeway 예시", "judge-agy"), filepath.Join(base, "o'brien 예시", "judge-agy")
	u, us := fileURI(plain), fileURI(spaced)
	uq := strings.ReplaceAll(fileURI(quoted), "%27", "'") // a single quote left as it is, the rest escaped
	if !strings.Contains(us, "%20") {
		t.Fatalf("the spaced folder's URI is not escaped: %s", us)
	}
	for _, c := range []struct {
		name, db, dir string
		want          bool
	}{
		{"no workspace yet", "SQLite format 3\x00 nothing yet", plain, false},
		{"no judge folder given", u, "", false},
		{"own URI, then a tag byte", "\x0a" + u + "\x1a\x02", plain, true},
		{"own URI at the end", "x" + u, plain, true},
		{"a file inside", "\x12" + u + "/.agents/hooks.json\x02", plain, true},
		{"printable tag only", "\x12" + u + "R\x00", plain, false},
		{"printable tag, then the URI again", "\x12" + u + "R\x00\x0a" + u + "\x0a", plain, true},
		{"sibling", "\x0a" + u + "2/x\x0a", plain, false},
		{"longer name", "\x0a" + u + "-old\x0a", plain, false},
		{"dot dot", "\x0a" + u + "/../other\x0a", plain, false},
		{"escaped folder", "\x0a" + us + "\x1a", spaced, true},
		{"escaped file inside", "\x0a" + us + "/.agents/hooks.json\x02", spaced, true},
		{"escaped dot dot", "\x0a" + us + "/%2E%2E/other\x0a", spaced, false},
		{"escaped dot dot after a plain folder", "\x0a" + u + "/%2E%2E/other\x0a", plain, false},
		{"escaped dot dot after a plain folder, lower case", "\x0a" + u + "/%2e%2e/other\x0a", plain, false},
		{"own URI in JSON", `{"uri":"` + u + `","x":1}`, plain, true},
		{"a dot dot far down a long path", "\x0a" + u + "/" + strings.Repeat("a", 6000) + "/../other\x0a", plain, false},
		{"a long path inside", "\x0a" + u + "/" + strings.Repeat("a", 6000) + "/x\x0a", plain, true},
		{"a single quote kept in the path", "\x0a" + uq + "\x1a", quoted, true},
		{"escaped sibling", "\x0a" + us + "2\x0a", spaced, false},
	} {
		writeFile(t, db, []byte(c.db))
		f, err := ParseAgyWith(p, c.dir)
		if err != nil || f.JudgeFolder != c.want {
			t.Errorf("%s: %v %v, want %v (%q)", c.name, err, f.JudgeFolder, c.want, c.db)
		}
	}
	// just after a run the workspace may be only in the write-ahead log; there is no size limit (agyWorkspaceMaxDB)
	writeFile(t, db, []byte("SQLite format 3\x00 nothing yet"))
	writeFile(t, db+"-wal", []byte("… "+u+" …"))
	_ = os.Truncate(db, agyWorkspaceMaxDB+1)
	if f, _ := ParseAgyWith(p, plain); !f.JudgeFolder {
		t.Error("only in the -wal of a large database: not caught")
	}
}

// Reading the file URIs of a large database takes time in proportion to its size, however its printable bytes run
// together: many URIs in one unbroken JSON array, "file://" repeated, a long printable run after one URI.
func TestAgyNamesFolderLarge(t *testing.T) {
	dirs := []string{"/tmp/x/judge-agy"}
	array := func(n int) []byte {
		var arr strings.Builder
		arr.WriteString("[")
		for i := range n {
			fmt.Fprintf(&arr, `"file:///w/proj/src/file%05d.go",`, i)
		}
		arr.WriteString("]")
		return []byte(arr.String())
	}
	for name, gen := range map[string]func(n int) []byte{ // n: the full size below (4), or a quarter of it (1)
		"a JSON array of 40,000 URIs":  func(n int) []byte { return array(40000 * n / 4) },
		`"file://" 600,000 times`:      func(n int) []byte { return bytes.Repeat([]byte("file://"), 600000*n/4) },
		"one URI, then 4 MB printable": func(n int) []byte { return append([]byte("file:///w/p"), bytes.Repeat([]byte("a"), (4<<20)*n/4)...) },
		`"file:///x/" repeated, 4 MB`:  func(n int) []byte { return bytes.Repeat([]byte("file:///x/"), 400000*n/4) },
	} {
		in := map[int][]byte{1: gen(1), 4: gen(4)}
		for _, b := range in {
			if agyNamesFolder(b, dirs, false) || agyURIAt(b, []byte("file:///tmp/x/judge-agy")) {
				t.Errorf("%s: names the judge folder", name)
			}
		}
		if perfTests() { // the reading time (LEEWAY_PERF_TESTS=1); the answers above are checked in every run
			linear(t, name, 1, func(n int) { agyNamesFolder(in[n], dirs, false); agyURIAt(in[n], []byte("file:///tmp/x/judge-agy")) })
		}
	}
	// the judge folder at the end of such a run is still found
	b := append(bytes.Repeat([]byte("file:///w/a,"), 200000), []byte("file:///tmp/x/judge-agy/.agents")...)
	if !agyNamesFolder(b, dirs, false) {
		t.Error("the judge folder after many URIs is not found")
	}
}

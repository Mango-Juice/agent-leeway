package logs

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// Source is one log file to read.
type Source struct {
	Tool string // "codex", "claude" or "agy"
	Path string
}

// Discovery settings. The reference reads <codex sessions>/**/*.jsonl(.zst) and <claude projects>/**/*.jsonl.
type Discovery struct {
	CodexDirs  []string // sessions first; later folders (archived_sessions) only add files not already seen
	ClaudeDir  string
	AgyDirs    []string // Antigravity CLI brain folders (none = not read); experimental
	SinceEpoch float64  // only files modified at or after this time (seconds); 0 = all
	// ReadSinceEpoch, when set and earlier, is where files are read from instead; InWindow still counts from SinceEpoch
	ReadSinceEpoch float64
	// AgySinceEpoch, when set and earlier, is where the Antigravity CLI files are read from instead (a report reads
	// them back to the oldest window a cost comparison may use); InWindow still counts from SinceEpoch
	AgySinceEpoch float64
}

// Folder says what was found in one log folder, so an empty result can be told apart from "nothing leaked".
type Folder struct {
	Tool           string
	Dir            string
	Err            error // the folder is missing or cannot be read
	Unreadable     int   // subfolders that could not be read
	Files          int   // session files found
	InWindow       int   // of those, modified in the window
	Newest, Oldest int64 // modification times (Unix ns) of the newest and oldest file; 0 when none
}

// Add counts another folder's files into f.
func (f *Folder) Add(g Folder) {
	f.Unreadable += g.Unreadable
	f.Files += g.Files
	f.InWindow += g.InWindow
	f.Newest = max(f.Newest, g.Newest)
	if f.Oldest == 0 || g.Oldest != 0 && g.Oldest < f.Oldest {
		f.Oldest = g.Oldest
	}
}

// Discover lists log files the way the reference does: recursive, hidden names skipped (as Python's glob
// does), sorted by path, Codex before Claude, a compressed rollout only when its plain twin is absent.
func Discover(d Discovery) []Source {
	s, _ := DiscoverReport(d)
	return s
}

// DiscoverReport is Discover plus what was found in each folder.
func DiscoverReport(d Discovery) ([]Source, []Folder) {
	var out []Source
	var codex []string
	var folders []Folder
	codexFolder := map[string]int{}
	seen := map[string]bool{} // file names already taken from an earlier Codex folder
	for i, dir := range d.CodexDirs {
		files, unread, err := walk(dir)
		folders = append(folders, Folder{Tool: "codex", Dir: dir, Err: err, Unreadable: unread})
		plain := map[string]bool{}
		for _, p := range files {
			if strings.HasSuffix(p, ".jsonl") {
				plain[fold(p)] = true
			}
		}
		var mine []string
		for _, p := range files {
			if strings.HasSuffix(p, ".jsonl.zst") && plain[fold(strings.TrimSuffix(p, ".zst"))] {
				continue // both forms exist: the plain one is read
			}
			mine = append(mine, p)
		}
		sort.Strings(mine)
		for _, p := range mine {
			name := fold(strings.TrimSuffix(filepath.Base(p), ".zst"))
			if i > 0 && seen[name] {
				continue
			}
			seen[name] = true
			codex = append(codex, p)
			codexFolder[p] = len(folders) - 1
		}
	}
	claude, unread, err := walk(d.ClaudeDir)
	folders = append(folders, Folder{Tool: "claude", Dir: d.ClaudeDir, Err: err, Unreadable: unread})
	ci := len(folders) - 1
	var cl []string
	for _, p := range claude {
		if strings.HasSuffix(p, ".jsonl") {
			cl = append(cl, p)
		}
	}
	sort.Strings(cl)
	// touched is a later change known from another copy of the file (0 = none)
	keep := func(p string, f *Folder, touched int64) bool {
		fi, err := os.Stat(p)
		if err != nil {
			return false
		}
		f.Files++
		mt := max(fi.ModTime().UnixNano(), touched)
		if f.Newest == 0 || mt > f.Newest {
			f.Newest = mt
		}
		if f.Oldest == 0 || mt < f.Oldest {
			f.Oldest = mt
		}
		since := d.SinceEpoch
		if d.ReadSinceEpoch != 0 && d.ReadSinceEpoch < since {
			since = d.ReadSinceEpoch
		}
		if f.Tool == "agy" && d.AgySinceEpoch != 0 && d.AgySinceEpoch < since {
			since = d.AgySinceEpoch
		}
		if d.SinceEpoch == 0 || float64(mt)/1e9 >= d.SinceEpoch {
			f.InWindow++
		}
		return since == 0 || float64(mt)/1e9 >= since
	}
	kept, whole := map[string]bool{}, map[string]bool{} // by path, and by the id of a thread that goes on in several files
	for _, p := range codex {
		if keep(p, &folders[codexFolder[p]], 0) {
			kept[p], whole[codexThreadID(p)] = true, !config.Legacy
		}
	}
	whole[""] = false         // names without an id say nothing of each other
	for _, p := range codex { // a thread is read whole: a part of it would be numbered, judged and dated as if it were all
		if kept[p] || whole[codexThreadID(p)] {
			out = append(out, Source{"codex", p})
		}
	}
	for _, p := range cl {
		if keep(p, &folders[ci], 0) {
			out = append(out, Source{"claude", p})
		}
	}
	for _, a := range agyFolders(d.AgyDirs) {
		folders = append(folders, a.Folder)
		for _, p := range a.files {
			if keep(p, &folders[len(folders)-1], a.touched[p]) {
				out = append(out, Source{"agy", p})
			}
		}
	}
	return out, folders
}

// agyFolder is one Antigravity CLI brain folder and the transcripts read from it.
type agyFolder struct {
	Folder
	files   []string
	touched map[string]int64 // of a conversation saved in several folders: when its newest copy last changed
}

// agyFolders lists the transcripts of several brain folders. A folder given twice (also through a symbolic link) is
// read once. A conversation saved in two folders is read from the one with the larger transcript, the more complete
// copy as a transcript only grows; between equal ones, from the folder named first. A copy that cannot be opened is
// read only when there is no other. The conversation counts as changed when its newest copy was.
func agyFolders(dirs []string) []agyFolder {
	var out []agyFolder
	seen := map[string]bool{}
	type choice struct {
		path          string
		size, touched int64
	}
	best := map[string]choice{}
	for _, dir := range dirs {
		// a linked home of the Orca app is not read (agyTranscripts), so it does not stand for the real one
		if real, err := filepath.EvalSymlinks(dir); err == nil && !(config.IsAgyOrcaDir(dir) && linked(dir, 2)) {
			if seen[fold(real)] {
				continue
			}
			seen[fold(real)] = true
		}
		files, unread, err := agyTranscripts(dir)
		out = append(out, agyFolder{Folder{Tool: "agy", Dir: dir, Err: err, Unreadable: unread}, files, map[string]int64{}})
		for _, p := range files {
			c := choice{path: p, size: -1}
			if f, err := os.Open(p); err == nil {
				if fi, err := f.Stat(); err == nil {
					c.size, c.touched = fi.Size(), fi.ModTime().UnixNano()
				}
				f.Close()
			}
			if b, ok := best[AgyConversation(p)]; ok {
				if c.size <= b.size {
					c.path, c.size = b.path, b.size
				}
				c.touched = max(c.touched, b.touched)
			}
			best[AgyConversation(p)] = c
		}
	}
	for i := range out {
		a := &out[i]
		a.files = slices.DeleteFunc(a.files, func(p string) bool { return best[AgyConversation(p)].path != p })
		for _, p := range a.files {
			a.touched[p] = best[AgyConversation(p)].touched
		}
	}
	return out
}

// agyTranscripts lists <brain>/<conversation>/.system_generated/logs/transcript_full.jsonl, sorted (the
// shortened transcript.jsonl beside it cuts long fields and is not read). In a folder of the Orca app, which Leeway
// found by itself, a transcript that is or lies behind a symbolic link is not read: it may lead to any file.
func agyTranscripts(dir string) ([]string, int, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, 0, err
	}
	if !fi.IsDir() {
		return nil, 0, &fs.PathError{Op: "read", Path: dir, Err: errNotDir}
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var out []string
	unreadable, found := 0, config.IsAgyOrcaDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") || AgyJudge.IDs[e.Name()] { // a judge run Leeway recorded: never read
			continue
		}
		p := join(join(join(join(dir, e.Name()), ".system_generated"), "logs"), "transcript_full.jsonl")
		st, err := os.Stat(p)
		switch {
		case found && linked(p, 6): // up to the chat's home
			unreadable++
		case err == nil && st.Mode().IsRegular():
			out = append(out, p)
		case err != nil && !os.IsNotExist(err):
			unreadable++
		}
	}
	sort.Strings(out)
	return out, unreadable, nil
}

// linked says whether one of the last n parts of a path is a symbolic link.
func linked(p string, n int) bool {
	for ; n > 0; n-- {
		if st, err := os.Lstat(p); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			return true
		}
		p = filepath.Dir(p)
	}
	return false
}

func fold(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// walk returns regular files under dir named *.jsonl or *.jsonl.zst, skipping names that start with ".",
// following symbolic links to folders (as glob does) without looping. Paths keep dir as given as their prefix.
func walk(dir string) ([]string, int, error) {
	if dir == "" {
		return nil, 0, os.ErrNotExist
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, 0, err
	}
	if !fi.IsDir() {
		return nil, 0, &fs.PathError{Op: "read", Path: dir, Err: errNotDir}
	}
	if _, err := os.ReadDir(dir); err != nil {
		return nil, 0, err
	}
	unreadable := 0
	var out []string
	visited := map[string]bool{}
	var rec func(abs string)
	rec = func(abs string) {
		real, err := filepath.EvalSymlinks(abs)
		if err != nil || visited[real] {
			return
		}
		visited[real] = true
		ents, err := os.ReadDir(abs)
		if err != nil {
			unreadable++
			return
		}
		for _, e := range ents {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			p := join(abs, name)
			typ := e.Type()
			if typ&fs.ModeSymlink != 0 {
				fi, err := os.Stat(p)
				if err != nil {
					continue
				}
				if fi.IsDir() {
					rec(p)
					continue
				}
				typ = fi.Mode().Type()
			}
			if e.IsDir() {
				rec(p)
			} else if typ.IsRegular() && (strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".jsonl.zst")) {
				out = append(out, p)
			}
		}
	}
	rec(dir)
	return out, unreadable, nil
}

var errNotDir = errorString("not a folder")

type errorString string

func (e errorString) Error() string { return string(e) }

// join is os.path.join(a, b) without cleaning a (the reference keeps the folder prefix as written).
func join(a, b string) string {
	if strings.HasSuffix(a, string(os.PathSeparator)) || (runtime.GOOS == "windows" && strings.HasSuffix(a, "/")) {
		return a + b
	}
	return a + string(os.PathSeparator) + b
}

package logs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// Source is one log file to read.
type Source struct {
	Tool string // "codex", "claude" or "agy"
	Path string
}

// Discovery says where the logs are and how far back to read: <codex sessions>/**/*.jsonl(.zst) and <claude projects>/**/*.jsonl.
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

// Discover lists the log files: recursive, hidden names skipped, sorted by path, Codex before Claude, a compressed
// rollout only when its plain twin is absent.
func Discover(d Discovery) []Source {
	s, _ := DiscoverReport(d)
	return s
}

// DiscoverReport is Discover plus what was found in each folder.
func DiscoverReport(d Discovery) ([]Source, []Folder) {
	claude, unreadable, err := walk(d.ClaudeDir)
	claude = slices.DeleteFunc(claude, func(p string) bool { return strings.HasSuffix(p, ".zst") })
	folders := append(codexFolders(d.CodexDirs),
		&logFolder{Folder: Folder{Tool: "claude", Dir: d.ClaudeDir, Err: err, Unreadable: unreadable}, files: claude})
	folders = append(folders, agyFolders(d.AgyDirs)...)

	kept, whole := map[string]bool{}, map[string]bool{} // by path, and by the id of a thread that goes on in several files
	for _, f := range folders {
		since := d.readSince(f.Tool)
		for _, p := range f.files {
			changed, ok := f.changed(p)
			if !ok {
				continue
			}
			f.count(changed, seconds(changed) >= d.SinceEpoch)
			kept[p] = seconds(changed) >= since
			if kept[p] && f.Tool == "codex" {
				whole[CodexThreadID(p)] = true
			}
		}
	}
	whole[""] = false // names without an id say nothing of each other
	var out []Source
	report := make([]Folder, len(folders))
	for i, f := range folders {
		report[i] = f.Folder
		for _, p := range f.files {
			// a thread is read whole: a part of it would be numbered, judged and dated as if it were all
			if kept[p] || f.Tool == "codex" && whole[CodexThreadID(p)] {
				out = append(out, Source{f.Tool, p})
			}
		}
	}
	return out, report
}

// readSince is the time a tool's files are read from: the earliest of those set.
func (d Discovery) readSince(tool string) float64 {
	since := d.SinceEpoch
	if d.ReadSinceEpoch != 0 {
		since = min(since, d.ReadSinceEpoch)
	}
	if tool == "agy" && d.AgySinceEpoch != 0 {
		since = min(since, d.AgySinceEpoch)
	}
	return since
}

func seconds(ns int64) float64 { return float64(ns) / 1e9 }

// logFolder is one folder and the session files read from it.
type logFolder struct {
	Folder
	files   []string
	touched map[string]int64 // by path: a later change known from another copy of the conversation (agyFolders)
}

// changed is when a file was last modified (Unix ns), false when it is gone.
func (f *logFolder) changed(p string) (int64, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, false
	}
	return max(fi.ModTime().UnixNano(), f.touched[p]), true
}

func (f *Folder) count(changed int64, inWindow bool) {
	one := Folder{Files: 1, Newest: changed, Oldest: changed}
	if inWindow {
		one.InWindow = 1
	}
	f.Add(one)
}

// codexFolders lists the rollouts of several folders: a compressed one only when its plain twin is absent, and one
// file name only from the first folder that has it.
func codexFolders(dirs []string) []*logFolder {
	var out []*logFolder
	seen := map[string]bool{}
	for i, dir := range dirs {
		files, unreadable, err := walk(dir)
		plain := map[string]bool{}
		for _, p := range files {
			plain[fold(p)] = true
		}
		files = slices.DeleteFunc(files, func(p string) bool {
			name := fold(strings.TrimSuffix(filepath.Base(p), ".zst"))
			if strings.HasSuffix(p, ".zst") && plain[fold(strings.TrimSuffix(p, ".zst"))] || i > 0 && seen[name] {
				return true
			}
			seen[name] = true
			return false
		})
		out = append(out, &logFolder{Folder: Folder{Tool: "codex", Dir: dir, Err: err, Unreadable: unreadable}, files: files})
	}
	return out
}

// agyFolders lists the transcripts of several brain folders. A folder given twice (also through a symbolic link) is
// read once. A conversation saved in two folders is read from the one with the larger transcript, the more complete
// copy as a transcript only grows; between equal ones, from the folder named first. A copy that cannot be opened is
// read only when there is no other. The conversation counts as changed when its newest copy was.
func agyFolders(dirs []string) []*logFolder {
	var out []*logFolder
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
		out = append(out, &logFolder{Folder{Tool: "agy", Dir: dir, Err: err, Unreadable: unread}, files, map[string]int64{}})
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
	for _, a := range out {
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
	ents, err := listDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var out []string
	unreadable, found := 0, config.IsAgyOrcaDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") || AgyJudge.IDs[e.Name()] { // a judge run Leeway recorded: never read
			continue
		}
		p := join(dir, filepath.Join(e.Name(), ".system_generated", "logs", "transcript_full.jsonl"))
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
	slices.Sort(out)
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

// listDir is os.ReadDir that says when dir is no folder.
func listDir(dir string) ([]os.DirEntry, error) {
	if fi, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, &fs.PathError{Op: "read", Path: dir, Err: errors.New("not a folder")}
	}
	return os.ReadDir(dir)
}

// walk returns, sorted, regular files under dir named *.jsonl or *.jsonl.zst, skipping names that start with ".",
// following symbolic links to folders (as glob does) without looping. Paths keep dir as given as their prefix.
func walk(dir string) ([]string, int, error) {
	if dir == "" {
		return nil, 0, os.ErrNotExist
	}
	if _, err := listDir(dir); err != nil {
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
				typ = fi.Mode().Type()
			}
			if typ.IsDir() {
				rec(p)
			} else if typ.IsRegular() && (strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".jsonl.zst")) {
				out = append(out, p)
			}
		}
	}
	rec(dir)
	slices.Sort(out)
	return out, unreadable, nil
}

// join is filepath.Join without cleaning a: the cache and the thread ids go by the path, so the folder stays as
// it was written.
func join(a, b string) string {
	if strings.HasSuffix(a, string(os.PathSeparator)) || (runtime.GOOS == "windows" && strings.HasSuffix(a, "/")) {
		return a + b
	}
	return a + string(os.PathSeparator) + b
}

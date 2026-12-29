package logs

import (
	"bytes"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// AgyJudge identifies Leeway's own judge runs among Antigravity CLI conversations: agy saves every run and has no
// switch to turn that off. Three independent signs, any one enough to leave a conversation out of every report:
//   - IDs: the conversation ids Leeway recorded from its judge runs (set by the caller before reading);
//   - the judge message's first line (AgyJudgeMarker) at the start of the conversation's first request;
//   - Dir: Leeway's judge folder, the run's workspace, whose file URI agy stores in the conversation's database
//     (<agy folder>/conversations/<id>.db, next to brain/).
var AgyJudge struct {
	Dir string
	IDs map[string]bool
}

// AgyJudgeMarker starts every judge message Leeway sends (the judge task's first sentence).
const AgyJudgeMarker = "You diagnose an AI coding/writing agent session."

func agyIsJudgeRequest(content string) bool {
	req := content
	if m := agyRequestRE.FindStringSubmatch(content); m != nil {
		req = m[1]
	}
	return strings.HasPrefix(strings.TrimSpace(req), AgyJudgeMarker)
}

// DropAgyJudge leaves out Leeway's own judge runs (any sign of AgyJudge).
func DropAgyJudge(files []*File) []*File {
	var out []*File
	for _, f := range files {
		if f.Thread.Tool != "agy" || !f.JudgeMarker && !f.JudgeFolder && !AgyJudge.IDs[f.Thread.ThreadID] {
			out = append(out, f)
		}
	}
	return out
}

// agyJudgeFolder says the conversation's database names Leeway's judge folder (or a path inside it) in a file URI.
// The database's write-ahead log (-wal) is read too: just after a run the workspace may be only there. The quick path
// takes the folder's own URI when what follows it is "/", a byte outside a path (agy 1.5.19 writes the workspace
// URI several times, followed by a protobuf tag such as 0x0a or 0x1a, by "/.agents/…", and once by the printable
// tag 'R', which this path then leaves to the next occurrences), or the end; everything else (a sibling
// "…/judge-agy2", an escaped URI) is read by agyNamesFolder.
// Known limits: a UNC host URI "file://server/share/…" is not matched to a \\server\share judge folder
// ("file:////server/…" is), which stops agy judging (FolderCaught false) rather than let a judge run into a report;
// an unescaped space or non-ASCII byte right after the folder name ("…/judge-agy old/…") reads as the judge folder,
// which would leave that conversation out of reports, a sibling name the judge folder in the cache makes unlikely.
func agyJudgeFolder(transcript, conv, judgeDir string) bool {
	if judgeDir == "" {
		return false
	}
	b := agyDB(transcript, conv, 0) // no size limit: this check keeps judge runs out of reports
	if b == nil {
		return false
	}
	dirs := []string{judgeDir}
	if r, err := filepath.EvalSymlinks(judgeDir); err == nil && r != judgeDir {
		dirs = append(dirs, r) // agy may store the resolved path (/var -> /private/var on macOS)
	}
	for _, d := range dirs {
		d = filepath.ToSlash(d)
		if !strings.HasPrefix(d, "/") {
			d = "/" + d // file:///C:/…
		}
		if agyURIAt(b, []byte("file://"+d)) {
			return true
		}
	}
	return agyNamesFolder(b, dirs, runtime.GOOS == "windows")
}

// agyURIAt says b holds uri followed by the end, "/" (a path inside it, without a "." or ".." part) or a byte that
// cannot be in a path agy writes (below 0x21 or above 0x7e).
// A path with a percent escape after the folder ("…/judge-agy/%2E%2E/x") is left to agyNamesFolder, which decodes it.
func agyURIAt(b, uri []byte) bool {
	for off := 0; ; {
		i := bytes.Index(b[off:], uri)
		if i < 0 {
			return false
		}
		e := off + i + len(uri)
		off = off + i + 1
		switch {
		case e == len(b) || agyURIStop(b[e]):
			return true
		case b[e] == '/':
			rest := b[e:agyURIEnd(b, e)]
			if bytes.IndexByte(rest, '%') < 0 && !agyDotPart(string(rest)) {
				return true
			}
		}
	}
}

// agyURIStop says a byte ends a file URI: it cannot be in one agy writes (below 0x21 or above 0x7e, or a double
// quote, angle bracket, backtick or backslash, all percent-escaped in a URI). A single quote is a sub-delimiter a
// URI path may hold as it is, so it does not end one.
func agyURIStop(c byte) bool {
	return c < 0x21 || c > 0x7e || c == '"' || c == '<' || c == '>' || c == '`' || c == '\\'
}

// agyURIEnd is where the file URI whose path starts at j ends: at a byte that cannot be in it or at the next
// "file://", so reading every URI of a database takes time in proportion to its size, however its printable bytes
// run together (each byte is read here once for the URI before it). There is no length limit: a cut-off URI could
// drop a ".." part that keeps it from naming the judge folder.
func agyURIEnd(b []byte, j int) int {
	limit := len(b)
	if n := bytes.Index(b[j:], []byte("file://")); n >= 0 {
		limit = j + n
	}
	k := j
	for k < limit && !agyURIStop(b[k]) {
		k++
	}
	return k
}

// agyDotPart says a path has a "." or ".." part ("/a/../b"): it is not taken as naming the folder it starts with.
func agyDotPart(p string) bool {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	for _, s := range strings.Split(p, "/") {
		if s == "." || s == ".." {
			return true
		}
	}
	return false
}

// agyNamesFolder says a file URI in b names one of dirs or a folder inside it, read as a URI: percent escapes
// decoded (a space, a non-ASCII name, "c%3A"), the drive letter in any case, "file://C:/" as well as
// "file:///C:/", and, with fold (Windows), any case. A URI that only starts like a folder ("…/judge-agy2"), names
// another folder, or has a "." or ".." part ("…/judge-agy/../other", also escaped) does not count.
func agyNamesFolder(b []byte, dirs []string, fold bool) bool {
	var want []string
	for _, d := range dirs {
		if w := agyFolderKey(d, fold); w != "" {
			want = append(want, w)
		}
	}
	for off := 0; ; {
		j := bytes.Index(b[off:], []byte("file://"))
		if j < 0 {
			return false
		}
		j += off + len("file://")
		off = j
		k := agyURIEnd(b, j)
		p, err := url.PathUnescape(string(b[j:k]))
		if err != nil {
			continue
		}
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		if agyDotPart(strings.ReplaceAll(p, `\`, "/")) {
			continue
		}
		got := agyFolderKey(p, fold)
		for _, w := range want {
			if got == w || strings.HasPrefix(got, w+"/") {
				return true
			}
		}
	}
}

// agyFolderKey is a path in one form for comparing: a leading slash, a drive letter in lower case and no trailing
// slash; with fold (Windows), backslashes as slashes and all in lower case. "" for an empty path.
func agyFolderKey(p string, fold bool) string {
	if p == "" {
		return ""
	}
	if fold {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) >= 3 && p[2] == ':' && (p[1]|0x20) >= 'a' && (p[1]|0x20) <= 'z' {
		p = "/" + string(p[1]|0x20) + p[2:]
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	if fold {
		p = strings.ToLower(p)
	}
	return p
}

package logs

import (
	"bytes"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Antigravity CLI (agy), experimental. One conversation per folder:
// <brain>/<conversation id>/.system_generated/logs/transcript_full.jsonl, one JSON object per step. The format is
// not documented; it is read by which fields are present, and a step of an unknown type is counted and skipped.
//
//   - USER_INPUT (source USER_EXPLICIT): the user's message; the request is inside <USER_REQUEST>…</USER_REQUEST>.
//   - PLANNER_RESPONSE (source MODEL): a model response. With token fields it is one priced response: input_tokens
//     is the uncached prompt, cache_read_tokens the cached prompt, output_tokens the output (thinking included).
//     tool_calls lists the calls it made, each {name, args}; there is no call id.
//   - GENERIC: one tool result, in the order of the calls (the n-th result answers the n-th pending call). A
//     command's result ends with "Command exited with code N.".
//   - CHECKPOINT: a compaction; it carries the tokens of the summarizing call.
//   - SYSTEM_MESSAGE: a message of a program, as it says itself; a Note, not a turn.
//   - ERROR_MESSAGE: kept out of the turns.
//
// A sub-agent (invoke_subagent) runs as a conversation of its own; the parent learns its id only from the call's
// result text. LinkAgy, run after loading, marks those conversations as the parent's sub-agents.

// agyTypes are the step types this version knows.
var agyTypes = map[string]bool{"USER_INPUT": true, "PLANNER_RESPONSE": true, "GENERIC": true, "CHECKPOINT": true,
	"SYSTEM_MESSAGE": true, "ERROR_MESSAGE": true}

var (
	agyExitRE     = py.Re(`Command exited with code (-?\d+)`)
	agyRequestRE  = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	agySettingRE  = regexp.MustCompile(`(?s)<USER_SETTINGS_CHANGE>\s*(.*?)\s*</USER_SETTINGS_CHANGE>`)
	agySkillRE    = regexp.MustCompile(`(?s)<SKILL>.*?(?:invoked the \(([^()\n]{1,200})\) skill|use the "([^"\n]{1,200})" skill).*?</SKILL>`)
	agySlashRE    = regexp.MustCompile(`^/[\p{L}\p{N}._:+@-]+(?:\s|$)`)
	agyOrcaHomeRE = regexp.MustCompile(`/orca/agy-sessions/[0-9a-f]{32}(/|$)`)
	agyUUIDRE     = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
)

// AgyConversation is the conversation id of a transcript path (the folder under brain/).
func AgyConversation(path string) string {
	p := filepath.ToSlash(path)
	if i := strings.Index(p, "/.system_generated/"); i >= 0 {
		return filepath.Base(p[:i])
	}
	return strings.TrimSuffix(filepath.Base(p), ".jsonl")
}

// ParseAgy reads one Antigravity CLI transcript (the judge folder of AgyJudge tells Leeway's own runs).
func ParseAgy(path string) (*File, error) { return ParseAgyWith(path, AgyJudge.Dir) }

// ParseAgyWith is ParseAgy with the judge folder given (no shared state: judge calls running at the same time check
// their own runs with it).
func ParseAgyWith(path, judgeDir string) (*File, error) {
	b := &builder{tool: "agy", path: path}
	var st Stats
	conv := AgyConversation(path)
	b.meta.threadID, b.meta.sessionID = py.String(conv), py.String(conv)
	b.meta.source = py.String("user")
	b.meta.originator = py.String("agy")
	var pending []int // calls waiting for their result, in order
	compaction := false
	var children []string
	firstInput, judgeMarker, nInputs := true, false, 0
	err := ReadLines(path, &st, func(o py.Value) {
		b.line = st.line
		if o.K != py.Obj {
			st.NotObject++
			return
		}
		typ := o.Get("type")
		if typ.K != py.Str {
			st.unknown("agy:(no type)")
			return
		}
		if !agyTypes[typ.S] {
			st.unknown("agy:" + typ.S)
			return
		}
		ts := o.Get("created_at")
		b.ts(ts)
		switch typ.S {
		case "USER_INPUT":
			content := py.PyStr(o.Get("content").Or(py.String("")))
			nInputs++
			if firstInput {
				firstInput = false
				judgeMarker = agyIsJudgeRequest(content)
			}
			text, kind := AgyTurn(content)
			if text == "" {
				return
			}
			b.meta.typedPrompts++
			b.turn(Turn{TS: tsOf(ts), Kind: kind, Text: text})
		case "SYSTEM_MESSAGE":
			if s := py.PyStr(o.Get("content").Or(py.String(""))); strings.TrimSpace(s) != "" {
				b.program(tsOf(ts), s)
			}
		case "PLANNER_RESPONSE", "CHECKPOINT":
			if typ.S == "CHECKPOINT" {
				b.meta.nCompactions++
			}
			b.acted()
			if o.Has("input_tokens") || o.Has("output_tokens") || o.Has("cache_read_tokens") {
				// the compaction call itself re-reads the context to summarize it: not a cache miss either
				b.addStep(ts, orZero(o.Get("input_tokens")), orZero(o.Get("cache_read_tokens")), 0, orZero(o.Get("output_tokens")), 0, compaction || typ.S == "CHECKPOINT")
				compaction = false
				st := &b.steps[len(b.steps)-1]
				st.Model = FromValue(o.Get("model"))
				if st.Model.Truthy() {
					b.meta.model = b.meta.model.Or(o.Get("model"))
				}
			}
			if typ.S == "CHECKPOINT" {
				compaction = true // the next response starts from the summary
				return
			}
			calls := o.Get("tool_calls")
			if calls.K != py.Arr || len(calls.A) == 0 {
				if py.PyStr(o.Get("content").Or(py.String(""))) != "" {
					b.meta.hasFinalMsg = true
				}
				b.working = false
				return
			}
			step := b.lastStep()
			if !(o.Has("input_tokens") || o.Has("output_tokens")) {
				step = -1 // the response that issued the calls was not priced: the next priced response takes them
			}
			for _, c := range calls.A {
				if c.K != py.Obj {
					continue
				}
				ci := b.addCall(agyCall(c, tsOf(ts)), step)
				pending = append(pending, ci)
			}
		case "GENERIC":
			if len(pending) == 0 {
				return
			}
			ci := pending[0]
			pending = pending[1:]
			text := py.PyStr(o.Get("content").Or(py.String("")))
			c := &b.calls[ci]
			c.OutChars = py.Len(text)
			switch {
			case o.Has("error") && o.Get("error").Truthy():
				c.Failed = TriTrue
			case c.Name.S == "run_command":
				if m := agyExitRE.FindStringSubmatch(text); m != nil {
					c.Failed = TriOf(m[1] != "0")
				}
			default:
				c.Failed = TriFalse
			}
			if c.Kind == "commit" {
				b.addCommits(text, ts, b.calls[ci].Cwd)
			}
			if c.Name.S == "invoke_subagent" {
				for _, id := range agyUUIDRE.FindAllString(text, -1) {
					if id != conv && !slices.Contains(children, id) {
						children = append(children, id)
					}
				}
			}
		case "ERROR_MESSAGE":
			b.meta.nAborted++
		}
	})
	if err != nil {
		return nil, err
	}
	f := b.finish()
	f.Thread.ThreadID = conv
	f.JudgeMarker = judgeMarker
	if nInputs == 1 { // a judge run sends one message: other conversations' databases (up to tens of MB) are not read
		f.JudgeFolder = agyJudgeFolder(path, conv, judgeDir)
	}
	if !f.Thread.Cwd.OK { // the transcript does not record the workspace: the folder most commands ran in
		f.Thread.Cwd = agyCwd(f.Calls)
	}
	if !f.Thread.Cwd.OK { // nothing to go by in the transcript: the workspace agy stored, for the project name only
		f.Thread.Workspace = agyWorkspace(path, conv)
	}
	f.Stats = st
	f.Children = children
	return f, nil
}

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

// agyDB is the conversation's database (<agy folder>/conversations/<id>.db, next to brain/) with its write-ahead log
// (-wal) appended, nil when there is none. With max > 0, a database or -wal larger than max bytes gives nil too.
func agyDB(transcript, conv string, max int64) []byte {
	p, err := filepath.Abs(transcript) // <agy folder>/brain/<id>/.system_generated/logs/<transcript>
	if err != nil {
		return nil
	}
	brain := filepath.Join(filepath.Dir(p), "..", "..", "..")
	if filepath.Base(brain) != "brain" {
		return nil
	}
	db := filepath.Join(filepath.Dir(brain), "conversations", conv+".db")
	for _, f := range []string{db, db + "-wal"} {
		if config.IsAgyOrcaDir(brain) && linked(f, 3) { // as for a transcript there (agyTranscripts)
			return nil
		}
		if fi, err := os.Stat(f); max > 0 && err == nil && fi.Size() > max {
			return nil
		}
	}
	b, err := os.ReadFile(db)
	if err != nil {
		return nil
	}
	if w, err := os.ReadFile(db + "-wal"); err == nil {
		b = append(b, w...)
	}
	return b
}

// agyWorkspaceMaxDB is the largest database (or -wal) read for a workspace; a larger one leaves it unknown. The judge
// folder check has no such limit: skipping it could let a judge run into a report.
const agyWorkspaceMaxDB = 64 << 20

// agyWorkspace is the workspace agy stored for a conversation, read from its database without a SQLite reader: the
// conversation's metadata record (undocumented) holds the workspace's file URI twice, as the first field of its
// first workspace entry and as field 7. Only a URI found both ways, and the only such URI in the file (the -wal
// included), is taken; anything else leaves the workspace unknown rather than guessed.
func agyWorkspace(transcript, conv string) NS {
	b := agyDB(transcript, conv, agyWorkspaceMaxDB)
	if b == nil {
		return NS{}
	}
	first, seven := map[string]bool{}, map[string]bool{}
	uvarint := func(at int) (int, int) { // value and end of the varint at b[at:], -1 when there is none
		v, sh := 0, 0
		for i := at; i < len(b) && sh <= 14; i++ {
			v |= int(b[i]&0x7f) << sh
			if b[i] < 0x80 {
				return v, i + 1
			}
			sh += 7
		}
		return -1, -1
	}
	for off := 0; ; {
		j := bytes.Index(b[off:], []byte("file://"))
		if j < 0 {
			break
		}
		j += off
		off = j + 1
		for ln := 1; ln <= 2; ln++ { // the string's length (one or two bytes) just before it, then its field tag
			if j-ln-1 < 0 {
				continue
			}
			n, end := uvarint(j - ln)
			if end != j || n < len("file://") || j+n > len(b) || !agyURI(b[j:j+n]) {
				continue
			}
			uri := string(b[j : j+n])
			switch b[j-ln-1] {
			case 0x3a: // field 7, length-delimited
				seven[uri] = true
			case 0x0a: // field 1 inside a field-1 message that holds it
				for ol := 1; ol <= 2; ol++ {
					p := j - ln - 1 - ol - 1
					if p < 0 || b[p] != 0x0a {
						continue
					}
					if on, oend := uvarint(p + 1); oend == j-ln-1 && on >= n+1+ln {
						first[uri] = true
					}
				}
			}
		}
	}
	var got []string
	for u := range first {
		if seven[u] {
			got = append(got, u)
		}
	}
	if len(got) != 1 {
		return NS{}
	}
	d := agyURIPath(got[0])
	if d == "" {
		return NS{}
	}
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() { // a file, or a folder no longer there: not a name to trust
		return NS{}
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(d) == filepath.Clean(home) { // as agyCwd: home names no project
		return NS{}
	}
	return Some(d)
}

// agyURIPath is the folder a workspace file URI names, "" for anything else: another scheme, a query, a fragment, an
// opaque URI, or an escaped slash inside a name.
func agyURIPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery ||
		strings.ContainsAny(uri, "?#") || strings.Contains(strings.ToLower(uri), "%2f") {
		return ""
	}
	d := u.Path
	if len(d) > 2 && d[0] == '/' && d[2] == ':' { // file:///C:/…
		d = d[1:]
	}
	if d != "/" {
		d = strings.TrimRight(d, "/")
	}
	return d
}

// agyURI is a file URI as agy writes it: printable ASCII, no spaces (the rest is percent-escaped).
func agyURI(b []byte) bool {
	for _, c := range b {
		if c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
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

// DropAgyJudge leaves out Leeway's own judge runs (any sign of AgyJudge); it returns the files kept and how many
// were left out.
func DropAgyJudge(files []*File) ([]*File, int) {
	var out []*File
	n := 0
	for _, f := range files {
		if f.Thread.Tool == "agy" && (f.JudgeMarker || f.JudgeFolder || AgyJudge.IDs[f.Thread.ThreadID]) {
			n++
			continue
		}
		out = append(out, f)
	}
	return out, n
}

// AgyTurn is a user message as the turn keeps it: short marker lines for what the user did besides typing (a
// setting change such as a switch to planning mode, a skill invoked), then the request. The judge excerpt moves the
// markers under the request (SplitAgyTurn), after clipping the request alone, so they are never cut off and never
// share a line with the excerpt's header tag. kind is "slash" when the request starts with a slash command.
// Everything else in the message (the local time, the mentioned items' boilerplate) is left out.
func AgyTurn(content string) (text, kind string) {
	req := ""
	if m := agyRequestRE.FindStringSubmatch(content); m != nil {
		req = m[1]
	} else if !strings.Contains(content, "<USER_") {
		req = strings.TrimSpace(content) // no request tag: the whole message, as before
	}
	var marks []string
	for _, m := range agySettingRE.FindAllStringSubmatch(content, -1) {
		first, _, _ := strings.Cut(strings.TrimSpace(m[1]), "\n")
		if i := strings.Index(first, ". "); i >= 0 { // "… from A to B. No need to comment …": the change only
			first = first[:i+1]
		}
		if first != "" {
			marks = append(marks, agySettingMark+first)
		}
	}
	for _, m := range agySkillRE.FindAllStringSubmatch(content, -1) {
		marks = append(marks, agySkillMark+m[1]+m[2])
	}
	kind = "human"
	if agySlashRE.MatchString(req) {
		kind = "slash"
	}
	if strings.TrimSpace(req) == "" { // a message without a request is no turn (not seen in agy 1.5.17 logs)
		return "", kind
	}
	return strings.Join(append(marks, req), "\n"), kind
}

// The marks AgyTurn puts before the request.
const (
	agySettingMark = "[setting change] "
	agySkillMark   = "[skill] "
)

// SplitAgyTurn splits an Antigravity CLI turn (AgyTurn) into the request and its marker lines. In the judge excerpt
// the markers follow the request inside the same location: the location's first line, right after the "[U#]" header
// and its tag, is always what the user typed, and a marker line stands alone (it can be quoted on its own, never run
// together with the header tag).
func SplitAgyTurn(text string) (request, marks string) {
	lines := strings.Split(text, "\n")
	i := 0
	for i < len(lines) && (strings.HasPrefix(lines[i], agySettingMark) || strings.HasPrefix(lines[i], agySkillMark)) {
		i++
	}
	if i == 0 || i == len(lines) {
		return text, ""
	}
	return strings.Join(lines[i:], "\n"), strings.Join(lines[:i], "\n")
}

// agyCwd stands for the workspace the transcript does not record: the working folder most of a conversation's
// commands ran in (the first on a tie), else the deepest folder holding every file it edited, else every file it
// read (Antigravity's own folders, Orca's agy homes and temporary ones left out; none at the filesystem root or at home).
func agyCwd(calls []Call) NS {
	n := map[string]int{}
	best := ""
	var edited, read []string
	for _, c := range calls {
		if c.HasCwd && c.Cwd.OK && c.Cwd.S != "" {
			n[c.Cwd.S]++
			if best == "" || n[c.Cwd.S] > n[best] {
				best = c.Cwd.S
			}
		}
		if !c.Path.OK || !strings.HasPrefix(c.Path.S, "/") && !(len(c.Path.S) > 2 && c.Path.S[1] == ':') {
			continue
		}
		d := path.Dir(filepath.ToSlash(c.Path.S))
		if strings.Contains(d, "/.gemini/") || agyOrcaHomeRE.MatchString(d) || strings.HasPrefix(d, "/tmp") || strings.HasPrefix(d, "/private/") || strings.HasPrefix(d, "/var/folders/") {
			continue
		}
		switch c.Kind {
		case "edit":
			edited = append(edited, d)
		case "read":
			read = append(read, d)
		}
	}
	if best != "" {
		return Some(best)
	}
	for _, ds := range [][]string{edited, read} {
		if c := commonDir(ds); c != "" {
			return Some(c)
		}
	}
	return NS{}
}

// commonDir is the deepest folder holding every given folder ("" when that is the root or the home folder).
func commonDir(ds []string) string {
	if len(ds) == 0 {
		return ""
	}
	c := ds[0]
	for _, d := range ds[1:] {
		for c != "/" && c != "." && d != c && !strings.HasPrefix(d, c+"/") {
			c = path.Dir(c)
		}
	}
	home, _ := os.UserHomeDir()
	if c == "/" || c == "." || strings.Count(c, "/") < 2 || (home != "" && c == strings.TrimRight(filepath.ToSlash(home), "/")) {
		return ""
	}
	return c
}

// agyCall reads one tool call: its kind and target follow the Claude Code reader's (read, edit, exec, search,
// agent, tool).
func agyCall(c py.Value, ts int64) Call {
	nameV := c.Get("name")
	name := py.PyStr(nameV)
	a := c.Get("args")
	inp := py.Dumps(a.Or(py.Value{K: py.Obj, O: &py.Object{}}))
	call := Call{TS: ts, Name: FromValue(nameV), Kind: "tool", Target: FromValue(nameV), InChars: py.Len(inp)}
	str := func(k string) string { return py.PyStr(a.Get(k).Or(py.String(""))) }
	switch name {
	case "read_file", "view_file":
		p := str("Path")
		if p == "" {
			p = str("AbsolutePath")
		}
		call.Kind, call.Path = "read", Some(p)
		call.Target = Some("read:" + p + ":" + py.PyStr(a.Get("StartLine")) + ":" + py.PyStr(a.Get("EndLine")))
	case "edit_file", "write_file":
		p := str("Path")
		call.Kind, call.Path, call.Target = "edit", Some(p), Some("edit:"+p)
	case "run_command":
		cmd := str("CommandLine")
		call.Kind, call.Target = "exec", Some("cmd:"+H(cmd))
		if strings.Contains(cmd, "git commit") {
			call.Kind = "commit"
		}
		if cwd := str("Cwd"); cwd != "" {
			call.Cwd, call.HasCwd = Some(cwd), true
		}
	case "search_web":
		call.Kind, call.Target = "search", Some("search:"+callKey(a))
	case "invoke_subagent", "send_message":
		call.Kind = "agent"
	}
	return call
}

// LinkAgy marks the conversations a parent started with invoke_subagent as its sub-agents: they join the parent's
// session, their first message (the parent's prompt) is not a person's, and they are not sessions of their own.
func LinkAgy(files []*File) {
	byID := map[string]*File{}
	for _, f := range files {
		if f.Thread.Tool == "agy" {
			byID[f.Thread.ThreadID] = f
		}
	}
	root := func(f *File) *File { // follow parents up, at most a few levels
		for i := 0; i < 8 && f.Thread.ParentID.OK; i++ {
			p := byID[f.Thread.ParentID.S]
			if p == nil {
				break
			}
			f = p
		}
		return f
	}
	for _, f := range files {
		if f.Thread.Tool != "agy" {
			continue
		}
		for _, id := range f.Children {
			if c := byID[id]; c != nil && c != f {
				c.Thread.ParentID = Some(f.Thread.ThreadID)
			}
		}
	}
	for _, f := range files {
		if f.Thread.Tool != "agy" || !f.Thread.ParentID.OK {
			continue
		}
		f.Thread.Source = Some("subagent")
		f.Thread.SessionID = Some(root(f).Thread.ThreadID)
		f.Thread.TypedPrompts = 0
		f.Thread.NHumanTurns = 0
		for i := range f.Turns {
			if f.Turns[i].Kind == "human" {
				f.Turns[i].Kind = "subagent_prompt"
			}
		}
	}
}

// AgyStoredWorkspace is the workspace folder agy stored for the conversation of a transcript in its database (next to
// the brain folder the transcript is in: <agy folder>/conversations/<id>.db), read the way agyWorkspace reads it, or
// "" when it is unknown, is not a folder that exists, or is your home folder. Unlike a working folder taken from the
// commands a conversation ran, it is the folder agy itself started in.
func AgyStoredWorkspace(transcript string) string {
	return agyWorkspace(transcript, AgyConversation(transcript)).S
}

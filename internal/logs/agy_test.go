package logs

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func agyFixture(id string) string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", "testdata", "logs", "agy", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
}

// The Antigravity CLI reader on the synthetic fixtures: priced responses (a compaction included), calls paired with
// their results by order, exit codes from the result text, the sub-agent's conversation id, an unknown step kind
// counted and skipped; LinkAgy joins the sub-agent to its parent.
func TestParseAgy(t *testing.T) {
	p, err := ParseAgy(agyFixture("7a9e0000-0000-4000-8000-00000000a001"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Thread.Tool != "agy" || p.Thread.ThreadID != "7a9e0000-0000-4000-8000-00000000a001" || len(p.Steps) != 10 || p.Thread.NCompactions != 1 {
		t.Fatalf("thread: %+v steps %d", p.Thread, len(p.Steps))
	}
	if s := p.Steps[1]; s.Uncached != 500 || s.Cached != 12301 || s.Output != 400 || s.Model.S != "gemini-4-neon-high" {
		t.Errorf("step: %+v", s)
	}
	var names, failed []string
	for _, c := range p.Calls {
		names = append(names, c.Kind+":"+c.Name.S)
		failed = append(failed, map[Tri]string{TriNone: "?", TriFalse: "ok", TriTrue: "fail"}[c.Failed])
	}
	if strings.Join(names, ",") != "read:read_file,exec:run_command,exec:run_command,exec:run_command,read:read_file,agent:invoke_subagent,edit:edit_file" ||
		strings.Join(failed, ",") != "ok,fail,fail,ok,ok,ok,ok" {
		t.Errorf("calls: %v %v", names, failed)
	}
	if len(p.Turns) != 2 || p.Turns[0].Text != "Fix the failing parser test in /workspace/trail-planner and keep the API as it is." || p.Thread.TypedPrompts != 2 { // privacy-ok: made-up path
		t.Errorf("turns: %+v", p.Turns)
	}
	if strings.Join(p.Children, ",") != "7a9e0000-0000-4000-8000-00000000a002" || p.Stats.Unknown["agy:NEW_STEP_KIND"] != 1 {
		t.Errorf("children %v, unknown %v", p.Children, p.Stats.Unknown)
	}
	c, err := ParseAgy(agyFixture("7a9e0000-0000-4000-8000-00000000a002"))
	if err != nil {
		t.Fatal(err)
	}
	LinkAgy([]*File{p, c})
	if c.Thread.Source.S != "subagent" || c.Thread.SessionID.S != p.Thread.ThreadID || c.Thread.ParentID.S != p.Thread.ThreadID || c.Turns[0].Kind == "human" {
		t.Errorf("sub-agent not linked: %+v %+v", c.Thread, c.Turns)
	}
	if p.Thread.Source.S != "user" {
		t.Errorf("parent: %+v", p.Thread)
	}
}

// Broken or odd lines never stop the reader: a line that is not JSON, not an object, or without a type.
func TestParseAgyOddLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", ".system_generated", "logs", "transcript_full.jsonl")
	writeFile(t, p, []byte("not json\n[1,2]\n{\"source\":\"MODEL\"}\n{\"type\":\"GENERIC\",\"content\":\"orphan result\"}\n{\"type\":\"PLANNER_RESPONSE\",\"tool_calls\":\"x\",\"input_tokens\":\"7\"}\n"))
	f, err := ParseAgy(p)
	if err != nil || f == nil {
		t.Fatalf("%v %v", f, err)
	}
	if f.Stats.Broken != 1 || f.Stats.NotObject != 1 || f.Stats.Unknown["agy:(no type)"] != 1 {
		t.Errorf("stats: %+v", f.Stats)
	}
}

// The transcript records no workspace: the folder most commands ran in stands for it (first on a tie, none
// without commands).
func TestAgyCwd(t *testing.T) {
	c := func(d string) Call { return Call{Cwd: Some(d), HasCwd: d != ""} }
	if got := agyCwd([]Call{c("/w/a"), c("/w/b"), c("/w/b"), c("")}); got.S != "/w/b" {
		t.Errorf("mode: %+v", got)
	}
	if got := agyCwd([]Call{c("/w/a"), c("/w/b")}); got.S != "/w/a" {
		t.Errorf("tie: %+v", got)
	}
	f := func(kind, p string) Call { return Call{Kind: kind, Path: Some(p)} }
	if got := agyCwd([]Call{f("read", "/w/x/README.md"), f("edit", "/w/p/a/b.go"), f("edit", "/w/p/c/d.go"), f("edit", "/u/.gemini/x/plan.md")}); got.S != "/w/p" {
		t.Errorf("edited files: %+v", got)
	}
	if got := agyCwd([]Call{f("read", "/w/p/a/b.go"), f("read", "/w/p/c.go")}); got.S != "/w/p" {
		t.Errorf("read files: %+v", got)
	}
	if got := agyCwd([]Call{f("edit", "/w/a.go"), f("edit", "/v/b.go")}); got.OK {
		t.Errorf("root: %+v", got)
	}
	if got := agyCwd(nil); got.OK {
		t.Errorf("none: %+v", got)
	}
}

// A user message as the turn keeps it: marker lines for a setting change and an invoked skill (both wordings seen),
// then the request; a slash command is kind "slash"; the local time and item boilerplate are left out.
func TestAgyTurn(t *testing.T) {
	text, kind := AgyTurn("<USER_REQUEST>\nplan the login flow\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-10-14T11:05:40+09:00.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nThe user changed setting `Agent Mode` from Fast to Planning. No need to comment on this change if the user doesn't ask about it.\n</USER_SETTINGS_CHANGE>")
	if text != "[setting change] The user changed setting `Agent Mode` from Fast to Planning.\nplan the login flow" || kind != "human" {
		t.Errorf("setting: %q %s", text, kind)
	}
	text, kind = AgyTurn("<USER_REQUEST>\n/commit-helper commit it\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/commit-helper is a [Slash Command]:\n<SKILL>The user requested you read and use the \"commit-helper\" skill. The path to the skill file is:\n/w/SKILL.md</SKILL>\n</ADDITIONAL_METADATA>")
	if text != "[skill] commit-helper\n/commit-helper commit it" || kind != "slash" {
		t.Errorf("skill: %q %s", text, kind)
	}
	if text, _ = AgyTurn("<USER_REQUEST>x</USER_REQUEST><SKILL>The user has explicitly invoked the (essay-kit) skill. You must follow it.</SKILL>"); text != "[skill] essay-kit\nx" {
		t.Errorf("skill, other wording: %q", text)
	}
	if text, _ = AgyTurn("<USER_SETTINGS_CHANGE>\nThe user changed setting `Model Selection` from A to B.\n</USER_SETTINGS_CHANGE>"); text != "" {
		t.Errorf("no request: %q", text)
	}
}

// The judge folder sign reads the conversation database's write-ahead log too: just after a run the workspace may
// be only there. ParseAgyWith takes the folder as an argument (no shared state).
func TestAgyJudgeFolderInWAL(t *testing.T) {
	base := t.TempDir()
	conv := "7a9e0000-0000-4000-8000-00000000c001"
	d := filepath.Join(base, "brain", conv, ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	_ = os.MkdirAll(filepath.Join(base, "conversations"), 0o755)
	p := filepath.Join(d, "transcript_full.jsonl")
	_ = os.WriteFile(p, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T00:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`+"\n"), 0o644)
	judge := filepath.Join(base, "judge-agy")
	_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db"), []byte("SQLite format 3\x00 nothing yet"), 0o644)
	f, err := ParseAgyWith(p, judge)
	if err != nil || f.JudgeFolder {
		t.Fatalf("no workspace yet: %v %v", err, f.JudgeFolder)
	}
	_ = os.WriteFile(filepath.Join(base, "conversations", conv+".db-wal"), []byte("… file://"+filepath.ToSlash(judge)+" …"), 0o644)
	if f, _ := ParseAgyWith(p, judge); !f.JudgeFolder {
		t.Error("workspace only in the -wal: not caught")
	}
	if f, _ := ParseAgyWith(p, ""); f.JudgeFolder {
		t.Error("no judge folder given: caught anyway")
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
	ws := filepath.Join(base, "w", "예시", "trail-planner") // privacy-ok: made-up path
	_ = os.MkdirAll(ws, 0o755)
	_ = os.MkdirAll(home, 0o755)
	_ = os.WriteFile(filepath.Join(ws, "notes.md"), []byte("x"), 0o644)
	fileURI := func(p string) string { // file:///C:/… on Windows
		s := filepath.ToSlash(p)
		if !strings.HasPrefix(s, "/") {
			s = "/" + s
		}
		return "file://" + (&url.URL{Path: s}).EscapedPath()
	}
	uri := fileURI(ws) + "/"
	if !strings.Contains(uri, "%EC%98%88%EC%8B%9C") {
		t.Fatalf("fixture: %s", uri)
	}
	conv := "7a9e0000-0000-4000-8000-00000000d001"
	d := filepath.Join(base, "brain", conv, ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	_ = os.MkdirAll(filepath.Join(base, "conversations"), 0o755)
	p := filepath.Join(d, "transcript_full.jsonl")
	_ = os.WriteFile(p, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T00:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`+"\n"), 0o644)
	str := func(tag byte, s string) []byte {
		b := []byte{tag}
		for n := len(s); ; n >>= 7 {
			if n < 0x80 {
				b = append(b, byte(n))
				break
			}
			b = append(b, byte(n&0x7f|0x80))
		}
		return append(b, s...)
	}
	meta := func(ws, seven string) []byte {
		entry := string(append(str(0x0a, ws), str(0x12, ws)...))
		b := append([]byte("SQLite format 3\x00…"), str(0x0a, entry)...)
		b = append(b, str(0x1a, "7a9e0000-0000-4000-8000-0000000000bb")...)
		return append(append(b, str(0x3a, seven)...), "…"...)
	}
	both := func(u string) string { return string(meta(u, u)) }
	db := filepath.Join(base, "conversations", conv+".db")
	gone := filepath.Join(base, "w", "gone")
	for _, c := range []struct {
		name, db, wal, want string
		big                 bool
	}{
		{"no database", "", "", "", false},
		{"both fields", both(uri), "", ws, false},
		{"field 7 differs", string(meta(uri, fileURI(home))), "", "", false},
		{"only field 7", "SQLite format 3\x00" + string(str(0x3a, uri)), "", "", false},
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
			_ = os.WriteFile(db, []byte(c.db), 0o644)
		}
		if c.wal != "" {
			_ = os.WriteFile(db+"-wal", []byte(c.wal), 0o644)
		}
		if c.big {
			_ = os.Truncate(db, agyWorkspaceMaxDB+1) // sparse: the record stays at the start
		}
		f, err := ParseAgyWith(p, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Thread.Workspace; (c.want != "" && filepath.Clean(got.S) != c.want) || got.OK != (c.want != "") || f.Thread.Cwd.OK {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
	// the judge folder check has no size limit: a large database still names a judge run
	judge := filepath.Join(base, "judge-agy")
	_ = os.Remove(db + "-wal")
	_ = os.WriteFile(db, []byte("SQLite format 3\x00 "+fileURI(judge)+" "), 0o644)
	_ = os.Truncate(db, agyWorkspaceMaxDB+1)
	if f, _ := ParseAgyWith(p, judge); !f.JudgeFolder {
		t.Error("a judge run in a large database is not caught")
	}
	// a transcript whose commands tell the folder, with a database next to it, reads no workspace
	fx, err := os.ReadFile(agyFixture("7a9e0000-0000-4000-8000-00000000a001"))
	if err != nil {
		t.Fatal(err)
	}
	conv2 := "7a9e0000-0000-4000-8000-00000000d002"
	d2 := filepath.Join(base, "brain", conv2, ".system_generated", "logs")
	_ = os.MkdirAll(d2, 0o755)
	_ = os.WriteFile(filepath.Join(d2, "transcript_full.jsonl"), fx, 0o644)
	_ = os.WriteFile(filepath.Join(base, "conversations", conv2+".db"), meta(uri, uri), 0o644)
	if f, _ := ParseAgyWith(filepath.Join(d2, "transcript_full.jsonl"), ""); f.Thread.Workspace.OK || !f.Thread.Cwd.OK {
		t.Errorf("transcript with a folder: %+v %+v", f.Thread.Cwd, f.Thread.Workspace)
	}
}

// The workspace URI's path: decoded, a Windows drive kept, and nothing for another scheme, a query, a fragment, an
// opaque URI or an escaped slash.
func TestAgyURIPath(t *testing.T) {
	for in, want := range map[string]string{
		"file:///w/%EC%98%88%EC%8B%9C/p/": "/w/예시/p",          // privacy-ok: made-up path
		"file:///C:/Users/me/proj":        "C:/Users/me/proj", // privacy-ok: made-up path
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
	win := []string{`C:\Users\RUNNER~1\AppData\Local\Temp\x\judge-agy`}    // privacy-ok: made-up path
	sp := []string{`C:\Users\Jo Kim\AppData\Local\agent-leeway\judge-agy`} // privacy-ok: made-up path
	ko := []string{"/home/예시/.cache/agent-leeway/judge-agy"}               // privacy-ok: made-up path
	nix := []string{"/tmp/x/judge-agy"}                                    // privacy-ok: made-up path
	for _, c := range []struct {
		db   string
		dirs []string
		fold bool
		want bool
	}{
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, true},    // privacy-ok: made-up path
		{"file:///c%3A/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy/", win, true, true}, // privacy-ok: made-up path
		{"file:///c:/users/runner~1/appdata/local/temp/x/JUDGE-AGY", win, true, true},
		{"file://C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, true},         // privacy-ok: made-up path
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy/run1", win, true, true},   // privacy-ok: made-up path
		{"file:///c%3A/Users/Jo%20Kim/AppData/Local/agent-leeway/judge-agy", sp, true, true}, // privacy-ok: made-up path
		{"file:///home/%EC%98%88%EC%8B%9C/.cache/agent-leeway/judge-agy", ko, false, true},
		{"x file:///tmp/x/judge-agy y", nix, false, true},
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy2", win, true, false}, // privacy-ok: made-up path
		{"file:///C:/Users/RUNNER~1/AppData/Local/Temp/x", win, true, false},            // privacy-ok: made-up path
		{"file:///D:/Users/RUNNER~1/AppData/Local/Temp/x/judge-agy", win, true, false},  // privacy-ok: made-up path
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

// agyJudgeFolder on a conversation database laid out as agy 1.5.19 writes it (the workspace URI followed by a
// protobuf tag byte such as 0x0a or 0x1a, by "/.agents/…", or once by the printable tag 'R'): the folder itself and a
// path inside it count; a sibling, a longer name, a ".." path and a URI followed only by a printable byte do not; a
// folder whose name needs escaping (a space, Korean) is found from its escaped URI alone.
func TestAgyJudgeFolderDB(t *testing.T) {
	root := t.TempDir()
	conv := "7a9e0000-0000-4000-8000-00000000f0d1"
	tr := filepath.Join(root, "brain", conv, ".system_generated", "logs", "transcript_full.jsonl")
	_ = os.MkdirAll(filepath.Dir(tr), 0o700)
	_ = os.MkdirAll(filepath.Join(root, "conversations"), 0o700)
	uriOf := func(d string) string {
		p := filepath.ToSlash(d)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return (&url.URL{Scheme: "file", Path: p}).String()
	}
	plain := filepath.Join(t.TempDir(), "judge-agy")
	spaced := filepath.Join(t.TempDir(), "agent leeway 예시", "judge-agy")
	for _, d := range []string{plain, spaced} {
		_ = os.MkdirAll(d, 0o700)
	}
	quoted := filepath.Join(t.TempDir(), "o'brien 예시", "judge-agy")
	_ = os.MkdirAll(quoted, 0o700)
	u, us := uriOf(plain), uriOf(spaced)
	uq := strings.ReplaceAll(uriOf(quoted), "%27", "'") // a single quote left as it is, the rest escaped
	if !strings.Contains(us, "%20") {
		t.Fatalf("the spaced folder's URI is not escaped: %s", us)
	}
	for _, c := range []struct {
		name, db, dir string
		want          bool
	}{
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
		if err := os.WriteFile(filepath.Join(root, "conversations", conv+".db"), []byte(c.db), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := agyJudgeFolder(tr, conv, c.dir); got != c.want {
			t.Errorf("%s: %v, want %v (%q)", c.name, got, c.want, c.db)
		}
	}
}

// Reading the file URIs of a large database takes time in proportion to its size, however its printable bytes run
// together: many URIs in one unbroken JSON array, "file://" repeated, a long printable run after one URI.
func TestAgyNamesFolderLarge(t *testing.T) {
	dirs := []string{"/tmp/x/judge-agy"} // privacy-ok: made-up path
	array := func(n int) []byte {
		var arr strings.Builder
		arr.WriteString("[")
		for i := 0; i < n; i++ {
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

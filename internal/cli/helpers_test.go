package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := Main(args, &out, &errb)
	return out.String(), errb.String(), rc
}

// noSpans is a page without the spans around the words of its commands.
func noSpans(h string) string { return strings.NewReplacer("<span>", "", "</span>", "").Replace(h) }

func repo(p ...string) string {
	a, _ := filepath.Abs(filepath.Join(append([]string{"..", ".."}, p...)...))
	return a
}

// fixtureEnv points every location at the fixtures and temporary folders, at a fixed clock and zone.
func fixtureEnv(t *testing.T) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })
	tmp := t.TempDir()
	for k, v := range map[string]string{"LEEWAY_NOW": "2026-01-20T00:00:00Z", "LEEWAY_CLAUDE_DIR": repo("testdata", "logs", "claude"),
		"LEEWAY_CODEX_DIR": repo("testdata", "logs", "codex"), "LEEWAY_CONFIG": filepath.Join(tmp, "config"), "LEEWAY_CACHE": filepath.Join(tmp, "cache"),
		"CLAUDE_CONFIG_DIR": filepath.Join(tmp, "claude-home"), "LEEWAY_RUBRIC": repo("testdata", "rubric-v2.1-b636272b.md"), "FIXTURE_JUDGE_DIR": repo("testdata", "judge"), "LEEWAY_FAKE_MODE": "ok"} {
		t.Setenv(k, v)
	}
	exe, _ := os.Executable()
	t.Setenv("LEEWAY_JUDGE_CMD", exe)
	// a home of its own: the Antigravity CLI folder is read whenever it exists, and this computer's must not be
	home := filepath.Join(tmp, "home")
	_ = os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming")) // and so for the agy homes of the Orca app
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, v := range []string{"CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "ANTIGRAVITY_CONVERSATION_ID"} {
		t.Setenv(v, "") // as from a terminal: no calling conversation, whatever runs the tests
	}
	return tmp
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writeFile writes a file and the folders it is in, and dates it when a time is given.
func writeFile(t *testing.T, p, body string, at ...time.Time) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(p), 0o755)
	if err == nil {
		err = os.WriteFile(p, []byte(body), 0o600)
	}
	for _, m := range at {
		if err == nil {
			err = os.Chtimes(p, m, m)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
}

// mustRun is run for a command that ends well.
func mustRun(t *testing.T, args ...string) (out, errs string) {
	t.Helper()
	out, errs, rc := run(t, args...)
	if rc != 0 {
		t.Fatalf("%v: rc %d\n%s", args, rc, errs)
	}
	return out, errs
}

// mustCheck is run for a real check: the stand-in judge fails on some sessions, which is exit code 1.
func mustCheck(t *testing.T, args ...string) (out, errs string) {
	t.Helper()
	out, errs, rc := run(t, args...)
	if rc != 0 && rc != 1 {
		t.Fatalf("%v: rc %d\n%s", args, rc, errs)
	}
	return out, errs
}

// reportOf runs report and returns the Markdown and HTML files it wrote and the terminal summary.
func reportOf(t *testing.T, args ...string) (md, html, term string) {
	t.Helper()
	return reportIn(t, t.TempDir(), args...)
}

// reportIn is reportOf with the reports in dir, an empty folder.
func reportIn(t *testing.T, dir string, args ...string) (md, html, term string) {
	t.Helper()
	term, _ = mustRun(t, append([]string{"report", "--out", dir}, args...)...)
	read := func(ext string) string {
		f, _ := filepath.Glob(filepath.Join(dir, "*."+ext))
		if len(f) != 1 {
			t.Fatalf("%d %s files", len(f), ext)
		}
		return readFile(t, f[0])
	}
	return read("md"), read("html"), term
}

type sessionCount struct{ Sessions, Judged, Unjudged, Outdated int }

// counts are the numbers of a tool's sessions in report --json.
func counts(t *testing.T, tool string, args ...string) sessionCount {
	t.Helper()
	out, _ := mustRun(t, append([]string{"report", "--tool", tool, "--json", "--out", t.TempDir()}, args...)...)
	var v struct {
		Tools map[string]sessionCount
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err)
	}
	return v.Tools[tool]
}

// planned runs a dry run that writes the judge inputs and returns the session ids it would judge, in order, and
// its stderr.
func planned(t *testing.T, args ...string) ([]string, string) {
	t.Helper()
	dir := t.TempDir()
	_, errs := mustRun(t, append([]string{"drift", "--dry-run", "--write-inputs", dir}, args...)...)
	names, _ := filepath.Glob(filepath.Join(dir, "[0-9]*.txt")) // in the order of their numbers
	full := map[string]string{}                                 // the input files name a session by its id's last 12 characters
	for _, root := range []string{os.Getenv("LEEWAY_CLAUDE_DIR"), os.Getenv("LEEWAY_CODEX_DIR"), os.Getenv("LEEWAY_AGY_DIR")} {
		_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
			for _, id := range uuidRE.FindAllString(p, -1) {
				full[id[len(id)-12:]] = id
			}
			return nil
		})
	}
	var ids []string
	for _, n := range names {
		parts := strings.SplitN(strings.TrimSuffix(filepath.Base(n), ".txt"), "-", 3)
		id := parts[len(parts)-1]
		ids = append(ids, cmp.Or(full[id], id))
	}
	return ids, errs
}

// flat is a text without its line breaks and indents.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// golden compares got with testdata/expected-go/name.
func golden(t *testing.T, name, got string) {
	t.Helper()
	if want := testfake.Golden(t, name, got); want != got {
		t.Errorf("%s differs (run go test -update to accept):\n%s", name, firstLineDiff(want, got))
	}
}

// reportGolden compares a report's Markdown, HTML and terminal summary with the golden files of this name.
func reportGolden(t *testing.T, name, lang string, args ...string) (html string) {
	t.Helper()
	dir := t.TempDir()
	md, html, term := reportIn(t, dir, append([]string{"--lang", lang}, args...)...)
	golden(t, name+"."+lang+".md", md)
	golden(t, name+"."+lang+".html", html)
	golden(t, name+"-terminal."+lang+".txt", strings.ReplaceAll(term, dir+string(filepath.Separator), "<reports>/"))
	return html
}

func firstLineDiff(a, b string) string {
	for i := 1; ; i++ {
		x, restA, moreA := strings.Cut(a, "\n")
		y, restB, moreB := strings.Cut(b, "\n")
		if x != y || !moreA && !moreB {
			return fmt.Sprintf("line %d\nwant: %s\ngot:  %s", i, x, y)
		}
		a, b = restA, restB
	}
}

func pyValue(t *testing.T, format string, args ...any) py.Value {
	t.Helper()
	v, err := py.Loads(fmt.Sprintf(format, args...))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func quoted(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func skillLines(nameDir ...string) (ls []logs.SkillLine) {
	for i := 0; i < len(nameDir); i += 2 {
		source, _, plugin := strings.Cut(nameDir[i], ":")
		if !plugin {
			source = ""
		}
		ls = append(ls, logs.SkillLine{Name: nameDir[i], Source: source, Dir: atHome.Replace(nameDir[i+1])})
	}
	return ls
}

// setupFile is the log of one session: a response at its end, and a request with it when a person wrote one.
func setupFile(tool, id, source string, start, end int64, human bool, s logs.Setup) *logs.File {
	s.SkillsAt, s.InstrAt, s.AgentsAt = cmp.Or(s.SkillsAt, logs.NaT), cmp.Or(s.InstrAt, logs.NaT), cmp.Or(s.AgentsAt, logs.NaT)
	f := &logs.File{Thread: logs.Thread{Tool: tool, ThreadID: id, SessionID: logs.Some(id), Source: logs.Some(source), Cwd: logs.Some("/nowhere/trail-planner"), // privacy-ok: made-up path
		Entrypoint: logs.Some("cli"), Originator: logs.Some("codex-tui"), TypedPrompts: 1, Start: start, End: end},
		Setup: &s, Steps: []logs.Step{{TS: end, Model: logs.Some("claude-opus-5-5"), Uncached: 10}}}
	if human {
		f.Turns = []logs.Turn{{TS: end, Kind: "human", Text: "please do it"}}
	}
	return f
}

// unusedSkills are the skills each tool's row calls unused.
func unusedSkills(t *testing.T, files []*logs.File, now time.Time) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, x := range setupOf(t, &driftOpts{}, files, now) {
		if x.Idle != nil {
			var names []string
			for _, g := range x.Idle.Groups {
				names = append(names, g.Names...)
			}
			slices.Sort(names)
			out[x.Tool] = strings.Join(names, ",")
		}
	}
	return out
}

var cmpNow = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

// emptyHome is a home with empty Claude Code and Codex log folders and settings of its own, its dates in UTC.
func emptyHome(t *testing.T) string {
	t.Helper()
	old := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = old })
	tmp := t.TempDir()
	for env, dir := range map[string]string{"LEEWAY_CLAUDE_DIR": "claude", "LEEWAY_CODEX_DIR": "codex", "CLAUDE_CONFIG_DIR": "claude-home", "CODEX_HOME": "codex-home",
		"LEEWAY_CONFIG": "config", "LEEWAY_CACHE": "cache"} {
		t.Setenv(env, filepath.Join(tmp, dir))
	}
	for _, dir := range []string{"claude", "codex"} {
		if err := os.Mkdir(filepath.Join(tmp, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return tmp
}

// claudeSettings writes Claude Code's settings.json and dates it.
func claudeSettings(t *testing.T, tmp, body string, changed time.Time) {
	t.Helper()
	writeFile(t, filepath.Join(tmp, "claude-home", "settings.json"), body, changed)
}

// cmpEnv is an empty home with made-up Claude Code sessions, one per day offset given (days before cmpNow), each file
// modified at its last turn, as Claude Code leaves it.
func cmpEnv(t *testing.T, days ...int) string {
	t.Helper()
	tmp := emptyHome(t)
	t.Setenv("LEEWAY_NOW", cmpNow.Format(time.RFC3339))
	for i, d := range days {
		writeSession(t, filepath.Join(tmp, "claude"), "cmp", i+1, cmpNow.AddDate(0, 0, -d), "Rename the helper.", 100000, 0)
	}
	return tmp
}

// runCompare is what `report` does for the comparison, on the made-up logs, of a window this long.
func runCompare(t *testing.T, o *driftOpts, window time.Duration) *report.Compare {
	t.Helper()
	o.store = &compareStore{errw: io.Discard}
	since := cmpNow.Add(-window)
	x, tb, err := leakReports(&o.logOpts, since, cmpNow, true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return compareWithPrevious(o, tb, x, nil, since, cmpNow, nil, nil)
}

func aggOf(total, leak float64, sessions int) report.Agg {
	return report.Agg{Total: total, Leak: leak, Sessions: sessions, Habits: map[string]float64{}}
}

// writeSession writes the n-th made-up Claude Code session: a request answered with so many output tokens and, when
// again is not 0, a second one after 100 minutes that writes so many tokens to the prompt cache again.
func writeSession(t *testing.T, claudeDir, proj string, n int, at time.Time, text string, output, again int) {
	t.Helper()
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
	body := ""
	turn := func(ts time.Time, text, msg string, cached, output int) {
		for _, l := range []struct{ kind, message string }{
			{"user", fmt.Sprintf(`{"role":"user","content":%q}`, text)},
			{"assistant", fmt.Sprintf(`{"id":"%s%d","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":10,"cache_read_input_tokens":0,"cache_creation_input_tokens":%d,"output_tokens":%d}}`, msg, n, cached, output)},
		} {
			body += fmt.Sprintf(`{"type":%q,"sessionId":%q,"cwd":"/tmp/%s","version":"1.0.80","timestamp":%q,"uuid":"%s-%s","message":%s,"origin":{"kind":"human"}}`+"\n",
				l.kind, id, proj, ts.Format("2006-01-02T15:04:05.000Z"), id, l.kind, l.message)
			ts = ts.Add(10 * time.Second)
		}
	}
	turn(at, text, "m", 4000, output)
	if again > 0 {
		at = at.Add(100 * time.Minute)
		turn(at, "Continue please.", "r", again, 500)
	}
	writeFile(t, filepath.Join(claudeDir, "-tmp-"+proj, id+".jsonl"), body, at.Add(time.Minute))
}

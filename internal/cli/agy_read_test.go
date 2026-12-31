package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// The cost side end to end on the synthetic fixtures. The cache misses are a reference table by gap, outside the leak and
// the rating, and the support is said to be experimental.
func TestAgyCostSide(t *testing.T) {
	agyEnv(t)
	out, _ := mustRun(t, "leak", "--tool", "agy", "--no-archived")
	golden(t, "leak-agy.txt", out)
	for _, lang := range []string{"en", "ko"} {
		dir := t.TempDir()
		md, _, term := reportIn(t, dir, "--tool", "agy", "--lang", lang)
		golden(t, "report-agy."+lang+".md", md)
		golden(t, "report-agy-terminal."+lang+".txt", strings.ReplaceAll(term, dir+string(filepath.Separator), "<reports>/"))
	}
}

// leak --json lists by_tool in the tool table's order, not by name; prices names agy's fallback model and the Gemini
// caching source as it does the others'.
func TestAgyBesideTheOtherTools(t *testing.T) {
	agyEnv(t)
	js, _ := mustRun(t, "leak", "--json", "--since", "3650d")
	if !regexp.MustCompile(`"by_tool": \{[^}]*"claude"[^}]*"codex"[^}]*"agy"`).MatchString(js) {
		t.Errorf("by_tool order: %s", js)
	}
	out, _ := mustRun(t, "prices")
	if !strings.Contains(out, "Codex gpt-6.2-astra, Antigravity CLI gemini-4-neon (and reported)") || !strings.Contains(out, "  https://aistudio.google.com/docs/caching\n") {
		t.Errorf("prices: %s", out)
	}
}

// The Antigravity CLI logs are read whenever their default folder exists, like the other tools' logs, and not at
// all without it; settings.json "agy": false turns that off, and LEEWAY_AGY_DIR and --tool agy still read them.
func TestAgyReadWhenFound(t *testing.T) {
	fixtureEnv(t)
	_, errs, rc := run(t, "leak")
	if rc != 0 || strings.Contains(errs, "Antigravity") {
		t.Fatalf("no agy folder: rc %d %s", rc, errs)
	}
	agyHome(t, 2)
	out, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, "Read Antigravity CLI logs: "+config.AgyStandardDir()) || !strings.Contains(out, "Antigravity CLI") {
		t.Fatalf("found: rc %d %s %s", rc, out, errs)
	}
	writeSettings(t, `{"agy": false}`)
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity") {
		t.Errorf("\"agy\": false still read it: %s", errs)
	}
	if _, errs, _ = run(t, "leak", "--tool", "agy"); !strings.Contains(errs, "Read Antigravity CLI logs") {
		t.Errorf("--tool agy with \"agy\": false: %s", errs)
	}
	t.Setenv("LEEWAY_AGY_DIR", agyFixture())
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity CLI logs") {
		t.Errorf("LEEWAY_AGY_DIR with \"agy\": false still read it: %s", errs)
	}
}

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

// Conversations agy saved in Orca's homes are read with the standard folder's, said in one line for all homes;
// "agy": false turns them off with it, and a folder the user names is read instead of all of them.
func TestAgyOrcaHomesRead(t *testing.T) {
	fixtureEnv(t)
	now := config.Now()
	old, recent := now.Add(-9*24*time.Hour), now.Add(-24*time.Hour)
	copyFixture(t, orcaBrain(orcaHome1), agyConv(1), old)
	copyFixture(t, orcaBrain(orcaHome2), agyConv(2), recent)
	orca := "Read Antigravity CLI logs: " + config.AgyOrcaPattern() + " (2 session files, 2 touched in this window)"
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, orca) || strings.Count(errs, "Antigravity") != 1 {
		t.Fatalf("without the standard folder: rc %d %s", rc, errs)
	}
	std := agyHome(t, 3)
	_, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, orca) || !strings.Contains(errs, "Read Antigravity CLI logs: "+std+" (3 session files") {
		t.Fatalf("with the standard folder: rc %d %s", rc, errs)
	}
	o := logOpts{tool: "agy", cache: t.TempDir()}
	tb, err := loadTables(&o, now.Add(-30*24*time.Hour), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(agyThreads(tb)); n != 5 || tb.OldestAgy != old.UnixNano() { // not the last folder's: the oldest of all
		t.Errorf("%d conversations, oldest %v", n, time.Unix(0, tb.OldestAgy).UTC())
	}
	fix := agyFixture()
	if _, errs, _ = run(t, "leak", "--agy-dir", fix); !strings.Contains(errs, "logs: "+fix) || strings.Count(errs, "Read Antigravity") != 1 {
		t.Errorf("--agy-dir: %s", errs)
	}
	writeSettings(t, `{"agy": false}`)
	if _, errs, _ = run(t, "leak"); strings.Contains(errs, "Antigravity") {
		t.Errorf("\"agy\": false: %s", errs)
	}
}

// shutFolder takes away the permission to read a folder until the test ends.
func shutFolder(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("this user reads folders without permission (Windows, root)")
	}
}

// An Orca home that cannot be read is said and skipped; the others are read.
func TestAgyOrcaHomeUnreadable(t *testing.T) {
	fixtureEnv(t)
	recent := config.Now().Add(-24 * time.Hour)
	copyFixture(t, orcaBrain(orcaHome1), agyConv(1), recent)
	copyFixture(t, orcaBrain(orcaHome2), agyConv(2), recent)
	shut := filepath.Dir(orcaBrain(orcaHome1))
	shutFolder(t, shut)
	_, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, "The Antigravity CLI log folder "+orcaBrain(orcaHome1)+" cannot be read") ||
		!strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files, 1 touched") {
		t.Errorf("rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "leak", "--tool", "claude"); rc != 0 || strings.Contains(errs, "Antigravity") {
		t.Errorf("--tool claude: rc %d %s", rc, errs)
	}
}

// Neither an unreadable standard folder nor an unreadable list of Orca homes stops a check of the other tools; the
// list is said.
func TestAgyDefaultFoldersUnreadable(t *testing.T) {
	fixtureEnv(t)
	agyHome(t, 1)
	copyFixture(t, orcaBrain(orcaHome1), agyConv(1), config.Now())
	gemini, root := filepath.Join(os.Getenv("HOME"), ".gemini"), filepath.Dir(filepath.Dir(config.AgyOrcaPattern()))
	shutFolder(t, gemini)
	shutFolder(t, root)
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, "The Antigravity CLI log folder "+root+" cannot be read") {
		t.Errorf("rc %d %s", rc, errs)
	}
	if out, _, _ := run(t, "privacy"); !strings.Contains(out, "(0 found now") {
		t.Errorf("the list counted as a home: %s", out)
	}
	// asked for, the standard folder's error is not hidden by an Orca home that can be read
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, errs, rc := run(t, "leak", "--tool", "agy"); rc != 1 || !strings.Contains(errs, "The Antigravity CLI log folder "+config.AgyStandardDir()+" cannot be read") {
		t.Errorf("--tool agy: rc %d %s", rc, errs)
	}
}

// With no Antigravity CLI folder found, --tool agy says where it looked; a folder the user named that is missing is
// an error, however it was named.
func TestAgyFolderMissing(t *testing.T) {
	fixtureEnv(t)
	for _, cmd := range [][]string{{"leak"}, {"drift", "--dry-run"}} {
		if _, errs, rc := run(t, append(cmd, "--tool", "agy")...); rc != 1 || !strings.Contains(errs, "No Antigravity CLI logs at "+config.AgyStandardDir()) {
			t.Errorf("%s --tool agy: rc %d %s", cmd[0], rc, errs)
		}
		none := filepath.Join(t.TempDir(), "none")
		want := "The Antigravity CLI log folder " + none + " does not exist"
		check := func(how string, args ...string) {
			t.Helper()
			if _, errs, rc := run(t, append(cmd, args...)...); rc != 1 || !strings.Contains(errs, want) {
				t.Errorf("%s, %s: rc %d %s", cmd[0], how, rc, errs)
			}
		}
		check("flag", "--agy-dir", none)
		t.Setenv("LEEWAY_AGY_DIR", none)
		check("environment")
		t.Setenv("LEEWAY_AGY_DIR", "")
		writeSettings(t, `{"agy_dir": "`+filepath.ToSlash(none)+`"}`)
		want = "The Antigravity CLI log folder " + filepath.ToSlash(none) + " does not exist"
		check("settings")
		writeSettings(t, `{}`)
	}
}

// A transcript in one of Orca's homes that is a symbolic link, or lies behind one, is not read: Leeway found the
// folder by itself, and the link may lead to any file.
func TestAgyOrcaLinkedTranscriptNotRead(t *testing.T) {
	fixtureEnv(t)
	recent := config.Now().Add(-24 * time.Hour)
	copyFixture(t, orcaBrain(orcaHome1), agyConv(1), recent)
	copyFixture(t, orcaBrain(orcaHome2), agyConv(2), recent)
	outside := filepath.Join(t.TempDir(), "conv")
	move := func(from, to string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(to), 0o755)
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	move(filepath.Join(orcaBrain(orcaHome2), agyConv(2)), outside)
	link := func(to, at string) {
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Skip("no symbolic links here: ", err)
		}
	}
	link(outside, filepath.Join(orcaBrain(orcaHome2), agyConv(2)))
	link(agyTranscript(filepath.Dir(outside), "conv"), agyTranscript(orcaBrain(orcaHome2), agyConv(3)))
	if _, errs, rc := run(t, "leak"); rc != 0 || !strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files, 1 touched") || !strings.Contains(errs, "2 subfolders could not be read") {
		t.Errorf("rc %d %s", rc, errs)
	}
	// the whole folder of an Orca home behind a link
	brain := orcaBrain(orcaHome1)
	move(brain, filepath.Join(outside, "brain"))
	link(filepath.Join(outside, "brain"), brain)
	if _, errs, _ := run(t, "leak"); !strings.Contains(errs, config.AgyOrcaPattern()+" (0 session files") {
		t.Errorf("a linked folder: %s", errs)
	}
	// a link that sorts before the real home it leads to does not hide that one
	real := orcaBrain("ffffffffffffffffffffffffffffffff")
	move(filepath.Join(outside, "brain"), real)
	if err := os.Remove(brain); err != nil {
		t.Fatal(err)
	}
	link(real, brain)
	if _, errs, _ := run(t, "leak"); !strings.Contains(errs, config.AgyOrcaPattern()+" (1 session files") {
		t.Errorf("a link beside the real folder: %s", errs)
	}
}

// privacy names both places, read or not, and only the folder the user chose when there is one.
func TestAgyOrcaPrivacy(t *testing.T) {
	fixtureEnv(t)
	std, orca := config.AgyStandardDir(), config.AgyOrcaPattern()
	for _, lang := range []string{"en", "ko"} {
		if out, _, _ := run(t, "privacy", "--lang", lang); !strings.Contains(out, std) || !strings.Contains(out, orca) {
			t.Errorf("%s, not read: %s", lang, out)
		}
	}
	copyFixture(t, orcaBrain(orcaHome1), agyConv(1), config.Now())
	if out, _, _ := run(t, "privacy"); !strings.Contains(out, std+" and "+orca+", the agy homes of the Orca app (1 found now") {
		t.Errorf("read: %s", out)
	}
	if out, _, _ := run(t, "privacy", "--agy-dir", "chosen"); !strings.Contains(out, "(experimental): chosen\n") || strings.Contains(out, orca) {
		t.Errorf("--agy-dir: %s", out)
	}
}

// Leeway's own judge runs, which agy saves among the user's conversations, are not read as sessions, in the standard
// folder and in an Orca home: by their recorded id, and without it by the judge message and the judge folder. The judge
// log and folder are under --cache.
func TestAgyJudgeRunsAreNoSessions(t *testing.T) {
	agyEnv(t)
	fakeCLIs(t, "agy")
	agyOptIn(t)
	cache := filepath.Join(t.TempDir(), "c")
	mustRun(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache)
	judgeLog := filepath.Join("drift", "agy-judge.jsonl")
	for _, p := range []string{judgeLog, filepath.Join("judge-agy", ".agents", "hooks.json")} {
		if _, err := os.Stat(filepath.Join(cache, p)); err != nil {
			t.Errorf("not under --cache: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("LEEWAY_CACHE"), judgeLog)); err == nil {
		t.Error("judge log written to the default cache too")
	}
	if rs := drift.LoadResults(cache); len(rs) != 1 || rs[0].Get("model").S != "gemini-4-neon-medium" {
		t.Errorf("results: %v", rs)
	}
	t.Setenv("LEEWAY_AGY_DIR", "")
	if ents, err := os.ReadDir(config.AgyStandardDir()); err != nil || len(ents) != 1 {
		t.Fatalf("the fake agy saved no run: %v %v", ents, err)
	}
	copyFixture(t, orcaBrain(orcaHome2), agyConv(2), config.Now()) // one conversation of the user's
	check := func(where string) {
		t.Helper()
		o := logOpts{tool: "agy", cache: cache, refresh: true}
		tb, err := loadTables(&o, config.Now().AddDate(0, 0, -400), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if got := agyThreads(tb); !slices.Equal(got, []string{agyConv(2)}) {
			t.Errorf("%s: %v read", where, got)
		}
	}
	check("the standard folder")
	if err := os.Rename(filepath.Dir(config.AgyStandardDir()), filepath.Dir(orcaBrain(orcaHome1))); err != nil {
		t.Fatal(err)
	}
	check("an Orca home")
	if err := os.Remove(filepath.Join(cache, judgeLog)); err != nil {
		t.Fatal(err)
	}
	check("an Orca home, without the id log")
}

// Through the real log reading: a saved cost record is a baseline only when agy's logs were read over its whole window,
// and then with agy's real spend in it (record 20 sessions, agy 1). The report reads them back to the oldest window a
// record may cover (agyFrom), other callers only as far as their own.
func TestAgyPartOfAnOldRecord(t *testing.T) {
	cmpEnv(t, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 40, 42, 44) // Claude Code logs from 44 days back: a record is needed
	since := cmpNow.AddDate(0, 0, -30)
	back := cmpNow.AddDate(0, 0, -report.CmpMaxAgeDays-31) // as cmdReport sets it
	for _, c := range []struct {
		name     string
		agyFrom  time.Time
		age      int           // days from the record's end to this window
		first    time.Duration // from the record's start to the oldest agy conversation
		compared bool
	}{
		{"a record from before what was read", time.Time{}, 29, 12 * time.Hour, false},
		{"the previous window's record", time.Time{}, 0, 12 * time.Hour, true},
		{"read as far as a record may go", back, 29, 12 * time.Hour, true},
		{"agy logs start after the record does", back, 29, 5 * day, false},
	} {
		tmp := t.TempDir()
		brain, cache := filepath.Join(tmp, "brain"), filepath.Join(tmp, "cache")
		t.Setenv("LEEWAY_AGY_DIR", brain)
		t.Setenv("LEEWAY_CACHE", cache)
		end := since.AddDate(0, 0, -c.age)
		start := end.AddDate(0, 0, -30)
		for n, at := range []time.Time{start.Add(c.first), cmpNow.AddDate(0, 0, -2)} {
			ts := at.Format(time.RFC3339)
			writeFile(t, agyTranscript(brain, agyConv(n)), `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"`+ts+`","content":"<USER_REQUEST>\nfix the bug\n</USER_REQUEST>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+ts+`","model":"gemini-4-neon-high","input_tokens":2000000,"cache_read_tokens":0,"output_tokens":10000,"content":"done"}
`, at)
		}
		o := &driftOpts{}
		o.agyFrom = c.agyFrom
		if err := saveSnapshots(cache, snapSources(&o.logOpts), start, end, 720, map[string]report.Agg{"claude": aggOf(200, 20, 20)}); err != nil {
			t.Fatal(err)
		}
		cmp := runCompare(t, o, 30*day)
		if c.compared && (cmp.Cost == nil || cmp.Cost.NPrv != 21) || !c.compared && (cmp.Cost != nil || cmp.CostWhy != "cmp_why_cost_agy") {
			t.Errorf("%s: %+v %+v", c.name, cmp, cmp.Cost)
		}
	}
}

// The line after the header "[slash command]" is the user's own words and Leeway's "[skill]" marker follows under the
// request, also after a request ending in a blank line: a quote of the request verifies, and one of the marker or of a
// header tag, which are in no location, does not.
func TestAgyMarkerLayout(t *testing.T) {
	tmp := agyEnv(t)
	brain := filepath.Join(tmp, "brain")
	writeFile(t, agyTranscript(brain, agyConv(1)), `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-10T09:10:40Z","content":"<USER_REQUEST>\n/commit-helper commit what changed\n\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/commit-helper is a [Slash Command]:\n<SKILL>The user requested you read and use the \"commit-helper\" skill. The path to the skill file is:\n/workspace/.agents/skills/commit-helper/SKILL.md</SKILL>\n</ADDITIONAL_METADATA>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-10T09:10:50Z","model":"gemini-4-neon-high","input_tokens":10,"cache_read_tokens":0,"output_tokens":5,"content":"Committed."}
{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-10T09:11:40Z","content":"<USER_REQUEST>\nthanks\n</USER_REQUEST>"}
`) // with a typed request: a session with only a slash command is not selected
	since := config.Now().AddDate(0, 0, -30)
	o := logOpts{tool: "agy", agyDir: brain, noArchived: true}
	tb, err := loadTables(&o, since, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := loadRubric(&driftOpts{})
	if err != nil {
		t.Fatal(err)
	}
	items := drift.Prepare(drift.NewRenderer(tb), drift.Select(tb, since, config.Now(), nil, "", true, 0), rb, map[string]string{"agy": "claude:opus"}, false, config.Now())
	if len(items) != 1 {
		t.Fatalf("items %d", len(items))
	}
	it := items[0]
	if !strings.Contains(it.Body, "[U1] [slash command] /commit-helper commit what changed\n[skill] commit-helper\n") {
		t.Fatalf("layout:\n%s", it.Body)
	}
	check := func(q string) float64 {
		out, _ := py.Loads(`{"events":[{"loc":"U1","evidence":[{"loc":"U1","quote":` + py.Dumps(py.String(q)) + `}]}]}`)
		v := drift.Verify(out, it.Locs)
		n, _ := v.Get("bad_quotes").Num()
		return n
	}
	if check("/commit-helper commit what changed") != 0 {
		t.Error("a quote of the request does not verify")
	}
	if check("[skill] commit-helper") != 1 {
		t.Error("the marker line, which Leeway adds, passes for the user's words")
	}
	if check("[slash command] [skill] commit-helper") != 1 {
		t.Error("a header tag is not part of the location")
	}
}

// agySwitch is an Antigravity CLI conversation whose model changes without the user switching: Orchestrator hands
// steps from the planner (Gemini 4 Neon) to the executor (Gemini 4 Hydrogen) and back within one response, then
// /effort low moves to another model variant. No step reads the cache, so every later response re-processes the
// prefix it already sent.
var agySwitch = []string{
	`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T09:00:00.000Z","content":"<USER_REQUEST>\nAdd input validation to the signup form and run the tests.\n</USER_REQUEST>"}`,
	`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:05.000Z","model":"gemini-4-neon-high","input_tokens":40000,"cache_read_tokens":0,"output_tokens":300,"tool_calls":[{"name":"read_file","args":{"Path":"/workspace/signup/form.ts"}}]}`,
	`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-15T09:00:06.000Z","content":"Showing lines 1-40 of 40"}`,
	`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:10.000Z","model":"gemini-4-hydrogen-tiered-high","input_tokens":41000,"cache_read_tokens":0,"output_tokens":400,"tool_calls":[{"name":"run_command","args":{"CommandLine":"npm test","WaitMsBeforeAsync":5000,"toolSummary":"run"}}]}`,
	`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-15T09:00:12.000Z","content":"Command exited with code 0.\nCommand output:\nok"}`,
	`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:15.000Z","model":"gemini-4-neon-high","input_tokens":42000,"cache_read_tokens":0,"output_tokens":350,"content":"Done; the tests pass."}`,
	`{"step_index":6,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T09:01:00.000Z","content":"<USER_REQUEST>\n/effort low\n</USER_REQUEST>"}`,
	`{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:01:05.000Z","model":"gemini-4-neon-low","input_tokens":43000,"cache_read_tokens":0,"output_tokens":200,"content":"Ok."}`,
}

// A model or effort change in an Antigravity CLI conversation is not counted as the user's switch mid-session
// (mid_switch): agy logs no switch event and its re-processing is never a reset, so the amount goes only to the
// reference table by gap, outside the leak, the habits and the fixes, and no "pick the model first" card appears.
func TestAgyModelChangeIsNotMidSwitch(t *testing.T) {
	fixtureEnv(t)
	brain := t.TempDir()
	writeFile(t, agyTranscript(brain, agyConv(1)), strings.Join(agySwitch, "\n")+"\n")
	t.Setenv("LEEWAY_AGY_DIR", brain)
	out, _ := mustRun(t, "leak", "--tool", "agy", "--no-archived", "--json")
	var R struct {
		Total  float64 `json:"total_usd"`
		Leak   float64 `json:"leak_usd"`
		Causes []struct {
			Cause string
			USD   float64
		}
		Habits []struct {
			Habit string
			USD   float64
		}
		Info struct {
			Gaps []struct {
				Gap string
				USD float64
			} `json:"agy_cache_gaps"`
		}
	}
	if err := json.Unmarshal([]byte(out), &R); err != nil {
		t.Fatal(err)
	}
	if R.Total <= 0 || R.Leak != 0 {
		t.Errorf("spend %v, leak %v: the re-processing after a model change must stay out of the leak", R.Total, R.Leak)
	}
	for _, c := range R.Causes {
		if c.USD != 0 {
			t.Errorf("cause %s: %v", c.Cause, c.USD)
		}
	}
	for _, h := range R.Habits {
		if h.USD != 0 {
			t.Errorf("habit %s: %v", h.Habit, h.USD)
		}
	}
	if len(R.Info.Gaps) != 3 || R.Info.Gaps[0].Gap != "short" || R.Info.Gaps[0].USD <= 0 {
		t.Errorf("gaps %+v: the re-processing belongs in the table by gap", R.Info.Gaps)
	}
	for _, lang := range []string{"en", "ko"} {
		_, html, term := reportOf(t, "--tool", "agy", "--lang", lang)
		for _, bad := range []string{"Pick the model", "모델은 시작할 때", "f-leak-mid-switch", "leak-mid-switch"} {
			if strings.Contains(html+term, bad) {
				t.Errorf("%s: %q in the report", lang, bad)
			}
		}
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

func TestMain(m *testing.M) {
	drift.AgyTranscriptPoll = 10 * time.Millisecond // the fake agy saves its transcript before it ends
	testfake.QuickExit()
	base := filepath.Base(os.Args[0])
	if strings.HasPrefix(base, "agy") && (os.Getenv("LEEWAY_FAKE_MODE") == "agy-cli" || os.Getenv("LEEWAY_FAKE_BY_NAME") != "") { // a fake agy on PATH
		os.Exit(testfake.Main("agy-cli"))
	}
	if strings.HasPrefix(base, "codex") && os.Getenv("LEEWAY_FAKE_BY_NAME") != "" { // a fake codex next to a fake agy
		os.Exit(testfake.Main("codex-cli"))
	}
	for _, a := range os.Args[1:] {
		if a == "-fake-judge" { // a judge started by a CLI under test
			os.Exit(testfake.Main(os.Getenv("LEEWAY_FAKE_MODE")))
		}
	}
	if args := os.Getenv("LEEWAY_CLI_ARGS"); args != "" { // the CLI itself, run as a child process
		os.Exit(Main(strings.Fields(args), os.Stdout, os.Stderr))
	}
	if mode := os.Getenv("LEEWAY_FAKE_MODE"); mode != "" {
		os.Exit(testfake.Main(mode))
	}
	// a home of its own for every test: the Antigravity CLI folder is read whenever it exists, and this computer's
	// must not be (a test that needs a home sets its own)
	home, err := os.MkdirTemp("", "leeway-test-home-")
	if err == nil {
		os.Setenv("HOME", home)
		os.Setenv("USERPROFILE", home)
		os.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
		os.Unsetenv("XDG_CONFIG_HOME")
	}
	rc := m.Run()
	if err == nil {
		os.RemoveAll(home)
	}
	os.Exit(rc)
}

// fixedJudge is the Claude judge of the stored outputs, so that a newer preferred model does not change them.
const fixedJudge = "claude=claude-opus-5-5"

func TestLeakCommand(t *testing.T) {
	fixtureEnv(t)
	out, errs, rc := run(t, "leak")
	if rc != 0 || !strings.HasPrefix(out, readFile(t, testfake.GoldenPath("leak_noprev.txt"))) {
		t.Fatalf("rc %d, stderr %s\n%s", rc, errs, out)
	}
	// the cached second run gives the same text
	if out2, _, _ := run(t, "leak"); out2 != out {
		t.Error("cached run differs")
	}
	js, _, rc := run(t, "leak", "--json")
	if rc != 0 || !strings.Contains(js, `"currency": "USD (API list-price equivalent)"`) {
		t.Fatalf("json: rc %d", rc)
	}
}

func TestDriftAndReportCommands(t *testing.T) {
	tmp := fixtureEnv(t)
	_, errs, rc := run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run")
	if rc != 0 || !strings.Contains(errs, readFile(t, testfake.GoldenPath("drift_estimate.txt"))[:40]) || !strings.Contains(errs, "--dry-run") {
		t.Fatalf("dry run: rc %d\n%s", rc, errs)
	}
	out, errs, rc := run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--yes", "--concurrency", "1")
	if rc != 0 || !strings.Contains(errs, "9 checked") || !strings.Contains(out, "In-depth check: 9 sessions") {
		t.Fatalf("drift: rc %d\n%s\n%s", rc, errs, out)
	}
	_, errs, _ = run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run")
	if !strings.Contains(errs, "9 sessions already checked are skipped") {
		t.Errorf("resume: %s", errs)
	}
	for _, lang := range []string{"en", "ko"} {
		// (rc is 1: the two sessions whose judgment did not parse are judged again and fail again)
		out, _, _ := run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--yes", "--refresh", "--lang", lang)
		if i := strings.Index(out, "\n\n"); i < 0 {
			t.Fatalf("drift summary: %s", out)
		} else {
			golden(t, "drift-terminal."+lang+".txt", out[i+2:])
		}
		out, _, rc := run(t, "leak", "--lang", lang)
		if i := strings.LastIndex(out, "\n\n"); rc != 0 || i < 0 {
			t.Fatalf("leak: %d %s", rc, out)
		} else {
			golden(t, "leak-cards."+lang+".txt", out[i+2:])
		}
		reportGolden(t, "report", lang, "--include-auto")
	}
	// the themed state: a stored grouping (hand-written, the shape drift.GroupAll stores) over the fixture sessions
	themed := `{"tool": "claude", "tier": "claude:opus", "group_version": "` + drift.GroupVersion + `", "input_hash": "fixture", "n_events": 5, "error": null, "ts": 9e9,` +
		` "themes": [{"tool": "claude", "label": "Keep existing tables as they are", "events": ["claude:00000000-0000-4000-8000-000000000101#0",` +
		` "claude:00000000-0000-4000-8000-000000000102#0", "claude:00000000-0000-4000-8000-000000000103#0"], "sessions": [], "n_sessions": 3,` +
		` "draft_rule": "Do not change or remove existing tables unless I ask you to edit them."}], "dropped": []}` + "\n"
	gp := drift.GroupsPath(filepath.Join(tmp, "cache"))
	writeFile(t, gp, readFile(t, gp)+themed)
	for _, lang := range []string{"en", "ko"} {
		const theme = `class="bq theme"`
		if html := reportGolden(t, "report-themed", lang, "--include-auto"); !strings.Contains(html, theme) {
			t.Error("the themed report shows no theme")
		}
		if _, html, _ := reportOf(t, "--include-auto", "--lang", lang, "--grouping", "claude=off"); strings.Contains(html, theme) {
			t.Error("themes shown from a tool whose grouping is off")
		}
	}
}

func TestSinceAndModels(t *testing.T) {
	now := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{"30d": 720 * time.Hour, " 2w ": 336 * time.Hour, "12h": 12 * time.Hour, "36500d": 876000 * time.Hour} {
		got, err := parseSince(in, now)
		if err != nil || now.Sub(got) != want {
			t.Errorf("parseSince(%q) = %v %v", in, got, err)
		}
	}
	for _, s := range []string{"3m", "0d", "200000d", "99999999999999999999d", "5300w"} { // the last ones would overflow into a future window
		if got, err := parseSince(s, now); err == nil {
			t.Errorf("%s accepted: %v", s, got)
		}
	}
	m := parseModels("claude=sonnet, codex=codex:gpt-6-luna")
	if m["claude"] != "claude:sonnet" || m["codex"] != "codex:gpt-6-luna" {
		t.Errorf("parseModels = %v", m)
	}
}

// Missing, mistyped or unreadable folders are errors; files outside the window get a hint.
func TestNothingFoundIsNotNothingLeaked(t *testing.T) {
	tmp := fixtureEnv(t)
	_, errs, rc := run(t, "leak", "--claude-dir", filepath.Join(tmp, "typo"), "--codex-dir", filepath.Join(tmp, "typo2"))
	if rc == 0 || !strings.Contains(errs, "does not exist") {
		t.Errorf("mistyped folders: rc %d\n%s", rc, errs)
	}
	empty := filepath.Join(tmp, "empty")
	_ = os.MkdirAll(empty, 0o755)
	if _, errs, rc = run(t, "leak", "--claude-dir", empty, "--codex-dir", empty); rc == 0 || !strings.Contains(errs, "No Claude Code, Codex or Antigravity CLI session files") {
		t.Errorf("empty folders: rc %d\n%s", rc, errs)
	}
	t.Setenv("LEEWAY_NOW", "2026-11-20T00:00:00Z") // the fixtures' sessions are older than this window
	out, errs, rc := run(t, "leak")
	if rc != 0 || !strings.Contains(errs, "Read Claude Code logs:") || !strings.Contains(errs, "session files") {
		t.Errorf("folder summary missing: %s", errs)
	}
	if !strings.Contains(out, "no responses in this window") {
		t.Errorf("empty window should say so:\n%s", out)
	}
	if runtime.GOOS != "windows" {
		locked := filepath.Join(tmp, "locked")
		_ = os.MkdirAll(locked, 0o000)
		defer os.Chmod(locked, 0o755)
		if _, errs, rc = run(t, "leak", "--claude-dir", locked, "--tool", "claude"); rc == 0 || !strings.Contains(errs, "cannot be read") {
			t.Errorf("unreadable folder: rc %d\n%s", rc, errs)
		}
	}
}

// rubric --copy-to never overwrites without --force, and --force keeps a backup.
func TestRubricCopyDoesNotOverwrite(t *testing.T) {
	fixtureEnv(t)
	p := filepath.Join(t.TempDir(), "my.md")
	mustRun(t, "rubric", "--copy-to", p)
	writeFile(t, p, "my edits")
	if _, errs, rc := run(t, "rubric", "--copy-to", p); rc == 0 || !strings.Contains(errs, "already exists") {
		t.Errorf("second copy: rc %d %s", rc, errs)
	}
	if readFile(t, p) != "my edits" {
		t.Fatal("edits lost")
	}
	mustRun(t, "rubric", "--copy-to", p, "--force")
	if held := backups(t, p); !slices.Equal(held, []string{"my edits"}) {
		t.Errorf("backups: %q", held)
	}
}

// backups are the contents of a file's backups, sorted.
func backups(t *testing.T, p string) (held []string) {
	t.Helper()
	files, _ := filepath.Glob(p + ".bak-*")
	for _, f := range files {
		held = append(held, readFile(t, f))
	}
	slices.Sort(held)
	return held
}

// A backup name that cannot be looked up (a file name near the 255-byte limit: the backup name is longer) does not
// keep the command looking for another name: it ends, on every system. Where the rename fails (macOS and
// Linux say "file name too long", Windows another error) it says so, exits 1 and leaves the file as it was; where
// the system takes the name, the backup holds the file. A name taken a thousand times over is an error too, and no
// backup is replaced.
func TestRubricBackupNameEnds(t *testing.T) {
	fixtureEnv(t)
	p := filepath.Join(t.TempDir(), strings.Repeat("r", 240)+".md") // 243 bytes
	if err := os.WriteFile(p, []byte("my edits"), 0o644); err != nil {
		t.Skip("this file system does not take a 243-byte name:", err)
	}
	// run directly: a search for a free name that never ended would hang here until go test's own -timeout ends
	// the test binary; this test judges nothing by the clock
	_, errs, rc := run(t, "rubric", "--copy-to", p, "--force")
	switch rc {
	case 1: // the rename failed: its error, and the file untouched
		if !strings.Contains(errs, "rename") {
			t.Errorf("rc 1 without the rename's error: %s", errs)
		}
		if b := readFile(t, p); b != "my edits" {
			t.Errorf("the file was changed: %q", b)
		}
	case 0: // the system took the long name: the edits are in the backup
		if held := backups(t, p); !slices.Equal(held, []string{"my edits"}) {
			t.Errorf("backups: %q", held)
		}
	default:
		t.Errorf("rc %d: %s", rc, errs)
	}
	q := filepath.Join(t.TempDir(), "my.md")
	now := time.Date(2026, 11, 30, 1, 2, 3, 0, time.Local)
	base := q + ".bak-" + now.Format("20060102-150405")
	writeFile(t, base, "taken")
	for i := 2; i <= 1000; i++ {
		writeFile(t, fmt.Sprintf("%s-%d", base, i), "taken")
	}
	if name, err := backupName(q, now); err == nil {
		t.Errorf("every name taken: %q, no error", name)
	}
	_ = os.Remove(base + "-1000") // the last name is looked at too
	if name, err := backupName(q, now); err != nil || name != base+"-1000" {
		t.Errorf("-1000 free: %q %v", name, err)
	}
}

// A second --force in the same second keeps both backups: a backup name already taken is never replaced.
func TestRubricBackupNameTaken(t *testing.T) {
	fixtureEnv(t)
	p := filepath.Join(t.TempDir(), "my.md")
	var taken []string
	for _, edits := range []string{"first edits", "second edits"} {
		writeFile(t, p, edits)
		now := time.Now()
		for _, d := range []time.Duration{0, time.Second} { // the names this run can take, already in use
			n := p + ".bak-" + now.Add(d).Format("20060102-150405")
			if _, err := os.Stat(n); err != nil {
				writeFile(t, n, "taken")
				taken = append(taken, "taken")
			}
		}
		mustRun(t, "rubric", "--copy-to", p, "--force")
	}
	if held := backups(t, p); !slices.Equal(held, append([]string{"first edits", "second edits"}, taken...)) {
		t.Errorf("backups: %q", held)
	}
}

// No judge CLI is an error; a run stopped by failures exits non-zero without an empty summary.
func TestDriftExitsNonZeroWhenNothingCanBeJudged(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("PATH", t.TempDir())
	if _, errs, rc := run(t, "drift", "--include-auto", "--dry-run"); rc == 0 || !strings.Contains(errs, "No judge CLI is available") {
		t.Errorf("no CLI: rc %d\n%s", rc, errs)
	}
	fixtureEnv(t)
	t.Setenv("LEEWAY_FAKE_MODE", "fail")
	out, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--concurrency", "1")
	if rc == 0 || strings.Contains(out, "In-depth check: 0 sessions") || !strings.Contains(errs, "two judge calls failed") {
		t.Errorf("failed run: rc %d\nout %s\nerr %s", rc, out, errs)
	}
}

// The dry run lists the sessions, says what is included and how it is billed, and can write the
// exact judge input to a folder.
func TestDryRunShowsWhatWouldBeSent(t *testing.T) {
	fixtureEnv(t)
	dir := filepath.Join(t.TempDir(), "inputs")
	_, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--dry-run", "--write-inputs", dir)
	if rc != 0 {
		t.Fatalf("rc %d %s", rc, errs)
	}
	for _, want := range []string{"Claude Code", "k tokens", "instruction files", "plan quota on a subscription, money on an API key", "Wrote the exact judge input of 11 sessions", "LEEWAY_JUDGE_CMD is set"} {
		if !strings.Contains(errs, want) {
			t.Errorf("dry run lacks %q:\n%s", want, errs)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	if len(files) != 11 {
		t.Fatalf("%d input files", len(files))
	}
	rb, err := drift.LoadRubric(os.Getenv("LEEWAY_RUBRIC"))
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "system-prompt.md")) != drift.BuildSystem(rb.Body, rb.Settings) {
		t.Error("system prompt written differs from the judge's")
	}
}

// The drift check leads with session counts, judges the 50 most recent sessions unless --max-sessions says
// otherwise, has no dollar limit unless --budget is given, and names the limit that cuts the run.
func TestDriftDefaultsAndPlanMessage(t *testing.T) {
	fixtureEnv(t)
	_, errs, rc := run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "11 sessions in the window; the 11 most recent not checked yet will be checked (one judge call per session)") ||
		strings.Contains(errs, "--budget $") || strings.Contains(errs, "Only the") {
		t.Fatalf("default run: rc %d\n%s", rc, errs)
	}
	if !strings.Contains(errs, "upper estimates for the input") {
		t.Errorf("the estimate is not labelled as an upper estimate:\n%s", errs)
	}
	_, errs, _ = run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run", "--max-sessions", "3")
	if !strings.Contains(errs, "the 3 most recent not checked yet will be checked") || !strings.Contains(errs, "Only the 3 most recent of the 11 sessions not checked yet are taken") || !strings.Contains(errs, "--max-sessions 0 for all 11") {
		t.Errorf("--max-sessions line missing:\n%s", errs)
	}
	for _, n := range []string{"100", "0"} {
		_, errs, _ = run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run", "--max-sessions", n)
		if !strings.Contains(errs, "the 11 most recent not checked yet will be checked") || strings.Contains(errs, "Only the") {
			t.Errorf("--max-sessions %s must take all 11:\n%s", n, errs)
		}
	}
	_, errs, _ = run(t, "drift", "--model", fixedJudge, "--include-auto", "--no-current-instructions", "--dry-run", "--budget", "0.5")
	if !strings.Contains(errs, "--budget $0.50 (API list-price equivalent) stops the run after about ") {
		t.Errorf("budget line missing:\n%s", errs)
	}
	_, errs, _ = run(t, "drift", "-h")
	if !strings.Contains(errs, "(default 50)") || strings.Contains(errs, "(default 30)") {
		t.Errorf("help defaults:\n%s", errs)
	}
}

// --group-only judges nothing and runs the grouping step on stored results; --no-grouping makes no grouping call.
func TestGroupingFlags(t *testing.T) {
	cache := filepath.Join(fixtureEnv(t), "cache")
	if _, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--no-grouping"); rc != 1 && rc != 0 {
		t.Fatalf("drift: %d %s", rc, errs)
	}
	if _, err := os.Stat(drift.GroupsPath(cache)); err == nil {
		t.Fatal("--no-grouping made a grouping call")
	}
	judged := len(drift.LoadResults(cache))
	// from here on the stand-in judge answers every grouping call with an answer that can be read: no themes
	answer := filepath.Join(t.TempDir(), "answer.json")
	writeFile(t, answer, `{"themes": []}`)
	t.Setenv("LEEWAY_FAKE_MODE", "text")
	t.Setenv("LEEWAY_FAKE_TEXT", answer)
	groupOnly := func(args ...string) (errs string, grouped []string) {
		t.Helper()
		_, errs, rc := run(t, append([]string{"drift", "--include-auto", "--no-current-instructions", "--group-only"}, args...)...)
		if rc != 0 {
			t.Errorf("--group-only %v: rc %d\n%s", args, rc, errs)
		}
		for _, g := range drift.LoadGroups(cache) {
			grouped = append(grouped, g.Get("tool").S)
		}
		return errs, grouped
	}
	if errs, grouped := groupOnly("--yes", "--grouping", "claude=off"); !slices.Equal(grouped, []string{"codex"}) || !strings.Contains(errs, "Claude Code off, Codex on") {
		t.Errorf("--grouping claude=off: grouped %v\n%s", grouped, errs)
	}
	// defaults: on for both tools, and the pre-run text says so; the Codex problems are grouped already
	if errs, grouped := groupOnly("--yes"); !slices.Equal(grouped, []string{"codex", "claude"}) || !strings.Contains(errs, "Claude Code on, Codex on") {
		t.Errorf("--group-only with defaults: grouped %v\n%s", grouped, errs)
	}
	// unchanged input: the next run makes no call and asks nothing (without --yes and a terminal, a question ends it with rc 2)
	if errs, grouped := groupOnly(); len(grouped) != 2 || strings.Contains(errs, "Confirmation needed") {
		t.Errorf("second run: grouped %v\n%s", grouped, errs)
	}
	if n := len(drift.LoadResults(cache)); n != judged {
		t.Errorf("--group-only judged %d sessions", n-judged)
	}
	if _, errs, rc := run(t, "drift", "--group-only", "--yes", "--grouping", "all=off"); rc != 0 || !strings.Contains(errs, "Grouping is off for every judged tool") {
		t.Errorf("all off: %d %s", rc, errs)
	}
	if _, errs, rc := run(t, "drift", "--dry-run", "--grouping", "claude=maybe"); rc != 2 || !strings.Contains(errs, "--grouping") {
		t.Errorf("bad --grouping value: %d %s", rc, errs)
	}
	// with --tool claude only Claude Code's problems are grouped, and the left-out Codex sessions are named
	_, errs, _ := run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--tool", "claude", "--no-grouping", "--dry-run")
	if !strings.Contains(errs, "Codex session(s) in the window are not judged") || !strings.Contains(errs, "--tool all") || !strings.Contains(errs, "Sessions in the window: Claude Code") {
		t.Errorf("--tool claude pre-run text:\n%s", errs)
	}
	if _, errs, rc := run(t, "drift", "--tool", "all", "--dry-run", "--include-auto", "--no-current-instructions"); rc != 0 || strings.Contains(errs, "are not judged in this run") {
		t.Errorf("--tool all: %d\n%s", rc, errs)
	}
}

// Grouping runs only for the tools that were judged.
func TestGroupingOnlyForJudgedTools(t *testing.T) {
	tmp := fixtureEnv(t)
	run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--no-grouping")
	run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--group-only", "--tool", "claude", "--grouping", "claude=on")
	g := drift.LoadGroups(filepath.Join(tmp, "cache"))
	if len(g) != 1 || g[0].Get("tool").S != "claude" {
		t.Errorf("grouping records: %d", len(g))
	}
}

// drift and report follow --lang: the Korean dry run has no English interface line left.
func TestDriftDryRunFollowsLang(t *testing.T) {
	fixtureEnv(t)
	_, errs, rc := run(t, "drift", "--dry-run", "--lang", "ko", "--include-auto", "--no-current-instructions")
	if rc != 0 {
		t.Fatalf("rc %d %s", rc, errs)
	}
	for _, want := range []string{"정밀 점검 ·", "이 기간 세션:", "점검 뒤 뜻으로 묶기: Claude Code 켬, Codex 켬", "개인정보:", "--dry-run: 예상만"} {
		if !strings.Contains(errs, want) {
			t.Errorf("Korean dry run lacks %q:\n%s", want, errs)
		}
	}
	for _, bad := range []string{"In-depth check", "Privacy:", "Sessions in the window", "Grouping by meaning", "estimate only", "Read Claude Code logs"} {
		if strings.Contains(errs, bad) {
			t.Errorf("English line %q in the Korean dry run", bad)
		}
	}
	// and the next command in English is English again
	_, errs, _ = run(t, "drift", "--dry-run", "--lang", "en", "--include-auto", "--no-current-instructions")
	if !strings.Contains(errs, "In-depth check ·") || strings.Contains(errs, "이탈 점검") {
		t.Errorf("English after Korean:\n%s", errs)
	}
}

// The dry run ends with how to change the scope (count, period, project), in the user's language; the part from
// the estimate down is a golden file per language.
func TestDryRunEndsWithScopeLine(t *testing.T) {
	fixtureEnv(t)
	for lang, want := range map[string]string{
		"en": "To check fewer or other sessions: --max-sessions N (how many, most recent first), --since 7d (the period), --project <name> (one project).",
		"ko": "범위를 바꾸려면: --max-sessions N(최근 몇 개), --since 7d(기간), --project <이름>(한 프로젝트만).",
	} {
		_, errs, rc := run(t, "drift", "--dry-run", "--lang", lang, "--include-auto", "--no-current-instructions")
		lines := strings.Split(strings.TrimRight(errs, "\n"), "\n")
		if rc != 0 || lines[len(lines)-1] != want {
			t.Errorf("%s: last line %q\n%s", lang, lines[len(lines)-1], errs)
		}
		head := map[string]string{"en": "In-depth check ·", "ko": "정밀 점검 ·"}[lang]
		if i := strings.Index(errs, head); i < 0 {
			t.Errorf("%s: no estimate in\n%s", lang, errs)
		} else {
			golden(t, "drift-dryrun."+lang+".txt", errs[i:])
		}
	}
}

// report: the summary ends with the asked-for tool's sessions that were never judged and the dry run to see them;
// with --tool the other tool's judged results are left out with one line saying how to see them; --json gives the
// counts per tool so an agent can tell "nothing judged" from "judged".
func TestReportSaysWhatIsNotJudged(t *testing.T) {
	fixtureEnv(t)
	// 3 sessions sent; the fixture judge's answer for one of them does not parse, so 2 are judged (rc 1)
	run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--tool", "claude", "--max-sessions", "3")
	for _, lang := range []string{"en", "ko"} {
		want := map[string][2]string{
			"en": {"No in-depth result yet: ", " Claude Code sessions in this period. To see what would be checked (nothing is sent): agent-leeway drift --dry-run --tool claude --since 30d"},
			"ko": {"아직 정밀 점검 결과가 없음: 이 기간의 Claude Code 세션 ", "개. 무엇을 점검할지 보려면(아무것도 보내지 않음): agent-leeway drift --dry-run --tool claude --since 30d"},
		}[lang]
		out, errs, rc := run(t, "report", "--include-auto", "--tool", "claude", "--lang", lang, "--out", filepath.Join(t.TempDir(), "r"))
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		last, cmdLine := lines[len(lines)-1], lines[len(lines)-3]
		ask := map[string]string{"en": "Run the in-depth check on the remaining sessions too and add them to the report's \"did the agent do what you asked\" result? It takes longer than the basic report.",
			"ko": "남은 세션도 정밀 점검해서 리포트의 \"요청대로 했는지\" 결과에 더할까요? 기본 리포트보다 시간이 더 걸립니다."}[lang]
		if rc != 0 || last != ask || !strings.HasPrefix(cmdLine, want[0]) || !strings.HasSuffix(cmdLine, want[1]) {
			t.Errorf("%s: the summary must end with the not-checked line and then line 5, got %q / %q\n%s%s", lang, cmdLine, last, out, errs)
		}
		// codex asked for: nothing of it was judged; the Claude Code results are kept out, with one line
		out, _, _ = run(t, "report", "--include-auto", "--tool", "codex", "--lang", lang, "--out", filepath.Join(t.TempDir(), "r"))
		other := map[string]string{"en": "This report covers Codex only. Left out: 2 Claude Code sessions checked in depth. To see them: agent-leeway report --tool claude",
			"ko": "이 리포트는 Codex만 다룹니다. 정밀 점검한 Claude Code 세션 2개는 뺐습니다. 보려면: agent-leeway report --tool claude"}[lang]
		if !strings.Contains(strings.ReplaceAll(out, "\n", " "), other) || strings.Contains(out, "CLAUDE.md") {
			t.Errorf("%s: --tool codex report:\n%s", lang, out)
		}
		if !strings.Contains(out, "agent-leeway drift --dry-run --tool codex --since 30d") {
			t.Errorf("%s: codex sessions not judged must be offered:\n%s", lang, out)
		}
	}
	out, _, rc := run(t, "report", "--include-auto", "--json", "--out", filepath.Join(t.TempDir(), "r"))
	var v struct {
		HTML      string                    `json:"html"`
		Tools     map[string]map[string]int `json:"tools"`
		NotJudged string                    `json:"not_judged"`
	}
	if strings.Contains(out, "judging_models") || strings.Contains(out, "\"checked\"") {
		t.Errorf("report --json must stay offline and carry no model check: %s", out)
	}
	if err := json.Unmarshal([]byte(out), &v); rc != 0 || err != nil {
		t.Fatalf("--json: %v %s", err, out)
	}
	c, x := v.Tools["claude"], v.Tools["codex"]
	if v.HTML == "" || c["judged"] != 2 || c["unjudged"] != c["sessions"]-2 || x["judged"] != 0 || x["unjudged"] != x["sessions"] || x["sessions"] == 0 ||
		!strings.Contains(v.NotJudged, "agent-leeway drift --dry-run --since 30d") {
		t.Errorf("--json counts: %+v", v)
	}
}

// --max-sessions counts sessions not judged yet: after the 3 most recent are judged, the next run with
// --max-sessions 3 takes the next 3 older ones instead of finding nothing to do; the dry run counts every
// session to judge by project.
func TestMaxSessionsContinuesWithOlder(t *testing.T) {
	fixtureEnv(t)
	run(t, "drift", "--include-auto", "--no-current-instructions", "--yes", "--max-sessions", "3")
	_, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--dry-run", "--max-sessions", "3")
	if rc != 0 || !strings.Contains(errs, "the 3 most recent not checked yet will be checked") || !strings.Contains(errs, "sessions already checked are skipped") ||
		!strings.Contains(errs, "Only the 3 most recent of the ") || !strings.Contains(errs, "By project, all 3 sessions to check: ") {
		t.Errorf("second run:\n%s", errs)
	}
}

// The dry run names the model expected to judge, name only; a missing entry in the account's list is only a
// hint (the checked model is still tried first); an older CLI keeps the checked model and says what updating
// gives; a model refused after approval stops with exit code 4 and the dry-run command for the next model, with
// every option given and without --yes; a model set in settings.json is kept (no automatic choice); when every
// candidate is refused the dry run says so and exits non-zero.
func TestExpectedJudgingModel(t *testing.T) {
	tmp := fixtureEnv(t)
	fakeCLIs(t, "codex")
	dry := func(extra ...string) (string, int) {
		drift.ResetPreflight()
		_, errs, rc := run(t, append([]string{"drift", "--dry-run", "--tool", "codex", "--include-auto", "--no-current-instructions"}, extra...)...)
		return errs, rc
	}
	if e, _ := dry(); !strings.Contains(e, "\nExpected judging model: GPT-6.2 Astra\n") {
		t.Errorf("the line holds only the name:\n%s", e)
	}
	t.Setenv("LEEWAY_FAKE_CATALOG", "no-astra")
	if e, _ := dry(); !strings.Contains(e, "\nExpected judging model: GPT-6.2 Astra\n") {
		t.Errorf("a missing catalog entry is only a hint:\n%s", e)
	}
	t.Setenv("LEEWAY_FAKE_CATALOG", "")
	t.Setenv("LEEWAY_FAKE_CODEX_VERSION", "codex-cli 0.169.0")
	if e, _ := dry(); !strings.Contains(e, "Codex CLI 0.169.0 is older than 0.171.0 and has no catalog entry for GPT-6.2 Astra. It still uses that model, with default settings.") ||
		!strings.Contains(e, "Expected judging model: GPT-6.2 Astra") {
		t.Errorf("older CLI:\n%s", e)
	}
	t.Setenv("LEEWAY_FAKE_CODEX_VERSION", "")
	t.Setenv("LEEWAY_FAKE_CODEX", "refuse")
	drift.ResetPreflight()
	_, errs, rc := run(t, "drift", "--yes", "--tool", "codex", "--include-auto", "--no-current-instructions", "--max-sessions", "2", "--budget", "5", "--concurrency", "2", "--lang", "en")
	cmd := "agent-leeway drift --dry-run --budget 5 --concurrency 2 --include-auto --lang en --max-sessions 2 --no-current-instructions --tool codex --model codex=gpt-6.2-sol"
	if rc != 4 || !strings.Contains(errs, "the judge CLI refused the model GPT-6.2 Astra") || !strings.Contains(errs, "Next model: GPT-6.2 Sol") || !strings.Contains(errs, cmd) {
		t.Errorf("refused model: rc %d\n%s", rc, errs)
	}
	if e, _ := dry(); !strings.Contains(e, "Expected judging model: GPT-6.2 Sol") {
		t.Errorf("the refusal is remembered for this CLI version:\n%s", e)
	}
	// every candidate refused: say so, non-zero, no panic
	drift.MarkUnavailable(filepath.Join(tmp, "cache"), "codex", "codex-cli 0.171.0", "codex:gpt-6.2-sol")
	if e, rc := dry(); rc == 0 || !strings.Contains(e, "No judging model is left to try for Codex sessions") {
		t.Errorf("all refused: rc %d\n%s", rc, e)
	}
	// a judge chosen in settings.json is kept, with its own stored results
	writeSettings(t, `{"judge": {"codex": "codex:gpt-6.1-terra"}}`)
	if e, rc := dry(); rc != 0 || !strings.Contains(e, "Expected judging model: GPT-6.1 Terra") || !strings.Contains(e, "codex:gpt-6.1-terra:") {
		t.Errorf("settings.json judge not kept: rc %d\n%s", rc, e)
	}
}

// privacy follows the language like the other commands: --lang, then settings.json, then LC_ALL / LANG.
func TestPrivacyFollowsLanguage(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LC_ALL", "")
	for _, c := range []struct {
		lang string
		args []string
		ko   bool
	}{
		{"", nil, false},
		{"ko_KR.UTF-8", nil, true},
		{"ko_KR.UTF-8", []string{"--lang", "en"}, false},
		{"", []string{"--lang", "ko"}, true},
	} {
		t.Setenv("LANG", c.lang)
		out, _ := mustRun(t, append([]string{"privacy"}, c.args...)...)
		if ko := strings.HasPrefix(out, "개인정보:") && strings.Contains(out, "\n캐시: "); ko != c.ko {
			t.Errorf("LANG=%q %v: Korean %v\n%.200s", c.lang, c.args, ko, out)
		}
	}
	if _, _, rc := run(t, "privacy", "--lang", "fr"); rc != 2 {
		t.Errorf("--lang fr: rc %d", rc)
	}
}

// A prices.json that cannot be read is said in the user's language, the built-in table used. The table is read
// once per process, so each run is a child process.
func TestPricesWarningInLanguage(t *testing.T) {
	fixtureEnv(t)
	p := config.PricesPath()
	writeFile(t, p, "{not json")
	exe, _ := os.Executable()
	for lang, want := range map[string]string{"en_US.UTF-8": "Warning: " + p + " could not be read (", "ko_KR.UTF-8": "경고: " + p + "를 읽지 못했습니다("} {
		c := exec.Command(exe)
		c.Env = append(os.Environ(), "LEEWAY_CLI_ARGS=prices", "LC_ALL="+lang, "LEEWAY_FAKE_MODE=")
		var out, errs bytes.Buffer
		c.Stdout, c.Stderr = &out, &errs
		if err := c.Run(); err != nil || !strings.Contains(errs.String(), want) || !strings.Contains(out.String(), "Price table (built in)") {
			t.Errorf("%s: %v\n%s", lang, err, errs.String())
		}
	}
}

// LEEWAY_JUDGE_CMD of only spaces counts as unset: the run looks for the judge CLIs as usual (none here, so it
// says so and exits 1) instead of panicking in a judge call. The CLI runs as a child process so a panic would
// end only that.
func TestBlankJudgeCmdIsUnset(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("PATH", "")
	exe, _ := os.Executable()
	c := exec.Command(exe)
	c.Env = append(os.Environ(), "LEEWAY_CLI_ARGS=drift --since 30d --yes --max-sessions 1 --concurrency 1", "LEEWAY_JUDGE_CMD=   ", "LEEWAY_FAKE_MODE=")
	out, err := c.CombinedOutput()
	code := 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	}
	if strings.Contains(string(out), "panic") || code != 1 || !strings.Contains(string(out), "No judge CLI is available") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// The command printed to run again quotes every argument a shell would read as more than text: a project name with
// $(...) is not run when the command is pasted, in a POSIX shell or in PowerShell (where a comma also splits).
func TestFollowUpQuotesArguments(t *testing.T) {
	for _, c := range []struct{ in, posix, ps string }{
		{"30d", "30d", "30d"},
		{"claude=opus,codex=gpt-6.2-astra", "claude=opus,codex=gpt-6.2-astra", "'claude=opus,codex=gpt-6.2-astra'"},
		{"$(touch pwned)", "'$(touch pwned)'", "'$(touch pwned)'"},
		{"`id`", "'`id`'", "'`id`'"},
		{"a;b|c&d", "'a;b|c&d'", "'a;b|c&d'"},
		{"*", "'*'", "'*'"},
		{"my project", "'my project'", "'my project'"},
		{"it's", `'it'\''s'`, "'it''s'"},
		{"~/x", "'~/x'", "'~/x'"},
		{"C:/Users/Bob\u2019s/x", "'C:/Users/Bob\u2019s/x'", "'C:/Users/Bob\u2019\u2019s/x'"},
		{"\u2018a\u201Ab\u201B", "'\u2018a\u201Ab\u201B'", "'\u2018\u2018a\u201A\u201Ab\u201B\u201B'"},
	} {
		if got := argQuote(c.in, "darwin"); got != c.posix {
			t.Errorf("POSIX %q: %s, want %s", c.in, got, c.posix)
		}
		if got := argQuote(c.in, "windows"); got != c.ps {
			t.Errorf("PowerShell %q: %s, want %s", c.in, got, c.ps)
		}
	}
	o := &driftOpts{setFlags: [][2]string{{"project", "$(touch pwned)"}, {"since", "30d"}, {"yes", ""}, {"recheck", ""}}}
	got := followUp(o, "codex=gpt-6.2-sol")
	if !strings.Contains(got, "--project '$(touch pwned)' --since 30d --recheck --model codex=gpt-6.2-sol") || strings.Contains(got, "--yes") {
		t.Errorf("follow-up: %s", got)
	}
	o.setFlags = append(o.setFlags, [2]string{"group-only", ""}, [2]string{"model", "claude=opus"}, [2]string{"rubric", "/x/my rules.md"})
	o.model = "claude=opus"
	if got := recheckCmd(o); got != "agent-leeway drift --dry-run --project '$(touch pwned)' --since 30d --rubric '/x/my rules.md' --model claude=opus --recheck" {
		t.Errorf("the command that judges again: %s", got)
	}
	if got := followUp(o, ""); strings.Contains(got, "--model") {
		t.Errorf("no model to name: %s", got)
	}
}

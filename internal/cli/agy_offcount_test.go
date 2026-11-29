package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

var offCountRE = regexp.MustCompile(`(\d+) Antigravity CLI session\(s\) were not checked`)

// offCount is the number on the line that says Antigravity CLI sessions were not checked (-1 without that line).
func offCount(errs string) int {
	m := offCountRE.FindStringSubmatch(errs)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// reportUnjudged is the report's count of agy sessions not checked yet (report --tool agy --json).
func reportUnjudged(t *testing.T) int {
	t.Helper()
	out, errs, rc := run(t, "report", "--tool", "agy", "--out", t.TempDir(), "--json")
	var v struct {
		Tools map[string]struct{ Unjudged int } `json:"tools"`
	}
	if rc != 0 || json.Unmarshal([]byte(out), &v) != nil {
		t.Fatalf("report --json: rc %d %s %s", rc, out, errs)
	}
	return v.Tools["agy"].Unjudged
}

// With judging off, the line counts only the Antigravity CLI sessions not checked yet, the same number as the
// report's: 30 checked before (as by 0.2.0's agy judge, here by a chosen judge) and 5 new say 5, in a dry run and a
// real run, with --tool agy and --tool all. --recheck counts them all. With none left, neither the line nor the why
// line is shown and the run ends as when nothing is left: "No new sessions to check.", exit 0.
func TestAgyOffCountsUnchecked(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 35))
	if _, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--model", "agy=claude", "--max-sessions", "30"); rc != 0 {
		t.Fatalf("judging 30: rc %d %s", rc, errs)
	}
	if n := reportUnjudged(t); n != 5 {
		t.Fatalf("report: %d not checked, want 5", n)
	}
	for _, args := range [][]string{{"--tool", "agy", "--dry-run"}, {"--tool", "agy", "--yes"}, {"--tool", "all", "--dry-run"}, {"--dry-run"}} {
		_, errs, rc := run(t, append([]string{"drift"}, args...)...)
		if rc != 0 || offCount(errs) != 5 {
			t.Errorf("%v: rc %d, count %d\n%s", args, rc, offCount(errs), errs)
		}
	}
	if _, errs, _ := run(t, "drift", "--tool", "agy", "--dry-run", "--recheck"); offCount(errs) != 35 {
		t.Errorf("--recheck: count %d\n%s", offCount(errs), errs)
	}
	if _, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--model", "agy=claude"); rc != 0 {
		t.Fatalf("judging the rest: rc %d %s", rc, errs)
	}
	if n := reportUnjudged(t); n != 0 {
		t.Fatalf("report: %d not checked, want 0", n)
	}
	t.Cleanup(func() { messages.SetLang("en") })
	for _, lang := range []string{"en", "ko"} {
		messages.SetLang(lang)
		why, nothing := messages.Drift["agy_off_why"], messages.Drift["nothing"]
		for _, mode := range []string{"--dry-run", "--yes"} {
			_, errs, rc := run(t, "drift", "--tool", "agy", mode, "--lang", lang)
			if rc != 0 || offCount(errs) != -1 || strings.Contains(errs, "--model agy=agy") || strings.Contains(errs, why) || !strings.Contains(errs, nothing) {
				t.Errorf("%s %s, all checked: rc %d\n%s", lang, mode, rc, errs)
			}
		}
	}
	// with other sessions to judge, the run goes on without the line
	if _, errs, rc := run(t, "drift", "--dry-run"); rc != 0 || offCount(errs) != -1 || !strings.Contains(errs, "Claude Code") {
		t.Errorf("no --tool, agy all checked: rc %d\n%s", rc, errs)
	}
}

// A missing Claude Code or Codex CLI still ends the check with "no judge CLI" and exit code 1, as before: with
// Antigravity CLI logs read (the off line comes first, and the count names only the other tools' sessions) and
// without them (the output of before). With only Antigravity CLI sessions it ends with exit code 0.
func TestAgyOffMissingCLI(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("PATH", t.TempDir()) // no claude, codex or agy
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	noCLI := regexp.MustCompile(`No judge CLI is available for the (\d+) selected sessions`)
	for _, mode := range []string{"--dry-run", "--yes"} {
		t.Setenv("LEEWAY_AGY_DIR", "")
		_, before, rc := run(t, "drift", "--since", "400d", mode)
		m := noCLI.FindStringSubmatch(before)
		if rc != 1 || m == nil || strings.Contains(before, "Antigravity") {
			t.Fatalf("no agy logs %s: rc %d\n%s", mode, rc, before)
		}
		t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
		for _, tool := range [][]string{nil, {"--tool", "all"}} {
			_, errs, rc := run(t, append([]string{"drift", "--since", "400d", mode}, tool...)...)
			m2 := noCLI.FindStringSubmatch(errs)
			if rc != 1 || m2 == nil || m2[1] != m[1] || offCount(errs) != 1 || strings.Index(errs, m2[0]) < offCountRE.FindStringIndex(errs)[0] {
				t.Errorf("agy logs %v %s: rc %d\n%s", tool, mode, rc, errs)
			}
		}
		// only Antigravity CLI sessions: nothing else waits for a CLI
		t.Setenv("LEEWAY_CLAUDE_DIR", t.TempDir())
		t.Setenv("LEEWAY_CODEX_DIR", t.TempDir())
		_, errs, rc := run(t, "drift", "--since", "400d", mode)
		if rc != 0 || offCount(errs) != 1 || noCLI.MatchString(errs) {
			t.Errorf("agy only %s: rc %d\n%s", mode, rc, errs)
		}
		t.Setenv("LEEWAY_CLAUDE_DIR", repo("testdata", "logs", "claude"))
		t.Setenv("LEEWAY_CODEX_DIR", repo("testdata", "logs", "codex"))
	}
}

// The report's card for Antigravity CLI sessions not checked yet: with judging off it shows the command that
// chooses a way (--model agy=claude, or agy=codex, agy=agy) in the terminal summary, the Markdown and the HTML;
// with a judge chosen in settings.json it shows the usual command. `--model agy=` names no model: off in the JSON.
func TestAgyOffReportCard(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	card := func(lang string) (term, md, html string) {
		t.Helper()
		dir := t.TempDir()
		out, errs, rc := run(t, "report", "--tool", "agy", "--lang", lang, "--out", dir)
		if rc != 0 {
			t.Fatalf("report: rc %d %s", rc, errs)
		}
		read := func(glob string) string {
			f, _ := filepath.Glob(filepath.Join(dir, glob))
			if len(f) != 1 {
				t.Fatalf("files %v", f)
			}
			b, _ := os.ReadFile(f[0])
			return string(b)
		}
		return strings.Join(strings.Fields(out), " "), read("*.md"), read("*.html")
	}
	want := map[string]string{"en": "(or agy=codex, agy=agy)", "ko": "(또는 agy=codex, agy=agy)"}
	for _, lang := range []string{"en", "ko"} {
		term, md, html := card(lang)
		for name, s := range map[string]string{"terminal": term, "markdown": md, "html": html} {
			if !strings.Contains(s, "agent-leeway drift --tool agy --since 30d --model agy=claude") || !strings.Contains(s, want[lang]) {
				t.Errorf("%s %s: no command choosing a way", lang, name)
			}
		}
	}
	writeSettings(t, `{"judge": {"agy": "agy"}}`)
	term, md, html := card("en")
	for name, s := range map[string]string{"terminal": term, "markdown": md, "html": html} {
		if strings.Contains(s, "--model agy=claude") || !strings.Contains(s, "agent-leeway drift --tool agy --since 30d") ||
			!strings.Contains(s, "it shows what it would send and asks first") {
			t.Errorf("chosen in settings, %s: not the usual command", name)
		}
	}
	writeSettings(t, "{}")
	out, _, _ := run(t, "report", "--tool", "agy", "--out", t.TempDir(), "--json", "--model", "agy=")
	if !strings.Contains(out, `"agy_judge": "off"`) {
		t.Errorf("--model agy=: %s", out)
	}
}

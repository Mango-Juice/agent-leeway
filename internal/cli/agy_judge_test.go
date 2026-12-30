package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

// One function says whether Antigravity CLI sessions have a judge, for drift and report --json alike.
func TestAgyJudgeChoice(t *testing.T) {
	fixtureEnv(t)
	for _, c := range []struct {
		model, tier string
		st          agyJudgeState
		choice      string
	}{
		{"", "", agyJudgeOff, "off"},
		{"claude=opus", "", agyJudgeOff, "off"},
		{"agy=", "", agyJudgeNoModel, "off"},
		{"agy=agy:default", "", agyJudgeNoModel, "off"},
		{"agy=claude", "claude", agyJudgeChosen, "claude"},
		{"agy=codex", "codex", agyJudgeChosen, "codex"},
		{"agy=agy", "agy", agyJudgeChosen, "agy"},
		{"agy=gemini-4-neon-high", "agy:gemini-4-neon-high", agyJudgeChosen, "agy"},
	} {
		tier, st := agyJudge(parseModels(c.model))
		if tier != c.tier || st != c.st {
			t.Errorf("--model %q: %q %v, want %q %v", c.model, tier, st, c.tier, c.st)
		}
		if got := agyJudgeChoice(&driftOpts{model: c.model}); got != c.choice {
			t.Errorf("--model %q: report says %q, want %q", c.model, got, c.choice)
		}
	}
}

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

// offLines are the lines a check prints about Antigravity CLI sessions left unjudged because no judge was chosen,
// found with the texts of lang (the language is set back to English when the test ends).
func offLines(t *testing.T, errs string, lang string) []string {
	t.Helper()
	messages.SetLang(lang)
	t.Cleanup(func() { messages.SetLang("en") })
	why := messages.Drift["agy_off_why"]
	var out []string
	for _, l := range strings.Split(errs, "\n") {
		if strings.Contains(l, "--model agy=agy") && strings.Contains(l, "Antigravity CLI") || l == why {
			out = append(out, l)
		}
	}
	return out
}

// By default no Antigravity CLI session is judged and agy is never called: a check with no --tool judges the Codex
// session and says in one line how many agy sessions were not checked and how to turn it on; --tool agy also says
// why, and ends without an error. The dry run and the real run say the same lines, in English and Korean. No line
// of the check note is shown without the choice.
func TestAgyOffByDefault(t *testing.T) {
	agyEnv(t)
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	fakeCLIs(t, "agy", "codex")
	for _, lang := range []string{"en", "ko"} {
		for _, tool := range [][]string{nil, {"--tool", "agy"}, {"--tool", "all"}} {
			var seen [][]string
			for _, mode := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
				drift.ResetPreflight()
				cache := filepath.Join(t.TempDir(), "c")
				args := append(append([]string{"drift", "--since", "400d", "--max-sessions", "0", "--lang", lang, "--cache", cache}, tool...), mode...)
				out, errs, rc := run(t, args...)
				if rc != 0 {
					t.Fatalf("%v: rc %d\n%s\n%s", args, rc, out, errs)
				}
				lines := offLines(t, errs, lang)
				want := 1
				if len(tool) > 0 && tool[1] == "agy" {
					want = 2
				}
				if len(lines) != want || !strings.Contains(lines[0], "1") {
					t.Errorf("%v: off lines %q\n%s", args, lines, errs)
				}
				if harsh(errs) || strings.Contains(errs, "antigravity.google") || strings.Contains(errs, "judged by agy itself") || strings.Contains(errs, "agy가 직접 판정합니다") {
					t.Errorf("%v: agy's notice or consent without the choice:\n%s", args, errs)
				}
				if mode[0] == "--yes" && (len(tool) == 0 || tool[1] == "all") && !strings.Contains(errs, " codex ") {
					t.Errorf("%v: the Codex session was not judged:\n%s", args, errs)
				}
				for _, r := range drift.LoadResults(cache) {
					if r.Get("tool").S == "agy" {
						t.Errorf("%v: an agy session was judged: %v", args, r)
					}
				}
				seen = append(seen, lines)
			}
			if strings.Join(seen[0], "\n") != strings.Join(seen[1], "\n") {
				t.Errorf("%s %v: dry run and run differ:\n%q\n%q", lang, tool, seen[0], seen[1])
			}
		}
	}
	if n := judgeCalls(argv, "agy"); n != 0 {
		t.Errorf("agy called %d time(s) without being chosen", n)
	}
	// "agy": false in settings.json still turns the reading off: no agy line at all
	writeSettings(t, `{"agy": false}`)
	t.Setenv("LEEWAY_AGY_DIR", "")
	if _, errs, rc := run(t, "drift", "--since", "400d", "--dry-run"); rc != 0 || strings.Contains(errs, "Antigravity") {
		t.Errorf("\"agy\": false: rc %d %s", rc, errs)
	}
}

// Choosing agy as the judge, by --model agy=agy or by settings.json "judge", has agy judge: the plan's consent
// line starts with the check sentence (that Leeway runs the installed agy on the user's account, that Google decides
// whether this use is permitted, and the FAQ link), starting with the words both skill copies quote, in the dry run
// and in the run, every time. --model agy=claude still sends them to the Claude judge, without that notice.
func TestAgyChosen(t *testing.T) {
	agyEnv(t)
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	fakeCLIs(t, "agy")
	// the notice word for word; it starts with the words both skill copies quote (internal/install/agy_test.go)
	notice := map[string]string{
		"en": "Check: Leeway runs your installed agy on your account. Whether this use is permitted under Google's terms " +
			"is for Google to decide. https://antigravity.google/docs/faq",
		"ko": "확인: Leeway는 설치된 agy를 내 계정으로 실행합니다. 이 사용이 약관상 허용되는지는 Google이 판단합니다. " +
			"https://antigravity.google/docs/faq",
	}
	consent := map[string]string{"en": "judged by agy itself", "ko": "agy가 직접 판정합니다"}
	hasNotice := func(errs, lang string) bool {
		for _, l := range strings.Split(errs, "\n") {
			// the notice starts the consent line, before the consent text
			if strings.HasPrefix(strings.TrimSpace(l), notice[lang]+" ") && strings.Contains(l, consent[lang]) {
				return true
			}
		}
		return false
	}
	for i, how := range []struct {
		name string
		args []string
		set  string
	}{{"--model", []string{"--model", "agy=agy"}, ""}, {"settings", nil, `{"judge": {"agy": "agy"}}`}} {
		writeSettings(t, how.set+"\n")
		for _, lang := range []string{"en", "ko"} {
			cache := filepath.Join(t.TempDir(), "c")
			for _, mode := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
				drift.ResetPreflight()
				args := append(append([]string{"drift", "--tool", "agy", "--since", "400d", "--lang", lang, "--cache", cache}, how.args...), mode...)
				_, errs, rc := run(t, args...)
				if rc != 0 || !hasNotice(errs, lang) || len(offLines(t, errs, lang)) != 0 || harsh(errs) {
					t.Errorf("%s %v: rc %d, notice %v\n%s", how.name, args, rc, hasNotice(errs, lang), errs)
				}
			}
			agy := 0
			for _, r := range drift.LoadResults(cache) {
				if r.Get("tool").S == "agy" && strings.HasPrefix(r.Get("tier").S, "agy:") {
					agy++
				}
			}
			if agy != 1 {
				t.Errorf("%s %s: %d agy session(s) judged by agy", how.name, lang, agy)
			}
		}
		if n := judgeCalls(argv, "agy"); n != 2*(i+1) {
			t.Errorf("%s: agy called %d time(s) in all", how.name, n)
		}
	}
	writeSettings(t, "{}")
	// agy=claude: the Claude judge (the fixture judge stands in), its own consent line, no check note
	agyEnv(t)
	if _, errs := mustRun(t, "drift", "--tool", "agy", "--model", "agy=claude", "--dry-run", "--lang", "ko"); !strings.Contains(errs, "Anthropic에 보냅니다") || !strings.Contains(errs, "판정을 맡은 공식 CLI") ||
		strings.Contains(errs, "Claude Code 로그를") || strings.Contains(errs, "Codex 로그를") { // --tool agy reads only its own logs
		t.Errorf("agy=claude, ko: %s", errs)
	}
	for _, mode := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
		_, errs, rc := run(t, append([]string{"drift", "--tool", "agy", "--model", "agy=claude"}, mode...)...)
		if rc != 0 || !strings.Contains(errs, "go to Anthropic") || strings.Contains(errs, "antigravity.google") || len(offLines(t, errs, "en")) != 0 {
			t.Errorf("agy=claude %v: rc %d %s", mode, rc, errs)
		}
	}
	recs := drift.LoadResults(os.Getenv("LEEWAY_CACHE"))
	if len(recs) != 1 || recs[0].Get("tool").S != "agy" || !strings.HasPrefix(recs[0].Get("tier").S, "claude:") {
		t.Errorf("agy=claude records: %v", recs)
	}
}

// Claude Code and Codex judging do not change with agy's default: the same sessions are planned, with and without
// the Antigravity CLI logs read.
func TestAgyOffLeavesOthersAlone(t *testing.T) {
	fixtureEnv(t)
	without, _ := planned(t, "--max-sessions", "0")
	t.Setenv("LEEWAY_AGY_DIR", agyFixture())
	with, errs := planned(t, "--max-sessions", "0")
	if len(without) == 0 || strings.Join(without, ",") != strings.Join(with, ",") || len(offLines(t, errs, "en")) != 1 {
		t.Errorf("planned without agy %v, with agy %v\n%s", without, with, errs)
	}
	for _, tool := range []string{"claude", "codex"} {
		_, errs := planned(t, "--tool", tool, "--max-sessions", "0")
		if strings.Contains(errs, "--model agy=agy") || strings.Contains(errs, "antigravity.google") {
			t.Errorf("--tool %s speaks of agy's default:\n%s", tool, errs)
		}
	}
}

// The default number of Antigravity CLI sessions in a check is 30: the limit of a --tool agy run, and a cap on the
// agy sessions in a run of several tools (whose limit stays 50); --max-sessions replaces both.
func TestAgyDefaultLimit(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 32))
	agyOptIn(t)
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "at most 30)") || !strings.Contains(errs, "Only the 30 most recent of the 32 sessions") ||
		!strings.Contains(errs, "the 30 most recent not checked yet will be checked") || !strings.Contains(errs, "They use your agy plan's usage") ||
		!strings.Contains(errs, "The 30 Antigravity CLI session(s) are judged by agy itself") || !strings.Contains(errs, "converted at API list prices") {
		t.Fatalf("--tool agy: rc %d %s", rc, errs)
	}
	_, errs, _ = run(t, "drift", "--tool", "agy", "--dry-run", "--max-sessions", "0")
	if strings.Contains(errs, "most recent of the") || !strings.Contains(errs, "the 32 most recent not checked yet") {
		t.Errorf("--max-sessions 0: %s", errs)
	}
	if _, errs, _ = run(t, "drift", "--tool", "agy", "--dry-run", "--max-sessions", "5"); !strings.Contains(errs, "at most 5)") {
		t.Errorf("--max-sessions 5: %s", errs)
	}
	_, errs, rc = run(t, "drift", "--tool", "all", "--dry-run", "--lang", "ko")
	if rc != 0 || !strings.Contains(errs, "최대 50개") || !strings.Contains(errs, "Antigravity CLI 세션은 아직 점검하지 않은 32개 중 최근 30개만 점검합니다") ||
		!strings.Contains(errs, "이 기간 세션: Claude Code") || !strings.Contains(errs, "· Antigravity CLI 32개") {
		t.Fatalf("--tool all: rc %d %s", rc, errs)
	}
	_, errs, _ = run(t, "drift", "--tool", "all", "--dry-run", "--max-sessions", "40")
	if strings.Contains(errs, "Antigravity CLI sessions: only the") {
		t.Errorf("--max-sessions 40 still capped agy: %s", errs)
	}
}

// With the folder found: a check asked for one tool (as the skill does) leaves the agy sessions out and says how
// many; a check with no --tool judges Claude Code and Codex and says the agy sessions are not checked (off by
// default); with agy chosen as their judge it takes all three tools, agy at most 30 of the 50, with agy's consent line.
func TestAgyFoundDriftScope(t *testing.T) {
	fixtureEnv(t)
	agyHome(t, 32)
	_, errs, rc := run(t, "drift", "--tool", "claude", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "32 Antigravity CLI session(s) in the window are not judged in this run") ||
		strings.Contains(errs, "judged by agy itself") || strings.Contains(errs, "Antigravity CLI trail-planner") {
		t.Fatalf("--tool claude: rc %d %s", rc, errs)
	}
	agyOptIn(t)
	_, errs, rc = run(t, "drift", "--dry-run")
	if rc != 0 || !strings.Contains(errs, "at most 50)") || !strings.Contains(errs, "Antigravity CLI sessions: only the 30 most recent of the 32") ||
		!strings.Contains(errs, "The 30 Antigravity CLI session(s) are judged by agy itself") || !strings.Contains(errs, "use your agy plan's usage") ||
		!strings.Contains(errs, "Sessions in the window: Claude Code 7 · Codex 3 · Antigravity CLI 32") {
		t.Fatalf("no --tool: rc %d %s", rc, errs)
	}
	if !strings.Contains(errs, "The 10 checked with Claude Code and Codex: on a subscription") || !strings.Contains(errs, "The 30 checked by agy use your agy plan's usage") ||
		!strings.Contains(errs, "the agy part, $") {
		t.Errorf("mixed amounts: %s", errs)
	}
	if n := strings.Count(errs, " trail-planner: about "); n != 30 || !strings.Contains(errs, "2 grouping call(s) (Claude Code, Codex)") {
		t.Errorf("the sessions the limit leaves: %d Antigravity CLI sessions listed, want 30: %s", n, errs)
	}
	_, errs, _ = run(t, "drift", "--dry-run", "--lang", "ko")
	if !strings.Contains(errs, "Claude Code와 Codex로 점검하는 10개는 구독이면 요금제 사용량을 쓰고, API 키면 정가로 약 $") ||
		!strings.Contains(errs, "agy가 점검하는 30개는 agy 요금제 사용량을 쓰며, API 정가로 환산하면 약 $") || !strings.Contains(errs, "agy 몫 $") {
		t.Errorf("mixed amounts, ko: %s", errs)
	}
}

// The plan's warning about an older agy names it once ("Antigravity CLI", not "Antigravity CLI CLI").
func TestAgyOlderWarning(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 1))
	fakeCLIs(t, "agy")
	agyOptIn(t)
	t.Setenv("LEEWAY_FAKE_AGY_VERSION", "1.5.0")
	if _, errs, _ := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", t.TempDir()); !strings.Contains(errs, "Antigravity CLI 1.5.0 is older than "+drift.AgyTested) {
		t.Errorf("plan with an older agy CLI: %s", errs)
	}
}

// A quota or credit message from agy stops the check at once, without a retry: nothing is recorded for that call,
// and the run says how to continue (the same handling as a Claude or Codex usage limit).
func TestAgyLimitStops(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 3))
	fakeCLIs(t, "agy")
	agyOptIn(t)
	t.Setenv("LEEWAY_FAKE_AGY_VERSION", drift.AgyTested) // the version the lock-down was checked on: no warning
	if _, errs, _ := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", t.TempDir()); !strings.Contains(errs, "Expected judging model: Gemini 4 Neon Medium\n") ||
		strings.Contains(errs, "is not the version") {
		t.Errorf("plan with the agy CLI: %s", errs)
	}
	t.Setenv("LEEWAY_FAKE_AGY", "credit")
	cache := filepath.Join(t.TempDir(), "c")
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--concurrency", "1", "--cache", cache)
	if rc == 0 || !strings.Contains(out+errs, "usage-limit response; stopped immediately") || !strings.Contains(out+errs, "Run the same command again to continue") {
		t.Fatalf("rc %d\n%s\n%s", rc, out, errs)
	}
	if n := len(drift.LoadResults(cache)); n != 0 {
		t.Errorf("%d results recorded after a limit", n)
	}
	if n := len(drift.AgyJudgeIDs(cache)); n != 1 {
		t.Errorf("%d agy calls made; want 1 (no retry, no further call)", n)
	}
}

// With judging off, the line counts only the Antigravity CLI sessions not checked yet, the same number as the
// report's: 30 checked before (as by 0.2.0's agy judge, here by a chosen judge) and 5 new say 5, in a dry run and a
// real run, with --tool agy and --tool all. --recheck counts them all. With none left, neither the line nor the why
// line is shown and the run ends as when nothing is left: "No new sessions to check.", exit 0.
func TestAgyOffCountsUnchecked(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", agyBrain(t, 35))
	mustRun(t, "drift", "--tool", "agy", "--yes", "--model", "agy=claude", "--max-sessions", "30")
	if n := counts(t, "agy").Unjudged; n != 5 {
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
	mustRun(t, "drift", "--tool", "agy", "--yes", "--model", "agy=claude")
	if n := counts(t, "agy").Unjudged; n != 0 {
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
		t.Setenv("LEEWAY_AGY_DIR", agyFixture())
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

// What stops a check by agy: a model it does not have or answers instead of (nothing is judged with another one on its
// own), a model without its thinking effort, a time limit of nothing.
func TestAgyCheckRefused(t *testing.T) {
	for _, c := range []struct {
		name, env, model string // env: a setting of the fake agy
		args             []string
		rc               int
		want             []string
	}{
		{"answers with another model", "LEEWAY_FAKE_AGY_MODEL=gemini-3-flash", "agy", []string{"--yes", "--no-grouping"}, 4, []string{"agy answered with another model than the one asked for", "--model agy=agy:<model>"}},
		{"does not take the model", "LEEWAY_FAKE_AGY=bad-model", "agy:gemini-4-neon-minimal", []string{"--yes", "--no-grouping"}, 4, []string{"agy did not take the model Gemini 4 Neon Minimal", "--model agy=agy:<model>"}},
		{"no model named", "", "agy:", []string{"--dry-run"}, 2, []string{"names no model"}},
		{"no effort", "", "agy:gemini-4-neon", []string{"--dry-run"}, 2, []string{"has no thinking effort in its name", "--model agy=agy:gemini-4-neon-medium"}},
		{"effort in capitals", "", "agy:Gemini-4-Neon-HIGH", []string{"--dry-run"}, 0, nil},
		{"--timeout 0", "", "agy", []string{"--dry-run", "--timeout", "0"}, 2, []string{"--timeout must be longer than 0"}},
		{"--timeout 0s", "", "agy", []string{"--dry-run", "--timeout", "0s"}, 2, []string{"--timeout must be longer than 0"}},
		{"--timeout below 0", "", "agy", []string{"--dry-run", "--timeout", "-1s"}, 2, []string{"--timeout must be longer than 0"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			agyEnv(t)
			fakeCLIs(t, "agy")
			if name, value, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(name, value)
			}
			_, errs, rc := run(t, append([]string{"drift", "--tool", "agy", "--model", "agy=" + c.model}, c.args...)...)
			if rc != c.rc {
				t.Errorf("rc %d, want %d", rc, c.rc)
			}
			for _, w := range c.want {
				if !strings.Contains(errs, w) {
					t.Errorf("no %q in\n%s", w, errs)
				}
			}
			if strings.Contains(errs, "did not take") && strings.Contains(errs, "answered with another model") {
				t.Errorf("two reasons:\n%s", errs)
			}
		})
	}
}

// In the plan, and --agy-unlock: after a judge run ran a tool, the dry run says agy judging is refused (the
// sessions are not planned); --agy-unlock allows it again.
func TestAgyBlockedPlan(t *testing.T) {
	agyEnv(t)
	fakeCLIs(t, "agy")
	agyOptIn(t)
	cache := filepath.Join(t.TempDir(), "c")
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done")
	if _, _, rc := run(t, "drift", "--tool", "agy", "--yes", "--no-grouping", "--cache", cache); rc == 0 {
		t.Fatal("a tool ran: the check did not fail")
	}
	t.Setenv("LEEWAY_FAKE_AGY", "")
	_, errs, rc := run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache)
	if rc != 2 || !strings.Contains(errs, "agy judging is refused: a tool may have run") || strings.Contains(errs, "judged by agy itself") {
		t.Fatalf("plan after a tool ran: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--agy-unlock", "--cache", cache); rc != 2 || !strings.Contains(errs, "not used with --dry-run") {
		t.Fatalf("--agy-unlock with --dry-run: rc %d %s", rc, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache); rc != 2 {
		t.Fatalf("refused --agy-unlock --dry-run released anyway: rc %d %s", rc, errs)
	}
	out, errs, rc := run(t, "drift", "--tool", "agy", "--yes", "--agy-unlock", "--cache", cache)
	if rc != 0 || !strings.Contains(errs, "releases these 1 refusal") || !strings.Contains(errs, "agy judging is allowed again") || strings.Contains(errs, "In-depth check") || out != "" {
		t.Fatalf("--agy-unlock judged too: rc %d %s %s", rc, out, errs)
	}
	if _, errs, rc = run(t, "drift", "--tool", "agy", "--dry-run", "--cache", cache); rc != 0 || strings.Contains(errs, "refused") || !strings.Contains(errs, "judged by agy itself") {
		t.Errorf("after unlocking: rc %d %s", rc, errs)
	}
	// a release that cannot be recorded is not said to be done
	broken := filepath.Join(t.TempDir(), "broken")
	_ = os.MkdirAll(filepath.Join(broken, "drift", "agy-judge.jsonl"), 0o700)
	if _, errs, rc = run(t, "drift", "--agy-unlock", "--cache", broken); rc != 1 || strings.Contains(errs, "allowed again") {
		t.Errorf("unrecorded release: rc %d %s", rc, errs)
	}
}

// The judge log through real command orders (fake agy, one cache): only a real run and --agy-unlock write it;
// --agy-unlock shows and names the refusals it releases, and only those; the order of dry runs, unlocks and real runs
// never brings back a refusal the user released nor releases one never shown.
func TestAgyJudgeLogOrders(t *testing.T) {
	const refused, skipped = "agy judging is refused", "agy judging is skipped in this run"
	const conv, conv2 = "7a9e0000-0000-4000-8000-00000000c071", "7a9e0000-0000-4000-8000-00000000c072"
	dry, real, unlock := []string{"--tool", "agy", "--dry-run"}, []string{"--tool", "agy", "--yes", "--no-grouping"}, []string{"--agy-unlock"}
	setup := func(t *testing.T) (cache, log string) {
		agyEnv(t)
		fakeCLIs(t, "agy")
		agyOptIn(t)
		cache = filepath.Join(t.TempDir(), "c")
		return cache, filepath.Join(cache, "drift", "agy-judge.jsonl")
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	// started records a judge run that used a tool, and has not ended by itself
	started := func(t *testing.T, id, log string, at, deadline time.Duration) {
		t.Helper()
		writeFile(t, agyTranscript(config.AgyStandardDir(), id), `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"/x"}}]}`+"\n")
		stamp := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }
		writeFile(t, log, read(log)+quoted(map[string]string{"at": stamp(at), "conversation_id": id, "tier": "agy:gemini-4-neon-medium",
			"agy_version_before": "1.5.19", "deadline": stamp(deadline), "outcome": "started"})+"\n")
	}
	cut := func(t *testing.T, id, log string) { t.Helper(); started(t, id, log, -time.Hour, -10*time.Minute) }
	drifts := func(cache string, args []string) (string, int) {
		drift.ResetPreflight()
		_, errs, rc := run(t, slices.Concat([]string{"drift", "--cache", cache}, args)...)
		return errs, rc
	}
	// expect runs a check that must end with rc and say these words; with none, that nothing is refused
	expect := func(t *testing.T, cache string, args []string, rc int, words ...string) {
		t.Helper()
		errs, got := drifts(cache, args)
		if got != rc || len(words) == 0 && strings.Contains(errs, "refused") {
			t.Fatalf("%v: rc %d, want %d\n%s", args, got, rc, errs)
		}
		for _, w := range words {
			if !strings.Contains(errs, w) {
				t.Fatalf("%v: no %q in\n%s", args, w, errs)
			}
		}
	}

	type step struct {
		cut, version string // first: a judge run with this id is cut; agy is this version from here on
		args         []string
		rc           int
		words        []string
	}
	for _, c := range []struct {
		name  string
		steps []step
	}{
		{"dry run, unlock, run", []step{
			{cut: conv, args: dry, rc: 2, words: []string{refused, conv}},
			{args: unlock, words: []string{"releases these 1 refusal", conv}},
			{args: real},
			{args: dry}}},
		{"run, unlock, run", []step{
			{cut: conv, args: real, rc: 2, words: []string{refused}},
			{args: unlock},
			{args: real}}},
		{"refused, another agy version, back, unlock", []step{
			{cut: conv, version: "1.5.20", args: dry},
			{version: "1.5.19", args: dry, rc: 2, words: []string{refused}},
			{args: unlock, words: []string{"agy 1.5.19"}},
			{args: dry}}},
		{"nothing to release, then a cut run, unlock, and one cut after it", []step{
			{args: unlock, words: []string{"Nothing to release"}},
			{cut: conv, args: dry, rc: 2, words: []string{refused}},
			{args: unlock},
			{cut: conv2, args: dry, rc: 2, words: []string{refused, conv2}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cache, log := setup(t)
			for _, s := range c.steps {
				if s.cut != "" {
					cut(t, s.cut, log)
				}
				if s.version != "" {
					t.Setenv("LEEWAY_FAKE_AGY_VERSION", s.version)
				}
				before := read(log)
				if s.args[0] == "--agy-unlock" && s.words == nil {
					s.words = []string{"agy judging is allowed again"}
				}
				expect(t, cache, s.args, s.rc, s.words...)
				if slices.Contains(s.args, "--dry-run") && read(log) != before {
					t.Fatalf("a dry run wrote the judge log:\n%s", read(log))
				}
				if slices.Contains(s.args, "--yes") && !strings.Contains(read(log), "failed: cut: ") {
					t.Fatalf("a real run did not record the cut run's end:\n%s", read(log))
				}
			}
		})
	}
	t.Run("two refusals: one unlock shows and releases both", func(t *testing.T) {
		cache, log := setup(t)
		cut(t, conv, log)
		cut(t, conv2, log)
		expect(t, cache, unlock, 0, "releases these 2 refusal", conv, conv2)
		expect(t, cache, dry, 0)
	})
	t.Run("still going: skipped, nothing recorded, unlock has nothing to release", func(t *testing.T) {
		cache, log := setup(t)
		started(t, conv, log, -time.Minute, time.Hour)
		before := read(log)
		deadline := regexp.MustCompile(`"deadline":"([^"]+)"`).FindStringSubmatch(before)[1]
		expect(t, cache, dry, 2, skipped, deadline)
		expect(t, cache, real, 2, skipped, deadline)
		expect(t, cache, unlock, 0, "Nothing to release")
		expect(t, cache, dry, 2, skipped)
		if read(log) != before {
			t.Errorf("the judge log changed:\n%s", read(log))
		}
	})
	t.Run("cut in the default cache, run with another", func(t *testing.T) {
		cache, _ := setup(t)
		inUse := os.Getenv("LEEWAY_CACHE")
		log := filepath.Join(inUse, "drift", "agy-judge.jsonl")
		cut(t, conv, log)
		expect(t, cache, dry, 2, refused)
		expect(t, cache, real, 2, refused)
		if !strings.Contains(read(log), "failed: cut: ") {
			t.Errorf("the closing is not in the default cache's log:\n%s", read(log))
		}
		expect(t, cache, unlock, 0, conv) // an unlock from another cache releases it too
		expect(t, inUse, dry, 0)
	})
	t.Run("an unlock the default cache cannot take", func(t *testing.T) {
		cache, log := setup(t)
		cut(t, conv, log)
		shut := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")
		writeFile(t, shut, "")
		_ = os.Chmod(shut, 0o400)
		expect(t, cache, unlock, 1, "could not be written", "recorded only in")
	})
	t.Run("an unlock this cache cannot take", func(t *testing.T) {
		cache, log := setup(t)
		cut(t, conv, log)
		_ = os.Chmod(log, 0o400)
		expect(t, cache, unlock, 1, "could not be written", "the release holds for every check")
		expect(t, cache, dry, 0) // released for this cache's checks and the default cache's
		expect(t, os.Getenv("LEEWAY_CACHE"), dry, 0)
		expect(t, cache, unlock, 0, "no agy judging refusal is left unreleased")
	})
}

// --agy-unlock lists the refusals it releases by when they happened, then id, whatever order the judge log holds
// them in (judge runs at once write them in the order they ended), and the judge logs it could not write to by path.
func TestAgyUnlockListsInOrder(t *testing.T) {
	fixtureEnv(t)
	cache := filepath.Join(t.TempDir(), "c")
	log, defaultLog := filepath.Join(cache, "drift", "agy-judge.jsonl"), filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")
	writeFile(t, log, `{"at":"2026-11-29T03:00:00Z","conversation_id":"aa-late","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
{"at":"2026-11-29T01:00:00Z","conversation_id":"zz-early","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
{"at":"2026-11-29T01:00:00Z","conversation_id":"mm-early","outcome":"failed: a tool ran","tools_executed":1,"agy_version_before":"1.5.20"}
`)
	writeFile(t, defaultLog, "")
	logs := []string{log, defaultLog}
	slices.Sort(logs)
	for _, p := range logs {
		_ = os.Chmod(p, 0o400)
	}
	for range 10 { // the paths come from a map, whose order changes from run to run
		_, errs, rc := run(t, "drift", "--agy-unlock", "--yes", "--cache", cache)
		at := -1
		for _, want := range []string{"mm-early", "zz-early", "aa-late", logs[0], logs[1]} {
			i := strings.Index(errs, want)
			if rc != 1 || i <= at {
				t.Fatalf("rc %d, %s is missing or out of order:\n%s", rc, want, errs)
			}
			at = i
		}
	}
}

// A judge log that cannot be read leaves agy out of the check, in a dry run and a real run alike, with the same line
// and how to fix it; the other tools' sessions are still judged (a Codex one here). Only a record that cannot be
// written stops the check.
func TestDriftAgyJudgeLogUnreadable(t *testing.T) {
	for _, how := range []string{"a folder in its place", "mode 0"} {
		t.Run(how, func(t *testing.T) {
			fixtureEnv(t)
			t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
			agyOptIn(t)
			argv := filepath.Join(t.TempDir(), "argv")
			t.Setenv("LEEWAY_FAKE_ARGV", argv)
			fakeCLIs(t, "agy", "codex") // no claude: the Claude Code sessions are left out, whatever the order
			agyCalls := func() int { return judgeCalls(argv, "agy") }
			log := filepath.Join(os.Getenv("LEEWAY_CACHE"), "drift", "agy-judge.jsonl")
			readable := func() {
				_ = os.Chmod(log, 0o600)
				if fi, err := os.Stat(log); err == nil && fi.IsDir() {
					_ = os.RemoveAll(log)
				}
				writeFile(t, log, `{"at":"2026-11-29T01:00:00Z","conversation_id":"r1","outcome":"ok"}`+"\n")
			}
			readable()
			if how == "mode 0" { // a permission only POSIX systems keep; the folder case runs everywhere
				_ = os.Chmod(log, 0)
				t.Cleanup(func() { os.Chmod(log, 0o600) })
				if _, err := os.ReadFile(log); err == nil {
					t.Skip("this user or system can read a mode 0 file")
				}
			} else {
				_ = os.Remove(log)
				if err := os.Mkdir(log, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			const line = "a judge log cannot be read"
			// every session is picked (--max-sessions 0), the agy one included
			for _, args := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
				drift.ResetPreflight()
				out, errs, rc := run(t, append([]string{"drift", "--since", "400d", "--max-sessions", "0"}, args...)...)
				if rc != 0 || !strings.Contains(errs, line) || !strings.Contains(errs, "Fix its permissions or move it away") || strings.Contains(errs, "could not be recorded") {
					t.Errorf("%v: rc %d\n%s", args, rc, errs)
				}
				if args[0] == "--yes" && !strings.Contains(errs, " codex proyecto: As intended") {
					t.Errorf("the other tools were not judged:\n%s\n%s", out, errs)
				}
				if n := agyCalls(); n != 0 {
					t.Errorf("%v: agy judged %d time(s)", args, n)
				}
			}
			// the same check with the judge log readable judges the agy session: the count above can see one
			readable()
			drift.ResetPreflight()
			if _, errs, rc := run(t, "drift", "--since", "400d", "--max-sessions", "0", "--yes", "--no-grouping"); rc != 0 || agyCalls() != 1 || !strings.Contains(errs, " agy trail-planner: As intended") {
				t.Errorf("agy did not judge with a readable judge log (%d calls):\n%s", agyCalls(), errs)
			}
		})
	}
}

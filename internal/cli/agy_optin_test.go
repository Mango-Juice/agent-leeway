package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	driftpkg "github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

// agyCallCounter puts a fake agy and a fake codex on PATH (no claude): copies of the test binary, each the fake of
// the CLI it is named after. Every run of them records its argv, so a test can see that agy was never called to judge.
func agyCallCounter(t *testing.T) func() int {
	t.Helper()
	exe, _ := os.Executable()
	src, _ := os.ReadFile(exe)
	bin := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(bin, 0o755)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, c := range []string{"agy", "codex"} {
		if err := os.WriteFile(filepath.Join(bin, c+ext), src, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("LEEWAY_FAKE_BY_NAME", "1")
	t.Setenv("LEEWAY_FAKE_ARGV", argv)
	t.Setenv("LEEWAY_FAKE_MODE", "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	t.Setenv("LEEWAY_FAKE_TEXT", `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`)
	driftpkg.ResetPreflight()
	t.Cleanup(driftpkg.ResetPreflight)
	return func() int { // the judge calls of agy (not --version or --help)
		b, _ := os.ReadFile(argv)
		n := 0
		for _, line := range strings.Split(string(b), "\n") {
			args := strings.Split(line, "\x00")
			if strings.HasPrefix(filepath.Base(args[0]), "agy") && strings.Contains(line, "--output-format") {
				n++
			}
		}
		return n
	}
}

// harsh says whether a screen text uses the words the agy lines leave to the docs (breach, suspension, warning).
func harsh(s string) bool {
	for _, w := range []string{"위반", "정지", "주의", "violat", "breach", "suspen", "Warning: Google", "Note: Google"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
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
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyCalls := agyCallCounter(t)
	for _, lang := range []string{"en", "ko"} {
		for _, tool := range [][]string{nil, {"--tool", "agy"}, {"--tool", "all"}} {
			var seen [][]string
			for _, mode := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
				driftpkg.ResetPreflight()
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
				for _, r := range driftpkg.LoadResults(cache) {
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
	if n := agyCalls(); n != 0 {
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
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	agyCalls := agyCallCounter(t)
	// the notice word for word; it starts with the words both skill copies quote (internal/install/agy_test.go)
	notice := map[string]string{
		"en": "Check: Leeway runs your installed agy on your account. Whether this use is permitted under Google's terms " +
			"is for Google to decide. https://antigravity.google/docs/faq",
		"ko": "확인: Leeway는 설치된 agy를 내 계정으로 실행합니다. 이 사용이 약관상 허용되는지는 Google이 판단합니다. " +
			"https://antigravity.google/docs/faq",
	}
	opening := map[string]string{"en": "Check: Leeway runs your installed agy", "ko": "확인: Leeway는 설치된 agy를"}
	for lang, o := range opening {
		if !strings.HasPrefix(notice[lang], o) {
			t.Fatalf("%s notice does not start with the words the skill quotes, %q", lang, o)
		}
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
				driftpkg.ResetPreflight()
				args := append(append([]string{"drift", "--tool", "agy", "--since", "400d", "--lang", lang, "--cache", cache}, how.args...), mode...)
				_, errs, rc := run(t, args...)
				if rc != 0 || !hasNotice(errs, lang) || len(offLines(t, errs, lang)) != 0 || harsh(errs) {
					t.Errorf("%s %v: rc %d, notice %v\n%s", how.name, args, rc, hasNotice(errs, lang), errs)
				}
			}
			agy := 0
			for _, r := range driftpkg.LoadResults(cache) {
				if r.Get("tool").S == "agy" && strings.HasPrefix(r.Get("tier").S, "agy:") {
					agy++
				}
			}
			if agy != 1 {
				t.Errorf("%s %s: %d agy session(s) judged by agy", how.name, lang, agy)
			}
		}
		if n := agyCalls(); n != 2*(i+1) {
			t.Errorf("%s: agy called %d time(s) in all", how.name, n)
		}
	}
	writeSettings(t, "{}")
	// agy=claude: the Claude judge (the fixture judge stands in), its own consent line, no check note
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	for _, mode := range [][]string{{"--dry-run"}, {"--yes", "--no-grouping"}} {
		_, errs, rc := run(t, append([]string{"drift", "--tool", "agy", "--model", "agy=claude"}, mode...)...)
		if rc != 0 || !strings.Contains(errs, "go to Anthropic") || strings.Contains(errs, "antigravity.google") || len(offLines(t, errs, "en")) != 0 {
			t.Errorf("agy=claude %v: rc %d %s", mode, rc, errs)
		}
	}
	recs := driftpkg.LoadResults(os.Getenv("LEEWAY_CACHE"))
	if len(recs) != 1 || recs[0].Get("tool").S != "agy" || !strings.HasPrefix(recs[0].Get("tier").S, "claude:") {
		t.Errorf("agy=claude records: %v", recs)
	}
}

// Claude Code and Codex judging do not change with agy's default: the same sessions are planned, with and without
// the Antigravity CLI logs read.
func TestAgyOffLeavesOthersAlone(t *testing.T) {
	fixtureEnv(t)
	without, _ := planned(t, "--max-sessions", "0")
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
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

// The report asked for Antigravity CLI sessions ends with the question of which way to check them, and its JSON
// says the judging is off; with a judge chosen it says which, and the question is the usual one. A report for
// Claude Code keeps its usual question and has no agy_judge field.
func TestAgyOffReport(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	type js struct {
		AgyJudge string `json:"agy_judge"`
		Last     string `json:"message_last"`
	}
	get := func(args ...string) js {
		t.Helper()
		out, errs, rc := run(t, append([]string{"report", "--out", t.TempDir(), "--json"}, args...)...)
		var v js
		if rc != 0 || json.Unmarshal([]byte(out), &v) != nil {
			t.Fatalf("%v: rc %d %s %s", args, rc, out, errs)
		}
		return v
	}
	messages.SetLang("en")
	if v := get("--tool", "agy"); v.AgyJudge != "off" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_agy_off"]) {
		t.Errorf("--tool agy: %+v", v)
	}
	if v := get("--tool", "agy", "--lang", "ko"); !strings.HasPrefix(v.Last, messages.Story["ko"]["ask_agy_off"]) {
		t.Errorf("--tool agy ko: %+v", v)
	}
	if v := get("--tool", "agy", "--model", "agy=claude"); v.AgyJudge != "claude" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool agy, agy=claude: %+v", v)
	}
	writeSettings(t, `{"judge": {"agy": "agy"}}`)
	if v := get("--tool", "agy"); v.AgyJudge != "agy" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool agy, settings agy: %+v", v)
	}
	writeSettings(t, "{}")
	if v := get("--tool", "claude"); v.AgyJudge != "" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool claude: %+v", v)
	}
}

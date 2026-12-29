package cli

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

const earlierRules = "v2.1-cf92779d+t3"

var (
	everySession = []string{"drift", "--include-auto", "--no-current-instructions"}
	updateCheck  = slices.Concat(everySession, []string{"--yes", "--lang", "en"})
	updatePlan   = slices.Concat(everySession, []string{"--dry-run", "--lang", "en"})
)

// afterUpdate is a computer whose sessions were judged and grouped with the earlier rules just before Leeway came
// with the ones in use: a real check, its results then marked with the earlier version.
func afterUpdate(t *testing.T) (cache string) {
	t.Helper()
	cache = filepath.Join(fixtureEnv(t), "cache")
	t.Setenv("LEEWAY_RUBRIC", "")
	mustCheck(t, updateCheck...)
	b := readFile(t, drift.ResultsPath(cache))
	if !strings.Contains(b, drift.CurrentRules) || readFile(t, drift.GroupsPath(cache)) == "" {
		t.Fatal("the check before the update left no result or no grouping")
	}
	writeFile(t, drift.ResultsPath(cache), strings.ReplaceAll(b, drift.CurrentRules, earlierRules))
	return cache
}

// An update of the rules alone makes no grouping call: the stored grouping has the same findings. The control is the
// same check with a grouping of other findings.
func TestUpdateOfTheRulesGroupsNothingAgain(t *testing.T) {
	cache := afterUpdate(t)
	set := func(from, to string) {
		t.Helper()
		b := readFile(t, drift.GroupsPath(cache))
		c := regexp.MustCompile(from).ReplaceAllString(b, to)
		if b == c {
			t.Fatalf("no %s in the groupings", from)
		}
		writeFile(t, drift.GroupsPath(cache), c)
	}
	set(`"error": ?"[^"]*"`, `"error": null, "themes": []`) // the stand-in judge answers no grouping: these are made good ones
	calls := func() int {
		n := len(drift.LoadGroups(cache))
		mustCheck(t, slices.Concat(updateCheck, []string{"--tool", "codex"})...)
		return len(drift.LoadGroups(cache)) - n
	}
	if n := calls(); n != 0 {
		t.Errorf("%d grouping calls right after the update", n)
	}
	set(`"input_hash": ?"[^"]*"`, `"input_hash": "other"`)
	if n := calls(); n != 1 {
		t.Errorf("%d grouping calls for other findings, want 1: the check above shows nothing", n)
	}
}

// judgedOnce is the sessions with a judgment of the rules ver; one with two of them is an error.
func judgedOnce(t *testing.T, cache, ver string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, r := range drift.LoadResults(cache) {
		if k := r.Get("key").S; r.Get("rubric_version").S == ver && !r.Get("error").Truthy() {
			if out[k] {
				t.Errorf("%s was judged twice by %s", k, ver)
			}
			out[k] = true
		}
	}
	if len(out) < 3 {
		t.Fatalf("only %d sessions judged by %s", len(out), ver)
	}
	return out
}

// --recheck judges them, once: what the rules in use have judged is not paid for again.
func TestRecheckAfterAnUpdate(t *testing.T) {
	cache := afterUpdate(t)
	before := judgedOnce(t, cache, earlierRules)
	recheck := slices.Concat(updateCheck, []string{"--recheck", "--no-grouping"})
	if _, errs, rc := run(t, append(slices.Clone(recheck), "--dry-run")...); rc != 0 || strings.Contains(errs, "earlier rules") {
		t.Errorf("the plan of --recheck judges them all, so none stays with the earlier rules: rc %d\n%s", rc, errs)
	}
	for range 2 {
		mustCheck(t, recheck...)
		if now := judgedOnce(t, cache, drift.CurrentRules); !maps.Equal(now, before) {
			t.Errorf("judged by the rules in use: %v, want %v", now, before)
		}
		for _, r := range drift.Latest(drift.LoadResults(cache)) {
			if r.Get("rubric_version").S != drift.CurrentRules {
				t.Errorf("%s still counts by %s", r.Get("key").S, r.Get("rubric_version").S)
			}
		}
	}
}

// The plan says how many keep a judgment of the earlier rules when this run adds judgments of the ones in use.
func TestPlanSaysHowManyKeepEarlierRules(t *testing.T) {
	cache := afterUpdate(t)
	_, results, _ := strings.Cut(readFile(t, drift.ResultsPath(cache)), "\n")
	writeFile(t, drift.ResultsPath(cache), results) // one session is new
	for lang, want := range map[string]string{"en": `Of the (\d+) sessions already checked, (\d+) were judged with earlier rules \(v2\.1\)`, "ko": `이미 점검한 세션 (\d+)개 중 (\d+)개는 이전 규칙집\(v2\.1\)으로 판정했습니다`} {
		_, errs, rc := run(t, append(slices.Clone(updatePlan), "--lang", lang)...)
		m := regexp.MustCompile(want).FindStringSubmatch(errs)
		if rc != 0 || m == nil || m[1] != m[2] || m[1] == "0" || !strings.Contains(errs, "agent-leeway drift --dry-run --include-auto --lang "+lang+" --no-current-instructions --recheck") {
			t.Errorf("%s: rc %d %v\n%s", lang, rc, m, errs)
		}
	}
}

// With other settings the sessions are judged again anyway, and none is said to keep its result.
func TestPlanWithOtherSettings(t *testing.T) {
	afterUpdate(t)
	p := filepath.Join(t.TempDir(), "settings.json")
	writeFile(t, p, `{"S1": "4"}`)
	_, errs := mustRun(t, append(slices.Clone(updatePlan), "--settings", p, "--max-sessions", "2")...)
	if strings.Contains(errs, "earlier rules") || !strings.Contains(errs, "2 most recent") {
		t.Error(errs)
	}
}

// A --recheck that stops at --max-sessions leaves the others with the earlier rules: the plan and the summary say so.
// The stand-in judge answers in the earlier form, and the record says what was missing from it.
func TestRecheckOfAPart(t *testing.T) {
	cache := afterUpdate(t)
	n := len(drift.Latest(drift.LoadResults(cache)))
	out, errs := mustCheck(t, slices.Concat(updateCheck, []string{"--recheck", "--no-grouping", "--max-sessions", "10"})...)
	if !strings.Contains(errs, "1 keeps its result of earlier rules (v2.1)") || strings.Contains(errs, "see the cost first") {
		t.Errorf("the plan:\n%s", errs)
	}
	if !strings.Contains(flat(out), fmt.Sprintf("1 of the %d checked sessions was judged with earlier rules (v2.1)", n)) {
		t.Errorf("the summary:\n%s", out)
	}
	for _, r := range drift.LoadResults(cache) {
		if r.Get("rubric_version").S == drift.CurrentRules && len(r.Get("out").Get("events").A) > 0 && !strings.Contains(py.Repr(r.Get("schema_problems")), "corrected_at") {
			t.Errorf("%s: %s", r.Get("key").S, py.Repr(r.Get("schema_problems")))
		}
	}
}

// What is said of the rules, and what comes of it, for each rubric in use and the rules of the stored results. One more
// session is new. "earlier" is the line that sends to --recheck, "copy" the one on an unedited copy of the old rubric.
func TestNotesOnRules(t *testing.T) {
	const old = "v2.1-cf92779d"
	oldCopy := repo("testdata", "rubric-v2.1-cf92779d.md")
	edited := filepath.Join(t.TempDir(), "rubric.md")
	writeFile(t, edited, string(assets.Rubric)+"\nMy own note.\n")
	rb, err := drift.LoadRubric(edited)
	if err != nil {
		t.Fatal(err)
	}
	own, _, _ := strings.Cut(rb.Version, "+")
	const flag = "--rubric " // before a path: given with the option, else with LEEWAY_RUBRIC
	for _, c := range []struct {
		rubric       string
		results      []string // the rules of the stored results, in turn
		plan, report string
		next         string // what the next check judges
	}{
		{"", []string{old + "+t2"}, "earlier", "", "new"},
		{"", []string{old + "+t3"}, "earlier", "", "new"},
		{"", []string{old + "+t4"}, "earlier", "", "new"},
		{"", []string{old + "+t3", old + "+t4"}, "earlier", "", "new"},
		{"", []string{old + "+t3", drift.CurrentRules}, "earlier", "earlier", "new"},
		{"", []string{drift.CurrentRules}, "", "", "new"},

		{oldCopy, []string{old + "+t2"}, "copy", "copy", "new"},
		{oldCopy, []string{old + "+t3"}, "copy", "copy", "new"},
		{oldCopy, []string{old + "+t4"}, "copy", "copy", "new"},
		{oldCopy, []string{old + "+t3", old + "+t4"}, "copy", "copy", "new"},
		{oldCopy, []string{old + "+t3", drift.CurrentRules}, "copy", "copy", "other text"},
		{oldCopy, []string{drift.CurrentRules}, "copy", "copy", "other text"},

		{edited, []string{own + "+t2"}, "earlier", "", "new"},
		{edited, []string{own + "+t3"}, "earlier", "", "new"},
		{edited, []string{own + "+t4"}, "", "", "new"},
		{edited, []string{own + "+t3", own + "+t4"}, "earlier", "earlier", "new"},
		{flag + edited, []string{own + "+t3", own + "+t4"}, "earlier", "earlier", "new"}, // the commands shown keep it
		{edited, []string{own + "+t3", drift.CurrentRules}, "earlier", "earlier", "other text"},
		{edited, []string{drift.CurrentRules}, "", "", "other text"},
	} {
		name := map[string]string{"": "bundled", oldCopy: "copy", edited: "edited", flag + edited: "edited --rubric"}[c.rubric]
		t.Run(name+" "+strings.Join(c.results, " "), func(t *testing.T) { notesOnRules(t, c.rubric, c.results, c.plan, c.report, c.next) })
	}
}

func notesOnRules(t *testing.T, rubric string, results []string, plan, report, next string) {
	cache := filepath.Join(fixtureEnv(t), "cache")
	rubric, byOption := strings.CutPrefix(rubric, "--rubric ")
	t.Setenv("LEEWAY_RUBRIC", rubric)
	var with []string
	if byOption {
		t.Setenv("LEEWAY_RUBRIC", "")
		with = []string{"--rubric", rubric}
	}
	rb, err := drift.LoadRubric(rubric)
	if err != nil {
		t.Fatal(err)
	}
	inUse := rb.Version
	check, dry := slices.Concat(updateCheck, []string{"--no-grouping"}, with), slices.Concat(updatePlan, with)
	// toTheEnd runs a check until nothing is left of it, and returns what the first run said: two answers in a row that
	// the stand-in judge does not give stop a check, and the same command goes on with it
	toTheEnd := func(args ...string) (first string) {
		t.Helper()
		for i := range 10 {
			_, errs := mustCheck(t, args...)
			if i == 0 {
				first = errs
			}
			if !strings.Contains(errs, "Run the same command again to continue") {
				break
			}
		}
		return first
	}
	toTheEnd(check...)
	var kept []string
	was := map[string]string{} // session: the rules of its result
	fresh := ""                // the session that is new
	for l := range strings.Lines(readFile(t, drift.ResultsPath(cache))) {
		key := regexp.MustCompile(`"key": ?"([^"]+)"`).FindStringSubmatch(l)[1]
		switch {
		case !regexp.MustCompile(`"error": ?null`).MatchString(l) || strings.Contains(l, `"R6c"`): // judged again in any case
		case fresh == "":
			fresh = key
		default:
			ver := results[len(was)%len(results)]
			was[key] = ver
			kept = append(kept, strings.ReplaceAll(l, inUse, ver))
		}
	}
	if len(was) < 2 || fresh == "" {
		t.Fatalf("%d results", len(was))
	}
	store := func() { writeFile(t, drift.ResultsPath(cache), strings.Join(kept, "")) }
	// judged are the sessions with a new judgment, by the rules of it
	judged := func() map[string]string {
		out := map[string]string{}
		for _, r := range drift.LoadResults(cache)[len(kept):] {
			out[r.Get("key").S] = r.Get("rubric_version").S
		}
		return out
	}
	store()

	cmdRE := regexp.MustCompile(`agent-leeway (drift [^\n]*--recheck)`)
	said := func(where, s, want string) (cmd string) {
		t.Helper()
		earlier, copied := strings.Contains(s, "judged with earlier rules ("), strings.Contains(s, "unedited copy of the earlier bundled one (v2.1)")
		if earlier != (want == "earlier") || copied != (want == "copy") {
			t.Errorf("%s: the line on earlier rules %v, on the copy %v, want %q\n%s", where, earlier, copied, want, s)
		}
		m := cmdRE.FindStringSubmatch(s)
		if (m != nil) != (want == "earlier") {
			t.Fatalf("%s: the command shown: %v", where, m)
		}
		if m != nil {
			cmd = m[1]
		}
		return cmd
	}
	_, errs := mustCheck(t, dry...)
	cmds := map[string]string{"the plan": said("the plan", errs, plan)}
	md, _, _ := reportOf(t, append([]string{"--include-auto", "--lang", "en"}, with...)...)
	cmds["the report"] = said("the report", md, report)

	// the next check, whose plan says the same before anything is judged
	errs = toTheEnd(check...)
	said("the plan of a real check", errs, plan)
	got := judged()
	if got[fresh] != inUse {
		t.Errorf("the new session is judged by %q", got[fresh])
	}
	for k, ver := range was {
		again := next == "other text" && ver == drift.CurrentRules
		if _, ok := got[k]; ok != again {
			t.Errorf("%s, judged with %s: judged again %v, want %v", k, ver, ok, again)
		}
	}

	// the command shown judges with the rules in use what the line counted
	for where, cmd := range cmds {
		if cmd == "" {
			continue
		}
		store()
		args := strings.Fields(strings.Replace(cmd, "--dry-run", "--yes", 1))
		for i := range args {
			args[i] = strings.Trim(args[i], "'") // a Windows path can be quoted; none here has a space
		}
		toTheEnd(append(args, "--no-grouping", "--include-auto")...)
		got := judged()
		for k, ver := range was {
			if ver != inUse && got[k] != inUse {
				t.Errorf("%s: after %q %s, judged with %s, is judged by %q, want %s", where, cmd, k, ver, got[k], inUse)
			}
		}
	}
	if plan != "copy" {
		return
	}
	// the setting the line names, taken out: the new session is judged with the current rules, the others keep theirs
	store()
	t.Setenv("LEEWAY_RUBRIC", "")
	errs = toTheEnd(check...)
	if got := judged(); got[fresh] != drift.CurrentRules || strings.Contains(errs, "unedited copy") {
		t.Errorf("without the copy: %v\n%s", got, errs)
	} else {
		for k := range was {
			if got[k] != "" {
				t.Errorf("without the copy %s is judged again", k)
			}
		}
	}
	// and --recheck, which the plan now names, is what judges those
	if earlier := fmt.Sprint(results); strings.Contains(earlier, "v2.1") {
		store()
		_, errs = mustCheck(t, dry...)
		said("the plan without the copy", errs, "earlier")
	}
}

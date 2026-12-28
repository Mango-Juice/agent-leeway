package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

const earlierRules = "v2.1-cf92779d+t3"

// afterUpdate is a computer whose sessions were judged and grouped with the earlier rules just before Leeway came
// with the ones in use: a real check, its results then marked with the earlier version.
func afterUpdate(t *testing.T) (cache string) {
	t.Helper()
	return afterUpdateOf(t, "", drift.CurrentRules, earlierRules)
}

// afterUpdateOf is the same with the rubric file at path ("" = the bundled rules), which is version now after the update
// and was version before.
func afterUpdateOf(t *testing.T, path, now, before string) (cache string) {
	t.Helper()
	tmp := fixtureEnv(t)
	t.Setenv("LEEWAY_RUBRIC", path)
	if _, errs, rc := run(t, updateCheck...); rc != 0 && rc != 1 {
		t.Fatalf("the check before the update: rc %d\n%s", rc, errs)
	}
	cache = filepath.Join(tmp, "cache")
	b := readFile(t, drift.ResultsPath(cache))
	if !strings.Contains(b, now) || readFile(t, drift.GroupsPath(cache)) == "" {
		t.Fatal("the check before the update left no result or no grouping")
	}
	if err := os.WriteFile(drift.ResultsPath(cache), []byte(strings.ReplaceAll(b, now, before)), 0o600); err != nil {
		t.Fatal(err)
	}
	return cache
}

var updateCheck = []string{"drift", "--include-auto", "--no-current-instructions", "--yes", "--lang", "en"}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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
		if err := os.WriteFile(drift.GroupsPath(cache), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set(`"error": ?"[^"]*"`, `"error": null, "themes": []`) // the stand-in judge answers no grouping: these are made good ones
	codex := append(append([]string{}, updateCheck...), "--tool", "codex")
	calls := func() int {
		n := len(drift.LoadGroups(cache))
		if _, errs, rc := run(t, codex...); rc != 0 && rc != 1 {
			t.Fatalf("rc %d\n%s", rc, errs)
		}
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

// Right after an update a check with --yes, which asks nothing, pays for no session judged before.
func TestUpdateOfTheRulesJudgesNothingAgain(t *testing.T) {
	judgesNothingAgain(t, afterUpdate(t), earlierRules)
}

// The same with a rubric file of the user's own, whose text the update does not change. Another text is judged again.
func TestUpdateWithAnEditedRubricJudgesNothingAgain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rubric.md")
	write := func(more string) string {
		t.Helper()
		if err := os.WriteFile(p, append(slices.Clone(assets.Rubric), more...), 0o600); err != nil {
			t.Fatal(err)
		}
		rb, err := drift.LoadRubric(p)
		if err != nil {
			t.Fatal(err)
		}
		return rb.Version
	}
	now := write("\nMy own note.\n")
	before := strings.TrimSuffix(now, drift.TaskRevision) + "t3"
	cache := afterUpdateOf(t, p, now, before)
	judgesNothingAgain(t, cache, before)
	other := write("\nAnother note.\n")
	if _, errs, rc := run(t, updateCheck...); rc != 0 && rc != 1 {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
	judgedOnce(t, cache, other)
}

func judgesNothingAgain(t *testing.T, cache, before string) {
	t.Helper()
	good := judgedOnce(t, cache, before)
	_, errs, rc := run(t, updateCheck...)
	if rc != 0 && rc != 1 {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
	for _, r := range drift.LoadResults(cache) { // a session whose judgment failed is tried again, as before the update
		if k := r.Get("key").S; good[k] && r.Get("rubric_version").S != before {
			t.Errorf("%s was judged again", k)
		}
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
	recheck := append(append([]string{}, updateCheck...), "--recheck", "--no-grouping")
	if _, errs, rc := run(t, append(append([]string{}, recheck...), "--dry-run")...); rc != 0 || strings.Contains(errs, "earlier rules") {
		t.Errorf("the plan of --recheck judges them all, so none stays with the earlier rules: rc %d\n%s", rc, errs)
	}
	for range 2 {
		if _, errs, rc := run(t, recheck...); rc != 0 && rc != 1 {
			t.Fatalf("rc %d\n%s", rc, errs)
		}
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
	lines := strings.SplitAfter(strings.TrimSpace(readFile(t, drift.ResultsPath(cache)))+"\n", "\n")
	lines = lines[:len(lines)-1]
	if len(lines) < 3 {
		t.Fatalf("only %d results", len(lines))
	}
	if err := os.WriteFile(drift.ResultsPath(cache), []byte(strings.Join(lines[1:], "")), 0o600); err != nil { // one session is new
		t.Fatal(err)
	}
	for lang, want := range map[string]string{"en": `Of the (\d+) sessions already checked, (\d+) were judged with earlier rules \(v2\.1\)`, "ko": `이미 점검한 세션 (\d+)개 중 (\d+)개는 이전 규칙집\(v2\.1\)으로 판정했습니다`} {
		_, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--dry-run", "--lang", lang)
		m := regexp.MustCompile(want).FindStringSubmatch(errs)
		if rc != 0 || m == nil || m[1] != m[2] || m[1] == "0" || !strings.Contains(errs, "agent-leeway drift --dry-run --include-auto --lang "+lang+" --no-current-instructions --recheck") {
			t.Errorf("%s: rc %d %v\n%s", lang, rc, m, errs)
		}
	}
}

// The report says it with the judge, and only when judgments of both are shown; the comparison is then left out with
// that reason, and no check is recorded that a later one could be compared with.
func TestReportOfMixedRules(t *testing.T) {
	w := newWorld(t)
	inUse, earlier := *w.rb, *w.rb
	earlier.Version = earlierRules
	w.rb = &earlier
	w.sessions(day0, 30, 44, "app")
	w.check(day0, every(3), visitOpts{most: 24})
	d1 := day0.AddDate(0, 0, 30)
	const line, why = "judged with earlier rules (v2.1)", "This period&#39;s sessions were not all judged with the same rules"
	w.sessions(d1, 30, 44, "app")
	w.check(d1, every(4), visitOpts{most: 24})
	term := ""
	page := func() (string, string) {
		_ = os.RemoveAll(filepath.Join(w.tmp, "out-"+d1.Format("0102150405"))) // the page of the report before
		h, md, t := w.report(d1)
		term = strings.Join(strings.Fields(t), " ")
		return h, md
	}
	h, md := page()
	if strings.Contains(h+md, "earlier rules") {
		t.Error("all judged with the earlier rules, nothing mixed, and still said")
	}
	if p := strings.Join(pills(h), " | "); !strings.Contains(p, "1 Sep check: ") {
		t.Errorf("both periods by the same earlier rules: not compared (%s)", p)
	}
	before := readFile(t, checksPath(w.cache))
	w.rb = &inUse
	w.check(d1, every(4), visitOpts{})
	h, md = page()
	if !strings.Contains(h, "24 of the 44 checked sessions were "+line) || !strings.Contains(md, "24 of the 44 checked sessions were "+line) || !strings.Contains(h, "agent-leeway drift --dry-run --lang en --tool claude --recheck") || !strings.Contains(term, line) {
		t.Errorf("mixed, not said (HTML %v, Markdown %v)", strings.Contains(h, line), strings.Contains(md, line))
	}
	if !strings.Contains(h, why) && !strings.Contains(h, strings.ReplaceAll(why, "&#39;", "'")) {
		t.Errorf("no reason for the missing comparison: %v", pills(h))
	}
	if got := readFile(t, checksPath(w.cache)); got != before {
		t.Errorf("a check of mixed rules was recorded:\n%s", strings.TrimPrefix(got, before))
	}
	w.check(d1, every(4), visitOpts{recheck: true})
	if h, md = page(); strings.Contains(h+md, "earlier rules") {
		t.Error("all judged with the rules in use, and still said")
	}
}

// Sessions judged with a rubric the person edited and with the bundled one are not compared either, and two tools whose
// sessions were judged with different rules are not added up.
func TestOtherMixesAreNotCompared(t *testing.T) {
	w := newWorld(t)
	inUse, edited := *w.rb, *w.rb
	edited.Version = "v2.1-12345678+t3"
	w.sessions(day0, 30, 44, "app")
	w.check(day0, every(2), visitOpts{most: 24})
	d1 := day0.AddDate(0, 0, 30)
	w.sessions(d1, 30, 44, "app")
	w.rb = &edited
	w.check(d1, every(4), visitOpts{most: 20})
	w.rb = &inUse
	w.check(d1, every(8), visitOpts{most: 24})
	h, _, _ := w.report(d1)
	if hasCheckCard(h) || !strings.Contains(h, "not all judged with the same rules") {
		t.Errorf("an edited rubric and the bundled one: %v", pills(h))
	}
}

// A --recheck that fails for some sessions leaves no record of the others: they are the part that worked, and a later
// check would be compared with it.
func TestPartlyFailedRecheckIsNoBaseline(t *testing.T) {
	w := newWorld(t)
	inUse, earlier := *w.rb, *w.rb
	earlier.Version = earlierRules
	w.rb = &earlier
	w.sessions(day0, 30, 40, "app")
	w.check(day0, every(2), visitOpts{})
	n := len(loadChecks(w.cache))
	w.rb = &inUse
	w.check(day0.Add(time.Hour), every(2), visitOpts{recheck: true, most: 25, fail: 15})
	if got := loadChecks(w.cache); len(got) != n {
		t.Errorf("%d checks recorded, want %d: 15 sessions still count by the earlier rules", len(got), n)
	}
}

// With other settings the sessions are judged again anyway, and none is said to keep its result.
func TestPlanWithOtherSettings(t *testing.T) {
	afterUpdate(t)
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(`{"S1": "4"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errs, rc := run(t, "drift", "--include-auto", "--no-current-instructions", "--dry-run", "--lang", "en", "--settings", p, "--max-sessions", "2")
	if rc != 0 || strings.Contains(errs, "earlier rules") || !strings.Contains(errs, "2 most recent") {
		t.Errorf("rc %d\n%s", rc, errs)
	}
}

// A --recheck that stops at --max-sessions leaves the others with the earlier rules: the plan and the summary say so.
// The stand-in judge answers in the earlier form, and the record says what was missing from it.
func TestRecheckOfAPart(t *testing.T) {
	cache := afterUpdate(t)
	n := len(drift.Latest(drift.LoadResults(cache)))
	out, errs, _ := run(t, append(append([]string{}, updateCheck...), "--recheck", "--no-grouping", "--max-sessions", "10")...)
	if !strings.Contains(errs, "1 was judged with earlier rules (v2.1). It keeps its result") {
		t.Errorf("the plan:\n%s", errs)
	}
	if s := strings.Join(strings.Fields(out), " "); !strings.Contains(s, fmt.Sprintf("1 of the %d checked sessions was judged with earlier rules (v2.1)", n)) {
		t.Errorf("the summary:\n%s", out)
	}
	for _, r := range drift.LoadResults(cache) {
		if r.Get("rubric_version").S == drift.CurrentRules && len(r.Get("out").Get("events").A) > 0 && !strings.Contains(py.Repr(r.Get("schema_problems")), "corrected_at") {
			t.Errorf("%s: %s", r.Get("key").S, py.Repr(r.Get("schema_problems")))
		}
	}
}

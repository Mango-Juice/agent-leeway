package drift

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A new version of the rules counts no earlier judgment by itself: whoever ships one writes here which do (carry.go).
func TestEarlierRulesAreNamedForTheRulesInUse(t *testing.T) {
	rb, err := LoadRubric("")
	if err != nil {
		t.Fatal(err)
	}
	if rb.Version != CurrentRules {
		t.Fatalf("the bundled rules are %s, carry.go names the earlier ones for %s: decide which judgments still count, then set CurrentRules", rb.Version, CurrentRules)
	}
	for ver, want := range map[string]bool{"v2.1-cf92779d+t2": true, "v2.1-cf92779d+t3": true, "v2.1-cf92779d+t4": true, "v2.1-cf92779d": false,
		"v2.1-b636272b+t3": false, "v2.1-12345678+t3": false, CurrentRules: false, "": false} {
		if ByEarlierRules(ver, CurrentRules) != want {
			t.Errorf("%q counts: %v, want %v", ver, !want, want)
		}
	}
	for _, later := range []string{"v2.3-12345678+t4", "v2.2-12345678+t4", "v2.1-cf92779d+t3", ""} { // a later version, an edited rubric
		if ByEarlierRules("v2.1-cf92779d+t3", later) {
			t.Errorf("a judgment of v2.1 counts for %q by itself", later)
		}
	}
}

// The ids of the bundled rules that people may have judgments under, and last the one in use. Add an id below the others;
// replace the last one only if it was never published.
var publishedRules = []string{
	"v2.1-cf92779d+t2", // 0.1.0 to 0.2.4
	"v2.1-cf92779d+t3", // 0.3.0
	"v2.2-b008a251+t4",
}

// The judgments of a published version must not be judged again (and paid for) because its id was replaced in carry.go
// and not added to earlierRules.
func TestPublishedRulesStillCount(t *testing.T) {
	if last := publishedRules[len(publishedRules)-1]; last != CurrentRules {
		t.Errorf("the rules in use are %s and the last of publishedRules is %s: add the new id, and put %[2]s in earlierRules if it was published", CurrentRules, last)
	}
	for _, ver := range publishedRules {
		if ver != CurrentRules && !ByEarlierRules(ver, CurrentRules) {
			t.Errorf("%s was published and is not in earlierRules: sessions judged with it would all be judged again", ver)
		}
	}
}

// An unedited copy of an earlier bundled file is not a rubric the user edited, also where a record says "custom".
func TestCopyOfAnEarlierBundledRubric(t *testing.T) {
	for ver, want := range map[string]bool{"v2.1-cf92779d+t4": true, "v2.1-cf92779d+t2": true, "v2.1-cf92779d": true, CurrentRules: false,
		"v2.1-12345678+t4": false, "v2.2-12345678+t4": false, "": false} {
		if EarlierBundled(ver) != want {
			t.Errorf("%q is an earlier bundled rubric: %v, want %v", ver, !want, want)
		}
		if Edited("custom", ver) == want || Edited("bundled", ver) {
			t.Errorf("%q: edited %v when stored as custom, %v as bundled", ver, !want, true)
		}
	}
}

// A rubric file of the user's own: its text is the same after an update, only the judging instruction around it is not.
func TestSameTextOfAnEditedRubric(t *testing.T) {
	const inUse = "v2.1-12345678+" + TaskRevision
	for ver, want := range map[string]bool{"v2.1-12345678+t3": true, "v2.1-12345678+t2": true, "v2.1-12345678": false, "v2.1-12345678+t1": false,
		inUse: false, "v2.1-87654321+t3": false, "v2.1-12345678+t9": false} {
		if ByEarlierRules(ver, inUse) != want {
			t.Errorf("%s counts: %v, want %v", ver, !want, want)
		}
	}
	if ByEarlierRules("v2.1-12345678+t3", "v2.1-12345678+t9") {
		t.Error("a later revision takes t3 over by itself")
	}
	if n, names := EarlierRules([]string{"v2.1-12345678+t3", inUse}, inUse); n != 1 || names != "v2.1-12345678+t3" {
		t.Errorf("%d by %q: the name alone would be that of the rules in use", n, names)
	}
}

// The table in carry.go, a case per row: what is shown, and what the next check and --recheck judge.
func TestJudgmentsOfEarlierRules(t *testing.T) {
	const v21 = "v2.1-cf92779d+t3"
	sameText, _, _ := strings.Cut(CurrentRules, "+")
	rb, err := LoadRubric("")
	if err != nil {
		t.Fatal(err)
	}
	st, edited := rb.Settings, rb.Settings.ApplyOverrides(map[string]any{"S1": "4"})
	failed := judged(CurrentRules, "astra", "R2a", "A1", "x", st, 9)
	failed.O.Set("error", py.String("timeout"))
	for name, c := range map[string]struct {
		recs          []py.Value
		shown         string // the version of the result shown
		next, recheck bool   // judged by the next check, by one with --recheck
	}{
		"earlier rules":                 {[]py.Value{judged(v21, "astra", "R2a", "A1", "x", st, 1)}, v21, false, true},
		"earlier rules, t2":             {[]py.Value{judged("v2.1-cf92779d+t2", "astra", "R2a", "A1", "x", st, 1)}, "v2.1-cf92779d+t2", false, true},
		"by another model":              {[]py.Value{judged(v21, "sol", "R2a", "A1", "x", st, 1)}, v21, false, true},
		"given up":                      {[]py.Value{judged("v2.1-cf92779d+t2", "astra", "R6c", "A1", untrueQuote, st, 1)}, "", true, true},
		"other settings":                {[]py.Value{judged(v21, "astra", "R2a", "A1", "x", edited, 1)}, v21, true, true},
		"the same text, earlier":        {[]py.Value{judged(sameText+"+t3", "astra", "R2a", "A1", "x", st, 1)}, sameText + "+t3", false, true},
		"the same text, given up":       {[]py.Value{judged(sameText+"+t2", "astra", "R6c", "A1", untrueQuote, st, 1)}, "", true, true},
		"another text":                  {[]py.Value{judged("v2.1-12345678+t3", "astra", "R2a", "A1", "x", st, 1)}, "v2.1-12345678+t3", true, true},
		"then the rules in use":         {[]py.Value{judged(v21, "astra", "R2a", "A1", "x", st, 1), judged(CurrentRules, "astra", "R2a", "A1", "x", st, 9)}, CurrentRules, false, false},
		"then those, by another model":  {[]py.Value{judged(v21, "astra", "R2a", "A1", "x", st, 1), judged(CurrentRules, "sol", "R2a", "A1", "x", st, 9)}, CurrentRules, false, true},
		"then a failed call with those": {[]py.Value{judged(v21, "astra", "R2a", "A1", "x", st, 1), failed}, v21, false, true},
		"only a failed call with those": {[]py.Value{failed}, "", true, true},
		"the rules in use":              {[]py.Value{judged(CurrentRules, "astra", "R2a", "A1", "x", st, 1)}, CurrentRules, false, false},
	} {
		cache := t.TempDir()
		_ = os.MkdirAll(filepath.Dir(ResultsPath(cache)), 0o700)
		for _, r := range c.recs {
			if err := appendRecord(cache, r); err != nil {
				t.Fatal(err)
			}
		}
		recs := LoadResults(cache)
		got := ""
		if l := Latest(recs); len(l) > 1 {
			t.Errorf("%s: the session counts %d times", name, len(l))
		} else if len(l) == 1 {
			got = l[0].Get("rubric_version").S
		}
		if got != c.shown {
			t.Errorf("%s: shown is %q, want %q", name, got, c.shown)
		}
		for what, x := range map[string]struct {
			done map[string]bool
			want bool
		}{"the next check": {DoneIDs(recs), c.next}, "--recheck": {DoneIDsExact(recs), c.recheck}} {
			_, todo, _ := EstimateLines([]Item{{Key: "codex:s", Tool: "codex", Tier: "codex:astra"}}, x.done, CurrentRules, st, 0)
			if (len(todo) == 1) != x.want {
				t.Errorf("%s: judged by %s: %v, want %v", name, what, len(todo) == 1, x.want)
			}
		}
	}
}

func TestEarlierRulesCounted(t *testing.T) {
	const t2, t3 = "v2.1-cf92779d+t2", "v2.1-cf92779d+t3"
	if n, names := EarlierRules([]string{t2, CurrentRules, t3, "v2.1-12345678+t3"}, CurrentRules); n != 2 || names != "v2.1" {
		t.Errorf("%d by %q", n, names)
	}
	for _, c := range []struct {
		vers []string
		want bool
	}{{nil, false}, {[]string{t2, t3}, false}, {[]string{CurrentRules, CurrentRules}, false}, {[]string{t3, CurrentRules}, true}, {[]string{CurrentRules, t2, t3}, true},
		{[]string{CurrentRules, "v2.2-12345678+t4"}, true}, {[]string{"v2.1-b636272b+t3", t3}, true}} {
		if MixedRules(c.vers) != c.want {
			t.Errorf("%v mixed: %v, want %v", c.vers, !c.want, c.want)
		}
	}
}

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// What is said of the rules, and what comes of it, for each rubric in use and the rules of the stored results. One more
// session is new. "earlier" is the line that sends to --recheck, "copy" the one on an unedited copy of the old rubric.
func TestNotesOnRules(t *testing.T) {
	const old = "v2.1-cf92779d"
	oldCopy := repo("testdata", "rubric-v2.1-cf92779d.md")
	edited := filepath.Join(t.TempDir(), "rubric.md")
	if err := os.WriteFile(edited, append(slices.Clone(assets.Rubric), "\nMy own note.\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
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
	check := append(append(slices.Clone(updateCheck), "--no-grouping"), with...)
	dry := append([]string{"drift", "--include-auto", "--no-current-instructions", "--dry-run", "--lang", "en"}, with...)
	do := func(args ...string) (string, string) {
		t.Helper()
		out, errs, rc := run(t, args...)
		if rc != 0 && rc != 1 {
			t.Fatalf("%v: rc %d\n%s", args, rc, errs)
		}
		return strings.Join(strings.Fields(out), " "), errs
	}
	// toTheEnd runs a check until nothing is left of it, and returns what the first run said: two answers in a row that
	// the stand-in judge does not give stop a check, and the same command goes on with it
	toTheEnd := func(args ...string) (first string) {
		t.Helper()
		for i := range 10 {
			_, errs := do(args...)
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
	for _, l := range strings.Split(strings.TrimSpace(readFile(t, drift.ResultsPath(cache))), "\n") {
		key := regexp.MustCompile(`"key": ?"([^"]+)"`).FindStringSubmatch(l)[1]
		switch {
		case !regexp.MustCompile(`"error": ?null`).MatchString(l) || strings.Contains(l, `"R6c"`): // judged again in any case
		case fresh == "":
			fresh = key
		default:
			ver := results[len(was)%len(results)]
			was[key] = ver
			kept = append(kept, strings.ReplaceAll(l, inUse, ver)+"\n")
		}
	}
	if len(was) < 2 || fresh == "" {
		t.Fatalf("%d results", len(was))
	}
	store := func() {
		t.Helper()
		if err := os.WriteFile(drift.ResultsPath(cache), []byte(strings.Join(kept, "")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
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
	_, errs := do(dry...)
	cmds := map[string]string{"the plan": said("the plan", errs, plan)}
	dir := t.TempDir()
	do(append([]string{"report", "--include-auto", "--lang", "en", "--out", dir}, with...)...)
	md, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	if len(md) != 1 {
		t.Fatalf("reports: %v", md)
	}
	cmds["the report"] = said("the report", readFile(t, md[0]), report)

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
		_, errs = do(dry...)
		said("the plan without the copy", errs, "earlier")
	}
}

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// A settings.json that is not valid JSON is said once, before the command runs (it used to act as no settings
// without a word), and so is one with more text after its settings (they apply); an empty one, or one that only
// starts with a byte order mark, is not. The warning is in the language the settings or the environment give
// (Korean for "language": "ko").
func TestBrokenSettingsIsSaid(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LANG", "")
	t.Setenv("LC_ALL", "")
	for _, c := range []struct{ body, want string }{
		{"", ""},
		{`{"language": "en",`, "settings.json could not be read"},
		{`{"language": "en"} {"x": 1}`, "settings.json has more text after its settings"},
		{"\uFEFF{\"language\": \"en\"}", ""},                        // a byte order mark is skipped
		{`{"language": "ko"} 끝`, "settings.json의 설정 뒤에 다른 글이 있습니다"}, // the settings applied: Korean
	} {
		writeSettings(t, c.body)
		_, errs, _ := run(t, "leak", "--since", "30d")
		if c.want == "" && strings.Contains(errs, "settings.json") || c.want != "" && strings.Count(errs, c.want) != 1 {
			t.Errorf("settings %q:\n%s", c.body, errs)
		}
	}
}

// folderAt puts a folder where a file goes, so that the file cannot be written.
func folderAt(t *testing.T, path ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path...), 0o700); err != nil {
		t.Fatal(err)
	}
}

// The comparison salt that cannot be saved is said once, also when one run uses it twice (report --run-drift
// records the check and then compares it): a later run would make another, so checks of one project would never
// compare.
func TestUnsavedSaltIsSaid(t *testing.T) {
	tmp := fixtureEnv(t)
	folderAt(t, tmp, "cache", "compare", "salt")
	for _, args := range [][]string{{"report", "--since", "30d", "--project", "demo"},
		{"report", "--since", "30d", "--project", "demo", "--run-drift", "--yes", "--no-grouping"}} {
		_, errs, rc := run(t, args...)
		if rc != 0 || strings.Count(errs, "a comparison record could not be saved") != 1 || !strings.Contains(errs, "salt") {
			t.Fatalf("%v: rc %d\n%s", args, rc, errs)
		}
	}
}

// A check record or report window that cannot be saved (the compare folder is read-only) is said once, in the run's
// language, and the exit code stays 0.
func TestUnsavedCompareRecordsAreSaid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder modes are not kept on Windows")
	}
	tmp := fixtureEnv(t)
	compare := filepath.Join(tmp, "cache", "compare")
	if err := os.MkdirAll(compare, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(compare, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(compare, 0o700) })
	if f, err := os.Create(filepath.Join(compare, "probe")); err == nil { // running as root, for instance
		f.Close()
		t.Skip("the read-only folder is writable here")
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"drift", "--since", "30d", "--yes", "--no-grouping"}, "a comparison record could not be saved"},
		{[]string{"report", "--since", "30d", "--lang", "ko"}, "비교 기록을 저장하지 못했습니다"},
		// one project: the salt and the snapshot both fail to be saved, and it is said once
		{[]string{"report", "--since", "30d", "--project", "demo-app"}, "a comparison record could not be saved"},
	} {
		_, errs, rc := run(t, c.args...)
		if rc != 0 || strings.Count(errs, c.want) != 1 {
			t.Fatalf("%v: rc %d\n%s", c.args, rc, errs)
		}
	}
}

// prices --edit that cannot write says why.
func TestPricesEditSaysWhy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder modes are not kept on Windows")
	}
	tmp := fixtureEnv(t)
	cfg := filepath.Join(tmp, "config")
	writeFile(t, cfg, "a file where the settings folder goes")
	_, errs, rc := run(t, "prices", "--edit")
	// the reason must be on the prices line itself (the settings.json warning names the same cause)
	if rc != 1 || !regexp.MustCompile(`(?m)^could not write .*prices\.json: .*not a directory`).MatchString(errs) {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

// said is one run of a command on a cache with an unreadable file: its exit code and what it says once.
type said struct {
	args []string
	rc   int
	says string
}

// saidWithout runs the commands on a new cache with folders in the place of these files of stored results. Each run names
// the files, unless it says nothing of them; the judge must not have been called unless judges is set.
func saidWithout(t *testing.T, judges bool, files []string, runs ...said) {
	t.Helper()
	saidIn(t, agyEnv(t), judges, files, runs...)
}

// saidIn is saidWithout on the cache in this folder, with the results earlier runs left there.
func saidIn(t *testing.T, tmp string, judges bool, files []string, runs ...said) {
	t.Helper()
	for _, name := range files {
		folderAt(t, tmp, "cache", "drift", name)
	}
	calls := filepath.Join(tmp, "calls")
	t.Setenv("LEEWAY_FAKE_ARGV", calls)
	for _, c := range runs {
		_, errs, rc := run(t, c.args...)
		if rc != c.rc || strings.Count(errs, c.says) != 1 {
			t.Errorf("%v: rc %d, want %d and once %q\n%s", c.args, rc, c.rc, c.says, errs)
		}
		for _, name := range files {
			if n := strings.Count(errs, name); n != 1 && !(n == 0 && len(files) > 1 && c.rc != 0) { // a stop names the first
				t.Errorf("%v: %s named %d times\n%s", c.args, name, n, errs)
			}
		}
	}
	if _, err := os.Stat(calls); (err == nil) != judges {
		t.Errorf("a judge was called: %t, want %t", err == nil, judges)
	}
}

// Stored results that are there but cannot be read are not "no results": drift says so and stops before a call is paid
// for, a dry run too (its plan would count every session as new), and a report says what it leaves out.
func TestUnreadableResultsAreNotNoResults(t *testing.T) {
	saidWithout(t, false, []string{"results.jsonl"},
		said{[]string{"drift", "--since", "30d", "--yes"}, 1, "nothing was checked"},
		said{[]string{"drift", "--since", "30d", "--yes", "--no-grouping"}, 1, "nothing was checked"},
		said{[]string{"drift", "--since", "30d", "--dry-run", "--lang", "ko"}, 1, "아무것도 점검하지 않았습니다"},
		said{[]string{"report", "--since", "30d"}, 0, "the report leaves out what is in it"},
		said{[]string{"report", "--since", "30d", "--lang", "ko"}, 0, "리포트에서 뺐습니다"})
}

// Groupings that cannot be read stop only a run that may make a grouping call, before it judges; its dry run shows the
// plan and says so. Every other run goes on and says that they are left out.
func TestUnreadableGroupings(t *testing.T) {
	const stops, wouldStop, leftOut = "pay again for a grouping already made", "a real run stops", "are left out"
	groups := []string{"groups.jsonl"}
	t.Run("with grouping", func(t *testing.T) {
		saidWithout(t, false, groups,
			said{[]string{"drift", "--since", "30d", "--yes"}, 1, stops},
			said{[]string{"drift", "--since", "30d", "--yes", "--lang", "ko"}, 1, "이미 한 묶기에 비용을 다시"},
			said{[]string{"report", "--since", "30d", "--run-drift", "--yes"}, 1, stops},
			said{[]string{"drift", "--since", "30d", "--dry-run"}, 0, wouldStop},
			said{[]string{"drift", "--since", "30d", "--dry-run", "--lang", "ko"}, 0, "실제로 실행하면"},
			said{[]string{"drift", "--since", "30d", "--dry-run", "--no-grouping"}, 0, leftOut},
			said{[]string{"report", "--since", "30d"}, 0, leftOut},
			said{[]string{"report", "--since", "30d", "--lang", "ko"}, 0, "묶은 결과는 뺐습니다"})
	})
	for name, args := range map[string][]string{
		"--no-grouping": {"drift", "--since", "30d", "--yes", "--no-grouping"},
		"--grouping":    {"drift", "--since", "30d", "--yes", "--grouping", "all=off"},
		"--tool agy":    {"drift", "--since", "400d", "--yes", "--tool", "agy", "--model", "agy=claude"}, // these are not grouped
		"report":        {"report", "--since", "30d", "--run-drift", "--yes", "--no-grouping"},
	} {
		t.Run(name, func(t *testing.T) { saidWithout(t, true, groups, said{args, 0, leftOut}) })
	}
	t.Run("both files", func(t *testing.T) {
		both := []string{"results.jsonl", "groups.jsonl"}
		saidWithout(t, false, both,
			said{[]string{"drift", "--since", "30d", "--yes"}, 1, "nothing was checked"},
			said{[]string{"report", "--since", "30d"}, 0, leftOut},
			said{[]string{"report", "--since", "30d", "--lang", "ko"}, 0, "묶은 결과는 뺐습니다"})
	})

	// checked is a new cache whose sessions one run checked, without grouping them; with noProblem
	// the judge finds none.
	checked := func(t *testing.T, noProblem bool, args ...string) string {
		t.Helper()
		tmp := agyEnv(t)
		if noProblem {
			answer := filepath.Join(tmp, "answer")
			writeFile(t, answer, `{"events": [], "verdict": "as_intended", "verdict_reason": "ok", "summary": "ok"}`)
			t.Setenv("LEEWAY_FAKE_MODE", "text")
			t.Setenv("LEEWAY_FAKE_TEXT", answer)
		}
		if _, errs, rc := run(t, append([]string{"drift", "--yes", "--no-grouping"}, args...)...); rc != 0 {
			t.Fatalf("rc %d\n%s", rc, errs)
		}
		return tmp
	}
	t.Run("all checked, still to group", func(t *testing.T) {
		saidIn(t, checked(t, false, "--since", "30d", "--project", "demo"), false, groups, // the judge answers for all of these
			said{[]string{"drift", "--since", "30d", "--yes", "--project", "demo"}, 1, stops},
			said{[]string{"drift", "--since", "30d", "--yes", "--project", "demo", "--group-only"}, 1, stops})
	})
	t.Run("no problem to group, only agy to judge", func(t *testing.T) {
		tmp := checked(t, true, "--since", "400d")
		saidIn(t, tmp, true, groups, said{[]string{"drift", "--since", "400d", "--yes", "--model", "agy=claude"}, 0, leftOut})
	})
	t.Run("nothing to judge, results shown", func(t *testing.T) { // agy judging is off again
		tmp := checked(t, false, "--since", "400d", "--tool", "agy", "--model", "agy=claude")
		saidIn(t, tmp, false, groups, said{[]string{"drift", "--since", "400d", "--yes", "--tool", "agy"}, 0, leftOut})
	})
}

// readOnlyFile puts an empty file there that can be read but not written.
func readOnlyFile(t *testing.T, path ...string) {
	t.Helper()
	p := filepath.Join(path...)
	writeFile(t, p, "")
	if err := os.Chmod(p, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o600) })
	if f, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil { // running as root, for instance
		f.Close()
		t.Skip("the read-only file is writable here")
	}
}

// drift --yes whose judgments cannot be saved ends with exit code 1 and says so, after the first call.
func TestUnsavedJudgmentFailsTheRun(t *testing.T) {
	tmp := fixtureEnv(t)
	readOnlyFile(t, tmp, "cache", "drift", "results.jsonl")
	_, errs, rc := run(t, "drift", "--since", "30d", "--yes", "--concurrency", "1", "--no-grouping")
	if rc != 1 || !strings.Contains(errs, "could not be saved") || !strings.Contains(errs, "0 checked") ||
		!strings.Contains(errs, "Once the cache folder can be written again") || strings.Contains(errs, "Run the same command again") {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

// drift --yes whose grouping result cannot be saved ends with exit code 1 (the judgments were saved) and says so.
func TestUnsavedGroupingFailsTheRun(t *testing.T) {
	tmp := fixtureEnv(t)
	readOnlyFile(t, tmp, "cache", "drift", "groups.jsonl")
	_, errs, rc := run(t, "drift", "--since", "30d", "--yes", "--concurrency", "1")
	if rc != 1 || !strings.Contains(errs, "the result could not be saved") {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

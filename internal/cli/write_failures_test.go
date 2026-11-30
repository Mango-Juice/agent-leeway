package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A settings.json that is not valid JSON is said once, before the command runs (it used to act as no settings
// without a word), and so is one with more text after its settings (they apply); an empty one, or one that only
// starts with a byte order mark, is not. The warning is in the language the settings or the environment give
// (Korean for "language": "ko").
func TestBrokenSettingsIsSaid(t *testing.T) {
	tmp := fixtureEnv(t)
	cfg := filepath.Join(tmp, "config")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LANG", "")
	t.Setenv("LC_ALL", "")
	for _, c := range []struct{ body, want string }{
		{"", ""},
		{`{"language": "en",`, "settings.json could not be read"},
		{`{"language": "en"} {"x": 1}`, "settings.json has more text after its settings"},
		{"\uFEFF{\"language\": \"en\"}", ""},                        // a byte order mark is skipped
		{`{"language": "ko"} 끝`, "settings.json의 설정 뒤에 다른 글이 있습니다"}, // the settings applied: Korean
	} {
		if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, errs, _ := run(t, "leak", "--since", "30d")
		if c.want == "" && strings.Contains(errs, "settings.json") || c.want != "" && strings.Count(errs, c.want) != 1 {
			t.Errorf("settings %q:\n%s", c.body, errs)
		}
	}
}

// The comparison salt that cannot be saved is said once, also when one run uses it twice (report --run-drift
// records the check and then compares it): a later run would make another, so checks of one project would never
// compare.
func TestUnsavedSaltIsSaid(t *testing.T) {
	tmp := fixtureEnv(t)
	compare := filepath.Join(tmp, "cache", "compare")
	if err := os.MkdirAll(filepath.Join(compare, "salt", "x"), 0o700); err != nil { // a folder where the salt goes
		t.Fatal(err)
	}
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
	if err := os.WriteFile(cfg, []byte("a file where the settings folder goes"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errs, rc := run(t, "prices", "--edit")
	var line string // the reason must be on the prices line itself (the settings.json warning names the same cause)
	for _, l := range strings.Split(errs, "\n") {
		if strings.HasPrefix(l, "could not write ") && strings.Contains(l, "prices.json") {
			line = l
		}
	}
	if rc != 1 || !strings.Contains(line, "prices.json: ") || !strings.Contains(line, "not a directory") {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

// drift --yes whose judgments cannot be saved ends with exit code 1 and says so, after the first call.
func TestUnsavedJudgmentFailsTheRun(t *testing.T) {
	tmp := fixtureEnv(t)
	if err := os.MkdirAll(filepath.Join(tmp, "cache", "drift", "results.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, errs, rc := run(t, "drift", "--since", "30d", "--yes", "--concurrency", "1", "--no-grouping")
	if rc != 1 || !strings.Contains(errs, "could not be saved") || !strings.Contains(errs, "0 checked") ||
		!strings.Contains(errs, "Once the cache folder can be written again") || strings.Contains(errs, "Run the same command again") {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

// drift --yes whose grouping result cannot be saved ends with exit code 1 (the judgments were saved) and says so.
func TestUnsavedGroupingFailsTheRun(t *testing.T) {
	tmp := fixtureEnv(t)
	if err := os.MkdirAll(filepath.Join(tmp, "cache", "drift", "groups.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, errs, rc := run(t, "drift", "--since", "30d", "--yes", "--concurrency", "1")
	if rc != 1 || !strings.Contains(errs, "the result could not be saved") {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
}

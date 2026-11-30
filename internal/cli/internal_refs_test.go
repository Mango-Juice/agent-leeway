package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

// internalRef is a reference into the project's private design notes (a numbered note, a section of one): it
// means nothing to a reader of a report, of `prices --edit`'s copy or of the data files.
var internalRef = regexp.MustCompile(`docs/[0-9]|§[0-9]|public/docs/`)

// No report file and no built-in data file carries such a reference.
func TestNoInternalRefsInOutputs(t *testing.T) {
	fixtureEnv(t)
	dir := t.TempDir()
	if _, errs, rc := run(t, "report", "--include-auto", "--out", dir); rc != 0 {
		t.Fatalf("report rc %d\n%s", rc, errs)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "report-*"))
	if len(files) != 2 {
		t.Fatalf("report files: %v", files)
	}
	for _, p := range files {
		b, _ := os.ReadFile(p)
		if m := internalRef.FindString(string(b)); m != "" {
			t.Errorf("%s has %q", filepath.Base(p), m)
		}
	}
	for name, b := range map[string][]byte{"prices.json": assets.Prices, "judges.json": assets.Judges, "advice.json": assets.Advice} {
		if m := internalRef.FindString(string(b)); m != "" {
			t.Errorf("%s has %q", name, m)
		}
	}
}

// The public documents (README, CHANGELOG, CONTRIBUTING, docs/) do not cite an internal design note either. A "§"
// there is a section of the public document itself (validation.md §1.4), so only note paths are looked for.
func TestNoInternalRefsInPublicDocs(t *testing.T) {
	notePath := regexp.MustCompile(`docs/[0-9]|public/docs/`)
	files, _ := filepath.Glob(repo("docs", "*.md"))
	for _, n := range []string{"README.md", "CHANGELOG.md", "CONTRIBUTING.md"} {
		files = append(files, repo(n))
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		if m := notePath.FindString(string(b)); m != "" {
			t.Errorf("%s has %q", filepath.Base(p), m)
		}
	}
}

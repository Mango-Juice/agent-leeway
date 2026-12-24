package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Antigravity CLI (experimental), cost side end to end on the synthetic fixtures: `leak --tool agy` and
// `report --tool agy` (Markdown and terminal, en and ko). The cache misses are a reference table by gap, outside
// the leak and the rating, and both say the support is experimental.
func TestAgyCostSide(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	out, errs, rc := run(t, "leak", "--tool", "agy", "--no-archived")
	if rc != 0 {
		t.Fatalf("leak: %d %s", rc, errs)
	}
	golden(t, "leak-agy.txt", out)
	for _, want := range []string{"5 to 60 min $0.03 (1)", "Same command repeated (3rd run onward)"} {
		if !strings.Contains(out, want) {
			t.Errorf("leak: missing %q", want)
		}
	}
	if strings.Contains(out, "1. \n") || strings.Contains(out, "mechanical leak $0.05") {
		t.Error("leak: the gap re-processing must stay out of the leak and the fixes")
	}
	for _, lang := range []string{"en", "ko"} {
		dir := filepath.Join(t.TempDir(), "r")
		term, errs, rc := run(t, "report", "--tool", "agy", "--lang", lang, "--out", dir)
		if rc != 0 {
			t.Fatalf("report: %d %s", rc, errs)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
		if len(files) != 1 {
			t.Fatalf("files %v", files)
		}
		md, _ := os.ReadFile(files[0])
		golden(t, "report-agy."+lang+".md", string(md))
		golden(t, "report-agy-terminal."+lang+".txt", strings.ReplaceAll(term, dir+string(filepath.Separator), "<reports>/"))
		exp := map[string]string{"en": "Antigravity CLI is read experimentally", "ko": "Antigravity CLI는 실험적으로 읽습니다"}[lang]
		gap := map[string]string{"en": "Antigravity CLI: text re-read, by time since the last response", "ko": "Antigravity CLI: 쉰 시간별로 다시 읽은 비용"}[lang]
		if !strings.Contains(string(md), exp) || !strings.Contains(term, exp) || !strings.Contains(string(md), gap) {
			t.Errorf("%s: the experimental note or the gap block is missing", lang)
		}
	}
}

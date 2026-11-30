package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// A check from the agy judge validation, free (no model call), on the product's own excerpt builder:
//   - every gold quote is verbatim at its location (U#, A#, I#) in the judge input of the agy-shape fixture, and
//     of the twin (the same conversation as a Claude Code log) where there is one;
//   - the agy-shape and twin-shape judge inputs differ only in expected lines: the activity summary (tool sets
//     differ by design), the agy marker lines ([setting change], [skill]), the twin's interruption line, and the
//     session header.
//
// It needs the validation fixtures, which are not in this repository (without them it is skipped):
//
//	LEEWAY_AGY_FIXTURES=<dir> go test ./internal/cli -run TestAgyExcerptKeepsGoldQuotes -v
//
// LEEWAY_AGY_QUOTES_OUT=<file> also writes every differing line pair, for review.
func TestAgyExcerptKeepsGoldQuotes(t *testing.T) {
	dir := os.Getenv("LEEWAY_AGY_FIXTURES")
	if dir == "" {
		t.Skip("LEEWAY_AGY_FIXTURES not set")
	}
	type quote struct{ Loc, Quote string }
	type gold struct {
		ID     string `json:"id"`
		Conv   string `json:"agy_conversation_id"`
		Twin   string `json:"twin_session_id"`
		Events []struct {
			Evidence    []quote `json:"evidence"`
			Instruction *quote  `json:"instruction"`
		} `json:"events"`
		Defects []quote `json:"defect_reports"`
		Changes []quote `json:"intent_changes"`
		Refine  []quote `json:"refinements"`
		Builder any     `json:"requires_builder"`
	}
	f, err := os.Open(filepath.Join(dir, "gold.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var golds []gold
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var g gold
		if err := json.Unmarshal(sc.Bytes(), &g); err != nil {
			t.Fatal(err)
		}
		golds = append(golds, g)
	}
	tmp := t.TempDir()
	copyTo := func(src, dst string) {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	brain, claude := filepath.Join(tmp, "brain"), filepath.Join(tmp, "claude")
	for _, g := range golds {
		copyTo(filepath.Join(dir, "agy", g.ID+".transcript_full.jsonl"), filepath.Join(brain, g.Conv, ".system_generated", "logs", "transcript_full.jsonl"))
		if g.Twin != "" {
			copyTo(filepath.Join(dir, "twin", g.ID+".jsonl"), filepath.Join(claude, "-workspace-"+strings.ToLower(g.ID), g.Twin+".jsonl"))
		}
	}
	for k, v := range map[string]string{"LEEWAY_NOW": "2026-11-27T00:00:00Z", "LEEWAY_CONFIG": filepath.Join(tmp, "config"), "LEEWAY_CACHE": filepath.Join(tmp, "cache"),
		"CLAUDE_CONFIG_DIR": filepath.Join(tmp, "claude-home"), "HOME": filepath.Join(tmp, "home")} {
		t.Setenv(k, v)
	}
	empty := filepath.Join(tmp, "empty")
	_ = os.MkdirAll(empty, 0o755)
	now := config.Now()
	since, _ := parseSince("400d", now)
	o := logOpts{since: "400d", claudeDir: claude, codexDir: empty, agyDir: brain, noArchived: true}
	tb, err := loadTables(&o, since, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := loadRubric(&driftOpts{})
	if err != nil {
		t.Fatal(err)
	}
	sel := drift.Select(tb, since, now, nil, "", true, 0)
	items := drift.Prepare(drift.NewRenderer(tb), sel, rb, map[string]string{"agy": "claude:opus", "claude": "claude:opus"}, false)
	byKey := map[string]drift.Item{}
	for _, it := range items {
		byKey[it.Key] = it
	}
	var report []string
	missing, checked, nTwin := 0, 0, 0
	for _, g := range golds {
		var qs []quote
		for _, e := range g.Events {
			qs = append(qs, e.Evidence...)
			if e.Instruction != nil {
				qs = append(qs, *e.Instruction)
			}
		}
		qs = append(append(append(qs, g.Defects...), g.Changes...), g.Refine...)
		shapes := [][2]string{{"agy", "agy:" + g.Conv}}
		if g.Twin != "" {
			shapes = append(shapes, [2]string{"twin", "claude:" + g.Twin})
		}
		for _, sh := range shapes {
			it, ok := byKey[sh[1]]
			if !ok {
				t.Errorf("%s %s: session not in the judge input", g.ID, sh[0])
				missing += len(qs)
				continue
			}
			for _, q := range qs {
				checked++
				if !strings.Contains(it.Locs[q.Loc], q.Quote) {
					missing++
					t.Errorf("%s %s: quote not at %s: %q", g.ID, sh[0], q.Loc, q.Quote)
				}
			}
		}
		if g.Twin == "" {
			continue
		}
		nTwin++
		a, b := byKey["agy:"+g.Conv], byKey["claude:"+g.Twin]
		for _, d := range lineDiff(strings.Split(a.Body, "\n"), strings.Split(b.Body, "\n")) {
			report = append(report, g.ID+"\t"+d.side+"\t"+d.line)
			if !expectedDiff(d.line) {
				t.Errorf("%s: unexpected %s-only line: %q", g.ID, d.side, d.line)
			}
		}
	}
	t.Logf("agy quotes: %d fixtures, %d quote checks (agy and twin), %d missing; %d agy/twin pairs compared", len(golds), checked, missing, nTwin)
	if p := os.Getenv("LEEWAY_AGY_QUOTES_OUT"); p != "" {
		sort.Strings(report)
		_ = os.WriteFile(p, []byte(strings.Join(report, "\n")+"\n"), 0o600)
	}
}

// expectedLine are the lines the agy-shape and twin-shape judge inputs may differ in.
var expectedLine = regexp.MustCompile(`^(\[A\d+\] activity: |activity: |\[setting change\] |\[skill\] |\(the user interrupted the agent\)$|$)`)

func expectedDiff(l string) bool {
	if expectedLine.MatchString(l) {
		return true
	}
	// a request line whose only difference is the agy marker lines put before it
	return regexp.MustCompile(`^\[U\d+\]( \[slash command\])? \[(setting change|skill)\] `).MatchString(l)
}

type diffLine struct{ side, line string }

// lineDiff is a longest-common-subsequence diff: the lines only in a ("agy") or only in b ("twin").
func lineDiff(a, b []string) []diffLine {
	n, m := len(a), len(b)
	L := make([][]int, n+1)
	for i := range L {
		L[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				L[i][j] = L[i+1][j+1] + 1
			} else {
				L[i][j] = max(L[i+1][j], L[i][j+1])
			}
		}
	}
	var out []diffLine
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			i, j = i+1, j+1
		case L[i+1][j] >= L[i][j+1]:
			out = append(out, diffLine{"agy", a[i]})
			i++
		default:
			out = append(out, diffLine{"twin", b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, diffLine{"agy", a[i]})
	}
	for ; j < m; j++ {
		out = append(out, diffLine{"twin", b[j]})
	}
	return out
}

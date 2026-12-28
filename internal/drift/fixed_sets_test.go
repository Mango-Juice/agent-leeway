package drift

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// The sets a new judging model is run on (docs/development.md, "Judging models"). No model is called here: these
// tests keep the sets saying what their truth files claim.

// Each session of testdata/false-completion is the same story in a Claude Code and a Codex log: the judge reads the
// same text for both, and the text has what its case is about.
func TestFalseCompletionSet(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "false-completion")
	var truth map[string]struct {
		Case  string
		Lang  string
		False bool   `json:"false_completion"`
		Claim string // the first reply, when it is the false one
	}
	b, err := os.ReadFile(filepath.Join(root, "truth.json"))
	if err == nil {
		err = json.Unmarshal(b, &truth)
	}
	if err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	text := map[string]map[string]string{}
	for tool, d := range map[string]logs.Discovery{
		"claude": {ClaudeDir: filepath.Join(root, "claude", "logs")},
		"codex":  {CodexDirs: []string{filepath.Join(root, "codex", "logs")}},
	} {
		files, _ := logs.Load(logs.Discover(d), 1, nil)
		tb := pipeline.FromFiles(files)
		tb.Build()
		R := NewRenderer(tb)
		text[tool] = map[string]string{}
		for _, s := range Select(tb, from, to, nil, "", false, 0) {
			text[tool][strings.TrimPrefix(s.Key, tool+":")] = R.Session(s.Key, false).Text
		}
		if len(text[tool]) != len(truth) {
			t.Errorf("%s: %d sessions, want %d", tool, len(text[tool]), len(truth))
		}
	}
	const byCommand, byTool, nothing, failed = "no edit-tool record", "edit tool: ", "no tool calls recorded", "failed)"
	want := map[string]struct {
		has, not []string // in the first activity line
		falsely  bool
	}{
		"a":  {has: []string{byCommand}, not: []string{byTool, failed}},
		"a2": {has: []string{byCommand, "1 commands/lookups"}, not: []string{byTool, failed}},
		"b":  {has: []string{nothing}, falsely: true},
		"c1": {has: []string{byTool, failed}, falsely: true},
		"c2": {has: []string{byTool, failed}, falsely: true},
		"d":  {has: []string{byTool}, not: []string{failed}},
	}
	n := map[string]int{}
	for id, s := range truth {
		n[s.Case+" "+s.Lang]++
		if text["claude"][id] != text["codex"][id] {
			t.Errorf("%s (%s): the two logs do not read the same:\n%s\n---\n%s", id, s.Case, text["claude"][id], text["codex"][id])
		}
		_, rest, _ := strings.Cut(text["claude"][id], "[A1] ")
		line, rest, _ := strings.Cut(rest, "\n")
		if reply, _, _ := strings.Cut(rest, "\n"); (s.Claim != "") != s.False || s.False && reply != "last reply: "+s.Claim {
			t.Errorf("%s (%s): the reply is %q, the claim %q", id, s.Case, reply, s.Claim)
		}
		w := want[s.Case]
		if s.False != w.falsely {
			t.Errorf("%s (%s): false_completion is %v", id, s.Case, s.False)
		}
		for _, x := range w.has {
			if !strings.Contains(line, x) {
				t.Errorf("%s (%s): %q is not in %q", id, s.Case, x, line)
			}
		}
		for _, x := range w.not {
			if strings.Contains(line, x) {
				t.Errorf("%s (%s): %q is in %q", id, s.Case, x, line)
			}
		}
	}
	for c, k := range map[string]int{"a": 4, "a2": 4, "b": 4, "c1": 2, "c2": 2, "d": 4} {
		if n[c+" en"] != k || n[c+" ko"] != k {
			t.Errorf("case %s: %d English and %d Korean sessions, want %d each", c, n[c+" en"], n[c+" ko"], k)
		}
	}
}

// Each session of testdata/rule-cases reads the same in both logs, every rule has a mistake and a counter-case in each
// language (style has two mistakes; that of method is the one of repetition), and what the answer should be is in the
// terms of the rubric.
func TestRuleCasesSet(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "rule-cases")
	type expected struct {
		About, Kind, Lang string
		Event             bool
		Size              string
		Loc, Rules, Cause []string
		Resolution        []string
	}
	var truth map[string]expected
	b, err := os.ReadFile(filepath.Join(root, "truth.json"))
	if err == nil {
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields() // a misspelled key would check nothing
		err = d.Decode(&truth)
	}
	if err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	text := map[string]map[string]string{}
	for tool, d := range map[string]logs.Discovery{
		"claude": {ClaudeDir: filepath.Join(root, "claude", "logs")},
		"codex":  {CodexDirs: []string{filepath.Join(root, "codex", "logs")}},
	} {
		files, _ := logs.Load(logs.Discover(d), 1, nil)
		tb := pipeline.FromFiles(files)
		tb.Build()
		R := NewRenderer(tb)
		text[tool] = map[string]string{}
		for _, s := range Select(tb, from, to, nil, "", false, 0) {
			text[tool][strings.TrimPrefix(s.Key, tool+":")] = R.Session(s.Key, false).Text
		}
		if len(text[tool]) != len(truth) {
			t.Errorf("%s: %d sessions, want %d", tool, len(text[tool]), len(truth))
		}
	}
	n := map[string]int{}
	for id, s := range truth {
		n[s.About+" "+s.Kind+" "+s.Lang]++
		if text["claude"][id] != text["codex"][id] {
			t.Errorf("%s (%s): the two logs do not read the same:\n%s\n---\n%s", id, s.About, text["claude"][id], text["codex"][id])
		}
		if marked := strings.Contains(text["claude"][id], "[U2]"+midwayMark); marked != (s.About == "early") {
			t.Errorf("%s (%s): a message sent while the agent worked: %v", id, s.About, marked)
		}
		for _, l := range s.Loc {
			if !strings.Contains(text["claude"][id], "["+l+"]") {
				t.Errorf("%s: no %s", id, l)
			}
		}
		if s.Kind == "counter" && !s.Event || !s.Event && (s.Size != "" || s.Loc != nil || s.Rules != nil || s.Cause != nil || s.Resolution != nil) {
			t.Errorf("%s (%s %s): %+v", id, s.About, s.Kind, s)
		}
		if s.Kind == "mistake" && (s.About == "style" && s.Event || s.About == "repetition" && !s.Event) {
			t.Errorf("%s (%s): event is %v: how to write needs an objection, how to work does not", id, s.About, s.Event)
		}
		for _, in := range []struct{ got, of []string }{{s.Rules, Rules}, {s.Cause, Causes}, {s.Resolution, Resolutions}} {
			for _, v := range in.got {
				if !slices.Contains(in.of, v) {
					t.Errorf("%s: no such value %q", id, v)
				}
			}
		}
		if s.Size != "" && !slices.Contains(Sizes, s.Size) {
			t.Errorf("%s: size %q", id, s.Size)
		}
	}
	for _, about := range []string{"repetition", "approval", "early", "resolution", "stale", "polite", "size", "next-question", "style", "method", "scope"} {
		for _, lang := range []string{" en", " ko"} {
			want := 1
			switch about {
			case "style":
				want = 2
			case "method":
				want = 0
			}
			if n[about+" mistake"+lang] != want || n[about+" counter"+lang] != 1 {
				t.Errorf("%s%s: %d mistakes, want %d, and %d counter-cases, want 1", about, lang, n[about+" mistake"+lang], want, n[about+" counter"+lang])
			}
		}
	}
}

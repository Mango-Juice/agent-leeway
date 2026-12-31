package leak

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/testfake"
)

// The estimate of every fixture log is the stored one.
func TestIdleGolden(t *testing.T) {
	root := testdata("logs")
	var got strings.Builder
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintln(&got, filepath.ToSlash(rel))
		if e := Estimate(p, fxNow); e != nil {
			fmt.Fprintf(&got, "  %s %s, %d tokens at %s, %.6f min ago, expired %t, resuming $%.6f\n",
				e.Tool, e.Model.S, e.ContextTokens, e.TS, e.GapMin, e.Expired, e.ResumeCost)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sameText(t, "idle.txt", testfake.Golden(t, "idle.txt", got.String()), got.String())
}

// idle shows project labels and short keys, never a folder path or a full file name.
func TestIdleReportLabels(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	out := IdleReport(filepath.Join(root, "claude"), filepath.Join(root, "codex"), 3650, fxNow.Add(24*time.Hour))
	if !strings.Contains(out, "데모 프로젝트") || !strings.Contains(out, "proyecto") {
		t.Errorf("project labels missing:\n%s", out)
	}
	for _, bad := range []string{root, "-tmp-", ".jsonl", "rollout-"} {
		if strings.Contains(out, bad) {
			t.Errorf("idle output contains %q:\n%s", bad, out)
		}
	}
}

// The cache lifetime a session's age is held against: Codex by its model, Claude by its last write.
func TestResumeLifetime(t *testing.T) {
	for _, c := range []struct {
		tool, model string
		fiveMinute  bool
		want        float64
	}{{"codex", "gpt-6.2-astra", false, 30}, {"claude", "claude-opus-5-5", false, 60}, {"claude", "claude-opus-5-5", true, 5}} {
		if _, ttl, _ := resumePrice(&Last{Tool: c.tool, Model: logs.Some(c.model), ContextTokens: 1000, FiveMinute: c.fiveMinute}, fxNow); ttl != c.want {
			t.Errorf("%s, 5-minute write %t: %v minutes, want %v", c.model, c.fiveMinute, ttl, c.want)
		}
	}
}

const codexStart = `{"timestamp":"2026-01-19T09:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"/w/app"}}
{"timestamp":"2026-01-19T09:00:01Z","type":"turn_context","payload":{"cwd":"/w/app","model":"gpt-5.4-mini"}}
`

// A long turn puts the model's name far before the last response: the price is still that model's.
func TestIdleFindsTheModelOfALongTurn(t *testing.T) {
	const usage = `{"timestamp":"2026-01-19T09:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":200000}}}}` + "\n"
	for _, mb := range []int{0, 2, 5} { // in the last megabyte, in the part read for the response, before it
		p := filepath.Join(t.TempDir(), "rollout.jsonl")
		output := `{"type":"response_item","payload":{"type":"function_call_output","output":"` + strings.Repeat("x", mb<<20) + `"}}` + "\n"
		if err := os.WriteFile(p, []byte(codexStart+output+usage), 0o644); err != nil {
			t.Fatal(err)
		}
		if e := Estimate(p, fxNow); e == nil || e.Model.S != "gpt-5.4-mini" {
			t.Errorf("%d MB after the model's name: %+v", mb, e)
		}
	}
}

// A session that moved to a subfolder keeps the project it started in, as in the leak check.
func TestIdleProjectIsWhereTheSessionStarted(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "project", "s.jsonl")
	line := func(cwd string) string {
		return `{"timestamp":"2026-01-19T09:00:05Z","cwd":"` + cwd + `","type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":200000}}}` + "\n"
	}
	os.Mkdir(filepath.Dir(p), 0o755)
	picture := `{"type":"user","cwd":"/w/shop","image":"` + strings.Repeat("x", 1<<20) + `"}` + "\n"
	for want, log := range map[string]string{"shop": `{"type":"summary"}` + "\n" + line("/w/shop") + line("/w/shop/cart"),
		"cart": picture + line("/w/shop/cart")} { // the start is too long to look at: where the session is now
		if err := os.WriteFile(p, []byte(log), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := IdleReport(dir, t.TempDir(), 3650, fxNow.Add(24*time.Hour)); !strings.Contains(out, " · "+want+" · ") {
			t.Errorf("want project %s:\n%s", want, out)
		}
	}
}

// Only a turn_context that names a model says which one: an empty name, or a record that only quotes such a line, does not.
func TestIdleSkipsWhatNamesNoModel(t *testing.T) {
	const usage = `{"timestamp":"2026-01-19T09:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":200000}}}}` + "\n"
	for name, record := range map[string]string{
		"an empty name":  `{"type":"turn_context","payload":{"cwd":"/w/app","model":""}}`,
		"another record": `{"type":"response_item","payload":{"type":"turn_context","model":"gpt-6.2-astra"}}`,
	} {
		for _, mb := range []int{0, 5} { // found among the last lines, or only in the whole file
			p := filepath.Join(t.TempDir(), "rollout.jsonl")
			output := `{"type":"response_item","payload":{"type":"function_call_output","output":"` + strings.Repeat("x", mb<<20) + `"}}` + "\n"
			writeLog(t, p, codexStart+record+"\n"+output+usage)
			if e := Estimate(p, fxNow); e == nil || e.Model.S != "gpt-5.4-mini" {
				t.Errorf("%s, %d MB: %+v", name, mb, e)
			}
		}
	}
}

func writeLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A price that is not the model's own is marked, with the model it was taken from.
func TestIdleMarksAnAssumedPrice(t *testing.T) {
	for _, c := range []struct {
		tool, model string
		marked      bool
	}{
		{"claude", "claude-opus-5-5", false}, {"claude", "claude-9-unheard-of", true},
		{"codex", "gpt-5.4-mini", false}, {"codex", "gpt-9-unheard-of", true},
	} {
		claudeDir, codexDir := t.TempDir(), t.TempDir()
		if c.tool == "claude" {
			writeLog(t, filepath.Join(claudeDir, "project", "s.jsonl"),
				`{"timestamp":"2026-01-19T09:00:05Z","cwd":"/w/app","type":"assistant","message":{"model":"`+c.model+`","usage":{"input_tokens":200000}}}`+"\n")
		} else {
			writeLog(t, filepath.Join(codexDir, "2026", "01", "19", "rollout-2026-01-19T09-00-00-x.jsonl"),
				strings.Replace(codexStart, "gpt-5.4-mini", c.model, 1)+
					`{"timestamp":"2026-01-19T09:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":200000}}}}`+"\n")
		}
		out := IdleReport(claudeDir, codexDir, 3650, fxNow.Add(24*time.Hour))
		if !strings.Contains(out, " · app · ") || strings.Contains(out, "assumed price, that of "+config.Prices().FallbackRow(c.tool).ID) != c.marked {
			t.Errorf("%s:\n%s", c.model, out)
		}
	}
}

// Resuming is priced at the time it would happen, not at that of the last response.
func TestResumeHasThePriceOfToday(t *testing.T) {
	rows := config.Prices().Models
	defer func() { config.Prices().Models = rows }()
	config.Prices().Models = []config.ModelPrice{{ID: "gpt-5.4-mini", Provider: "openai", Rates: config.Rates{Input: 2, CacheRead: 1, Output: 1},
		Changes: []config.PriceChange{{From: "2027-01-01", Rates: config.Rates{Input: 5, CacheRead: 1, Output: 1}}}}}
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	const usage = `{"timestamp":"2026-12-31T12:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1000000}}}}` + "\n"
	if err := os.WriteFile(p, []byte(codexStart+usage), 0o644); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]float64{"2026-12-31T23:59:59Z": 1, "2027-01-01T00:00:00Z": 4} {
		now, _ := time.Parse(time.RFC3339, day)
		if e := Estimate(p, now); e == nil || e.ResumeCost != want || e.Assumed {
			t.Errorf("%s: %+v, want $%v", day, e, want)
		}
	}
}

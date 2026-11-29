package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agySwitch is an Antigravity CLI conversation whose model changes without the user switching: Orchestrator hands
// steps from the planner (Gemini 4 Neon) to the executor (Gemini 4 Hydrogen) and back within one response, then
// /effort low moves to another model variant. No step reads the cache, so every later response re-processes the
// prefix it already sent.
var agySwitch = []string{
	`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T09:00:00.000Z","content":"<USER_REQUEST>\nAdd input validation to the signup form and run the tests.\n</USER_REQUEST>"}`,
	`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:05.000Z","model":"gemini-4-neon-high","input_tokens":40000,"cache_read_tokens":0,"output_tokens":300,"tool_calls":[{"name":"read_file","args":{"Path":"/workspace/signup/form.ts"}}]}`,
	`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-15T09:00:06.000Z","content":"Showing lines 1-40 of 40"}`,
	`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:10.000Z","model":"gemini-4-hydrogen-tiered-high","input_tokens":41000,"cache_read_tokens":0,"output_tokens":400,"tool_calls":[{"name":"run_command","args":{"CommandLine":"npm test","WaitMsBeforeAsync":5000,"toolSummary":"run"}}]}`,
	`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-01-15T09:00:12.000Z","content":"Command exited with code 0.\nCommand output:\nok"}`,
	`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:00:15.000Z","model":"gemini-4-neon-high","input_tokens":42000,"cache_read_tokens":0,"output_tokens":350,"content":"Done; the tests pass."}`,
	`{"step_index":6,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-15T09:01:00.000Z","content":"<USER_REQUEST>\n/effort low\n</USER_REQUEST>"}`,
	`{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-15T09:01:05.000Z","model":"gemini-4-neon-low","input_tokens":43000,"cache_read_tokens":0,"output_tokens":200,"content":"Ok."}`,
}

// A model or effort change in an Antigravity CLI conversation is not counted as the user's switch mid-session
// (mid_switch): agy logs no switch event and its re-processing is never a reset, so the amount goes only to the
// reference table by gap, outside the leak, the habits and the fixes, and no "pick the model first" card appears.
func TestAgyModelChangeIsNotMidSwitch(t *testing.T) {
	fixtureEnv(t)
	brain := filepath.Join(t.TempDir(), "brain")
	logs := filepath.Join(brain, "7a9e0000-0000-4000-8000-00000000b001", ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "transcript_full.jsonl"), []byte(strings.Join(agySwitch, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEEWAY_AGY_DIR", brain)
	out, errs, rc := run(t, "leak", "--tool", "agy", "--no-archived", "--json")
	if rc != 0 {
		t.Fatalf("leak: %d %s", rc, errs)
	}
	var R struct {
		Total  float64 `json:"total_usd"`
		Leak   float64 `json:"leak_usd"`
		Causes []struct {
			Cause string
			USD   float64
		}
		Habits []struct {
			Habit string
			USD   float64
		}
		Info struct {
			Gaps []struct {
				Gap string
				USD float64
			} `json:"agy_cache_gaps"`
		}
	}
	if err := json.Unmarshal([]byte(out), &R); err != nil {
		t.Fatal(err)
	}
	if R.Total <= 0 || R.Leak != 0 {
		t.Errorf("spend %v, leak %v: the re-processing after a model change must stay out of the leak", R.Total, R.Leak)
	}
	for _, c := range R.Causes {
		if c.USD != 0 {
			t.Errorf("cause %s: %v", c.Cause, c.USD)
		}
	}
	for _, h := range R.Habits {
		if h.USD != 0 {
			t.Errorf("habit %s: %v", h.Habit, h.USD)
		}
	}
	if len(R.Info.Gaps) != 3 || R.Info.Gaps[0].Gap != "short" || R.Info.Gaps[0].USD <= 0 {
		t.Errorf("gaps %+v: the re-processing belongs in the table by gap", R.Info.Gaps)
	}
	for _, lang := range []string{"en", "ko"} {
		dir := filepath.Join(t.TempDir(), "r")
		term, errs, rc := run(t, "report", "--tool", "agy", "--lang", lang, "--out", dir)
		if rc != 0 {
			t.Fatalf("report: %d %s", rc, errs)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.html"))
		if len(files) != 1 {
			t.Fatalf("files %v", files)
		}
		h, _ := os.ReadFile(files[0])
		for _, bad := range []string{"Pick the model", "모델은 시작할 때", "f-leak-mid-switch", "leak-mid-switch"} {
			if strings.Contains(string(h)+term, bad) {
				t.Errorf("%s: %q in the report", lang, bad)
			}
		}
	}
}

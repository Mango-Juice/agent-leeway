package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A trap found in the agy validation: the header tag "[slash command]" was followed on the same line
// by the builder's "[skill]" marker, so a judge copying that line quoted text no location holds. Now the line after
// the header is the user's own words, the marker follows under the request (also after a request ending in a
// blank line), a quote of the marker alone verifies, and header tags stay outside every location, as for Claude
// Code slash commands.
func TestAgyMarkerLayout(t *testing.T) {
	tmp := t.TempDir()
	conv := "7a9e0000-0000-4000-8000-0000000000aa"
	d := filepath.Join(tmp, "brain", conv, ".system_generated", "logs")
	_ = os.MkdirAll(d, 0o755)
	line := func(m map[string]any) string { b, _ := json.Marshal(m); return string(b) + "\n" }
	body := line(map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE", "created_at": "2026-10-22T09:10:40Z",
		"content": "<USER_REQUEST>\n/commit-helper commit what changed\n\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/commit-helper is a [Slash Command]:\n<SKILL>The user requested you read and use the \"commit-helper\" skill. The path to the skill file is:\n/workspace/.agents/skills/commit-helper/SKILL.md</SKILL>\n</ADDITIONAL_METADATA>"}) +
		line(map[string]any{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": "2026-10-22T09:10:50Z",
			"model": "gemini-4-neon-high", "input_tokens": 10, "cache_read_tokens": 0, "output_tokens": 5, "content": "Committed."}) +
		line(map[string]any{"step_index": 2, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE", "created_at": "2026-10-22T09:11:40Z",
			"content": "<USER_REQUEST>\nthanks\n</USER_REQUEST>"}) // a typed request: a session with only a slash command is not selected
	if err := os.WriteFile(filepath.Join(d, "transcript_full.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"LEEWAY_NOW": "2026-11-27T00:00:00Z", "LEEWAY_CONFIG": filepath.Join(tmp, "config"), "LEEWAY_CACHE": filepath.Join(tmp, "cache"), "HOME": filepath.Join(tmp, "home")} {
		t.Setenv(k, v)
	}
	since, _ := parseSince("400d", config.Now())
	o := logOpts{since: "400d", tool: "agy", agyDir: filepath.Join(tmp, "brain"), noArchived: true}
	tb, err := loadTables(&o, since, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := loadRubric(&driftOpts{})
	if err != nil {
		t.Fatal(err)
	}
	items := drift.Prepare(drift.NewRenderer(tb), drift.Select(tb, since, config.Now(), nil, "", true, 0), rb, map[string]string{"agy": "claude:opus"}, false)
	if len(items) != 1 {
		t.Fatalf("items %d", len(items))
	}
	it := items[0]
	if !strings.Contains(it.Body, "[U1] [slash command] /commit-helper commit what changed\n[skill] commit-helper\n") {
		t.Fatalf("layout:\n%s", it.Body)
	}
	check := func(q string) float64 {
		out, _ := py.Loads(`{"events":[{"loc":"U1","evidence":[{"loc":"U1","quote":` + py.Dumps(py.String(q)) + `}]}]}`)
		v := drift.Verify(out, it.Locs)
		n, _ := v.Get("bad_quotes").Num()
		return n
	}
	if check("/commit-helper commit what changed") != 0 {
		t.Error("a quote of the request does not verify")
	}
	if check("[skill] commit-helper") != 1 {
		t.Error("the marker line, which Leeway adds, passes for the user's words")
	}
	if check("[slash command] [skill] commit-helper") != 1 {
		t.Error("a header tag is not part of the location")
	}
}

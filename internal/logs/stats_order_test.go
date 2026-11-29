package logs

import (
	"reflect"
	"testing"
)

// The unknown record types are listed by tool (Claude Code, Codex, Antigravity CLI, then others), then by type,
// whatever order they were met in.
func TestUnknownKindsOrder(t *testing.T) {
	want := []string{"claude:a", "claude:b", "codex:mystery_record", "agy:NEW_STEP_KIND", "agy:z", "zzz:x"}
	for i := 0; i < 50; i++ {
		var s Stats
		for _, k := range []string{"zzz:x", "agy:z", "codex:mystery_record", "claude:b", "agy:NEW_STEP_KIND", "claude:a"} {
			s.unknown(k)
		}
		var all Stats
		all.Add(s)
		if got := all.UnknownKinds(); !reflect.DeepEqual(got, want) {
			t.Fatalf("run %d: %v", i, got)
		}
	}
}

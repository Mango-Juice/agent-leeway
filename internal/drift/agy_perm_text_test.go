package drift

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A run in another permission mode and a run that says no mode stop agy judging with two different lines, and
// the second has no empty quotes. The decision is the same: both stop the check (ErrConfig).
func TestAgyPermLinesDiffer(t *testing.T) {
	got := map[string]string{}
	for _, behave := range []string{"strict", "no-perm"} {
		fakeAgy(t)
		t.Setenv("LEEWAY_FAKE_AGY", behave)
		_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute)
		var ec *ErrConfig
		if !errors.As(err, &ec) {
			t.Fatalf("%s: %v", behave, err)
		}
		got[behave] = err.Error()
	}
	if !strings.Contains(got["strict"], `"strict"`) || strings.Contains(got["no-perm"], `""`) || got["strict"] == got["no-perm"] {
		t.Fatalf("lines:\n%s\n%s", got["strict"], got["no-perm"])
	}
}

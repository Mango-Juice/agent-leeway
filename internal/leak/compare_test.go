package leak

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// leakDoc is a `leak --json` document of a window; more are further fields, each with a comma before it.
func leakDoc(t *testing.T, start, end string, leakUSD float64, causes, more string) py.Value {
	t.Helper()
	v, err := py.Loads(fmt.Sprintf(`{"window_start": "%sT00:00:00+00:00", "window_end": "%sT00:00:00+00:00", "total_usd": 100, "leak_usd": %g, "causes": [%s], "habits": []%s}`,
		start, end, leakUSD, causes, more))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Two documents that counted different sets of causes: each cause is compared on its own, the total and
// the habits are not (a 0.1.7 file has no screenshots cause).
func TestCompareAcrossCauseSets(t *testing.T) {
	const expiry = `{"cause": "expiry", "usd": 2, "count": 1}`
	old := leakDoc(t, "2026-10-01", "2026-10-31", 2, expiry, "")
	now := leakDoc(t, "2026-10-01", "2026-10-31", 5, expiry+`, {"cause": "image", "usd": 3, "count": 4}`, fmt.Sprintf(`, "cause_set": %d`, CauseSet))
	for _, c := range []struct {
		before py.Value
		same   bool
	}{{old, false}, {now, true}} {
		out := Compare(c.before, now)
		if strings.Contains(out, messages.Compare["warn_causes"]) == c.same || strings.Contains(out, ")  total") != c.same {
			t.Errorf("same set %v:\n%s", c.same, out)
		}
	}
}

func TestCompareWarnsOnMismatchedWindows(t *testing.T) {
	out := Compare(leakDoc(t, "2026-01-01", "2026-01-31", 0.1, "", ""), leakDoc(t, "2026-01-24", "2026-01-31", 0.1, "", ""))
	for _, want := range []string{"30.0 days -> 7.0 days", "different lengths", "overlap", "all sessions"} { // the habit block covers all sessions
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

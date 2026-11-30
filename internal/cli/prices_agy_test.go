package cli

import (
	"strings"
	"testing"
)

// prices names the Antigravity CLI's fallback model and the Gemini caching source, as it does Claude Code's and
// Codex's.
func TestPricesNameAgy(t *testing.T) {
	fixtureEnv(t)
	out, errs, rc := run(t, "prices")
	if rc != 0 || !strings.Contains(out, "Codex gpt-6.2-astra, Antigravity CLI gemini-4-neon (and reported)") ||
		!strings.Contains(out, "  https://aistudio.google.com/docs/caching\n") {
		t.Fatalf("rc %d\n%s%s", rc, out, errs)
	}
}

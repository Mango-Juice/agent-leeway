package cli

import (
	"strings"
	"testing"
)

// leak --json lists by_tool in the tool table's order (claude, codex, agy), not by name.
func TestLeakByToolOrder(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LEEWAY_AGY_DIR", repo("testdata", "logs", "agy", "brain"))
	js, errs, rc := run(t, "leak", "--json", "--since", "3650d")
	i := strings.Index(js, `"by_tool": {`)
	if rc != 0 || i < 0 {
		t.Fatalf("rc %d\n%s", rc, errs)
	}
	bt := js[i : i+strings.Index(js[i:], "}")]
	c, x, a := strings.Index(bt, `"claude"`), strings.Index(bt, `"codex"`), strings.Index(bt, `"agy"`)
	if c < 0 || x < 0 || a < 0 || !(c < x && x < a) {
		t.Fatalf("by_tool order: %s", bt)
	}
}

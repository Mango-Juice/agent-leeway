package drift

import (
	"os"
	"testing"
	"time"
)

// A judge log line that cannot be written (the log is read-only) is no longer lost without a word: the call goes
// on as before (the refusal rules are unchanged), and the error is kept once for the check to say.
func TestAgyLogLineLostIsKept(t *testing.T) {
	fakeAgy(t)
	takeAgyLogLost()
	readOnly(t, AgyJudgeLog())
	_, _, _, err := Call(t.Context(), "agy:gemini-4-neon-high", Task, "x", time.Minute)
	if err != nil {
		t.Logf("call: %v", err)
	}
	if takeAgyLogLost() == nil {
		t.Fatal("the unwritten judge log line was not kept")
	}
	if takeAgyLogLost() != nil {
		t.Fatal("kept twice")
	}
}

// A deny hook log that exists but cannot be written is kept the same way (the hook still denies inside agy; only
// its count would be short). A missing hook log is not: the hook makes it.
func TestAgyHookLogUnwritableIsKept(t *testing.T) {
	dir := t.TempDir()
	if err := hookLogUnwritable(dir); err != nil {
		t.Fatalf("missing hook log: %v", err)
	}
	readOnly(t, AgyHookLog(dir))
	if _, err := os.Stat(AgyHookLog(dir)); err != nil || hookLogUnwritable(dir) == nil {
		t.Fatal("an unwritable hook log was not said")
	}
}

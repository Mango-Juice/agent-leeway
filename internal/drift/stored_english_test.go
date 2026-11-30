package drift

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// hangul says whether s has Korean letters.
func hangul(s string) bool {
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 {
			return true
		}
	}
	return false
}

func korean(t *testing.T) {
	messages.SetLang("ko")
	t.Cleanup(func() { messages.SetLang("en") })
}

// With the Korean interface, the agy judge log's outcome of a run in another permission mode stays English; the
// screen gets the Korean text.
func TestAgyPermStopStaysEnglish(t *testing.T) {
	korean(t)
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY", "strict")
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-high", Task, "x", time.Minute)
	if err == nil || hangul(err.Error()) || !hangul(shownText(err)) {
		t.Fatalf("stored %q, shown %q", err, shownText(err))
	}
	cs := agyChecks(t)
	if len(cs) != 1 || !strings.HasPrefix(cs[0].Outcome, "failed: agy ran with permission mode") || hangul(cs[0].Outcome) {
		t.Fatalf("judge log outcome: %+v", cs)
	}
}

// The error of an agy shim refusal is English as stored, Korean as shown.
func TestAgyShimTextStaysEnglish(t *testing.T) {
	korean(t)
	shim := agyShimArgs("C:/x/agy.bat")
	if shim == nil || hangul(shim.Error()) || !hangul(shownText(shim)) || !strings.Contains(shownText(shim), ".bat") {
		t.Fatalf("shim: stored %q, shown %q", shim, shownText(shim))
	}
}

// failCallsWith makes judgeOne's calls fail with err for the test.
func failCallsWith(t *testing.T, err error) {
	t.Helper()
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	judgeCall = func(context.Context, string, string, string, time.Duration) (string, config.Usage, float64, error) {
		return "", config.Usage{}, 0, err
	}
	t.Cleanup(func() { judgeCall = Call })
}

// A judge call that fails with a text in both languages: results.jsonl keeps the English one, the check's failed
// line shows the Korean one.
func TestResultsErrorStaysEnglish(t *testing.T) {
	korean(t)
	failCallsWith(t, &localErr{"stored in English", "화면에는 한국어"})
	items, rb := fixtureItems(t)
	cache := t.TempDir()
	var lines []string
	JudgeAll(context.Background(), cache, items[:1], rb, Options{Concurrency: 1, Timeout: time.Minute, Log: func(s string) { lines = append(lines, s) }})
	b, err := os.ReadFile(ResultsPath(cache))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := py.Loads(strings.TrimSpace(string(b)))
	if err != nil || rec.Get("error").S != "stored in English" {
		t.Fatalf("results.jsonl: %s (%v)", b, err)
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, "화면에는 한국어") || strings.Contains(all, "stored in English") {
		t.Fatalf("the failed line:\n%s", all)
	}
}

// A configuration stop is shown in the user's language.
func TestStopShownInLanguage(t *testing.T) {
	korean(t)
	failCallsWith(t, &ErrConfig{Msg: "stopped, in English", Local: "멈춤, 한국어로"})
	items, rb := fixtureItems(t)
	out := JudgeAll(context.Background(), t.TempDir(), items[:1], rb, Options{Concurrency: 1, Timeout: time.Minute})
	if !strings.Contains(out.StoppedReason, "멈춤, 한국어로") || strings.Contains(out.StoppedReason, "in English") {
		t.Fatalf("stop: %q", out.StoppedReason)
	}
}

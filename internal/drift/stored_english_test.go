package drift

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

func hangul(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Hangul, r) })
}

func korean(t *testing.T) {
	messages.SetLang("ko")
	t.Cleanup(func() { messages.SetLang("en") })
}

// With the Korean interface, the errors of agy judging, and the judge log's outcome, stay English as stored; the
// screen gets the Korean text.
func TestAgyErrorsStayEnglish(t *testing.T) {
	korean(t)
	fakeAgy(t, "strict")
	for _, err := range []error{askAgy(t.Context()), agyShimArgs("C:/x/agy.bat")} {
		if err == nil || hangul(err.Error()) || !hangul(shownText(err)) {
			t.Errorf("stored %q, shown %q", err, shownText(err))
		}
	}
	if cs := closedAgyRuns(); len(cs) != 1 || !strings.HasPrefix(cs[0].Outcome, "failed: agy ran with permission mode") || hangul(cs[0].Outcome) {
		t.Errorf("judge log outcome: %+v", cs)
	}
}

// failCallsWith makes judgeOne's calls fail with err for the test.
func failCallsWith(t *testing.T, err error) {
	t.Helper()
	t.Setenv("LEEWAY_JUDGE_CMD", "")
	judgeCall = func(context.Context, string, string, string, time.Duration) (Answer, error) {
		return Answer{}, err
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
	JudgeAll(t.Context(), cache, items[:1], rb, Options{Log: func(s string) { lines = append(lines, s) }})
	if recs := LoadResults(cache); len(recs) != 1 || recs[0].Get("error").S != "stored in English" {
		t.Errorf("results.jsonl: %s", readText(ResultsPath(cache)))
	}
	if all := strings.Join(lines, "\n"); !strings.Contains(all, "화면에는 한국어") || strings.Contains(all, "stored in English") {
		t.Errorf("the failed line:\n%s", all)
	}
}

// A configuration stop is shown in the user's language.
func TestStopShownInLanguage(t *testing.T) {
	failCallsWith(t, &ErrConfig{Msg: "stopped, in English", Local: "멈춤, 한국어로"})
	items, rb := fixtureItems(t)
	out := JudgeAll(t.Context(), t.TempDir(), items[:1], rb, Options{})
	if !strings.Contains(out.StoppedReason, "멈춤, 한국어로") || strings.Contains(out.StoppedReason, "in English") {
		t.Fatalf("stop: %q", out.StoppedReason)
	}
}

package messages

import (
	"strings"
	"testing"
)

// The privacy line for a check that judges Antigravity CLI sessions is the plain one with only the part about
// where a session goes changed, in both languages: an edit of one that forgets the other fails here.
func TestPrivacyAgyDiffersOnlyWhereSessionsGo(t *testing.T) {
	for _, c := range []struct {
		lang, plain, agy, was, is string
	}{
		{"en", privacyEN, privacyAgyEN, "each selected session to its own provider's official CLI (claude -p or codex exec)",
			"each selected session to the official CLI of the judge chosen for it (claude -p or codex exec for their own sessions; for Antigravity CLI sessions agy itself, or the CLI --model agy= names)"},
		{"ko", privacyKO, privacyAgyKO, "고른 세션마다 해당 제공사의 공식 CLI(claude -p 또는 codex exec)로",
			"고른 세션마다 그 세션의 판정을 맡은 공식 CLI(자기 세션에는 claude -p 또는 codex exec, Antigravity CLI 세션에는 agy 자신이나 --model agy=로 고른 CLI)로"},
	} {
		if strings.Count(c.plain, c.was) != 1 || strings.Replace(c.plain, c.was, c.is, 1) != c.agy {
			t.Errorf("%s: the agy privacy line is not the plain one with where sessions go changed", c.lang)
		}
	}
	SetLang("ko")
	defer SetLang("en")
	if Privacy != privacyKO || PrivacyAgy != privacyAgyKO {
		t.Error("SetLang(ko) does not switch both privacy lines")
	}
}

package messages

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every text has a Korean one with the same placeholders, and the reverse, except the Drift keys that are judge input or
// stored data (KeepEnglish).
func TestTranslations(t *testing.T) {
	ph := regexp.MustCompile(`\{[a-z_0-9]+(:[^}]*)?\}`)
	for name, c := range map[string]struct {
		en, ko map[string]string
		each   bool // a placeholder used twice in one language is used twice in the other
	}{
		"Drift":      {driftEN, driftKO, true},
		"Cli":        {cliEN, cliKO, true},
		"ReportText": {ReportText["en"], ReportText["ko"], true},
		"Story":      {Story["en"], Story["ko"], false},
	} {
		placeholders := func(s string) []string {
			m := ph.FindAllString(s, -1)
			slices.Sort(m)
			if !c.each {
				m = slices.Compact(m)
			}
			return m
		}
		for k, en := range c.en {
			ko, ok := c.ko[k]
			if base, one := strings.CutSuffix(k, ".one"); one && !ok && name == "Story" {
				ko, ok = c.ko[base] // the report shows this one when there is no singular
				en = c.en[base]
			}
			if ok == (name == "Drift" && KeepEnglish[k]) {
				t.Errorf("%s[%q]: Korean text %v", name, k, ok)
			} else if ok && !slices.Equal(placeholders(en), placeholders(ko)) {
				t.Errorf("%s[%q]: placeholders differ: en %q, ko %q", name, k, en, ko)
			}
		}
		for k := range c.ko {
			if _, ok := c.en[k]; !ok {
				t.Errorf("%s[%q] is Korean only", name, k)
			}
		}
	}
}

func TestSetLang(t *testing.T) {
	SetLang("ko")
	defer SetLang("en")
	if Drift["truncated"] != driftEN["truncated"] || Drift["head"] != driftKO["head"] || Privacy != privacyKO || PrivacyAgy != privacyAgyKO {
		t.Error("SetLang(ko) must switch the interface text and keep the judge-input text")
	}
	if SetLang("en"); Drift["head"] != driftEN["head"] || Privacy != privacyEN {
		t.Error("SetLang(en) must restore English")
	}
}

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
}

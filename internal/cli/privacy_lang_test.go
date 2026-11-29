package cli

import (
	"strings"
	"testing"
)

// privacy follows the language like the other commands: --lang, then settings.json, then LC_ALL / LANG.
func TestPrivacyFollowsLanguage(t *testing.T) {
	fixtureEnv(t)
	t.Setenv("LC_ALL", "")
	for _, c := range []struct {
		lang string
		args []string
		ko   bool
	}{
		{"", nil, false},
		{"ko_KR.UTF-8", nil, true},
		{"ko_KR.UTF-8", []string{"--lang", "en"}, false},
		{"", []string{"--lang", "ko"}, true},
	} {
		t.Setenv("LANG", c.lang)
		out, errs, rc := run(t, append([]string{"privacy"}, c.args...)...)
		if rc != 0 {
			t.Fatalf("LANG=%q %v: rc %d %s", c.lang, c.args, rc, errs)
		}
		if ko := strings.HasPrefix(out, "개인정보:") && strings.Contains(out, "\n캐시: "); ko != c.ko {
			t.Errorf("LANG=%q %v: Korean %v\n%.200s", c.lang, c.args, ko, out)
		}
	}
	if _, _, rc := run(t, "privacy", "--lang", "fr"); rc != 2 {
		t.Errorf("--lang fr: rc %d", rc)
	}
}

package advice

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

// The built-in catalogue has no "setting" example (no report showed one).
func TestSettingExampleIsGone(t *testing.T) {
	if strings.Contains(string(assets.Advice), `"setting"`) {
		t.Error(`the built-in advice.json still has a "setting" example`)
	}
}

// A user's advice.json that still has a "setting" reads without an error, the field ignored.
func TestUserSettingIsIgnored(t *testing.T) {
	b := Builtin()
	var id, tool string
	for _, e := range b.Entries {
		for k := range e.Tools {
			id, tool = e.ID, k
			break
		}
		if id != "" {
			break
		}
	}
	user := strings.Replace(string(assets.Advice), `"basis": "`, `"setting": {"label": {"en": "x", "ko": "x"}, "file": ".claude/settings.json", "syntax": "json", "text": "{}"}, "basis": "`, 1)
	if user == string(assets.Advice) {
		t.Fatal("no place for the setting")
	}
	c, err := Parse([]byte(user))
	if err != nil {
		t.Fatalf("a user advice.json with a setting: %v", err)
	}
	if len(c.Entries) != len(b.Entries) || c.byID[id] == nil || c.byID[id].Tools[tool].Basis == "" {
		t.Fatal("the user catalogue reads differently")
	}
}

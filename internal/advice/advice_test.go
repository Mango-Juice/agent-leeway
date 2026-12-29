package advice

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

var ids = []string{"leak.long_break", "leak.mid_switch", "leak.let_repeat", "leak.no_map", "leak.big_output", "leak.automation",
	"drift.RESERVED", "drift.FALSE_DONE", "drift.ASKED_ONLY", "drift.BROKE_SAID.chat", "drift.BROKE_SAID.file", "drift.MISTAKE", "drift.PROMPT"}

var date = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// checkTool is what every tool's advice has: a known basis, whole sources and
// both languages.
func checkTool(t *testing.T, where string, a ToolAdvice, bases ...string) {
	t.Helper()
	if !slices.Contains(bases, a.Basis) {
		t.Errorf("%s: basis %q", where, a.Basis)
	}
	if len(a.Sources) == 0 {
		t.Errorf("%s: no source", where)
	}
	for _, s := range a.Sources {
		if !date.MatchString(s.Read) || strings.TrimSpace(s.Claim) == "" || s.URL == "" || s.Title == "" {
			t.Errorf("%s: incomplete source %+v", where, s)
		}
	}
	for _, lang := range []string{"en", "ko"} {
		if a.Action[lang] == "" || a.Instruction != nil && a.Instruction[lang] == "" {
			t.Errorf("%s: no %s text", where, lang)
		}
	}
}

func TestCatalogueComplete(t *testing.T) {
	t.Parallel()
	c := Builtin()
	for _, id := range ids {
		e := c.Get(id)
		if e == nil {
			t.Fatalf("missing %s", id)
		}
		for _, tool := range []string{"claude", "codex"} {
			checkTool(t, id+"/"+tool, e.Tools[tool], "official", "study", "ours", "heuristic")
		}
	}
}

// Each Do line is one sentence a person can act on without knowing setting names; the exact command or setting
// goes in "how", shown after it.
func TestActionsArePlainSentences(t *testing.T) {
	t.Parallel()
	jargon := regexp.MustCompile(`(?i)/[a-z]+\b|\.json|\.rules|approval_policy|prefix_rule|permissions\.|project_doc_max_bytes|\bMCP\b|Shift\+Tab|\bEsc\b`)
	for _, e := range Builtin().Entries {
		for tool, a := range e.Tools {
			for lang, s := range a.Action {
				if m := jargon.FindString(s); m != "" {
					t.Errorf("%s/%s/%s: setting or command %q in the sentence; put it in how", e.ID, tool, lang, m)
				}
				body, whole := strings.CutSuffix(strings.TrimRight(s, " "), ".")
				if !whole || strings.Contains(body, ". ") || strings.Contains(s, "; ") {
					t.Errorf("%s/%s/%s: not one full sentence: %q", e.ID, tool, lang, s)
				}
				if utf8.RuneCountInString(s) > 200 {
					t.Errorf("%s/%s/%s: too long", e.ID, tool, lang)
				}
			}
		}
	}
}

func TestOverrideAndStale(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil || c.Path != "" {
		t.Fatalf("built-in expected: %v %q", err, c.Path)
	}
	if _, _, stale := c.Stale(time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)); stale {
		t.Error("fresh catalogue reported stale")
	}
	if old, days, stale := c.Stale(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)); !stale || old != "2026-11-22" || days != 191 {
		t.Errorf("stale: %s %d %v", old, days, stale)
	}
	own := `{"version":"x","entries":[{"id":"drift.MISTAKE","tools":{"claude":{"basis":"ours","action":{"en":"Mine."},"sources":[{"title":"t","url":"u","read":"2020-01-01","claim":"c"}]}}}]}`
	if err := os.WriteFile(filepath.Join(dir, "advice.json"), []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = Load(dir)
	if err != nil || c.Path == "" || Pick(c.Get("drift.MISTAKE").Tools["claude"].Action, "ko") != "Mine." || c.StaleAfterDays != 180 {
		t.Fatalf("override not used: %v %+v", err, c)
	}
	os.WriteFile(filepath.Join(dir, "advice.json"), []byte("{"), 0o600)
	if c, err = Load(dir); err == nil || c.Path != "" {
		t.Fatal("broken file should fall back with an error")
	}
}

// The Antigravity CLI (agy) text: every entry but leak.mid_switch has one (the agy docs say nothing about a model
// switch and the cache), each source is the agy docs, Google's general Gemini API guide (titled "Gemini API docs"
// and never the only support of an official basis) or our own measurement, and the steps it names are ones agy
// 1.5.20 has (checked against its docs and agy --help), never a Claude Code or Codex name.
func TestAgyCatalogue(t *testing.T) {
	t.Parallel()
	c := Builtin()
	how := map[string]bool{"/clear": true, "~/.gemini/GEMINI.md": true, "GEMINI.md": true, "/compact": true, "agy -p": true,
		"permissions.ask (~/.gemini/antigravity-cli/settings.json)": true, "/permissions": true, "Shift+Tab": true, "/plan": true,
		"/learn": true, "/context": true, "permissions.deny (~/.gemini/antigravity-cli/settings.json)": true, ".agents/hooks.json": true,
		"Esc": true, "/rewind": true, "exclude (.agents/skills.json)": true, "/plugin disable": true, ".agents/rules/ (trigger: glob)": true,
		".agents/skills/": true, "/browser": true, "trigger: always_on": true}
	other := regexp.MustCompile(`Claude|CLAUDE\.md|\.claude|Codex|\.codex|AGENTS\.md in ~/.codex|config\.toml|approval_policy|prefix_rule|skillOverrides|disable-model-invocation|/skill-doctor|\bEnter\b|/new\b`)
	n := 0
	for _, e := range c.Entries {
		a, ok := e.Tools["agy"]
		if e.ID == "leak.mid_switch" {
			if ok {
				t.Errorf("leak.mid_switch: agy text without agy docs behind it")
			}
			continue
		}
		if !ok {
			t.Errorf("%s: no agy text", e.ID)
			continue
		}
		n++
		checkTool(t, e.ID+"/agy", a, "official", "heuristic")
		own := false
		for _, s := range a.Sources {
			switch {
			case strings.HasPrefix(s.URL, "https://antigravity.google/docs/") && strings.HasPrefix(s.Title, "Antigravity docs: "):
				own = true
			case strings.HasPrefix(s.URL, "https://aistudio.google.com/docs/") && strings.HasPrefix(s.Title, "Gemini API docs: "):
				if a.Basis == "official" {
					t.Errorf("%s: a Gemini API guide source on an official agy text", e.ID)
				}
			case s.URL == "docs/validation.md" && strings.HasPrefix(s.Title, "Leeway"):
			default:
				t.Errorf("%s: source %s %q is not the agy docs, the Gemini API guide or ours", e.ID, s.URL, s.Title)
			}
		}
		if !own {
			t.Errorf("%s: no Antigravity docs source", e.ID)
		}
		// a file in rules/ is the rule file (setup.instr, setup.rulefmt); GEMINI.md is the instruction file
		if e.ID != "setup.instr" && e.ID != "setup.rulefmt" && (strings.Contains(a.Action["ko"], "규칙 파일") || strings.Contains(a.Action["en"], "rule file")) {
			t.Errorf("%s: GEMINI.md is the instruction file: %q", e.ID, a.Action["ko"])
		}
		for _, h := range a.How {
			if !how[h] {
				t.Errorf("%s: how %q is not a checked agy step", e.ID, h)
			}
		}
		for _, x := range append([]string{a.Action["en"], a.Action["ko"], a.Instruction["en"], a.Instruction["ko"]}, a.How...) {
			if m := other.FindString(x); m != "" {
				t.Errorf("%s: %q in %q", e.ID, m, x)
			}
		}
	}
	if n != len(c.Entries)-1 {
		t.Errorf("%d agy texts for %d entries", n, len(c.Entries))
	}
}

// The built-in catalogue has no "setting" example (no report showed one); a user's advice.json that still has one
// reads as before, the field ignored.
func TestUserSettingIsIgnored(t *testing.T) {
	t.Parallel()
	builtin := string(assets.Advice)
	user := strings.Replace(builtin, `"basis": "`, `"setting": {"label": {"en": "x", "ko": "x"}, "file": ".claude/settings.json", "syntax": "json", "text": "{}"}, "basis": "`, 1)
	if strings.Contains(builtin, `"setting"`) || user == builtin {
		t.Fatal(`the built-in advice.json has a "setting" example, or no place for one`)
	}
	c, err := Parse([]byte(user))
	if err != nil || !reflect.DeepEqual(c.Entries, Builtin().Entries) {
		t.Fatalf("the user catalogue reads differently: %v", err)
	}
}

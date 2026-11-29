package advice

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var ids = []string{"leak.long_break", "leak.mid_switch", "leak.let_repeat", "leak.no_map", "leak.big_output", "leak.automation",
	"drift.RESERVED", "drift.FALSE_DONE", "drift.ASKED_ONLY", "drift.BROKE_SAID.chat", "drift.BROKE_SAID.file", "drift.MISTAKE", "drift.PROMPT"}

func TestCatalogueComplete(t *testing.T) {
	c := Builtin()
	date := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	for _, id := range ids {
		e := c.Get(id)
		if e == nil {
			t.Fatalf("missing %s", id)
		}
		for _, tool := range []string{"claude", "codex"} {
			a, ok := e.Tools[tool]
			if !ok {
				t.Fatalf("%s: no %s advice", id, tool)
			}
			switch a.Basis {
			case "official", "study", "ours", "heuristic":
			default:
				t.Errorf("%s/%s: basis %q", id, tool, a.Basis)
			}
			if len(a.Sources) == 0 {
				t.Errorf("%s/%s: no source", id, tool)
			}
			for _, s := range a.Sources {
				if !date.MatchString(s.Read) || strings.TrimSpace(s.Claim) == "" || s.URL == "" || s.Title == "" {
					t.Errorf("%s/%s: incomplete source %+v", id, tool, s)
				}
			}
			for _, lang := range []string{"en", "ko"} {
				if a.Action[lang] == "" {
					t.Errorf("%s/%s: no %s action", id, tool, lang)
				}
				if a.Instruction != nil && a.Instruction[lang] == "" {
					t.Errorf("%s/%s: no %s instruction", id, tool, lang)
				}
			}
		}
	}
}

// Each Do line is one sentence a person can act on without knowing setting names; the exact command or setting
// goes in "how", shown after it.
func TestActionsArePlainSentences(t *testing.T) {
	jargon := regexp.MustCompile(`(?i)/[a-z]+\b|\.json|\.rules|approval_policy|prefix_rule|permissions\.|project_doc_max_bytes|\bMCP\b|Shift\+Tab|\bEsc\b`)
	for _, e := range Builtin().Entries {
		for tool, a := range e.Tools {
			for lang, s := range a.Action {
				if m := jargon.FindString(s); m != "" {
					t.Errorf("%s/%s/%s: setting or command %q in the sentence; put it in how", e.ID, tool, lang, m)
				}
				end := strings.TrimRight(s, " ")
				if !strings.HasSuffix(end, ".") {
					t.Errorf("%s/%s/%s: not one full sentence: %q", e.ID, tool, lang, s)
				}
				if strings.Count(strings.TrimSuffix(end, "."), ". ") > 0 || strings.Contains(s, "; ") {
					t.Errorf("%s/%s/%s: more than one sentence: %q", e.ID, tool, lang, s)
				}
				if utf8.RuneCountInString(s) > 200 {
					t.Errorf("%s/%s/%s: too long", e.ID, tool, lang)
				}
			}
		}
	}
}

func TestOverrideAndStale(t *testing.T) {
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
	c := Builtin()
	date := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	how := map[string]bool{"/clear": true, "~/.gemini/GEMINI.md": true, "GEMINI.md": true, "/compact": true, "agy -p": true,
		"permissions.ask (~/.gemini/antigravity-cli/settings.json)": true, "/permissions": true, "Shift+Tab": true, "/plan": true,
		"/learn": true, "/context": true, "permissions.deny (~/.gemini/antigravity-cli/settings.json)": true, ".agents/hooks.json": true,
		"Esc": true, "/rewind": true, "exclude (.agents/skills.json)": true, "/plugin disable": true, ".agents/rules/ (trigger: glob)": true,
		".agents/skills/": true, "/browser": true}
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
		switch a.Basis {
		case "official", "heuristic":
		default:
			t.Errorf("%s: basis %q", e.ID, a.Basis)
		}
		own := false
		for _, s := range a.Sources {
			if !date.MatchString(s.Read) || strings.TrimSpace(s.Claim) == "" || s.Title == "" {
				t.Errorf("%s: incomplete source %+v", e.ID, s)
			}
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
		var text []string
		for _, lang := range []string{"en", "ko"} {
			if a.Action[lang] == "" || (a.Instruction != nil && a.Instruction[lang] == "") {
				t.Errorf("%s: no %s text", e.ID, lang)
			}
			text = append(text, a.Action[lang], a.Instruction[lang])
		}
		if e.ID != "setup.instr" && (strings.Contains(a.Action["ko"], "규칙 파일") || strings.Contains(a.Action["en"], "rule file")) {
			t.Errorf("%s: GEMINI.md is the instruction file: %q", e.ID, a.Action["ko"])
		}
		for _, h := range a.How {
			if !how[h] {
				t.Errorf("%s: how %q is not a checked agy step", e.ID, h)
			}
			text = append(text, h)
		}
		if a.Setting != nil {
			text = append(text, a.Setting.File, a.Setting.Text)
			if a.Setting.File != "~/.gemini/antigravity-cli/settings.json" {
				t.Errorf("%s: setting file %s", e.ID, a.Setting.File)
			}
		}
		for _, x := range text {
			if m := other.FindString(x); m != "" {
				t.Errorf("%s: %q in %q", e.ID, m, x)
			}
		}
	}
	if n != len(c.Entries)-1 {
		t.Errorf("%d agy texts for %d entries", n, len(c.Entries))
	}
}

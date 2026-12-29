package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGroupingDefaultsSettingsAndFlag(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", dir)
	for _, c := range []struct {
		settings, flag string
		claude, codex  bool
	}{
		{"", "", true, true}, // both on since the second grouping prompt passed its re-check
		{`{"grouping": {"claude": false}}`, "", false, true},
		{`{"grouping": {"claude": false}}`, "codex=off, claude=off", false, false},
		{`{"grouping": {"claude": false}}`, "all=on", true, true},
	} {
		if c.settings != "" {
			writeFile(t, filepath.Join(dir, "settings.json"), c.settings)
		}
		if g, err := Grouping(c.flag); err != nil || g["claude"] != c.claude || g["codex"] != c.codex {
			t.Errorf("%+v: %v %v", c, g, err)
		}
	}
	for _, bad := range []string{"claude", "gemini=on", "claude=maybe"} {
		if _, err := Grouping(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLanguageOrder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", dir)
	for _, c := range []struct{ name, lang, lcAll, settings, flag, want string }{
		{"default", "", "", "", "", "en"},
		{"LANG", "ko_KR.UTF-8", "", "", "", "ko"},
		{"LC_ALL before LANG", "ko_KR.UTF-8", "en_US.UTF-8", "", "", "en"},
		{"LC_ALL is not a report language", "ko_KR.UTF-8", "C.UTF-8", "", "", "ko"},
		{"settings before env", "ko_KR.UTF-8", "", `{"language":"en"}`, "", "en"},
		{"flag first", "", "", `{"language":"en"}`, "ko", "ko"},
	} {
		t.Setenv("LANG", c.lang)
		t.Setenv("LC_ALL", c.lcAll)
		if c.settings != "" {
			writeFile(t, filepath.Join(dir, "settings.json"), c.settings)
		}
		if got := Language(c.flag); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if ValidLanguage("fr") || !ValidLanguage("ko-KR") || !ValidLanguage("") {
		t.Error("ValidLanguage")
	}
}

// settings.json is read once while it stays the same, and read again when it changes.
func TestUserSettingsFollowsTheFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", dir)
	p := filepath.Join(dir, "settings.json")
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, body string
		mod        time.Time
		renamed    bool // saved the way many editors do: a new file renamed over the old one
		rubric     string
	}{
		{"first read", `{"rubric": "a.md"}`, t0, false, "a.md"},
		{"the same size, a later time", `{"rubric": "b.md"}`, t0.Add(time.Second), false, "b.md"},
		{"the same time, another size", `{"rubric": "bc.md"}`, t0.Add(time.Second), false, "bc.md"},
		{"another file of the same size and time", `{"rubric": "de.md"}`, t0.Add(time.Second), true, "de.md"},
	} {
		q := p
		if c.renamed {
			q += ".new"
		}
		writeFile(t, q, c.body)
		if err := os.Chtimes(q, c.mod, c.mod); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(q, p); err != nil {
			t.Fatal(err)
		}
		if got := UserSettings().Rubric; got != c.rubric {
			t.Errorf("%s: %q, want %q", c.name, got, c.rubric)
		}
	}
	s := UserSettings()
	s.Judge = map[string]string{"claude": "x"}
	if UserSettings().Judge != nil {
		t.Error("a caller's change reached the next caller")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := UserSettings().Rubric; got != "" {
		t.Errorf("after the file is gone: %q", got)
	}
}

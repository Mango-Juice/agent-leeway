package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// settings.json is read once while it stays the same, and read again when it changes: a different size, or the
// same size with another modification time.
func TestUserSettingsFollowsTheFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", dir)
	p := filepath.Join(dir, "settings.json")
	write := func(s string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	write(`{"language": "ko"}`, t0)
	if got := UserSettings().Language; got != "ko" {
		t.Fatalf("first read: %q", got)
	}
	write(`{"language": "en"}`, t0.Add(time.Second)) // the same size, a later time
	if got := UserSettings().Language; got != "en" {
		t.Fatalf("after a change of the same size: %q", got)
	}
	write(`{"language": "en", "rubric": "r.md"}`, t0.Add(time.Second)) // the same time, another size
	if got := UserSettings().Rubric; got != "r.md" {
		t.Fatalf("after a change of size: %q", got)
	}
	// saved the way many editors do: a new file renamed over the old one, same size and time
	tmp := p + ".new"
	if err := os.WriteFile(tmp, []byte(`{"language": "en", "rubric": "q.md"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, t0.Add(time.Second), t0.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if got := UserSettings().Rubric; got != "q.md" {
		t.Fatalf("after a save by rename: %q", got)
	}
	s := UserSettings()
	s.Judge = map[string]string{"claude": "x"} // a caller's change is its own
	if UserSettings().Judge != nil {
		t.Fatal("a caller's change reached the next caller")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := UserSettings(); got.Language != "" || got.Rubric != "" {
		t.Fatalf("after the file is gone: %+v", got)
	}
}

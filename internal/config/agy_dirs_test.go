package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The default Antigravity CLI folders are the standard one and exactly <Orca's data>/agy-sessions/<32 hex digits>/brain:
// no other name, no other depth, and only folders that exist.
func TestAgyDefaultDirs(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "AppData": filepath.Join(home, "AppData", "Roaming"), "XDG_CONFIG_HOME": ""} {
		t.Setenv(k, v)
	}
	if got := AgyDefaultDirs(); len(got) != 0 {
		t.Fatalf("nothing there: %v", got)
	}
	root := filepath.Dir(filepath.Dir(AgyOrcaPattern()))
	mk := func(parts ...string) string {
		d := filepath.Join(parts...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	const hex = "0123456789abcdef0123456789abcdef"
	b := mk(root, "f"+hex[1:], "brain")
	a := mk(root, hex, "brain")
	mk(root, hex[1:], "brain")          // 31 digits
	mk(root, hex+"0", "brain")          // 33
	mk(root, "g"+hex[1:], "brain")      // not a hex digit
	mk(root, "deeper", hex, "brain")    // another depth
	mk(root, "1"+hex[1:], "x", "brain") // a home without a brain folder
	noDir := mk(root, "2"+hex[1:])      // a home whose brain is a file
	_ = os.WriteFile(filepath.Join(noDir, "brain"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(root, "3"+hex[1:]), nil, 0o644) // a file named like a home
	if got := AgyDefaultDirs(); !slices.Equal(got, []string{a, b}) {
		t.Errorf("Orca's homes only: %v", got)
	}
	std := mk(AgyStandardDir())
	if got := AgyDefaultDirs(); !slices.Equal(got, []string{std, a, b}) {
		t.Errorf("with the standard folder: %v", got)
	}
}

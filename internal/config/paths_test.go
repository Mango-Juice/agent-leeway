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
	const hex = "0123456789abcdef0123456789abcdef"
	root := filepath.Dir(filepath.Dir(AgyOrcaPattern()))
	a, b, std := filepath.Join(root, hex, "brain"), filepath.Join(root, "f"+hex[1:], "brain"), AgyStandardDir()
	for _, d := range []string{a, b,
		filepath.Join(root, hex[1:], "brain"),          // 31 digits
		filepath.Join(root, hex+"0", "brain"),          // 33
		filepath.Join(root, "g"+hex[1:], "brain"),      // not a hex digit
		filepath.Join(root, "deeper", hex, "brain"),    // another depth
		filepath.Join(root, "1"+hex[1:], "x", "brain"), // a home without a brain folder
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(root, "2"+hex[1:], "brain"), "") // a home whose brain is a file
	writeFile(t, filepath.Join(root, "3"+hex[1:]), "")          // a file named like a home
	if got := AgyDefaultDirs(); !slices.Equal(got, []string{a, b}) {
		t.Errorf("Orca's homes only: %v", got)
	}
	if err := os.MkdirAll(std, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := AgyDefaultDirs(); !slices.Equal(got, []string{std, a, b}) {
		t.Errorf("with the standard folder: %v", got)
	}
}

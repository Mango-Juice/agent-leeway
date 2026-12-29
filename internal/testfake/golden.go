package testfake

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// Update (go test ./internal/<package> -update) rewrites the goldens the tests run compare with.
var Update = flag.Bool("update", false, "rewrite testdata/expected-go (outputs of the Go product's own defaults)")

// GoldenPath is a file or folder of testdata/expected-go, from a package's folder.
func GoldenPath(name string) string {
	return filepath.Join("..", "..", "testdata", "expected-go", name)
}

// Golden is the stored text a test's output got is compared with; with -update, got is stored first.
func Golden(t testing.TB, name, got string) string {
	t.Helper()
	p := GoldenPath(name)
	if *Update {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

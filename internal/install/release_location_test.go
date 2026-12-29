package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/meta"
)

// The release location used to be a placeholder. Built from two halves so this file does not contain it.
var oldPlaceholder = "OWNER-" + "PLACEHOLDER"

// The module path, the GoReleaser config and the release workflow all name the same repository as internal/meta.
func TestReleaseLocationAgrees(t *testing.T) {
	root := filepath.Join("..", "..")
	want := "github.com/" + meta.Owner + "/" + meta.Repo
	if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err != nil || !strings.HasPrefix(string(b), "module "+want+"\n") {
		t.Errorf("go.mod module path is not %s: %v", want, err)
	}
	b, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "-X "+want+"/internal/meta.Version=") {
		t.Errorf(".goreleaser.yaml: ldflags do not set %s/internal/meta.Version", want)
	}
	if n := strings.Count(s, "owner: "); n == 0 || n != strings.Count(s, "owner: "+meta.Owner+"\n") {
		t.Errorf(".goreleaser.yaml: every owner must be %s", meta.Owner)
	}
}

// No file that ships may still carry the old placeholder (the export check scans for it too).
func TestNoReleasePlaceholderLeft(t *testing.T) {
	root := filepath.Join("..", "..")
	roots := []string{"cmd", "internal", "install", "skills", "testdata", ".github", ".goreleaser.yaml", "go.mod",
		"docs", "README.md", "README.ko.md", "SECURITY.md", "CONTRIBUTING.md", "CHANGELOG.md"}
	for _, r := range roots {
		_ = filepath.WalkDir(filepath.Join(root, r), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err == nil && strings.Contains(string(b), oldPlaceholder) {
				rel, _ := filepath.Rel(root, p)
				t.Errorf("%s still contains the release placeholder", rel)
			}
			return nil
		})
	}
}

func TestScriptsUseMetaOwner(t *testing.T) {
	for _, n := range []string{"install.sh", "install.ps1"} {
		b, err := os.ReadFile(scriptPath(n))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"`+meta.Owner+`"`) && !strings.Contains(string(b), `'`+meta.Owner+`'`) {
			t.Errorf("%s: owner differs from internal/meta (%s)", n, meta.Owner)
		}
	}
}

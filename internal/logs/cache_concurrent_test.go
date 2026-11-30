package logs

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Runs that store the same file at once (a leak check next to a drift check) each write a temporary file of
// their own: a temporary file another run is still writing (here one at the name a fixed scheme would use) is
// left alone, the entry is whole afterwards, and no temporary file of this run is left.
func TestCachePutAtOnce(t *testing.T) {
	src, err := filepath.Glob(filepath.Join("..", "..", "testdata", "logs", "claude", "*", "*.jsonl"))
	if err != nil || len(src) == 0 {
		t.Fatal("no fixture transcripts")
	}
	b, _ := os.ReadFile(src[0])
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	before := StampOf(p)
	parsed, err := ParseClaude(p)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// another run's temporary file, half written, at "<entry>.tmp"
	other := NewFileCache(dir).name(p) + ".tmp"
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("another run, still writing"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := NewFileCache(dir)
			for k := 0; k < 20; k++ {
				c.Put(p, parsed, before)
			}
		}()
	}
	wg.Wait()
	if NewFileCache(dir).Get(p) == nil {
		t.Fatal("the entry is not readable")
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "another run, still writing" {
		t.Errorf("another run's temporary file was written over or moved: %q %v", b, err)
	}
	_ = filepath.Walk(dir, func(q string, info os.FileInfo, err error) error {
		if err == nil && q != other && strings.Contains(filepath.Base(q), ".tmp") {
			t.Errorf("left behind: %s", q)
		}
		return nil
	})
}

package logs

import (
	"bytes"
	"encoding/gob"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/meta"
)

// A parse is stored only under the stamp the file had before reading; a line appended in the meantime makes
// the parse stale, so it is not stored and the next run reads the file again.
func TestCacheNeverStoresAStaleParse(t *testing.T) {
	p := logOf(t, "s.jsonl", "timestamp", user("fix it"), says("done"))
	c := NewFileCache(t.TempDir())
	before := StampOf(p)
	parsed := parse(t, ParseClaude, p)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("\n{\"partial\": \n")
	f.Close()
	c.Put(p, parsed, before)
	if c.Get(p) != nil {
		t.Fatal("a parse that misses the newest lines was cached")
	}
	c.Put(p, parse(t, ParseClaude, p), StampOf(p))
	if c.Get(p) == nil {
		t.Fatal("an unchanged file was not cached")
	}
}

// An entry written by the previous cache version is ignored: the file is read again and the entry replaced.
func TestCacheOldVersionIgnored(t *testing.T) {
	p := logOf(t, "s.jsonl", "timestamp", user("fix it"))
	c := NewFileCache(t.TempDir())
	st := StampOf(p)
	var old bytes.Buffer
	_ = gob.NewEncoder(&old).Encode(entry{Version: cacheVersion - 1, Binary: meta.Version, Path: p, Size: st.Size, MTime: st.MTime, File: File{Thread: Thread{ThreadID: "stale"}}})
	writeFile(t, c.name(p), old.Bytes())
	if c.Get(p) != nil {
		t.Fatal("an entry of the previous cache version was used")
	}
	c.Put(p, parse(t, ParseClaude, p), st)
	if g := c.Get(p); g == nil || g.Thread.ThreadID == "stale" {
		t.Errorf("the entry was not rebuilt: %+v", g)
	}
}

// Runs that store the same file at once (a leak check next to a drift check) each write a temporary file of
// their own: a temporary file another run is still writing (here one at the name a fixed scheme would use) is
// left alone, the entry is whole afterwards, and no temporary file of this run is left.
func TestCachePutAtOnce(t *testing.T) {
	p := logOf(t, "s.jsonl", "timestamp", user("fix it"), says("done"))
	before, parsed := StampOf(p), parse(t, ParseClaude, p)
	dir := t.TempDir()
	other := NewFileCache(dir).name(p) + ".tmp"
	writeFile(t, other, []byte("another run, still writing"))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			c := NewFileCache(dir)
			for range 20 {
				c.Put(p, parsed, before)
			}
		})
	}
	wg.Wait()
	if NewFileCache(dir).Get(p) == nil {
		t.Fatal("the entry is not readable")
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "another run, still writing" {
		t.Errorf("another run's temporary file was written over or moved: %q %v", b, err)
	}
	ents, _ := os.ReadDir(filepath.Dir(other))
	for _, e := range ents {
		if e.Name() != filepath.Base(other) && strings.Contains(e.Name(), ".tmp") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

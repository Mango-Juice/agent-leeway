package logs

import (
	"runtime"
	"sync"
)

// Load parses sources in parallel (one file per worker at a time) and returns them in source order, and the paths of
// the files that could not be read. cache may be nil.
func Load(srcs []Source, workers int, cache *FileCache) (files []*File, skipped []string) {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	out := make([]*File, len(srcs))
	var wg sync.WaitGroup
	ch := make(chan int)
	for range workers {
		wg.Go(func() {
			for i := range ch {
				out[i] = loadOne(srcs[i], cache)
			}
		})
	}
	for i := range srcs {
		ch <- i
	}
	close(ch)
	wg.Wait()
	for i, f := range out {
		if f == nil {
			skipped = append(skipped, srcs[i].Path)
			continue
		}
		files = append(files, f)
	}
	return files, skipped
}

var parsers = map[string]func(path string) (*File, error){"claude": ParseClaude, "codex": ParseCodex, "agy": ParseAgy}

func loadOne(s Source, cache *FileCache) *File {
	before := StampOf(s.Path)
	if cache != nil {
		if f := cache.Get(s.Path); f != nil {
			return f
		}
	}
	f, err := parsers[s.Tool](s.Path)
	if err != nil {
		return nil
	}
	if cache != nil {
		cache.Put(s.Path, f, before)
	}
	return f
}

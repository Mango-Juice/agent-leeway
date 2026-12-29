package report

import (
	"path/filepath"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/agysetup"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// BuildAgySetup makes the Antigravity CLI rows from the rule files read when the report is made (agysetup.Scan): the
// largest file against agy's 24,000-byte limit, and the files in rules/ agy drops for want of a known trigger. Each
// project is a candidate and your personal files under ~/.gemini one more. When no file in rules/ was judged anywhere,
// the format row stands for the files not judged alone, over every scope.
func BuildAgySetup(scopes []agysetup.Scope, home string, now time.Time) []SetupItem {
	var size, format []SetupItem
	skipped, judged := 0, 0
	for _, sc := range scopes {
		skipped += sc.Skipped
		judged += len(sc.Rules)
		shown := func(p string) string {
			if sc.Project == "" {
				return logs.RelPath(p, "", home)
			}
			return logs.RelPath(p, sc.Root, home)
		}
		if len(sc.Files) > 0 {
			big := sc.Files[0]
			for _, f := range sc.Files[1:] {
				if f.Bytes > big.Bytes {
					big = f
				}
			}
			it := SetupItem{Tool: "agy", Kind: "rulesize", N: big.Bytes, Limit: agysetup.Limit, Over: big.Over(),
				Project: sc.Project, File: shown(big.Path), SeenAt: now}
			it.Share = float64(it.OverBy()) / agysetup.Limit // 0 within: the largest is shown first (worstSetup)
			size = append(size, it)
		}
		if len(sc.Rules) > 0 || sc.Skipped > 0 {
			it := SetupItem{Tool: "agy", Kind: "rulefmt", N: len(sc.Rules), Project: sc.Project, SeenAt: now, Skipped: sc.Skipped}
			for _, r := range sc.Rules {
				if r.Dropped {
					it.K++
					if it.File == "" {
						it.File = shown(filepath.Dir(r.Path)) + "/"
					}
					it.Names = append(it.Names, shown(r.Path))
				}
			}
			it.Over = it.K > 0
			if it.N > 0 {
				it.Share = float64(it.K) / float64(it.N)
			}
			format = append(format, it)
		}
	}
	var out []SetupItem
	for _, items := range [][]SetupItem{size, format} {
		if w := worstSetup(items); w != nil {
			if w.Kind == "rulefmt" && judged == 0 {
				w.Skipped = skipped
			}
			out = append(out, *w)
		}
	}
	return out
}

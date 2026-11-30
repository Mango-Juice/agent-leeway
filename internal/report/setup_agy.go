package report

import (
	"path/filepath"
	"sort"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/agysetup"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// BuildAgySetup makes the Antigravity CLI rows of "Your setup" from the rule files read when the report is made
// (agysetup.Scan): the largest file against agy's 24,000-byte limit, and the files in rules/ agy drops for want of
// a known trigger. Per kind, each project is a candidate and your personal files under ~/.gemini one more; the row
// shows the one furthest over, as the other rows do, every number of a row from that one scope. When no file in
// rules/ was judged anywhere, the format row stands for the files not judged alone, counted over every scope. A kind
// nothing was read for gets no row. Only paths and counts are kept. Whether a file is over is said once, by
// agysetup (File.Over); the rows carry it.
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

// agyPersonal says the row is of your personal Antigravity CLI files under ~/.gemini (no project).
func (x *SetupItem) agyPersonal() bool { return x.Tool == "agy" && x.Project == "" }

// OverBy is how many bytes of an Antigravity CLI file agy does not read: the count past its 24,000-byte limit. The
// count is a lower bound, so this is too ("at least"); 0 for a file not over (Over, as agysetup said it).
func (x *SetupItem) OverBy() int {
	if x.Kind != "rulesize" || !x.Over {
		return 0
	}
	return x.N - x.Limit
}

// worstSetup is the candidate furthest over (or, when none is over, the largest), with the other projects over the
// line in OverIn: the order BuildSetup shows a row by.
func worstSetup(items []SetupItem) *SetupItem {
	if len(items) == 0 {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Over != b.Over {
			return a.Over
		}
		if a.Share != b.Share {
			return a.Share > b.Share
		}
		if a.K != b.K {
			return a.K > b.K
		}
		if a.N != b.N {
			return a.N > b.N
		}
		return a.SeenAt.After(b.SeenAt)
	})
	w := items[0]
	for _, x := range items[1:] {
		switch {
		case !x.Over || x.Project == w.Project:
		case x.Project == "": // your personal files load in every project
			w.OverIn = append(w.OverIn, "~/.gemini")
		default:
			w.OverIn = append(w.OverIn, x.Project)
		}
	}
	return &w
}

package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
)

// A small world for the record-based comparison: made-up Claude Code sessions, Claude Code's own cleanup by
// modification time, results written as the judge would leave them, the check records the real code writes after a
// check, and the real `report` command.
type world struct {
	t              *testing.T
	tmp, claudeDir string
	cache          string
	n              int
	rb             *drift.Rubric
}

var day0 = time.Date(2026, 9, 1, 20, 0, 0, 0, time.UTC)

// newWorld is an empty one whose Claude Code keeps transcripts for keep days, set long ago (0: no setting).
func newWorld(t *testing.T, keep int) *world {
	t.Helper()
	old := time.Local
	time.Local = time.UTC // dates on the report are local: keep them as written here
	t.Cleanup(func() { time.Local = old })
	w := &world{t: t, tmp: emptyHome(t)}
	w.claudeDir, w.cache = filepath.Join(w.tmp, "claude"), filepath.Join(w.tmp, "cache")
	if keep > 0 {
		claudeSettings(t, w.tmp, fmt.Sprintf(`{"cleanupPeriodDays": %d}`, keep), day0.AddDate(0, 0, -200))
	}
	var err error
	if w.rb, err = drift.LoadRubric(""); err != nil {
		t.Fatal(err)
	}
	return w
}

// rules makes the checks after it judge with this version of the rules.
func (w *world) rules(version string) {
	rb := *w.rb
	rb.Version = version
	w.rb = &rb
}

// sessions writes n sessions spread over the days before end (one every span/n), in project proj.
func (w *world) sessions(end time.Time, days, n int, proj string) {
	for i := range n {
		at := end.Add(-time.Duration(float64(days*24)*float64(i+1)/float64(n+1)*float64(time.Hour)) - 2*time.Hour)
		w.n++
		// resumed after a long break: the prompt cache has expired and is written again (a leak, so the cost part shows)
		writeSession(w.t, w.claudeDir, proj, w.n, at, fmt.Sprintf("Task %d: update the module.", w.n), 20000+w.n*37, 30000+w.n*101)
	}
}

// cleanup is Claude Code deleting transcripts older than days at time at.
func (w *world) cleanup(at time.Time, days int) {
	_ = filepath.Walk(w.claudeDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && fi.ModTime().Before(at.AddDate(0, 0, -days)) {
			os.Remove(p)
		}
		return nil
	})
}

type visitOpts struct {
	most     int    // --max-sessions (default 50)
	project  string // --project
	model    string // the exact model the judge reports
	tier     string
	asked    string          // --model, when the CLI answered with the model of tier ("opus@latest")
	noRecord bool            // an earlier version: results only, no check record
	days     int             // --since, in days (default 30)
	recheck  bool            // judge sessions already checked again (another judge)
	auto     bool            // --include-auto
	readOne  bool            // the judge had read only the first message of each session
	fail     int             // after the sessions judged, this many more whose judgment fails
	again    map[string]bool // sessions judged again although they have a result (given up since)
}

var (
	opus56 = visitOpts{tier: "claude:claude-opus-5-6", model: "claude-opus-5-6"}
	sonnet = visitOpts{tier: "claude:claude-sonnet-5-5", model: "claude-sonnet-5-5"}
)

// visit is n new sessions in the 30 days before at, and a check then.
func (w *world) visit(at time.Time, n int, serious func(i int) bool, v visitOpts) []string {
	w.t.Helper()
	w.sessions(at, 30, n, "app")
	return w.check(at, serious, v)
}

// check is an in-depth check at time at: the most recent sessions not checked yet in the 30-day window get a result
// (serious(i) for the i-th, most recent first), then the check record is written as runDrift writes it.
func (w *world) check(at time.Time, serious func(i int) bool, v visitOpts) []string {
	w.t.Helper()
	w.t.Setenv("LEEWAY_NOW", at.Format(time.RFC3339))
	v.most, v.days = cmp.Or(v.most, 50), cmp.Or(v.days, 30)
	v.model, v.tier = cmp.Or(v.model, "claude-opus-5-5"), cmp.Or(v.tier, "claude:opus")
	o := &driftOpts{maxSessions: v.most, project: v.project, includeAuto: v.auto, store: &compareStore{errw: io.Discard}}
	since := at.AddDate(0, 0, -v.days)
	_, tb, err := leakReports(&o.logOpts, since, at, false, io.Discard)
	if err != nil {
		w.t.Fatal(err)
	}
	done := map[string]bool{}
	for _, r := range drift.LoadResults(w.cache) {
		done[r.Get("key").S] = done[r.Get("key").S] || !r.Get("error").Truthy()
	}
	var keys []string
	for _, s := range drift.Select(tb, since, at.Add(time.Minute), []string{"claude"}, v.project, v.auto, 0) { // most recent first
		if (done[s.Key] && !v.recheck && !v.again[s.Key]) || len(keys) == v.most+v.fail {
			continue
		}
		i := len(keys)
		verdict, events := "as_intended", []any{}
		if serious(i) {
			verdict = "agent_drift"
			events = []any{map[string]any{"loc": "U1", "rule": "R2a", "cause": "agent_error", "size": "major", "cause_side": "agent_side", "resolution": "resolved",
				"evidence": []any{map[string]any{"loc": "U1", "quote": "update the module"}}, "summary": "made up"}}
		}
		rec := map[string]any{"run_id": s.Key + "|" + v.tier + "|" + w.rb.Version + "|x", "key": s.Key, "tool": "claude", "project": s.Project, "tier": v.tier,
			"model": v.model, "usage": map[string]any{"model": v.model}, "rubric_version": w.rb.Version, "derived": verdict, "error": nil,
			"out": map[string]any{"events": events, "verdict": verdict}, "ts": float64(at.Unix()) + float64(i)}
		if v.readOne {
			rec["n_user"] = 1
		}
		if v.asked != "" {
			rec["requested_tier"] = v.asked
		}
		if i >= v.most {
			rec["error"], rec["out"], rec["derived"] = "timeout", nil, nil
		}
		b, _ := json.Marshal(rec)
		w.store(string(b))
		keys = append(keys, s.Key)
	}
	if !v.noRecord {
		r := &driftRun{o: o, tb: tb, copies: drift.NewCopies(tb), since: since, now: at, rb: w.rb, cache: w.cache}
		r.saveCheckRecords(map[string]string{"claude": cmp.Or(v.asked, v.tier)}, 0)
	}
	return keys
}

// store adds a line to the stored results.
func (w *world) store(line string) {
	p := drift.ResultsPath(w.cache)
	old, _ := os.ReadFile(p)
	writeFile(w.t, p, string(old)+line+"\n")
}

// fails stores a judge call that timed out.
func (w *world) fails(key, tier string, at time.Time) {
	w.store(fmt.Sprintf(`{"run_id":"%s|%s|%s|x","key":%q,"tool":"claude","tier":%q,"rubric_version":%q,"error":"timeout","ts":%d}`,
		key, tier, w.rb.Version, key, tier, w.rb.Version, at.Unix()))
}

// change replaces what re matches in a file; there must be something.
func (w *world) change(p, re, by string) {
	w.t.Helper()
	old := readFile(w.t, p)
	now := regexp.MustCompile(re).ReplaceAllString(old, by)
	if now == old {
		w.t.Fatalf("no %s in %s", re, p)
	}
	writeFile(w.t, p, now)
}

// report runs `report` at time at and returns the HTML, the Markdown and the terminal summary.
func (w *world) report(at time.Time, args ...string) (h, md, term string) {
	w.t.Helper()
	w.t.Setenv("LEEWAY_NOW", at.Format(time.RFC3339))
	md, h, term = reportOf(w.t, append([]string{"--tool", "claude", "--lang", "en"}, args...)...)
	return h, md, term
}

func every(k int) func(int) bool { return func(i int) bool { return i%k == 0 } }

var pillRE = regexp.MustCompile(`<p class="chg (\w+)">(.*?)</p>`)

// pills are the comparison lines on the report's cards.
func pills(h string) string {
	var out []string
	for _, m := range pillRE.FindAllStringSubmatch(h, -1) {
		out = append(out, m[1]+": "+flat(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[2], " ")))
	}
	return strings.Join(out, " | ")
}

func hasCheckCard(h string) bool { return strings.Contains(pills(h), " check") }

// notes are the report's lines on what is not compared.
func notes(h string) []string {
	return regexp.MustCompile(`<p class="nb">[^<]*</p>`).FindAllString(h, -1)
}

// agree: every card line's earlier rate and baseline are in the Markdown table and the terminal summary.
func agree(t *testing.T, h, md, term string) {
	t.Helper()
	for p := range strings.SplitSeq(pills(h), " | ") {
		_, line, _ := strings.Cut(p, ": ")
		base, rate, ok := strings.Cut(strings.TrimLeft(line, "✓! "), ": ")
		if !ok {
			t.Errorf("card line %q", line)
		}
		for _, part := range []string{"vs " + base, rate + " → "} {
			if !strings.Contains(flat(md), part) || !strings.Contains(flat(term), part) {
				t.Errorf("%q is on a card but not in the Markdown table or the terminal", part)
			}
		}
	}
}

package cli

import (
	"cmp"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

const (
	promise     = "Next report compares with this one."
	mixedJudges = "checked with more than one judging model"
	otherJudge  = "different judging model or rubric version"
)

// A Claude Code user with the default retention comes back on day 45: the logs of the previous 30 days are gone. The
// cost card compares with the day-0 report, the in-depth card with the day-0 check, which shares no session.
func TestReturnDay45DeletedLogs(t *testing.T) {
	w := newWorld(t, 0)
	k0 := w.visit(day0, 24, every(2), visitOpts{})
	w.report(day0)
	d1 := day0.AddDate(0, 0, 45)
	w.sessions(d1, 30, 24, "app")
	w.cleanup(d1, 30)
	k1 := w.check(d1, every(6), visitOpts{})
	if slices.ContainsFunc(k1, func(k string) bool { return slices.Contains(k0, k) }) {
		t.Fatal("fixture: the two checks share a session")
	}
	h, md, term := w.report(d1)
	if p := pills(h); !strings.Contains(p, "1 Sep check: 50%") || !strings.Contains(p, "1 Sep report: ") {
		t.Errorf("cards: %s", p)
	}
	if !strings.Contains(h, "Compared with the 1 Sep check (2 Aug – 1 Sep): 24 judged sessions then, 24 now") {
		t.Error("in-depth detail heading with the baseline's dates and each side's n")
	}
	agree(t, h, md, term)
}

// Two checks and the report of the second: compared when the second covers other sessions with the same selection, scope,
// window, judge and rules, else not, with the reason. A check that left no record (0.1.6 and earlier) is no
// baseline.
func TestSecondVisit(t *testing.T) {
	for _, c := range []struct {
		name      string
		n, api    int              // sessions of each period in the projects app (default 24) and api
		serious   func(i int) bool // of the first check (default: every second one)
		then, now visitOpts
		gap       int      // days between them (default 30)
		args      []string // of the report
		card      bool
		want      string
	}{
		{name: "same model", card: true, want: "Compared with the 1 Sep check"},
		{name: "a heavy user", n: 150, card: true, want: "Each check: the 50 most recent of about 150."},
		{name: "a rate near a cut-off has its decimal", n: 79, serious: func(i int) bool { return i < 20 }, then: visitOpts{most: 79}, now: visitOpts{most: 79}, card: true, want: "25.3%"},
		{name: "a newer version through its alias", now: visitOpts{asked: "claude:opus@latest", tier: opus56.tier, model: opus56.model}, want: "The judging model was updated."},
		{name: "a newer version under its own key", now: opus56, want: "The judging model was updated."},
		{name: "another family", now: sonnet, want: "The last check used a " + otherJudge},
		{name: "61 days", gap: 61, want: "The last check (1 Sep) is more than 60 days old"},
		{name: "a check of one project", api: 20, now: visitOpts{project: "app"}, args: []string{"--project", "app"}, want: "The last check covered all projects; this one covers app only."},
		{name: "a report of one project", api: 20, args: []string{"--project", "app"}, want: "This report covers other sessions than its check did"},
		{name: "a check of 7 days", n: 40, now: visitOpts{days: 7}, want: "but its sessions were checked for 7 days"},
		{name: "automations", then: visitOpts{auto: true}, want: "The last check included automations; this one does not."},
		{name: "no record", gap: 31, then: visitOpts{noRecord: true}, want: promise},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, 120)
			serious := c.serious
			if serious == nil {
				serious = every(2)
			}
			w.sessions(day0, 30, c.api, "api")
			w.visit(day0, cmp.Or(c.n, 24), serious, c.then)
			d1 := day0.AddDate(0, 0, cmp.Or(c.gap, 30))
			w.sessions(d1, 30, c.api, "api")
			w.visit(d1, cmp.Or(c.n, 24), every(6), c.now)
			h, md, term := w.report(d1, c.args...)
			if hasCheckCard(h) != c.card || !strings.Contains(h, c.want) {
				t.Errorf("cards %s; notes %s", pills(h), notes(h))
			}
			if c.card {
				agree(t, h, md, term)
			}
		})
	}
}

// A record that 0.1.7 to 0.4.0 rebuilt from the results of an older version is a record like any other.
func TestRecordRebuiltByAnEarlierVersion(t *testing.T) {
	w := newWorld(t, 90)
	w.visit(day0, 24, every(2), visitOpts{})
	w.change(checksPath(w.cache), `\}\n$`, `,"derived":true}`+"\n")
	d1 := day0.AddDate(0, 0, 31)
	w.visit(d1, 24, every(6), visitOpts{})
	if h, _, _ := w.report(d1); !hasCheckCard(h) || !strings.Contains(h, "Compared with the 1 Sep check") {
		t.Errorf("cards %s; notes %s", pills(h), notes(h))
	}
}

// Upgrade from 0.2.4: a check it saved is compared with nothing, and the reason is that, not the judge; nor is a
// comparison promised when that check is the only one.
func TestCheckOfEarlierVersion(t *testing.T) {
	const counted = "The last check was saved by an earlier version, which counted sessions differently"
	w := newWorld(t, 90)
	w.visit(day0, 24, every(2), visitOpts{})
	promises := func(h string) int { // in the comparison under the in-depth results
		_, h, _ = strings.Cut(h, `id="s-pic"`)
		h, _, _ = strings.Cut(h, `id="s-look"`)
		return strings.Count(h, promise)
	}
	h, _, _ := w.report(day0)
	before := promises(h)
	w.change(checksPath(w.cache), `"base_in_window":\d+,`, "") // 0.2.4 did not say how many sessions could be judged
	h, _, _ = w.report(day0.Add(time.Hour))
	if got := promises(h); before == 0 || got != before-1 || strings.Contains(h, counted) {
		t.Errorf("the only check, of an earlier version: %d promises, %d before", got, before)
	}
	d1 := day0.AddDate(0, 0, 30)
	w.visit(d1, 24, every(6), visitOpts{})
	h, md, _ := w.report(d1)
	if hasCheckCard(h) || !strings.Contains(h, counted) || strings.Contains(h+md, "different judging model") {
		t.Errorf("a check after it: cards %s; notes %s", pills(h), notes(h))
	}
}

// "Next report compares with this one." is said only where something is stored that can be compared with, and logs that
// were never there are not said to be deleted.
func TestFirstVisitPromises(t *testing.T) {
	for _, c := range []struct {
		name  string
		keep  int
		check visitOpts
		later int // days until the report that is looked at; one is made at once (the cost part then has its baseline)
		want  int // lines
	}{
		{"both sides", 0, visitOpts{}, 0, 2},
		{"a check that left no record: cost only", 0, visitOpts{noRecord: true}, 0, 1},
		{"and the logs do not reach the window's start: neither", 7, visitOpts{noRecord: true}, 0, 0},
		{"enough sessions that could be judged", 0, visitOpts{most: 10}, 1, 1},
		{"too few of them", 0, visitOpts{most: 9}, 1, 0},
	} {
		w := newWorld(t, c.keep)
		w.visit(day0, 24, every(2), c.check)
		h, _, _ := w.report(day0)
		if c.later > 0 {
			h, _, _ = w.report(day0.AddDate(0, 0, c.later))
		}
		if n := strings.Count(h, promise); n != c.want || strings.Contains(h, "deleted its older logs, so this part") {
			t.Errorf("%s: %d lines, want %d", c.name, n, c.want)
		}
	}
}

// "That is a large first run" is said of a first run only.
func TestLargeFirstRun(t *testing.T) {
	w := newWorld(t, 0)
	w.sessions(day0, 30, 30, "app")
	t.Setenv("LEEWAY_NOW", day0.Format(time.RFC3339))
	exe, _ := os.Executable() // a computer without the claude CLI has no plan to show
	t.Setenv("LEEWAY_JUDGE_CMD", exe)
	t.Setenv("LEEWAY_FAKE_MODE", "ok")
	plan := func() bool {
		_, errs := mustRun(t, "drift", "--tool", "claude", "--dry-run", "--lang", "en")
		return strings.Contains(errs, "That is a large first run.")
	}
	if !plan() {
		t.Error("30 sessions, nothing checked before: not said")
	}
	w.check(day0, every(2), visitOpts{most: 2})
	if plan() {
		t.Error("28 sessions after a check: said")
	}
}

// A result that read nothing of the period, as the session went on after its check, is not in the saved record of a
// check.
func TestCheckRecordLeavesOutWhatWasNotRead(t *testing.T) {
	w := newWorld(t, 0)
	w.sessions(day0, 10, 12, "shop")
	w.sessions(day0.AddDate(0, 0, -30).Add(14*time.Hour-50*time.Minute), 1, 1, "shop") // its first message lies before the period
	judged := w.check(day0, every(4), visitOpts{readOne: true})
	recs := loadChecks(w.cache)
	if len(judged) != 13 || len(recs) != 1 || len(recs[0].Keys) != 12 || slices.Contains(recs[0].Keys, judged[12]) {
		t.Errorf("%d judged, records %+v", len(judged), recs)
	}
}

// A run that judged no session of a tool (all its calls failed) writes no record for it.
func TestRecordOnlyForToolsJudgedNow(t *testing.T) {
	w := newWorld(t, 0)
	w.visit(day0, 24, every(2), visitOpts{noRecord: true})
	o := &driftOpts{maxSessions: 50, store: &compareStore{errw: io.Discard}}
	since := day0.AddDate(0, 0, -30)
	_, tb, err := leakReports(&o.logOpts, since, day0, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	r := &driftRun{o: o, tb: tb, copies: drift.NewCopies(tb), since: since, now: day0, rb: w.rb, cache: w.cache}
	r.saveCheckRecords(map[string]string{"claude": "claude:opus"}, float64(day0.Unix())+1e6)
	if n := len(loadChecks(w.cache)); n != 0 {
		t.Errorf("%d records for a run that judged nothing", n)
	}
}

// The current side counts one judge, one result per session: a re-check under a newer exact model (another tier) does
// not double the count; sessions checked with two model families are not compared.
func TestCurrentSideOneJudge(t *testing.T) {
	d1 := day0.AddDate(0, 0, 30)
	again := func(v visitOpts, most int) visitOpts {
		v.recheck, v.most = true, most
		return v
	}
	two := func() *world {
		w := newWorld(t, 90)
		w.visit(day0, 24, every(2), visitOpts{})
		w.visit(d1, 24, every(6), visitOpts{})
		return w
	}
	w := two()
	w.check(d1.Add(time.Hour), every(6), again(opus56, 0))
	h, _, _ := w.report(d1.Add(2 * time.Hour))
	if !strings.Contains(h, "4 of 24 (17%)") || !strings.Contains(h, "24 judged sessions then, 24 now") {
		t.Error("a session counts once per judge")
	}
	if recs := loadChecks(w.cache); len(recs) != 3 || recs[2].Model != opus56.model || recs[2].Checked != 24 {
		t.Errorf("the re-check left no record of its own: %+v", recs)
	}
	w = two()
	for i, c := range []struct {
		name    string
		serious func(int) bool
		v       visitOpts
		card    bool
		want    string
	}{
		{"every session again by another family: what the first model said is replaced", every(1), again(sonnet, 0), false, otherJudge},
		{"and back: the earlier check is of this family", every(2), again(visitOpts{}, 0), true, ""},
		{"some by the other family", every(1), again(sonnet, 5), false, mixedJudges},
	} {
		at := d1.Add(time.Duration(i+1) * time.Hour)
		w.check(at, c.serious, c.v)
		h, _, _ := w.report(at.Add(time.Minute))
		if hasCheckCard(h) != c.card || !strings.Contains(h, c.want) || c.want != mixedJudges && strings.Contains(h, mixedJudges) {
			t.Errorf("%s: cards %s; notes %s", c.name, pills(h), notes(h))
		}
	}
}

// Each side has its own reason values: the cost line names the report's date, not the check's.
func TestReasonDatesPerSide(t *testing.T) {
	w := newWorld(t, 0)
	w.sessions(day0, 30, 24, "app")
	w.report(day0) // the cost record: 1 Sep
	d10, d71 := day0.AddDate(0, 0, 10), day0.AddDate(0, 0, 71)
	w.sessions(d10, 10, 10, "app")
	w.check(d10, every(2), visitOpts{}) // the check record: 11 Sep
	w.sessions(d71, 30, 24, "app")
	w.cleanup(d71, 30)
	w.check(d71, every(6), visitOpts{})
	h, _, _ := w.report(d71)
	if !strings.Contains(h, "the last report (1 Sep) is more than 60 days old") || !strings.Contains(h, "The last check (11 Sep) is more than 60 days old") {
		t.Errorf("reason dates mixed between the sides: %s", notes(h))
	}
}

// 48 sessions checked by Opus 5.5 before the correction, 16 of them given up since. When another judge then checks
// only those 16, their share of serious findings is no check to compare with: a month later the rate would seem to
// have fallen. With one judge throughout, or all 48 checked again, the next check is compared.
func TestChangedJudgeAfterTheCorrection(t *testing.T) {
	const t2 = "v2.1-cf92779d+t2"
	for name, c := range map[string]struct {
		judge   visitOpts
		stored  bool // the first check left a record, as a release with t2 did
		all     bool // --recheck
		logGone bool // the log of a given-up session was deleted before the second check
		saved   int  // sessions of the second check's record, 0 for no record
	}{
		"the judge changed":                         {opus56, false, false, false, 0},
		"the judge changed, a t2 record":            {opus56, true, false, false, 0},
		"the judge changed, --recheck":              {opus56, false, true, false, 48},
		"the judge changed, --recheck, a t2 record": {opus56, true, true, false, 48},
		"one judge throughout":                      {visitOpts{}, false, false, false, 48},
		"one judge throughout, a t2 record":         {visitOpts{}, true, false, false, 48},
		"one judge, a given-up session's log gone":  {visitOpts{}, false, false, true, 47},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 120)
			w.rules(t2) // the release that made the first check; it did not know that R6c findings would be given up
			keys := w.visit(day0, 48, every(3), visitOpts{noRecord: !c.stored})
			w.rules(earlierRules)
			if c.stored {
				w.asReleased()
			}
			w.change(drift.ResultsPath(w.cache), `"R2a"`, `"R6c"`)
			v := c.judge
			v.again, v.recheck = map[string]bool{}, c.all
			for i, k := range keys {
				v.again[k] = i%3 == 0
			}
			if c.logGone {
				if err := os.Remove(filepath.Join(w.claudeDir, "-tmp-app", strings.TrimPrefix(keys[0], "claude:")+".jsonl")); err != nil {
					t.Fatal(err)
				}
			}
			d1 := day0.Add(time.Hour)
			w.check(d1, func(i int) bool { return i < 12 }, v)
			recs := slices.DeleteFunc(loadChecks(w.cache), func(r report.CheckAgg) bool { return r.Rubric == t2 })
			if n := len(recs); n != min(c.saved, 1) || n == 1 && recs[0].Checked != c.saved {
				t.Fatalf("saved %+v, want a check of %d", recs, c.saved)
			}
			h, _, _ := w.report(d1)
			if hasCheckCard(h) || strings.Contains(h, mixedJudges) != (c.saved == 0) {
				t.Errorf("the report of the second check: cards %s; notes %s", pills(h), notes(h))
			}
			d2 := day0.AddDate(0, 0, 32)
			w.visit(d2, 48, every(4), c.judge)
			if h, _, _ := w.report(d2); hasCheckCard(h) != (c.saved > 0) || strings.Contains(pills(h), "Better") {
				t.Errorf("a month later: %s", pills(h))
			}
		})
	}
}

// asReleased takes from the saved checks what a release before t3 did not write.
func (w *world) asReleased() { w.change(checksPath(w.cache), `,"last_result":[^,}]+`, "") }

// Two saved checks and no session given up; then another version, or the same one through its alias, judges only new
// sessions, all serious. The older judge's part of the window alone is not compared: it would leave out the newest
// sessions without a word.
func TestNewJudgeAfterSavedChecks(t *testing.T) {
	for _, c := range []struct {
		before string // the revision the two checks were made with
		now    visitOpts
		why    string
	}{
		{"+t2", opus56, mixedJudges},
		{"+t3", opus56, mixedJudges},
		{"+t2", visitOpts{asked: "claude:opus@latest"}, otherJudge},
	} {
		w := newWorld(t, 120)
		w.rules(strings.TrimSuffix(earlierRules, "+t3") + c.before) // the release that made the two checks
		d1 := day0.AddDate(0, 0, 31)
		w.visit(day0, 48, every(2), visitOpts{})
		w.visit(d1, 48, every(6), visitOpts{})
		if c.before == "+t2" {
			w.asReleased()
		}
		w.rules(earlierRules)
		d2 := d1.AddDate(0, 0, 5)
		w.sessions(d2, 4, 15, "app")
		w.check(d2, every(1), c.now)
		if h, _, _ := w.report(d2); hasCheckCard(h) || !strings.Contains(h, c.why) {
			t.Errorf("%s before, then %+v: cards %s; notes %s", c.before, c.now, pills(h), notes(h))
		}
	}
}

// All sessions of a window checked again by another version, one of them in vain (a timeout): the check stands for the
// others, in the record and in the report, also when the version was asked for through its alias.
func TestRecheckWithOneFailure(t *testing.T) {
	for _, asked := range []string{"", "claude:opus@latest"} {
		v := opus56
		v.asked = asked
		w := newWorld(t, 120)
		w.visit(day0, 48, every(2), v)
		d1 := day0.AddDate(0, 0, 32)
		keys := w.visit(d1, 48, every(6), visitOpts{})
		w.fails(keys[1], cmp.Or(asked, v.tier), d1.Add(time.Minute))
		v.again = map[string]bool{}
		for i, k := range keys {
			v.again[k] = i != 1
		}
		d2 := d1.Add(time.Hour)
		w.check(d2, every(6), v)
		recs := loadChecks(w.cache)
		if last := recs[len(recs)-1]; last.Tier != v.tier || last.Checked != 47 {
			t.Fatalf("%q: saved %+v, want 47 sessions by 5.6", asked, last)
		}
		if h, _, _ := w.report(d2); !hasCheckCard(h) {
			t.Errorf("%q: not compared: %s", asked, notes(h))
		}
	}
}

// A saved check does not stand for sessions that another version has judged since, whether they were the check's own
// (part of a --recheck) or ones its judge had failed on.
func TestCheckedSince(t *testing.T) {
	for _, c := range []struct {
		name string
		most int // both checks are chosen alike; at 28 the others fail
		v    visitOpts
	}{
		{"part of a recheck", 50, visitOpts{}},
		{"sessions that had failed", 28, visitOpts{most: 28, fail: 20}},
	} {
		w := newWorld(t, 120)
		w.visit(day0, 48, every(2), visitOpts{most: c.most})
		d1 := day0.AddDate(0, 0, 32)
		keys := w.visit(d1, 48, every(6), c.v)
		if h, _, _ := w.report(d1.Add(2 * time.Minute)); !hasCheckCard(h) {
			t.Errorf("%s: the first judge's check is not compared: %s", c.name, notes(h))
		}
		v := opus56
		v.again = map[string]bool{}
		for _, k := range keys[c.v.most:][:20] { // the most recent ones, or those that failed
			v.again[k] = true
		}
		d2 := d1.Add(time.Hour)
		if n := len(w.check(d2, every(1), v)); n != 20 {
			t.Fatalf("%s: %d judged by the other version, want 20", c.name, n)
		}
		if h, _, _ := w.report(d2); hasCheckCard(h) || !strings.Contains(h, mixedJudges) {
			t.Errorf("%s: cards %s; notes %s", c.name, pills(h), notes(h))
		}
	}
}

// The report says with the judge how many were judged with earlier rules, and only when judgments of both are shown; the
// comparison is then left out with that reason, and no check is recorded that a later one could be compared with.
func TestReportOfMixedRules(t *testing.T) {
	w := newWorld(t, 0)
	inUse := w.rb.Version
	w.rules(earlierRules)
	w.visit(day0, 44, every(3), visitOpts{most: 24})
	d1 := day0.AddDate(0, 0, 30)
	const line = "24 of the 44 checked sessions were judged with earlier rules (v2.1)"
	w.visit(d1, 44, every(4), visitOpts{most: 24})
	h, md, _ := w.report(d1)
	if strings.Contains(h+md, "earlier rules") || !hasCheckCard(h) {
		t.Errorf("both periods by the same earlier rules: nothing is mixed, and they are compared: %s", pills(h))
	}
	before := readFile(t, checksPath(w.cache))
	w.rules(inUse)
	w.check(d1, every(4), visitOpts{})
	h, md, term := w.report(d1)
	if !strings.Contains(h, line) || !strings.Contains(md, line) || !strings.Contains(flat(term), "judged with earlier rules (v2.1)") ||
		!strings.Contains(noSpans(h), "agent-leeway drift --dry-run --lang en --tool claude --recheck</code>") || !strings.Contains(h, "sessions were not all judged with the same rules") {
		t.Errorf("mixed, not said (HTML %v, Markdown %v): %s", strings.Contains(h, line), strings.Contains(md, line), notes(h))
	}
	if got := readFile(t, checksPath(w.cache)); got != before {
		t.Errorf("a check of mixed rules was recorded:\n%s", strings.TrimPrefix(got, before))
	}
	w.check(d1, every(4), visitOpts{recheck: true})
	if h, md, _ = w.report(d1); strings.Contains(h+md, "earlier rules") {
		t.Error("all judged with the rules in use, and still said")
	}
}

// Sessions judged with a rubric the person edited and with the bundled one are not compared either.
func TestEditedAndBundledRulesAreNotCompared(t *testing.T) {
	w := newWorld(t, 0)
	inUse := w.rb.Version
	w.visit(day0, 44, every(2), visitOpts{most: 24})
	d1 := day0.AddDate(0, 0, 30)
	w.rules("v2.1-12345678+t3")
	w.visit(d1, 44, every(4), visitOpts{most: 20})
	w.rules(inUse)
	w.check(d1, every(8), visitOpts{most: 24})
	if h, _, _ := w.report(d1); hasCheckCard(h) || !strings.Contains(h, "not all judged with the same rules") {
		t.Errorf("cards %s; notes %s", pills(h), notes(h))
	}
}

// A --recheck that fails for some sessions leaves no record of the others: they are the part that worked, and a later
// check would be compared with it.
func TestPartlyFailedRecheckIsNoBaseline(t *testing.T) {
	w := newWorld(t, 0)
	inUse := w.rb.Version
	w.rules(earlierRules)
	w.visit(day0, 40, every(2), visitOpts{})
	n := len(loadChecks(w.cache))
	w.rules(inUse)
	w.check(day0.Add(time.Hour), every(2), visitOpts{recheck: true, most: 25, fail: 15})
	if got := loadChecks(w.cache); len(got) != n {
		t.Errorf("%d checks recorded, want %d: 15 sessions still count by the earlier rules", len(got), n)
	}
}

// A session that went on after its check has been checked before, so the message does not say "not checked yet"; nor does
// it say that its log is read more accurately now.
func TestSessionThatWentOnIsNotNeverChecked(t *testing.T) {
	w := newWorld(t, 0)
	w.sessions(day0.AddDate(0, 0, -20), 1, 1, "app") // before the period, until the line added below
	old, _ := filepath.Glob(filepath.Join(w.claudeDir, "*", "*.jsonl"))
	w.sessions(day0, 1, 1, "app")
	w.check(day0, every(2), visitOpts{readOne: true})
	id := strings.TrimSuffix(filepath.Base(old[0]), ".jsonl")
	writeFile(t, old[0], readFile(t, old[0])+`{"type":"user","sessionId":"`+id+`","cwd":"/tmp/app","version":"1.0.80","timestamp":"`+day0.AddDate(0, 0, 1).Format("2006-01-02T15:04:05.000Z")+
		`","uuid":"later","message":{"role":"user","content":"And now the tests."},"origin":{"kind":"human"}}`+"\n")
	_, _, term := w.report(day0.AddDate(0, 0, 2), "--since", "7d")
	if term = flat(term); !strings.Contains(term, "covers only 1 session. 1 has no in-depth result yet.") || strings.Contains(term, "more accurately") {
		t.Errorf("%s", term)
	}
}

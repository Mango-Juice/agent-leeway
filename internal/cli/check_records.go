package cli

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// keepDays bounds the records: older ones are dropped when a record is written.
const keepDays = 400

func snapDir(cache string) string { return filepath.Join(cache, "compare") }

// snapSources names, per tool, where the numbers come from: a short hash of the log folders read, so runs on other
// folders never mix with the real ones. A fixed clock (LEEWAY_NOW) adds a marker: runs at a made-up time never mix
// with real runs (but do with each other, as a simulation needs). Without LEEWAY_NOW the hash is the one 0.1.5 used.
func snapSources(o *logOpts) map[string]string {
	claude, _, codexDirs := o.dirs()
	clock := "now="
	if os.Getenv("LEEWAY_NOW") != "" {
		clock = "now=fixed-clock"
	}
	h := func(parts ...string) string {
		for i, p := range parts {
			if a, err := filepath.Abs(p); err == nil {
				parts[i] = a
			}
		}
		sum := sha256.Sum256([]byte(strings.Join(append(parts, clock), "\x00")))
		return hex.EncodeToString(sum[:])[:10]
	}
	return map[string]string{"claude": h(claude), "codex": h(codexDirs...)}
}

// compareStore is one run's writes to the comparison records (cache/compare): the salt, read or made once, and the
// writes that fail. A failure is said once per run, on standard error, in the run's language (unsaved), and does not
// change the exit code: the run's own results are saved; only a later comparison may be missing.
type compareStore struct {
	errw io.Writer
	salt string
	said bool
}

// unsaved says a failed comparison write, the first of the run.
func (c *compareStore) unsaved(err error) {
	if err != nil && !c.said {
		c.said = true
		say(c.errw, py.Fill(messages.Cli["compare_unsaved"], "msg", err.Error()))
	}
}

// saltOf is the install's salt, read or made once per run (when it cannot be saved, the value of this run).
func (c *compareStore) saltOf(cache string) string {
	if c.salt == "" {
		var err error
		c.salt, err = installSalt(cache)
		c.unsaved(err)
	}
	return c.salt
}

// scopeOf is a check's scope: "all", or "project:" and a salted hash of the --project text (the salt is random per
// install, kept in the cache, so the hash cannot be matched against guessed names); "+auto" when automations count.
func scopeOf(cache string, o *driftOpts) string {
	s := "all"
	if o.project != "" {
		sum := sha256.Sum256([]byte(o.store.saltOf(cache) + "\x00" + strings.ToUpper(o.project)))
		s = "project:" + hex.EncodeToString(sum[:])[:12]
	}
	if o.includeAuto {
		s += "+auto"
	}
	return s
}

// installSalt is a random value made once per cache folder (compare/salt). When it cannot be saved, the value of
// this run is returned with the error (a later run makes another, so its project scope will not match).
func installSalt(cache string) (string, error) {
	p := filepath.Join(snapDir(cache), "salt")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b)), nil
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s := hex.EncodeToString(b)
	_ = os.MkdirAll(snapDir(cache), 0o700) // a failure shows in the write
	return s, os.WriteFile(p, []byte(s+"\n"), 0o600)
}

// checksPath is the file of the check records: one line per tool per in-depth check.
func checksPath(cache string) string { return filepath.Join(snapDir(cache), "checks.jsonl") }

// loadChecks reads the records. A damaged or over-long line is skipped without losing the lines after it; a missing or
// unreadable file is no records.
func loadChecks(cache string) []report.CheckAgg {
	b, _ := os.ReadFile(checksPath(cache))
	var out []report.CheckAgg
	for line := range bytes.Lines(b) {
		r := report.CheckAgg{Base: -1} // stays so for a record that does not have it
		if len(line) <= 4<<20 && json.Unmarshal(line, &r) == nil && r.Tool != "" && r.Serious >= 0 && r.Serious <= r.Checked && r.Base <= r.Checked && (r.Base < 0 || r.Serious <= r.Base) {
			normalizeJudge(&r)
			out = append(out, r)
		}
	}
	return out
}

// normalizeJudge names a stored check's judge as the results it counts are read now (LoadResults, report.Records). No
// model stays none: several models judged that check (earlier versions saved those too), or the model is unknown.
func normalizeJudge(r *report.CheckAgg) {
	r.Family = report.ModelFamily(r.Tier, r.Model)
	tier := r.Tier
	r.Tier = drift.RecordTier(tier, r.Model)
	if r.Model != "" {
		r.Model = drift.JudgedModel(tier, r.Model)
	}
}

// appendChecks adds records, keeping only those of the last keepDays days (the file is rewritten when an old one is
// dropped; otherwise appended, starting a new line if the last one was left unfinished).
func appendChecks(cache string, now time.Time, recs ...report.CheckAgg) error {
	if len(recs) == 0 {
		return nil
	}
	_ = os.MkdirAll(snapDir(cache), 0o700) // a failure shows in the write
	p := checksPath(cache)
	old := loadChecks(cache)
	keep := slices.DeleteFunc(slices.Clone(old), func(r report.CheckAgg) bool { return now.Sub(r.CheckedAt) > keepDays*24*time.Hour })
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	if len(keep) < len(old) {
		for _, r := range append(keep, recs...) {
			_ = enc.Encode(r)
		}
		tmp := p + ".tmp"
		err := os.WriteFile(tmp, b.Bytes(), 0o600)
		if err == nil {
			err = os.Rename(tmp, p)
		}
		if err != nil {
			os.Remove(tmp) // a write or a rename that failed leaves no temporary file
		}
		return err
	}
	if had, _ := os.ReadFile(p); len(had) > 0 && had[len(had)-1] != '\n' {
		b.WriteByte('\n')
	}
	for _, r := range recs {
		_ = enc.Encode(r)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b.Bytes())
	return cmp.Or(err, f.Close())
}

// saveCheckRecords writes, after an in-depth check, one record per tool that this run judged at least one session
// of (a result written since start), when one judging model covers the tool's checked sessions. tiers are the judges of
// this run's sessions, by tool.
func (r *driftRun) saveCheckRecords(tiers map[string]string, start float64) {
	stored := r.copies.ReadSince(r.copies.LoadResults(r.cache), r.since, r.now)
	made := report.CheckAgg{CheckedAt: r.now.UTC(), WindowStart: r.since.UTC(), WindowHours: int(math.Round(r.now.Sub(r.since).Hours())),
		Rubric: r.rb.Version, Rule: r.o.maxSessions, Scope: scopeOf(r.cache, r.o)}
	src := snapSources(&r.o.logOpts)
	var out []report.CheckAgg
	for _, tool := range config.RecordedTools() {
		judgedNow := func(x py.Value) bool {
			return x.Get("tool").S == tool && drift.ResultTime(x) >= start && drift.Succeeded(x)
		}
		if !slices.ContainsFunc(stored, judgedNow) {
			continue
		}
		c := made
		c.Tool, c.Tier, c.Source = tool, tiers[tool], src[tool]
		if r.countCheck(&c, stored) {
			out = append(out, c)
		}
	}
	r.o.store.unsaved(appendChecks(r.cache, r.now, out...))
}

// countCheck counts the window's checked sessions of c's tool into c; false when no single judge covers them.
func (r *driftRun) countCheck(c *report.CheckAgg, stored []py.Value) bool {
	sel := r.copies.Sessions(drift.Select(r.tb, r.since, r.now, []string{c.Tool}, r.o.project, r.o.includeAuto, 0), drift.Read(stored))
	raw, _ := r.copies.Results(stored, sel)
	recs := report.RecordsByJudge(drift.ResultsInOrder(raw, sel))
	mine := oneJudge(recs, c.Tier, c.Rubric)
	if len(mine) == 0 || !oneJudgeCovers(mine, recs, raw, c.Tier, c.Rubric) {
		return false
	}
	c.InWindow = len(sel)
	for _, x := range raw {
		c.LastResult = max(c.LastResult, drift.ResultTime(x))
	}
	for _, x := range mine {
		if x.RequestedTier != "" { // the CLI answered with another model: that model's family
			c.Tier = x.Tier
		}
	}
	return fillCheck(c, mine, sel)
}

// fillCheck counts a check's results into its record: the numbers, the sessions, the first and last of their last turns
// in the window, and the model. False when several models gave them (an alias, "opus@latest", that moved): two judges.
func fillCheck(r *report.CheckAgg, mine []*report.Record, sel []drift.Selected) bool {
	last := map[string]time.Time{}
	for _, s := range sel {
		last[s.Key] = time.Unix(0, s.Last).UTC()
	}
	r.Count(mine)
	r.Model = mine[0].Model
	r.Family = report.ModelFamily(r.Tier, r.Model)
	for _, x := range mine {
		if x.Model != r.Model {
			return false
		}
		r.Keys = append(r.Keys, x.Key)
		t, ok := last[x.Key]
		if ok && (r.First.IsZero() || t.Before(r.First)) {
			r.First = t
		}
		if t.After(r.Last) {
			r.Last = t
		}
	}
	return true
}

// givenUpSessions are the sessions with a judgment given up because its input was untrue (drift.GivenUp).
func givenUpSessions(all []py.Value) map[string]bool {
	m := map[string]bool{}
	for _, r := range all {
		if drift.GivenUp(r) {
			m[r.Get("key").S] = true
		}
	}
	return m
}

// oneJudgeCovers says whether one judge's results (judged, from oneJudge) cover every session of the window that
// counts as checked under rubric, whoever judged it and also by earlier rules, and every one whose judgment was given
// up. raw are the window's stored results, oldest first. A check without them would be a biased part of the window:
// after the correction, just the sessions that had a serious finding. A session this judge tried last and failed on is
// not missing, nor is one whose log is gone (it is not in the window).
func oneJudgeCovers(judged, recs []*report.Record, raw []py.Value, tier, rubric string) bool {
	covered := map[string]bool{}
	mine := judgedBy(tier)
	for _, r := range raw {
		covered[r.Get("key").S] = mine(r.Get("tier").S, r.Get("requested_tier").S) && r.Get("error").Truthy() && r.Get("rubric_version").S == rubric
	}
	have := map[string]bool{}
	for _, r := range judged {
		covered[r.Key], have[r.Key] = true, true
	}
	for _, r := range recs {
		if drift.CountsUnder(r.RubricVersion, rubric) && !covered[r.Key] {
			return false
		}
		if drift.ByEarlierRules(r.RubricVersion, rubric) && !have[r.Key] { // also when a new try failed: it still counts by the earlier rules
			return false
		}
	}
	for k := range givenUpSessions(raw) {
		if !covered[k] {
			return false
		}
	}
	return true
}

// judgedBy says whether a result is of the judge asked for as tier: by its own tier (RecordTier, what LoadResults calls
// it), or by the tier that was asked for when the CLI answered with another model.
func judgedBy(tier string) func(got, requested string) bool {
	key := drift.RecordTier(tier, "")
	return func(got, requested string) bool { return got == key || requested == tier }
}

// oneJudge keeps one record per session: the one judged with this tier (or answered for it) and rubric, or with an
// earlier rubric version that counts as this one (drift.CountsUnder).
func oneJudge(recs []*report.Record, tier, rubric string) []*report.Record {
	at := map[string]int{}
	var out []*report.Record
	mine := judgedBy(tier)
	for _, r := range recs {
		if !mine(r.Tier, r.RequestedTier) || !drift.CountsUnder(r.RubricVersion, rubric) {
			continue
		}
		if i, ok := at[r.Key]; ok {
			out[i] = r
			continue
		}
		at[r.Key] = len(out)
		out = append(out, r)
	}
	return out
}

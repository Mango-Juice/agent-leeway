package drift

import (
	"cmp"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// ResultsPath is the local results file: one JSON record per judged session, appended; reruns skip
// sessions already judged with the same tier, rubric file and settings.
func ResultsPath(cache string) string { return filepath.Join(cache, "drift", "results.jsonl") }

// LoadResults reads every record. Each one's tier is given by the model that judged it (RecordTier), so every reader
// tells two versions of a model apart; the file is not changed.
func LoadResults(cache string) []py.Value {
	recs := loadJSONL(ResultsPath(cache))
	for _, r := range recs {
		if t := r.Get("tier").S; t != "" {
			py.SetAll(r, "tier", RecordTier(t, recordedModel(r)))
		}
	}
	return recs
}

// ResultsUnreadable says why the results of earlier checks cannot be read (nil: they can be, or there are none yet).
// LoadResults takes such a file for an empty one, and a check would pay for its sessions again, so whoever judges or
// reports asks this first.
func ResultsUnreadable(cache string) error { return unreadable(ResultsPath(cache)) }

// GroupsUnreadable is ResultsUnreadable for the groupings (LoadGroups): a run that groups would pay for them again.
func GroupsUnreadable(cache string) error { return unreadable(GroupsPath(cache)) }

func unreadable(path string) error {
	if err := logs.ReadRawLines(path, func(string) {}); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// loadJSONL reads one JSON object per line; other lines are skipped. A file that cannot be read gives none
// (unreadable).
func loadJSONL(path string) (recs []py.Value) {
	_ = logs.ReadLines(path, &logs.Stats{}, func(v py.Value) { recs = append(recs, v) })
	return recs
}

// appendJSONL adds one record as a line; the error says why it is not on disk.
func appendJSONL(path string, rec py.Value) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o700) // a failure shows in the write
	return appendLine(path, []byte(py.DumpsOpt(rec, py.DumpOpts{})))
}

var appendMu sync.Mutex

// appendLine adds a line to a file of records (private to the user). When the file ends in a line that was left half
// written, the new one starts on a line of its own: only the half one is lost.
func appendLine(path string, line []byte) error {
	appendMu.Lock()
	defer appendMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	_, err = f.Write(line)
	return cmp.Or(err, f.Close())
}

// ResultsOf are the records of the given sessions, in file order.
func ResultsOf(records []py.Value, sessions []Selected) []py.Value {
	keys := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		keys[s.Key] = true
	}
	return slices.DeleteFunc(slices.Clone(records), func(r py.Value) bool { return !keys[r.Get("key").S] })
}

// ResultsInOrder are the records of the given sessions in the order of the sessions, so what a report shows does not depend
// on which of several judge calls running at once ended first. Records of one session keep their file order: its last one
// is still its most recent judgment.
func ResultsInOrder(records []py.Value, sessions []Selected) []py.Value {
	place := make(map[string]int, len(sessions))
	for i, s := range sessions {
		place[s.Key] = i
	}
	out := ResultsOf(records, sessions)
	slices.SortStableFunc(out, func(a, b py.Value) int { return cmp.Compare(place[a.Get("key").S], place[b.Get("key").S]) })
	return out
}

// RunID identifies a judgment: session, tier, rubric version and a hash of the settings. Spellings of one model
// ("claude:claude-opus-5-5[1m]") share the tier its results are read under.
func RunID(key, tier, rubricVer string, st Settings) string {
	return key + "|" + RecordTier(tier, "") + "|" + rubricVer + "|" + settingsHash(st)
}

// settingsHash is the part of a run id that names the rubric settings S1..S10.
func settingsHash(st Settings) string {
	s := py.DumpsOpt(st.Value(), py.DumpOpts{SortKeys: true})
	h := sha1.Sum([]byte(py.ReplaceSurrogates(s, "?")))
	return hex.EncodeToString(h[:])[:8]
}

// DoneIDs are run ids of successful records (resuming skips them).
//
// A session checked by any model of its tool also counts as done (AnyModelID), so a change of judging model never makes
// the user pay twice. So does one checked under earlier rules that still count (laterRules). --recheck (DoneIDsExact)
// counts only the same model and rules.
func DoneIDs(records []py.Value) map[string]bool {
	m := map[string]bool{}
	for id := range DoneIDsExact(records) {
		m[id] = true
		a := anyModelOf(id)
		if a == "" {
			continue
		}
		m[a] = true
		p := strings.Split(id, "|")
		for _, ver := range laterRules(p[2]) {
			m[AnyModelID(p[0], ver, p[3])] = true
		}
	}
	return m
}

// DoneIDsExact counts a session as done only for the same model: the run id of the tier that was asked for, and of
// the model that judged (RecordTier). A short key counts only when the model it stands for judged. A judgment resting
// on an untrue input (GivenUp) gives none.
func DoneIDsExact(records []py.Value) map[string]bool {
	m := map[string]bool{}
	for _, r := range records {
		if r.Get("error").Truthy() || GivenUp(r) {
			continue
		}
		id := r.Get("run_id").S
		p := strings.Split(id, "|")
		if len(p) != 4 {
			m[id] = true
			continue
		}
		tiers := []string{RecordTier(p[1], recordedModel(r))}
		if _, short := config.StoredJudgeModels[p[1]]; !short {
			tiers = append(tiers, p[1])
		}
		for _, t := range tiers {
			m[strings.Join([]string{p[0], t, p[2], p[3]}, "|")] = true
		}
	}
	return m
}

// AnyModelID is the done key of a session under a rubric version and settings hash, whatever model judged it.
func AnyModelID(key, rubricVer, settingsHash string) string {
	return "any|" + key + "|" + rubricVer + "|" + settingsHash
}

func anyModelOf(runID string) string {
	p := strings.Split(runID, "|")
	if len(p) != 4 {
		return ""
	}
	return AnyModelID(p[0], p[2], p[3])
}

// IsDone says a session already has a result for this rubric (from any model of its judge's tool, as the check
// counts it).
func IsDone(done map[string]bool, key, tier, rubricVer string, st Settings) bool {
	id := RunID(key, tier, rubricVer, st)
	return done[id] || done[anyModelOf(id)]
}

// IsDoneAnyModel says whether a session was checked by any model under this rubric and settings (done as DoneIDs
// gives it, which names every checked session that way too): for a tool no model is chosen for.
func IsDoneAnyModel(done map[string]bool, key, rubricVer string, st Settings) bool {
	return done[AnyModelID(key, rubricVer, settingsHash(st))]
}

// itemIdx is the field that keeps an event's place in the stored record once events before it were taken out: a
// stored grouping names its members by it (ThemeValue).
const itemIdx = "stored_idx"

// EventIdx is the place of an event in the stored record: i, its place in the list, unless events were taken out.
func EventIdx(e py.Value, i int) int {
	if v := e.Get(itemIdx); v.K == py.Int {
		return int(v.I)
	}
	return i
}

// Succeeded says whether a stored record holds a judgment.
func Succeeded(r py.Value) bool { return !r.Get("error").Truthy() && r.Get("out").Truthy() }

// ResultTime is when a stored result was made (Unix seconds; 0 when not kept).
func ResultTime(r py.Value) float64 { return num(r.Get("ts")) }

// Latest keeps the result that stands for each session: its most recent successful one, whichever model judged it,
// without those resting on an untrue input (GivenUp: not shown, and judged again by the next check). Every
// screen and the grouping count a session through it, so once.
func Latest(records []py.Value) []py.Value {
	return newest(records, false)
}

// LatestByJudge is Latest with one result per session and judge, for the comparison, which follows one judge.
func LatestByJudge(records []py.Value) []py.Value { return newest(records, true) }

func newest(records []py.Value, byJudge bool) []py.Value {
	type k struct{ key, tier string }
	best := map[k]int{}
	var out []py.Value
	for _, r := range records {
		if !Succeeded(r) || GivenUp(r) {
			continue
		}
		kk := k{key: r.Get("key").S}
		if byJudge {
			kk.tier = r.Get("tier").S
		}
		if i, ok := best[kk]; !ok {
			best[kk] = len(out)
			out = append(out, r)
		} else if ResultTime(r) >= ResultTime(out[i]) {
			out[i] = r
		}
	}
	return out
}

// InBase says whether a judged session counts for the rating: the person reacted to the agent's work and the judge
// reached a verdict. Without a reaction a session can only come out as a miss or as undeterminable, never as fine, so
// counting such misses would make the rate too high.
func InBase(noReaction bool, verdict string) bool { return !noReaction && verdict != "undeterminable" }

// ClipText collapses whitespace and shortens to n code points with "…".
func ClipText(v py.Value, n int) string {
	s := ""
	if v.Truthy() {
		s = py.PyStr(v)
	}
	s = strings.Join(py.Fields(s), " ")
	if py.Len(s) <= n {
		return s
	}
	return py.Head(s, n) + "…"
}

// Summary is what the line after an in-depth check says of the sessions judged.
type Summary struct {
	Sessions         int
	Partial          int // judged on a shortened transcript
	Custom           int // judged with an edited rubric
	Defects          int // other problems the user reported
	Verdicts, Models map[string]int
}

// Summarize counts judged records, each session once (Latest). Verdicts are recomputed in code.
func Summarize(records []py.Value) Summary {
	recs := Latest(records)
	sum := Summary{Sessions: len(recs), Verdicts: map[string]int{}, Models: map[string]int{}}
	for _, r := range recs {
		out := r.Get("out")
		verdict := r.Get("derived").Or(py.String(DerivedVerdict(out, SettingsFromValue(r.Get("settings"))))).S
		if !InBase(out.Get("no_user_reaction").Truthy(), verdict) {
			verdict = "undeterminable"
		}
		sum.Verdicts[verdict]++
		sum.Models[ResultJudge(r)]++
		if r.Get("partial").K == py.Obj {
			sum.Partial++
		}
		if Edited(r.Get("rubric_source").S, r.Get("rubric_version").S) {
			sum.Custom++
		}
		sum.Defects += len(listOf(out.Get("defect_reports")))
	}
	return sum
}

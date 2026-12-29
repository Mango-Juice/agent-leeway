package drift

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// GroupsPath is where grouping results are stored (one JSON line per call).
func GroupsPath(cache string) string { return filepath.Join(cache, "drift", "groups.jsonl") }

// LoadGroups reads the stored grouping records.
func LoadGroups(cache string) []py.Value { return loadJSONL(GroupsPath(cache)) }

// ThemeValue is a theme as stored: the tool, the label, the member events as
// "<session key>#<index in out.events>", the sessions they span, and the optional draft rule.
func ThemeValue(tool string, t Theme, byID map[string]GroupEvent) py.Value {
	var ids, sessions []string
	for _, id := range t.Events {
		e := byID[id]
		ids = append(ids, e.Key+"#"+strconv.Itoa(e.Idx))
		if !slices.Contains(sessions, e.Key) {
			sessions = append(sessions, e.Key)
		}
	}
	return py.NewObject("tool", tool, "label", t.Label, "events", ids, "sessions", sessions, "n_sessions", len(sessions), "draft_rule", orNull(t.Rule))
}

// LatestGroups is the newest usable grouping record per tool (no error, current prompt version).
func LatestGroups(recs []py.Value) map[string]py.Value {
	out := map[string]py.Value{}
	for _, r := range recs {
		if r.Get("error").Truthy() || r.Get("group_version").S != GroupVersion {
			continue
		}
		if tool := r.Get("tool").S; ResultTime(r) >= ResultTime(out[tool]) {
			out[tool] = r
		}
	}
	return out
}

// CurrentGroups is groups without the theme members that may name a problem of another record than the one shown
// now. A member is named by its place in the session's record ("key#0"), so it is dropped when the session was
// judged again after the grouping, or when the grouping was made of a record given up since (groupedGivenUp).
func CurrentGroups(groups, records []py.Value) []py.Value {
	judgedAt := map[string]float64{}
	for _, r := range Latest(records) {
		k := r.Get("key").S
		judgedAt[k] = max(judgedAt[k], ResultTime(r))
	}
	out := make([]py.Value, 0, len(groups))
	for _, g := range groups {
		givenUp := groupedGivenUp(g, records)
		var themes []py.Value
		for _, t := range listOf(g.Get("themes")) {
			keep := slices.DeleteFunc(slices.Clone(listOf(t.Get("events"))), func(id py.Value) bool {
				key, _, _ := strings.Cut(id.S, "#")
				return judgedAt[key] > ResultTime(g) || givenUp[key]
			})
			themes = append(themes, withField(t, "events", keep))
		}
		out = append(out, withField(g, "themes", themes))
	}
	return out
}

// groupedGivenUp are the sessions of which a grouping took in a record that is given up (GivenUp): their last
// record of some tier when it was made. So are sessions in which two models, or two spellings of one, found problems,
// which earlier versions grouped as two judges: which of them a member meant is not certain. A grouping made with these
// inputRules (correctedField) has none of them.
func groupedGivenUp(g py.Value, records []py.Value) map[string]bool {
	out := map[string]bool{}
	if made := g.Get(correctedField); made.K == py.Int && made.I >= inputRules {
		return out
	}
	type session struct{ key, tier string }
	last, judge := map[session]py.Value{}, map[string]string{}
	for _, r := range records {
		if !Succeeded(r) || ResultTime(r) > ResultTime(g) {
			continue
		}
		k := session{r.Get("key").S, r.Get("tier").S}
		if slices.ContainsFunc(eventsOf(r.Get("out")), isProblem) {
			by := k.tier
			if p := strings.Split(r.Get("run_id").S, "|"); len(p) == 4 {
				by += "|" + p[1]
			}
			if was, ok := judge[k.key]; ok && was != by {
				out[k.key] = true
			}
			judge[k.key] = by
		}
		if ResultTime(r) >= ResultTime(last[k]) {
			last[k] = r
		}
	}
	for k, r := range last {
		if GivenUp(r) {
			out[k.key] = true
		}
	}
	return out
}

// correctedField holds the inputRules a stored grouping was made with: since there are any, given-up records are left out
// of its input.
const correctedField = "without_given_up"

// InFileField marks a stored theme of which a problem cites a rule of an instruction file (MarkFileRules).
const InFileField = "in_file"

// MarkFileRules sets InFileField on the themes a member of which cites a rule of an instruction file. records are all
// stored results: a report leaves out the members outside its period, and its theme must still not offer to write down a
// rule the file has.
func MarkFileRules(groups, records []py.Value) []py.Value {
	cites := map[string]bool{}
	for _, r := range Latest(records) {
		for i, e := range eventsOf(r.Get("out")) {
			if strings.HasPrefix(e.Get("instruction").Get("loc").S, "I") {
				cites[r.Get("key").S+"#"+strconv.Itoa(EventIdx(e, i))] = true
			}
		}
	}
	out := make([]py.Value, 0, len(groups))
	now := CurrentGroups(groups, records) // a member of a session judged again since names another problem now
	for k, g := range groups {
		var themes []py.Value
		for i, t := range listOf(g.Get("themes")) {
			if slices.ContainsFunc(eventsOf(listOf(now[k].Get("themes"))[i]), func(id py.Value) bool { return cites[id.S] }) {
				t = withField(t, InFileField, true)
			}
			themes = append(themes, t)
		}
		out = append(out, withField(g, "themes", themes))
	}
	return out
}

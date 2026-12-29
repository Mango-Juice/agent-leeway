package drift

import (
	"slices"
	"strings"
)

// RulesName is the name of a rules version id, without its hash ("v2.2" of "v2.2-1234abcd+t4").
func RulesName(ver string) string {
	name, _, _ := strings.Cut(ver, "-")
	return name
}

// CountsUnder says whether a judgment made under ver counts as one made under rubricVer where stored judgments are compared
// with one another: t2 and t3 around one text are the same rules. It does not look at what was judged: a judgment to be
// given up is left out before (Latest, DoneIDs). Which ones the next check does not judge again is another question
// (earlierRules).
func CountsUnder(ver, rubricVer string) bool {
	text, t2 := strings.CutSuffix(ver, "+t2")
	return ver == rubricVer || t2 && rubricVer == text+"+t3"
}

// CurrentRules is the bundled rubric with the judging instruction in use: the version id the lists below are for.
// TestEarlierRulesAreNamedForTheRulesInUse fails when the bundled rubric gets another id.
const CurrentRules = "v2.2-b008a251+t4"

// Judgments made with earlier rules still count as a check of their session, so an update alone never makes the user
// pay for it again. They keep their results and are not re-counted by the new rules. Nothing counts by itself: an
// earlier version of the bundled rules is in earlierRules (v2.1 with t4 comes from an unedited copy of the old file,
// read by this version), an earlier revision of the judging instruction around a rubric whose text is the same (a file
// of the user's own) in countsForRevision. Sessions judged with any other rules are judged again.
//
//	session's judgments                  shown in reports   judged by the next drift   with --recheck
//	earlier bundled rules only           yes                no                         yes
//	the same, given up (GivenUp)         no                 yes                        yes
//	the same text, earlier revision      yes                no                         yes
//	other settings, or another text      yes                yes                        yes
//	earlier rules and the rules in use   the newest         no                         not by the same model
//	earlier rules, then a failed call    the earlier one    no                         yes
var (
	earlierRules      = []string{"v2.1-cf92779d+t2", "v2.1-cf92779d+t3", "v2.1-cf92779d+t4"}
	countsForRevision = map[string]string{"t2": "t4", "t3": "t4"}
)

// laterRules are the rules a judgment made under ver counts for as one of earlier rules.
func laterRules(ver string) (out []string) {
	if slices.Contains(earlierRules, ver) {
		out = append(out, CurrentRules)
	}
	text, rev, _ := strings.Cut(ver, "+")
	if later, ok := countsForRevision[rev]; ok {
		out = append(out, text+"+"+later)
	}
	return out
}

// EarlierBundled says whether a version id is of an earlier version of the bundled rubric, whatever the judging
// instruction around it: a file with that id is a copy nobody edited. The text in use is none, also once a new
// TaskRevision puts its present id in earlierRules.
func EarlierBundled(ver string) bool {
	text, _, _ := strings.Cut(ver, "+")
	return !strings.HasPrefix(CurrentRules, text+"+") && slices.ContainsFunc(earlierRules, func(v string) bool { return strings.HasPrefix(v, text+"+") })
}

// Edited says whether a stored judgment was made with a rubric the user edited. A copy of an earlier bundled one is
// stored as "custom" too, since it is not the text in use.
func Edited(source, ver string) bool { return source == "custom" && !EarlierBundled(ver) }

// ByEarlierRules says whether a judgment made under ver is one of the earlier rules that count for rubricVer. The plan,
// the report and the comparison ask it; the sessions a run skips (DoneIDs) come from the same laterRules.
func ByEarlierRules(ver, rubricVer string) bool { return slices.Contains(laterRules(ver), rubricVer) }

// EarlierRules counts, among the version ids of judgments, those made with earlier rules, and names these ("v2.1"; the
// whole id where the name alone is that of the rules in use, as for a file of the user's own).
func EarlierRules(vers []string, rubricVer string) (n int, names string) {
	var ns []string
	for _, v := range vers {
		if ByEarlierRules(v, rubricVer) {
			n++
			name := RulesName(v)
			if strings.HasPrefix(rubricVer, name+"-") {
				name = v
			}
			if !slices.Contains(ns, name) {
				ns = append(ns, name)
			}
		}
	}
	slices.Sort(ns)
	return n, strings.Join(ns, ", ")
}

// RulesNote is what is said of the rules in use and those the sessions were judged with: one of the two, or nothing.
type RulesNote struct {
	Copy  string // the rubric in use is an unedited copy of this earlier bundled one ("v2.1")
	N     int    // so many sessions were judged with earlier rules; --recheck judges them with those in use, where the tool has a judge
	Names string // those earlier rules (EarlierRules)
}

// NoteOnRules decides it, for the plan and the report alike. With a copy of an earlier bundled rubric --recheck would
// judge with the earlier rules once more, so nobody is sent there: only the copy is named. Where all sessions were judged
// with earlier rules there is nothing to tell apart, unless this run adds judgments of the rules in use.
func NoteOnRules(vers []string, inUse string, adds bool) RulesNote {
	if EarlierBundled(inUse) {
		return RulesNote{Copy: RulesName(inUse)}
	}
	if n, names := EarlierRules(vers, inUse); n < len(vers) || adds {
		return RulesNote{N: n, Names: names}
	}
	return RulesNote{}
}

// MixedRules says whether the judgments were not all made with one version of the rules (CountsUnder): numbers counted
// from them belong to none.
func MixedRules(vers []string) bool {
	return len(vers) > 0 && !slices.ContainsFunc(vers, func(of string) bool {
		return !slices.ContainsFunc(vers, func(v string) bool { return !CountsUnder(v, of) })
	})
}

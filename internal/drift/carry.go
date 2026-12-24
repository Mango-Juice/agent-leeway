package drift

import (
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Judgments made before TaskRevision t3 read "no files edited" where the agent had only not used an edit tool, and
// took it as proof that the agent said it was done when it was not (R6c). Those that may rest on it are given up;
// the others made with t2 stand under t3, so an update does not make the user pay for every session again.
//
//	record judged with     may rest on it        shown in reports   done under t3
//	same rubric, t3        no matter            yes                yes
//	same rubric, t2        no                   yes                yes
//	same rubric, t2        yes                  no                 no
//	same rubric, before t2 no                   yes                no (as before)
//	same rubric, before t2 yes                  no                 no
//	another rubric         as above             as above           no (as before)
//
// "Done" is for any model of the tool, and with --recheck only for the model asked for, as for every record.

// The two revisions of the carry-over, spelled out: a later TaskRevision does not take t2 judgments over by itself.
const (
	carriedFrom = "+t2"
	carriedTo   = "+t3"
)

// CarriedVersion is the rubric version a judgment made under ver also counts for, "" when there is none.
func CarriedVersion(ver string) string {
	if base, ok := strings.CutSuffix(ver, carriedFrom); ok {
		return base + carriedTo
	}
	return ""
}

// BeforeCorrection says whether a judgment made under ver read the untrue sentence: t2, or no revision at all.
func BeforeCorrection(ver string) bool {
	return CarriedVersion(ver) != "" || !strings.Contains(ver, "+")
}

// CountsUnder says whether a judgment made under ver counts as one made under rubricVer. It does not look at what
// was judged: a judgment to be given up is left out before (Latest, DoneIDs).
func CountsUnder(ver, rubricVer string) bool {
	return ver == rubricVer || rubricVer != "" && CarriedVersion(ver) == rubricVer
}

// MisledByNoEdits says whether a judged record may rest on the untrue sentence: judged before t3, with an R6c event
// (the claim may stand in the judge's own words only) or with an event of any rule that quotes the sentence.
func MisledByNoEdits(r py.Value) bool {
	if !BeforeCorrection(r.Get("rubric_version").S) {
		return false
	}
	for _, e := range listOf(r.Get("out").Get("events")) {
		if e.Get("rule").S == "R6c" {
			return true
		}
		for _, q := range listOf(e.Get("evidence")) {
			if strings.Contains(Norm(q.Get("quote")), noEditsLegacy) {
				return true
			}
		}
	}
	return false
}

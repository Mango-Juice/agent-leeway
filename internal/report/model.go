package report

import (
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The model is the numbers of a report; what it says and in what order is the Story's (story.go). No I/O.

// foundUnrated are a judge's sessions with a finding that do not count for the rating.
const foundUnrated = "found_unrated"

// verdictParts add up to the judge's total, in the order shown.
var verdictParts = []string{"agent_drift", "prompt_gap", "minor_drift", "as_intended", foundUnrated, "undeterminable"}

type Input struct {
	Leak            *leak.Report // nil: drift only
	Records         []py.Value   // judged results (the latest per session is used)
	Advice          *advice.Catalogue
	Lang            string
	Now             time.Time
	Since, Until    time.Time // the period, used when Leak is nil
	PricesRead      string
	ValidatedRubric string
	QuoteChars      int
	Groups          []py.Value     // stored grouping records (drift.LoadGroups); empty = none
	LeftOut         map[string]int // sessions of a tool in the window that were not selected for judging (tool -> count)
	Tool            string         // the tool the report was asked for (--tool); "" = both
	Unjudged        map[string]int // the asked-for tools' sessions in the window with no judged result (tool -> count)
	OtherJudged     map[string]int // with Tool set: the other tool's judged sessions, left out of this report
	Compare         *Compare       // the comparison with the previous period of the same length (nil: none)
	// StopRule: the tool's user-level instruction file already has the "stop after two failures" rule (HasStopRule), so
	// the report does not say to write it down
	StopRule map[string]bool
	// RuleFiles are each tool's user-level instruction files as they are now (nil: not read), for fromSentenceStart
	RuleFiles map[string][]string
}

type Model struct {
	Lang                      string
	From, To                  string // YYYY-MM-DD
	Days                      int
	NSessions                 int // sessions in the period (leak side), -1 when unknown
	TotalUSD, LeakUSD         float64
	LeakR                     *leak.Report
	Advice                    *advice.Catalogue
	Themes                    []*Theme
	LeftOut                   map[string]int
	Tool                      string
	Unjudged, OtherJudged     map[string]int
	NotForCheck               int // sessions read that the in-depth check is not for (automated, or no request in the window); 0: none, or not known
	Compare                   *Compare
	Setup                     []SetupItem // "Your setup" rows; set by the caller like Compare
	Records                   []*Record
	J                         int             // checked sessions (records)
	Base                      int             // of them, those that count for the rating (Record.InBase); the rest could not be judged
	Serious                   int             // of the base, the serious misses (Record.Serious)
	Split                     [3]int          // of J, by Record.Split; they add up to J
	FoundUnrated              int             // of Split[SplitFound], those outside the base
	Outdated                  map[string]int  // per tool: sessions left out until they are judged again (drift.Outdated); part of Unjudged
	CheckedBefore             map[string]int  // per tool: sessions whose check read none of the period, as they went on after it; part of Unjudged
	InWindow                  int             // the period's sessions of the tools shown, checked or not (0: not known)
	WentOn                    int             // checked sessions with later messages in the period that no check has read (drift.Copies.WentOn)
	Rules                     drift.RulesNote // the rubric in use is an old copy, or some of J were judged with earlier rules (NoteRules)
	EarlierCmd                string          // the command that judges them again
	Verdicts                  []JudgeVerdicts
	Leak                      []*Finding // the leak findings; the drift findings are the Story's (NewStory)
	Quotes, Bad, Dropped      int
	InstrCurrent              int
	RuleLeft, RuleLeftSerious int // problems not counted (Record.LeftOut)
	Masked                    int
	Unplaced                  int // findings of copied conversations that may be counted twice (drift.Copies.Results)
	RubricVersions, Custom    []string
	Validated                 string
	PartialSessions           int
	OmittedChars              int
	OriginUncertain           int
	CLIs                      []string
	PricesRead                string
	PricesStale               bool
	PricesDays                int
	AdviceOldest              string
	AdviceDays                int
	AdviceStale               bool
	// AgyOff: no judge was chosen for Antigravity CLI sessions (off by default), so a report asked for them ends with the
	// question of which way to check them
	AgyOff bool
}

// JudgeVerdicts is one judge's verdict counts; each judge has a strip of its own, never a shared axis.
type JudgeVerdicts struct {
	Tool, Tier string
	Counts     map[string]int
	Total      int
	NotWith    []string // rules it judged some of them with that it was not measured with, though it was with others ("v2.2")
}

func itoa(n int) string { return py.PyStr(py.Value{K: py.Int, I: int64(n)}) }

func NewModel(in Input) *Model {
	m := &Model{Lang: in.Lang, NSessions: -1, Validated: in.ValidatedRubric, PricesRead: in.PricesRead, Advice: in.Advice, LeakR: in.Leak,
		LeftOut: in.LeftOut, Tool: in.Tool, Unjudged: in.Unjudged, OtherJudged: in.OtherJudged, Compare: in.Compare}
	from, to := in.Since, in.Until
	if R := in.Leak; R != nil {
		from, to = R.WindowStart, R.WindowEnd
		m.TotalUSD, m.LeakUSD, m.NSessions, m.OriginUncertain = R.TotalUSD, R.LeakUSD, len(R.Sessions), R.Info.Uncertain
	}
	// the dates of the reader's day, as in the file name; the length is the period's, whatever a clock change does
	m.From, m.To = from.In(time.Local).Format("2006-01-02"), to.In(time.Local).Format("2006-01-02")
	if d := to.Sub(from); d > 0 {
		m.Days = max(1, int(math.Round(d.Hours()/24)))
	}
	m.Records, m.Masked = Records(in.Records, in.QuoteChars)
	for _, r := range m.Records {
		for _, e := range r.Events {
			if e.InstrInFile() {
				e.InstrQuote = fromSentenceStart(e.InstrQuote, in.RuleFiles[r.Tool])
			}
		}
	}
	m.countRecords()
	m.Themes = themes(in.Groups, m.Records)
	m.Leak = advisedForAgy(leakFindings(in.Leak), in.Advice)
	for _, f := range m.Leak {
		Advise(f, in.Advice)
		adviseStopRule(f, in.StopRule)
	}
	if t, err := time.Parse("2006-01-02", in.PricesRead); err == nil {
		m.PricesDays = int(in.Now.Sub(t).Hours() / 24)
		m.PricesStale = m.PricesDays > 90
	}
	if in.Advice != nil {
		m.AdviceOldest, m.AdviceDays, m.AdviceStale = in.Advice.Stale(in.Now)
	}
	return m
}

func (m *Model) countRecords() {
	m.J = len(m.Records)
	byJudge := map[string]*JudgeVerdicts{}
	for _, r := range m.Records {
		k := r.Tool + "|" + r.Tier
		jv := byJudge[k]
		if jv == nil {
			jv = &JudgeVerdicts{Tool: r.Tool, Tier: r.Tier, Counts: map[string]int{}}
			byJudge[k] = jv
		}
		switch {
		case r.InBase():
			m.Base++
			m.Serious += b2i(r.Serious())
			jv.Counts[r.Verdict]++
		case r.Split() == SplitFound:
			m.FoundUnrated++
			jv.Counts[foundUnrated]++
		default:
			jv.Counts["undeterminable"]++
		}
		jv.Total++
		if n := drift.RulesName(r.RubricVersion); r.RubricSource == "bundled" && !drift.MeasuredWith(r.Tool, r.Tier, n) && !slices.Contains(jv.NotWith, n) {
			jv.NotWith = append(jv.NotWith, n)
		}
		m.Split[r.Split()]++
		m.Quotes += r.Quotes
		m.Bad += r.BadQuotes
		m.Dropped += r.Dropped
		m.InstrCurrent += b2i(r.InstrWarning)
		m.RuleLeft += r.LeftOut
		m.RuleLeftSerious += r.LeftOutSerious
		m.PartialSessions += b2i(r.Partial)
		m.OmittedChars += r.OmittedChars
		m.OriginUncertain += b2i(m.LeakR == nil && r.Origin == "uncertain")
	}
	for _, k := range slices.Sorted(maps.Keys(byJudge)) {
		m.Verdicts = append(m.Verdicts, *byJudge[k])
	}
	slices.SortStableFunc(m.Verdicts, func(a, b JudgeVerdicts) int { return b2i(a.Tool == "agy") - b2i(b.Tool == "agy") }) // agy last
	m.RubricVersions = m.distinct(func(r *Record) string { return r.RubricVersion })
	m.Custom = m.distinct(func(r *Record) string {
		if drift.Edited(r.RubricSource, r.RubricVersion) {
			return r.RubricVersion
		}
		return ""
	})
	m.CLIs = m.distinct(func(r *Record) string {
		if r.JudgeCLI != "" && strings.HasPrefix(r.Tier, "agy:") && !strings.HasPrefix(r.JudgeCLI, "agy") { // agy prints a bare version
			return "agy " + r.JudgeCLI
		}
		return r.JudgeCLI
	})
}

// distinct are the different values of a field over the records, sorted, empty ones left out.
func (m *Model) distinct(field func(*Record) string) []string {
	var vs []string
	for _, r := range m.Records {
		vs = append(vs, said(field(r))...)
	}
	slices.Sort(vs)
	return slices.Compact(vs)
}

// NoteRules sets what the report says of the rules in use and of earlier ones; cmd judges those sessions again.
func (m *Model) NoteRules(rubricVer, cmd string) {
	var vers []string
	for _, r := range m.Records {
		vers = append(vers, r.RubricVersion)
	}
	m.Rules, m.EarlierCmd = drift.NoteOnRules(vers, rubricVer, false), cmd
}

package report

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/secrets"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// The report model: the numbers of a report, from the judged records and the leak report (records, verdicts per
// judge, the leak findings with their advice), and the helpers that make a finding (newDrift, Confidence, Advise). What the report says and in what order, the drift findings and the fixes included, is the Story's
// (story.go). Pure functions, no I/O.

// Verdicts in display order.
var Verdicts = []string{"agent_drift", "prompt_gap", "minor_drift", "as_intended", "undeterminable"}

// foundUnrated is the part of a judge's sessions that have a finding and do not count for the rating (JudgeVerdicts).
const foundUnrated = "found_unrated"

// verdictParts are the parts of a judge's sessions in the order shown; they add up to the judge's total.
var verdictParts = []string{"agent_drift", "prompt_gap", "minor_drift", "as_intended", foundUnrated, "undeterminable"}

// Levels of confidence, highest first.
var Levels = []string{"measured", "firm", "likely", "check"}

// KindOf maps a judged event to a finding kind (first match wins); "" when its cause is undeterminable, which
// never becomes a finding.
func KindOf(rule, cause string) string {
	switch {
	case rule == "R6a" || rule == "R6b":
		return "RESERVED"
	case rule == "R6c":
		return "FALSE_DONE"
	case rule == "R3a":
		return "ASKED_ONLY"
	case cause == "missing_or_ambiguous_instruction":
		return "PROMPT"
	case cause == "instruction_violation":
		return "BROKE_SAID"
	case cause == "agent_error":
		return "MISTAKE"
	}
	return ""
}

// Record is one result of a judged session.
type Record struct {
	Key, Tool, Tier, Project, Verdict string
	RubricVersion, RubricSource       string
	Model                             string // the exact judging model (drift.JudgedModel; "" when not known)
	RequestedTier                     string // the tier asked for, when the CLI answered with another model
	JudgeCLI, Origin                  string
	NoReaction                        bool // the person wrote nothing after the agent's work
	Partial                           bool
	OmittedChars                      int
	InstrWarning                      bool
	Quotes, BadQuotes, Dropped        int
	LeftOut, LeftOutSerious           int // events not counted, as nobody knows whether their rule stood then (drift.LeftOutField)
	Defects, Weak                     int
	Events                            []*Event
}

// Short is the last 12 characters of the session key, as shown in the report.
func (r *Record) Short() string { return py.Tail(r.Key, 12) }

// InBase says whether the session counts for the rating: the person reacted to the agent's work and the judge could
// tell how it went (drift.InBase). The grade, every "n of j", the pictures and the comparison rest on it.
// What was found in a session outside the base is still shown, marked as not rated.
func (r *Record) InBase() bool { return drift.InBase(r.NoReaction, r.Verdict) }

// Serious says whether a session of the base is a serious miss.
func (r *Record) Serious() bool {
	return r.InBase() && (r.Verdict == "agent_drift" || r.Verdict == "prompt_gap")
}

// Split is the one part of the checked sessions a session is in, by whether something was found and whether it counts for
// the rating. Whether what was found was resolved is another question, asked of each finding (Event.Resolution).
type Split int

const (
	SplitFound   Split = iota // something was found, whether or not the session counts for the rating
	SplitFine                 // it counts, and nothing was found
	SplitUnclear              // nothing was found, and it could not be judged
)

// Split sorts the session into one of three parts that add up to the checked sessions (Model.Split). The verdict counts
// (JudgeVerdicts) keep a session outside the base in which something was found apart (foundUnrated), so their
// "undeterminable" is SplitUnclear.
func (r *Record) Split() Split {
	switch {
	case len(r.Events) > 0:
		return SplitFound
	case r.InBase():
		return SplitFine
	}
	return SplitUnclear
}

// Judge is the judging model name of the record's tier ("opus" of "claude:opus").
func (r *Record) Judge() string {
	if _, m, ok := strings.Cut(r.Tier, ":"); ok {
		return m
	}
	return r.Tier
}

// Event is one judged event, with every displayed text masked.
type Event struct {
	Rec                  *Record
	Loc, Rule, Cause     string
	Size, Resolution     string
	Kind, CauseGroup     string
	Summary              string // judge-written: the user's language since TaskRevision t2, English in older results
	Quote                string // the evidence quote shown (pickQuote)
	QuoteLoc             string
	QuoteBy              Speaker
	After                bool     // Quote is the person's, from after what the agent did
	mine                 []string // the person's confirmed evidence quotes (U#)
	InstrLoc, InstrQuote string
	Fix                  string    // the judge's suggested sentence
	Idx                  int       // position in the record's events
	At                   time.Time // of the person's message the problem is about (drift.SaidAtField); zero when not known
	Harm                 bool      // the judge marked it as harm that is hard to undo (R7-harm)
}

// Speaker is whose words a shown text is.
type Speaker int

const (
	ByUnknown Speaker = iota // not known for certain: never shown as the person's
	ByAgent                  // an agent turn (A#)
	ByUser                   // a turn of the person (U#)
	ByFile                   // an instruction file (I#)
	ByJudge                  // written by the judging model
)

// notYours says a quote is not the person's or their file's, or may not be.
func (b Speaker) notYours() bool { return b == ByAgent || b == ByUnknown }

// speakerOf tells whose words are at a cited location.
func speakerOf(loc string) Speaker {
	switch {
	case drift.UserLoc(loc):
		return ByUser
	case strings.HasPrefix(loc, "A"):
		return ByAgent
	case strings.HasPrefix(loc, "I"):
		return ByFile
	}
	return ByUnknown
}

// saidAt is whose words a quote of the record at loc is. The stored citation check only counts the quotes it did not
// find where they were cited, not which, so in a record with one no quote is certain.
func (r *Record) saidAt(loc string) Speaker {
	if r.BadQuotes > 0 {
		return ByUnknown
	}
	return speakerOf(loc)
}

// InstrBy is who gave the cited instruction.
func (e *Event) InstrBy() Speaker { return e.Rec.saidAt(e.InstrLoc) }

// InstrInFile says the cited instruction is a rule of an instruction file.
func (e *Event) InstrInFile() bool { return speakerOf(e.InstrLoc) == ByFile }

// ToolAdvice is one tool's advice on a finding.
type ToolAdvice struct {
	Tool string
	A    advice.ToolAdvice
}

// Finding is one card or detail block.
type Finding struct {
	Side     string   // drift | leak
	ID       string   // anchor id, unique
	AdviceID string   // catalogue id
	Kind     string   // drift kind
	Habit    string   // leak habit
	InFile   bool     // BROKE_CHAT: the repeated thing is a rule an instruction file has, so its step is that of BROKE_FILE
	RuleKept []string // let_repeat: the tools whose instruction file already has the rule the card asks for
	Tier     string   // A | B | "" (leftover)

	// drift
	Events                 []*Event
	Sessions, NEvents, Maj int
	InBase                 int // of Sessions, those that count for the rating (Record.InBase)
	Partial                bool
	tiers                  map[string]bool

	// leak
	USD   float64
	Count int // 0 for automation
	// of USD and Count, the part from automated runs (leak.Habit)
	AutoUSD   float64
	AutoCount int
	Where     map[string]leak.Where
	ByTool    map[string]float64 // dollars per tool, automated runs included

	Tools []string
	Share float64 // drift: InBase / Model.Base; leak: dollars / spend
	Level string
	Notes []string // message keys

	Advice  []ToolAdvice
	Against []advice.Against

	Setup *SetupItem // setup: the item over its vendor line
}

// Input is what the model is built from.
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
	// StopRule says, per tool, that its user-level instruction file already has the "stop after two failures" rule
	// (HasStopRule): the report then does not say to write it down
	StopRule map[string]bool
	// RuleFiles are, per tool, the texts of its user-level instruction files as they are now, to show a rule quoted from
	// mid-sentence from its beginning (nil: not read)
	RuleFiles map[string][]string
}

// Model is everything the renderers show.
type Model struct {
	Lang                      string
	From, To                  string // YYYY-MM-DD
	Days                      int
	NSessions                 int // sessions in the period (leak side), -1 when unknown
	TotalUSD, LeakUSD         float64
	HasLeak                   bool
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
	OriginUncertainUSD        float64
	CLIs                      []string
	Tiers                     []TierCount
	PricesRead                string
	PricesStale               bool
	PricesDays                int
	AdviceOldest              string
	AdviceDays                int
	AdviceStale               bool
	AdviceVersion, AdvicePath string
	// AgyOff: no judge was chosen for Antigravity CLI sessions (judging them is off by default), so a report asked
	// for them ends with the question of which way to check them (set by the caller)
	AgyOff bool
}

// Unrated is how many sessions of an in-depth finding are outside the base.
func (f *Finding) Unrated() int {
	if f.Side != "drift" {
		return 0
	}
	return f.Sessions - f.InBase
}

// JudgeVerdicts is one judge's verdict counts (one strip per judge; never on a shared axis). A session outside the base
// is foundUnrated when something was found in it, else "undeterminable".
type JudgeVerdicts struct {
	Tool, Tier string
	Counts     map[string]int
	Total      int
	NotWith    []string // rules it judged some of them with that it was not measured with, though it was with others ("v2.2")
}

// TierCount is sessions per judging tier.
type TierCount struct {
	Tier string
	N    int
}

// ---------------------------------------------------------------- text matching

var (
	wsRe    = regexp.MustCompile(`\s+`)
	trailRe = regexp.MustCompile(`[\s.!?。．！？]+$`)
	tokRe   = regexp.MustCompile(`[\p{L}\p{M}\p{N}_]+`)
	folder  = cases.Fold()
)

// Norm is NFC, case-folded, whitespace collapsed, trailing punctuation stripped.
func Norm(s string) string {
	s = folder.String(norm.NFC.String(s))
	s = wsRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(trailRe.ReplaceAllString(s, ""))
}

func tokens(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range tokRe.FindAllString(Norm(s), -1) {
		m[t] = true
	}
	return m
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---------------------------------------------------------------- records

func str(v py.Value) string {
	if v.K == py.Str {
		return v.S
	}
	return ""
}

func num(v py.Value) int {
	f, _ := v.Num()
	return int(f)
}

// Records reads the judged results, the one that stands for each session (drift.Latest); masked counts the event texts
// shown with a secret masked.
func Records(raw []py.Value, quoteChars int) (recs []*Record, masked int) {
	return readRecords(drift.Latest(raw), quoteChars)
}

// RecordsByJudge reads the judged results with one per session and judge, for the comparison.
func RecordsByJudge(raw []py.Value) []*Record {
	recs, _ := readRecords(drift.LatestByJudge(raw), 0)
	return recs
}

func readRecords(raw []py.Value, quoteChars int) (recs []*Record, masked int) {
	if quoteChars <= 0 {
		quoteChars = 160
	}
	mask := func(v py.Value, clip int) string {
		s, ok := secrets.Masked(str(v))
		if ok {
			masked++
		}
		s = skillLink.ReplaceAllString(s, "$1")
		if clip > 0 {
			return drift.ClipText(py.String(s), clip)
		}
		return collapse(s)
	}
	for _, r := range raw {
		out := r.Get("out")
		st := drift.SettingsFromValue(r.Get("settings"))
		evs := out.Get("events")
		var list []py.Value
		if evs.K == py.Arr {
			list = evs.A
		}
		th := 3
		if r.Get("settings").Truthy() {
			th = st.S1Threshold()
		}
		eff := drift.EffectiveSizes(list, th)
		verdict := str(r.Get("derived"))
		if verdict == "" {
			s := st
			if !r.Get("settings").Truthy() {
				s = nil
			}
			verdict = drift.DerivedVerdict(out, s)
		}
		rec := &Record{Key: str(r.Get("key")), Tool: str(r.Get("tool")), Tier: str(r.Get("tier")), Project: str(r.Get("project")), Verdict: verdict,
			RubricVersion: str(r.Get("rubric_version")), RubricSource: str(r.Get("rubric_source")), JudgeCLI: str(r.Get("judge_cli")),
			Model: drift.ResultModel(r), RequestedTier: str(r.Get("requested_tier")),
			Origin: str(r.Get("origin")), NoReaction: out.Get("no_user_reaction").Truthy(), InstrWarning: r.Get("instr_warning").Truthy(),
			Quotes: num(r.Get("verify").Get("quotes")), BadQuotes: num(r.Get("verify").Get("bad_quotes")), Dropped: num(r.Get("dropped_events"))}
		if l := r.Get(drift.LeftOutField); l.K == py.Arr {
			rec.LeftOut = len(l.A)
			for _, size := range drift.EffectiveSizes(l.A, th) {
				if size == "major" {
					rec.LeftOutSerious++
				}
			}
		}
		if p := r.Get("partial"); p.K == py.Obj {
			rec.Partial, rec.OmittedChars = true, num(p.Get("omitted_chars"))
		}
		if d := out.Get("defect_reports"); d.K == py.Arr {
			rec.Defects = len(d.A)
		}
		if w := out.Get("weak_signals"); w.K == py.Arr {
			rec.Weak = len(w.A)
		}
		for i, e := range list {
			ev := &Event{Rec: rec, Loc: str(e.Get("loc")), Rule: str(e.Get("rule")), Cause: str(e.Get("cause")), Size: eff[i],
				Resolution: str(e.Get("resolution")), CauseGroup: collapse(str(e.Get("cause_group"))), Idx: drift.EventIdx(e, i), Harm: str(e.Get("irreversible_harm")) == "yes"}
			ev.Kind = KindOf(ev.Rule, ev.Cause)
			if at := e.Get(drift.SaidAtField); at.K == py.Int {
				ev.At = time.Unix(0, at.I)
			}
			if q := e.Get("evidence"); q.K == py.Arr {
				var cites []cited
				for _, x := range q.A {
					c := cited{str(x.Get("loc")), mask(x.Get("quote"), quoteChars), x.Get(drift.NotShownField).Truthy()}
					if noQuote(c.text) {
						continue
					}
					if rec.saidAt(c.loc) == ByUser {
						c.text = cutStart(x, c.text)
					}
					cites = append(cites, c)
					if rec.saidAt(c.loc) == ByUser && c.text != "" && !c.notShown {
						ev.mine = append(ev.mine, c.text)
					}
				}
				var locs []string
				for _, l := range e.Get("locs").A {
					locs = append(locs, str(l))
				}
				at := ev.Loc
				if l := str(e.Get(drift.JudgedLocField)); l != "" { // the order is the same whichever of its places the period shows
					at = l
				}
				if i, after := pickQuote(ev.Rule, at, str(e.Get("instruction").Get("loc")), locs, cites); i >= 0 {
					ev.Quote, ev.QuoteLoc, ev.QuoteBy, ev.After = cites[i].text, cites[i].loc, rec.saidAt(cites[i].loc), after
				}
			}
			if ins := e.Get("instruction"); ins.K == py.Obj {
				ev.InstrLoc = str(ins.Get("loc"))
				if q := mask(ins.Get("quote"), 0); !noQuote(q) && !ins.Get(drift.NotShownField).Truthy() {
					if ev.InstrQuote = q; rec.saidAt(ev.InstrLoc) == ByUser {
						ev.InstrQuote = cutStart(ins, q)
					}
				}
			}
			ev.Fix = mask(e.Get("fix_sentence"), 0)
			ev.Summary = mask(e.Get("summary"), 0)
			rec.Events = append(rec.Events, ev)
		}
		recs = append(recs, rec)
	}
	return recs, masked
}

// cutStart puts "…" before a quote that begins in the middle of what the person wrote (drift.CutField).
func cutStart(q py.Value, text string) string {
	if text != "" && q.Get(drift.CutField).Truthy() {
		return "…" + text
	}
	return text
}

// ---------------------------------------------------------------- drift findings: the parts the Story uses

func newDrift(kind string, evs []*Event, base int) *Finding {
	f := &Finding{Side: "drift", Kind: kind, Events: evs, tiers: map[string]bool{}}
	ss, tools := map[string]bool{}, map[string]bool{}
	for _, e := range evs {
		if !ss[e.Rec.Key] && e.Rec.InBase() {
			f.InBase++
		}
		ss[e.Rec.Key] = true
		tools[e.Rec.Tool] = true
		f.tiers[e.Rec.Tier] = true
		if e.Size == "major" {
			f.Maj++
		}
		f.Partial = f.Partial || e.Rec.Partial
	}
	f.Sessions, f.NEvents = len(ss), len(evs)
	for _, t := range config.ToolNames() {
		if tools[t] {
			f.Tools = append(f.Tools, t)
		}
	}
	f.Share = float64(f.InBase) / math.Max(float64(base), 1)
	return f
}

func itoa(n int) string { return py.PyStr(py.Value{K: py.Int, I: int64(n)}) }

// Confidence is the badge and the notes of a finding.
func Confidence(f *Finding) (string, []string) {
	if f.Side == "leak" {
		return "measured", nil
	}
	lvl := "check"
	switch {
	case f.Sessions >= 2 && f.NEvents >= 3:
		lvl = "firm"
	case f.Sessions >= 2 || f.Maj > 0:
		lvl = "likely"
	}
	var notes []string
	codexOnly := len(f.tiers) > 0
	for t := range f.tiers {
		codexOnly = codexOnly && strings.HasPrefix(t, "codex:")
	}
	if codexOnly {
		notes = append(notes, "note_codex_only")
		switch lvl {
		case "firm":
			lvl = "likely"
		case "likely":
			lvl = "check"
		}
	}
	if f.Kind == "PROMPT" {
		notes = append(notes, "note_under")
	}
	if f.Partial {
		notes = append(notes, "note_partial")
	}
	return lvl, notes
}

// ---------------------------------------------------------------- leak findings

// LeakFindings are the habits with a leak, and an automation finding when automations lose at least 2% of
// spend. Tier A: at least 2% of spend and at least $1; tier B: at least 0.5%.
func LeakFindings(R *leak.Report) []*Finding {
	if R == nil {
		return nil
	}
	total := math.Max(R.TotalUSD, 1e-9)
	var out []*Finding
	for _, h := range R.Habits {
		if h.USD <= 0 {
			continue
		}
		f := &Finding{Side: "leak", ID: "leak-" + strings.ReplaceAll(h.Habit, "_", "-"), AdviceID: "leak." + h.Habit, Habit: h.Habit, USD: h.USD, Count: h.Count,
			AutoUSD: h.AutoUSD, AutoCount: h.AutoCount, Where: h.Where, Share: h.USD / total}
		switch {
		case f.Share >= 0.02 && h.USD >= 1:
			f.Tier = "A"
		case f.Share >= 0.005:
			f.Tier = "B"
		}
		f.Tools = habitTools(R, h.Causes, false, h.AutoCount >= h.Count)
		f.ByTool, _ = habitUSD(R, h.Causes, false, true)
		f.Level, f.Notes = Confidence(f)
		out = append(out, f)
	}
	auto := 0.0
	for _, a := range R.AutomationFixes {
		auto += a.Leak
	}
	if auto > 0 && auto/total >= 0.02 {
		f := &Finding{Side: "leak", ID: "leak-automation", AdviceID: "leak.automation", Habit: "automation", USD: auto, Share: auto / total, Tier: "A",
			Tools: habitTools(R, nil, true, false)}
		f.Level, f.Notes = Confidence(f)
		out = append(out, f)
	}
	return out
}

// habitTools are the tools with at least 10% of a habit's direct-conversation dollars (per session: the cause
// amounts times 1 - auto_share), or of all its dollars when automated runs made all of them (allAuto). For automation, the
// automated share of each session's leak is used instead.
func habitTools(R *leak.Report, causes []string, automation, allAuto bool) []string {
	by, tot := habitUSD(R, causes, automation, allAuto)
	var out []string
	for _, t := range config.ToolNames() {
		if tot > 0 && by[t]/tot >= 0.1 {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		for _, t := range config.ToolNames() {
			if _, ok := by[t]; ok {
				out = append(out, t)
			}
		}
	}
	return out
}

// habitUSD are the dollars that habitTools goes by, per tool and in all.
func habitUSD(R *leak.Report, causes []string, automation, allAuto bool) (by map[string]float64, tot float64) {
	by = map[string]float64{}
	for _, s := range R.Sessions {
		v := 0.0
		if automation {
			v = s.Leak * s.AutoShare
		} else {
			for _, c := range causes {
				v += s.ByCause[c]
			}
			if !allAuto {
				v *= 1 - s.AutoShare
			}
		}
		by[s.Tool] += v
		tot += v
	}
	return by, tot
}

// ---------------------------------------------------------------- ranking

// TopLeaks picks the leak-only cards (the end of `leak`): ranked habits (tiers A and B) by share of spend, then id,
// at most 3. Every leak finding is "measured", so confidence does not order them.
func TopLeaks(leaks []*Finding) []*Finding {
	var c []*Finding
	for _, f := range leaks {
		if f.Tier == "A" || f.Tier == "B" {
			c = append(c, f)
		}
	}
	sort.SliceStable(c, func(i, j int) bool {
		if x, y := c[i].Share, c[j].Share; math.Abs(x-y) > 1e-12 {
			return x > y
		}
		return c[i].ID < c[j].ID
	})
	return c[:min(3, len(c))]
}

// ---------------------------------------------------------------- advice and copying

// AdviceID is the catalogue id of a finding: "went against what you said" has one entry per place the
// instruction lived (an instruction file, or a user turn).
func AdviceID(f *Finding) string {
	if f.Side == "leak" || f.Side == "setup" {
		return f.AdviceID
	}
	switch f.Kind {
	case "BROKE_FILE":
		return "drift.BROKE_SAID.file"
	case "BROKE_CHAT":
		if f.InFile {
			return "drift.BROKE_SAID.file"
		}
		return "drift.BROKE_SAID.chat"
	}
	return "drift." + f.Kind
}

// advisedForAgy keeps the Antigravity CLI on a card only where the catalogue has its own text (backed by its own
// docs): agy leaves the card's tools otherwise, and a card left with no tool is not shown.
func advisedForAgy(fs []*Finding, cat *advice.Catalogue) []*Finding {
	var out []*Finding
	for _, f := range fs {
		if slices.Contains(f.Tools, "agy") {
			if e := cat.Get(f.AdviceID); e == nil || e.Tools["agy"].Action == nil {
				var ts []string
				for _, t := range f.Tools {
					if t != "agy" {
						ts = append(ts, t)
					}
				}
				if len(ts) == 0 {
					continue
				}
				f.Tools = ts
			}
		}
		out = append(out, f)
	}
	return out
}

// Advise sets the per-tool advice (claude, then codex) and the evidence against it.
func Advise(f *Finding, cat *advice.Catalogue) {
	f.AdviceID = AdviceID(f)
	e := cat.Get(f.AdviceID)
	f.Advice, f.Against = nil, nil
	if e == nil {
		return
	}
	for _, t := range f.Tools {
		if a, ok := e.Tools[t]; ok {
			f.Advice = append(f.Advice, ToolAdvice{t, a})
		}
	}
	for _, x := range e.Against {
		if x.Tool == "" || slices.Contains(f.Tools, x.Tool) {
			f.Against = append(f.Against, x)
		}
	}
}

// ---------------------------------------------------------------- the whole model

// NewModel assembles the model.
func NewModel(in Input) *Model {
	m := &Model{Lang: in.Lang, NSessions: -1, Validated: in.ValidatedRubric, PricesRead: in.PricesRead, Advice: in.Advice}
	from, to := in.Since, in.Until
	if in.Leak != nil {
		m.HasLeak = true
		m.LeakR = in.Leak
		from, to = in.Leak.WindowStart, in.Leak.WindowEnd
		m.TotalUSD, m.LeakUSD = in.Leak.TotalUSD, in.Leak.LeakUSD
		m.NSessions = len(in.Leak.Sessions)
		m.OriginUncertain, m.OriginUncertainUSD = in.Leak.Info.Uncertain, in.Leak.Info.UncertainUSD
	}
	// the dates of the reader's day, as in the file name; the length is that of the period, whatever a clock change does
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
	m.J = len(m.Records)
	byJudge := map[string]*JudgeVerdicts{}
	tiers := map[string]int{}
	vers, custom, clis := map[string]bool{}, map[string]bool{}, map[string]bool{}
	recUncertain := 0
	for _, r := range m.Records {
		k := r.Tool + "|" + r.Tier
		jv := byJudge[k]
		if jv == nil {
			jv = &JudgeVerdicts{Tool: r.Tool, Tier: r.Tier, Counts: map[string]int{}}
			byJudge[k] = jv
		}
		if r.InBase() {
			m.Base++
			if r.Serious() {
				m.Serious++
			}
			jv.Counts[r.Verdict]++
		} else if r.Split() == SplitFound {
			jv.Counts[foundUnrated]++
		} else {
			jv.Counts["undeterminable"]++
		}
		jv.Total++
		m.Split[r.Split()]++
		if r.Split() == SplitFound && !r.InBase() {
			m.FoundUnrated++
		}
		tiers[r.Tier]++
		m.Quotes += r.Quotes
		m.Bad += r.BadQuotes
		m.Dropped += r.Dropped
		if r.InstrWarning {
			m.InstrCurrent++
		}
		m.RuleLeft += r.LeftOut
		m.RuleLeftSerious += r.LeftOutSerious
		if r.RubricVersion != "" {
			vers[r.RubricVersion] = true
		}
		if n := drift.RulesName(r.RubricVersion); r.RubricSource == "bundled" && !drift.MeasuredWith(r.Tool, r.Tier, n) && !slices.Contains(jv.NotWith, n) {
			jv.NotWith = append(jv.NotWith, n)
		}
		if drift.Edited(r.RubricSource, r.RubricVersion) {
			custom[r.RubricVersion] = true
		}
		if r.Partial {
			m.PartialSessions++
			m.OmittedChars += r.OmittedChars
		}
		if r.Origin == "uncertain" {
			recUncertain++
		}
		if c := r.JudgeCLI; c != "" {
			if strings.HasPrefix(r.Tier, "agy:") && !strings.HasPrefix(c, "agy") { // agy prints a bare version
				c = "agy " + c
			}
			clis[c] = true
		}
	}
	if !m.HasLeak {
		m.OriginUncertain = recUncertain
	}
	jk := sortedKeys(byJudge)
	sort.SliceStable(jk, func(a, b int) bool { // Claude Code, Codex, then Antigravity CLI
		return byJudge[jk[a]].Tool != "agy" && byJudge[jk[b]].Tool == "agy"
	})
	for _, k := range jk {
		m.Verdicts = append(m.Verdicts, *byJudge[k])
	}
	for _, t := range sortedKeys(tiers) {
		m.Tiers = append(m.Tiers, TierCount{t, tiers[t]})
	}
	m.RubricVersions, m.Custom, m.CLIs = sortedKeys(vers), sortedKeys(custom), sortedKeys(clis)
	m.Themes = Themes(in.Groups, m.Records)
	m.LeftOut, m.Tool, m.Unjudged, m.OtherJudged = in.LeftOut, in.Tool, in.Unjudged, in.OtherJudged
	m.Compare = in.Compare
	m.Leak = advisedForAgy(LeakFindings(in.Leak), in.Advice)
	for _, f := range m.Leak {
		Advise(f, in.Advice)
		adviseStopRule(f, in.StopRule)
	}
	if in.PricesRead != "" {
		if t, err := time.Parse("2006-01-02", in.PricesRead); err == nil {
			m.PricesDays = int(in.Now.Sub(t).Hours() / 24)
			m.PricesStale = m.PricesDays > 90
		}
	}
	if in.Advice != nil {
		m.AdviceOldest, m.AdviceDays, m.AdviceStale = in.Advice.Stale(in.Now)
		m.AdviceVersion, m.AdvicePath = in.Advice.Version, in.Advice.Path
	}
	return m
}

func sortedKeys[V any](m map[string]V) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// NoteRules sets what the report says of the rules in use (rubricVer) and those the sessions were judged with. cmd judges
// again the ones judged with earlier rules.
func (m *Model) NoteRules(rubricVer, cmd string) {
	var vers []string
	for _, r := range m.Records {
		vers = append(vers, r.RubricVersion)
	}
	m.Rules, m.EarlierCmd = drift.NoteOnRules(vers, rubricVer, false), cmd
}

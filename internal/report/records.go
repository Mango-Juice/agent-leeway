package report

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/secrets"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// VerdictRank is a verdict's place in the rubric's order (R11), worst first; one the rubric does not have comes last.
func VerdictRank(verdict string) int {
	if i := slices.Index(drift.Verdicts, verdict); i >= 0 {
		return i
	}
	return len(drift.Verdicts)
}

// kindOf maps a judged event to a finding kind (first match wins); "" when its cause is undeterminable, which never
// becomes a finding. inFile: the instruction it went against is a rule of an instruction file.
func kindOf(rule, cause string, inFile bool) string {
	switch {
	case rule == "R6a" || rule == "R6b":
		return "RESERVED"
	case rule == "R6c":
		return "FALSE_DONE"
	case rule == "R3a":
		return "ASKED_ONLY"
	case cause == "missing_or_ambiguous_instruction":
		return "PROMPT"
	case cause == "instruction_violation" && inFile:
		return "BROKE_FILE"
	case cause == "instruction_violation":
		return "BROKE_CHAT"
	case cause == "agent_error":
		return "MISTAKE"
	}
	return ""
}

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

func (r *Record) Short() string { return py.Tail(r.Key, 12) }

// InBase says whether the session counts for the rating: the person reacted to the agent's work and the judge could tell
// how it went. What was found outside the base is still shown, marked as not rated.
func (r *Record) InBase() bool { return drift.InBase(r.NoReaction, r.Verdict) }

func (r *Record) Serious() bool {
	return r.InBase() && (r.Verdict == "agent_drift" || r.Verdict == "prompt_gap")
}

// Split is the one part of the checked sessions a session is in; the three add up to them.
type Split int

const (
	SplitFound   Split = iota // something was found, whether or not the session counts for the rating
	SplitFine                 // it counts, and nothing was found
	SplitUnclear              // nothing was found, and it could not be judged
)

func (r *Record) Split() Split {
	switch {
	case len(r.Events) > 0:
		return SplitFound
	case r.InBase():
		return SplitFine
	}
	return SplitUnclear
}

// Event is one judged event, with every displayed text masked.
type Event struct {
	Rec                  *Record
	Loc, Rule            string
	Size, Resolution     string
	Kind                 string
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

// saidAt is whose words a quote of the record at loc is. The stored citation check only counts the quotes not found where
// they were cited, not which, so in a record with one no quote is certain.
func (r *Record) saidAt(loc string) Speaker {
	if r.BadQuotes > 0 {
		return ByUnknown
	}
	return speakerOf(loc)
}

func (e *Event) InstrBy() Speaker { return e.Rec.saidAt(e.InstrLoc) }

func (e *Event) InstrInFile() bool { return speakerOf(e.InstrLoc) == ByFile }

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

// Records reads the result that stands for each session (drift.Latest); masked counts the texts with a secret masked.
func Records(raw []py.Value, quoteChars int) (recs []*Record, masked int) {
	return readRecords(drift.Latest(raw), quoteChars)
}

// RecordsByJudge has one record per session and judge, for the comparison.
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
		recs = append(recs, readRecord(r, quoteChars, mask))
	}
	return recs, masked
}

// readRecord reads one judged result; mask gives a text without secrets, cut to clip characters when clip is above 0.
func readRecord(r py.Value, quoteChars int, mask func(v py.Value, clip int) string) *Record {
	out, verify, left := r.Get("out"), r.Get("verify"), r.Get(drift.LeftOutField).A
	var st drift.Settings
	if s := r.Get("settings"); s.Truthy() {
		st = drift.SettingsFromValue(s)
	}
	rec := &Record{Key: str(r.Get("key")), Tool: str(r.Get("tool")), Tier: str(r.Get("tier")), Project: str(r.Get("project")), Verdict: str(r.Get("derived")),
		RubricVersion: str(r.Get("rubric_version")), RubricSource: str(r.Get("rubric_source")), JudgeCLI: str(r.Get("judge_cli")),
		Model: drift.ResultModel(r), RequestedTier: str(r.Get("requested_tier")),
		Origin: str(r.Get("origin")), NoReaction: out.Get("no_user_reaction").Truthy(), InstrWarning: r.Get("instr_warning").Truthy(),
		Partial: r.Get("partial").K == py.Obj, OmittedChars: num(r.Get("partial").Get("omitted_chars")),
		Quotes: num(verify.Get("quotes")), BadQuotes: num(verify.Get("bad_quotes")), Dropped: num(r.Get("dropped_events")),
		Defects: len(out.Get("defect_reports").A), Weak: len(out.Get("weak_signals").A), LeftOut: len(left)}
	if rec.Verdict == "" {
		rec.Verdict = drift.DerivedVerdict(out, st)
	}
	for _, size := range drift.EffectiveSizes(left, st.S1Threshold()) {
		rec.LeftOutSerious += b2i(size == "major")
	}
	events := out.Get("events").A
	for i, size := range drift.EffectiveSizes(events, st.S1Threshold()) {
		e := events[i]
		ins := e.Get("instruction")
		ev := &Event{Rec: rec, Loc: str(e.Get("loc")), Rule: str(e.Get("rule")), Size: size, Resolution: str(e.Get("resolution")),
			InstrLoc: str(ins.Get("loc")), Fix: mask(e.Get("fix_sentence"), 0), Summary: mask(e.Get("summary"), 0),
			Idx: drift.EventIdx(e, i), Harm: str(e.Get("irreversible_harm")) == "yes"}
		ev.Kind = kindOf(ev.Rule, str(e.Get("cause")), ev.InstrInFile())
		if at := e.Get(drift.SaidAtField); at.K == py.Int {
			ev.At = time.Unix(0, at.I)
		}
		if q := mask(ins.Get("quote"), 0); !noQuote(q) && !ins.Get(drift.NotShownField).Truthy() {
			if ev.InstrQuote = q; ev.InstrBy() == ByUser {
				ev.InstrQuote = cutStart(ins, q)
			}
		}
		ev.readQuote(e, func(q py.Value) string { return mask(q, quoteChars) })
		rec.Events = append(rec.Events, ev)
	}
	return rec
}

func (e *Event) readQuote(raw py.Value, text func(q py.Value) string) {
	var cites []cited
	for _, x := range raw.Get("evidence").A {
		c := cited{str(x.Get("loc")), text(x.Get("quote")), x.Get(drift.NotShownField).Truthy()}
		if noQuote(c.text) {
			continue
		}
		if e.Rec.saidAt(c.loc) == ByUser {
			c.text = cutStart(x, c.text)
			if c.text != "" && !c.notShown {
				e.mine = append(e.mine, c.text)
			}
		}
		cites = append(cites, c)
	}
	var locs []string
	for _, l := range raw.Get("locs").A {
		locs = append(locs, str(l))
	}
	at := cmp.Or(str(raw.Get(drift.JudgedLocField)), e.Loc) // the order is the same whichever of its places the period shows
	if i, after := pickQuote(e.Rule, at, e.InstrLoc, locs, cites); i >= 0 {
		c := cites[i]
		e.Quote, e.QuoteLoc, e.QuoteBy, e.After = c.text, c.loc, e.Rec.saidAt(c.loc), after
	}
}

// cutStart puts "…" before a quote that begins in the middle of what the person wrote (drift.CutField).
func cutStart(q py.Value, text string) string {
	if text != "" && q.Get(drift.CutField).Truthy() {
		return "…" + text
	}
	return text
}

// verdictKey is the verdict a session is listed under. One with a problem is never "could not judge".
func (r *Record) verdictKey() string {
	if r.Split() == SplitFound && r.Verdict == "undeterminable" {
		return foundUnrated
	}
	return r.Verdict
}

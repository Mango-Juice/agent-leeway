package report

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Thing is the specific thing a fix names.
type Thing struct {
	Mode   string // theme (grouped by meaning) | repeat (same words in 2+ sessions) | example
	E      *Event
	Quote  string  // theme mode: the label
	By     Speaker // whose words Quote is (example and repeat modes)
	GS, GE int     // sessions and events of the group
	Theme  *Theme
	Quotes []string // theme mode: up to 3 distinct quotes of the person that say the request (themeQuotes; may be none)
}

// disp is the words that name the thing for one event, and whose they are: the instruction (a rule or an earlier
// request), the missing line, or the quote.
func disp(f *Finding, e *Event) (string, Speaker) {
	switch Key(f) {
	case "BROKE_FILE", "BROKE_CHAT":
		return e.InstrQuote, e.InstrBy()
	case "PROMPT":
		if e.Fix != "" {
			return e.Fix, ByJudge
		}
	}
	return e.Quote, e.QuoteBy
}

// saidBy is the label over a quote from a session of tool: yours, which may say the person said it, unless it is the
// agent's, a rule of the tool's instruction file, or cannot be told.
func (s *Story) saidBy(by Speaker, tool, yours string) string {
	switch by {
	case ByFile:
		return s.T("rule_in", "file", fileOf[tool])
	case ByAgent:
		return s.T("agent_reply")
	case ByUnknown:
		return s.T("quote_unsure")
	}
	return yours
}

// egLead introduces a fix's one quote on a line of text: "For example:" or "In at least 2 sessions:", with whose it is when it
// is not the person's.
func (s *Story) egLead(f *Finding, th *Thing) string {
	lead := s.T("eg")
	if th.Mode == "repeat" {
		lead = s.T("rep_short", "gs", th.GS)
	}
	by := s.saidBy(th.By, th.E.Rec.Tool, "")
	switch {
	case th.By == ByJudge: // the judge's words for what the request left out: the label says already that it is an example
		by = s.T("th_lab.PROMPT")
		if th.Mode != "repeat" {
			return by + ":"
		}
	case th.By == ByFile && Key(f) == "BROKE_FILE": // the card is about a rule already
		by = ""
	}
	if by == "" {
		return lead
	}
	return lead + " " + by + ":"
}

// GroupKey normalises words for the deterministic grouping: NFKC, lower case, letters and digits only.
func GroupKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(norm.NFKC.String(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var linkRe = regexp.MustCompile(`https?://`)

func quotable(q string) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(q))
	return n >= 4 && n <= 220 && !linkRe.MatchString(q)
}

func thingScore(e *Event) int {
	return 2*b2i(e.Size == "major") + b2i(e.InstrQuote != "") + b2i(e.Resolution == "unresolved") + b2i(e.Fix != "") + b2i(Wordy(e.Quote))
}

// best is the example of a finding: the highest score, one that is not the person's only when nothing else can be quoted.
func best(evs []*Event, f *Finding) *Event {
	var b *Event
	var bBy Speaker
	last := func(by Speaker) bool { return by.notYours() || (by == ByFile && !quoteKinds[Key(f)]) }
	for _, e := range evs {
		q, by := disp(f, e)
		if !quotable(q) || by == ByJudge && aboutSecrets(q) {
			continue
		}
		better := b == nil || thingScore(e) > thingScore(b)
		if b != nil && last(by) != last(bBy) {
			better = last(bBy)
		}
		if better {
			b, bBy = e, by
		}
	}
	return b
}

var quoteKinds = map[string]bool{"BROKE_FILE": true, "BROKE_CHAT": true, "PROMPT": true}

// Thing names the specific thing of a drift finding. A theme from the grouping step that spans two or
// more of the finding's sessions comes first; then the same normalised words in two or more sessions; otherwise
// one example, chosen by score.
func (s *Story) Thing(f *Finding) *Thing {
	if f.Side != "drift" {
		return nil
	}
	// themes whose kept events overlap the finding's events in 2+ sessions. The fix shows the one covering the most of
	// the finding's sessions (ties: more events, then label order). GS and GE count inside the finding, rated or not.
	var ths []*Thing
	for _, th := range s.M.Themes {
		evs := filter(th.Events, func(e *Event) bool { return slices.Contains(f.Events, e) })
		n := sessionsOf(evs, anyEvent)
		if n >= 2 && (th.InFile || !aboutSecrets(th.Label+"\n"+th.DraftRule)) { // "write it down" is no advice for a secret
			ths = append(ths, &Thing{Mode: "theme", E: evs[0], Quote: th.Label, GS: n, GE: len(evs), Theme: th, Quotes: themeQuotes(th.Label, evs, 3)})
		}
	}
	if len(ths) > 0 {
		return slices.MinFunc(ths, func(a, b *Thing) int { return cmp.Or(b.GS-a.GS, b.GE-a.GE, strings.Compare(a.Quote, b.Quote)) })
	}
	groups := map[string][]*Event{}
	var order []string
	if quoteKinds[Key(f)] {
		for _, e := range f.Events {
			q, by := disp(f, e)
			g := GroupKey(q)
			if g == "" || by.notYours() || by != ByFile && aboutSecrets(q) { // "you had to say this again" is about the person's words, and is no advice for a secret
				continue
			}
			if _, ok := groups[g]; !ok {
				order = append(order, g)
			}
			groups[g] = append(groups[g], e)
		}
	}
	var rep []*Event
	rs := 1
	for _, g := range order {
		if n := sessionsOf(groups[g], anyEvent); n > rs || n > 1 && n == rs && len(groups[g]) > len(rep) {
			rep, rs = groups[g], n
		}
	}
	if rep != nil {
		e := slices.MaxFunc(rep, func(a, b *Event) int { return thingScore(a) - thingScore(b) })
		q, by := disp(f, e)
		return &Thing{Mode: "repeat", E: e, Quote: q, By: by, GS: rs, GE: len(rep)}
	}
	e := best(f.Events, f)
	if e == nil {
		return nil
	}
	q, by := disp(f, e)
	return &Thing{Mode: "example", E: e, Quote: q, By: by, GS: 1, GE: 1}
}

// ThingText is the label above the quote and the context sentence of a fix section.
func (s *Story) ThingText(f *Finding, th *Thing) (string, string) {
	k := Key(f)
	kk := k
	if !quoteKinds[k] {
		kk = "other"
	}
	fn := fileOf[th.E.Rec.Tool]
	yours := ""
	if kk != "other" {
		yours = s.T("th_lab."+kk, "file", fn)
	}
	if kk == "other" || k == "PROMPT" && th.By == ByUser { // the event's quote, not a rule or the judge's words
		yours = s.saidWhen(th.E)
	}
	lab := s.saidBy(th.By, th.E.Rec.Tool, yours)
	switch th.Mode {
	case "theme":
		return th.Theme.Label, s.SizeLine(f)
	case "repeat":
		return lab, s.SizeLine(f) + " " + s.T("th_rep."+kk, "gs", th.GS, "ge", th.GE)
	}
	return lab, s.SizeLine(f)
}

// WithinLine introduces the theme inside its finding: "The same request, in 2 sessions:".
func (s *Story) WithinLine(f *Finding, th *Thing) string {
	key, x := "th_within", ""
	if Key(f) == "BROKE_FILE" { // every session of it broke a rule
		key = "th_within_rule"
	}
	if f.InBase > 0 && th.GS > f.InBase { // more than the finding's own number, which leaves these out
		x = s.T("th_unrated")
	}
	return s.T(key, "gs", th.GS, "x", x)
}

// Draft is a ready line from the theme's rule, the judge's suggested sentence or the user's repeated words, for
// something that came up in two or more sessions. A rule that is already in an instruction file never gets one.
type Draft struct {
	Line, Label string
	Code        bool // lines of a file, shown in a fixed-width font (the rule file's top lines)
}

// Draft is the copyable line of a fix, or nil: what came up in one session only is an example, not a standing rule,
// and a line about secret files, or with a masked value in it, is never offered.
func (s *Story) Draft(f *Finding, th *Thing) *Draft {
	if th == nil {
		return nil
	}
	k := Key(f)
	var d *Draft
	switch {
	case th.Mode == "theme" && !th.Theme.InFile: // never ask to write down a rule that is already in a file
		d = &Draft{Line: th.Theme.DraftRule, Label: s.T("draft_theme", "file", fileOf[th.Theme.Tool])}
	case th.Mode == "repeat" && (k == "PROMPT" || k == "BROKE_CHAT" && th.E.Fix != "" && !aboutSecrets(th.E.Fix)):
		d = &Draft{Line: th.E.Fix, Label: s.T("draft_prompt", "file", s.Plain(f).File)}
	case th.Mode == "repeat" && k == "BROKE_CHAT":
		d = &Draft{Line: strings.TrimPrefix(th.Quote, "…"), Label: s.T("draft_chat", "file", s.Plain(f).File)}
	}
	if d == nil || d.Line == "" || aboutSecrets(d.Line) || strings.Contains(d.Line, "[masked ") {
		return nil
	}
	return d
}

var wordyBad = regexp.MustCompile(`https?://|\.(md|pdf|py|go|js|ts|json)\b|#page=`)

// Wordy says whether a quote reads as natural language: 8 to 160 characters, at least 60% letters, not a link,
// path or file name.
func Wordy(q string) bool {
	q = strings.TrimSpace(q)
	n := utf8.RuneCountInString(q)
	if n < 8 || n > 160 || wordyBad.MatchString(q) {
		return false
	}
	for _, p := range []string{"[", "/", "`", "http"} {
		if strings.HasPrefix(q, p) {
			return false
		}
	}
	letters, all := 0, 0
	for _, r := range q {
		if r == ' ' {
			continue
		}
		all++
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return all > 0 && float64(letters)/float64(all) >= 0.6
}

// PickEvents chooses up to k cases that illustrate a finding: one per session, readable quotes only, bigger misses
// and ones that quote the instruction first.
func PickEvents(f *Finding, k int) []*Event {
	score := func(e *Event) int {
		overlap, ti := 0, tokens(e.InstrQuote)
		for t := range tokens(e.Quote) {
			overlap = max(overlap, b2i(ti[t]))
		}
		known := e.Resolution == "resolved" || e.Resolution == "unresolved" || e.Resolution == "user_took_over"
		return 2*b2i(e.Size == "major") + b2i(e.InstrQuote != "") + overlap + b2i(known)
	}
	evs := slices.SortedStableFunc(slices.Values(f.Events), func(a, b *Event) int { return score(b) - score(a) })
	return onePerSession(filter(evs, func(e *Event) bool { return Wordy(e.Quote) }), k)
}

// onePerSession are the first k events of different sessions.
func onePerSession(evs []*Event, k int) []*Event {
	seen := map[string]bool{}
	out := filter(evs, func(e *Event) bool {
		old := seen[e.Rec.Key]
		seen[e.Rec.Key] = true
		return !old
	})
	return out[:min(k, len(out))]
}

var sentRe = regexp.MustCompile(`^(.+?[.!?。])(\s|$)`)

// ShortText is the agent turn: the first sentence when it is long enough, cut at a word boundary.
func ShortText(t string, n int) string {
	t = collapse(t)
	if m := sentRe.FindStringSubmatch(t); m != nil && utf8.RuneCountInString(m[1]) >= 30 {
		t = m[1]
	}
	if utf8.RuneCountInString(t) > n {
		r := []rune(t)
		t = string(r[:n])
		if i := strings.LastIndex(t, " "); i > 0 {
			t = t[:i]
		}
		t = strings.TrimRight(t, ",;:") + "…"
	}
	return t
}

// Clip shows at most n characters of a quote (openings: 44).
func Clip(t string, n int) string {
	t = collapse(t)
	r := []rune(t)
	if len(r) <= n {
		return t
	}
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// SameWords says whether two texts are the same after GroupKey.
func SameWords(a, b string) bool { return GroupKey(a) == GroupKey(b) }

// CasesFor is the evidence cases of a fix: in theme mode the theme's own events first (one per session), then the
// usual pick.
func (s *Story) CasesFor(f *Finding, th *Thing) []*Event {
	evs := PickEvents(f, 3)
	if th == nil || th.Mode != "theme" {
		return evs
	}
	// the theme's cases that quote its request first: the reader should see it said
	own := filter(th.Theme.Events, func(e *Event) bool { return slices.Contains(f.Events, e) })
	quotes := func(e *Event) int { return len(themeQuotes(th.Theme.Label, []*Event{e}, 1)) }
	slices.SortStableFunc(own, func(a, b *Event) int { return quotes(b) - quotes(a) })
	return onePerSession(append(own, evs...), 3)
}

// saidOnce says the card's own step is the only one: the tools' advice to write a request into the instruction file is
// for what is repeated, and automated runs have a step of their own.
func (s *Story) saidOnce(f *Finding, th *Thing) bool {
	return Key(f) == "BROKE_CHAT" && (th == nil || th.Mode == "example") || s.allAutomated(f)
}

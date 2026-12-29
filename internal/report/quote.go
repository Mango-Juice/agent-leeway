package report

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/secrets"
)

// Quotation marks hold only words the person wrote (or a rule of their own file), "then" stands only over a message that
// came after what the agent did, and a rule starts where its sentence starts.

// cited is one quote of a judged problem with where it is from; notShown is drift.NotShownField.
type cited struct {
	loc, text string
	notShown  bool
}

// msgNo is the number of a location: 7 for "U7" and "A7" (the answer to U7), 0 when it has none.
func msgNo(loc string) int {
	if len(loc) < 2 {
		return 0
	}
	n, err := strconv.Atoi(loc[1:])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// quoteOrder is when the person's message at q was said, seen from what the agent did in the problem.
type quoteOrder int

const (
	orderUnknown quoteOrder = iota // not told by the record: such a quote is not shown
	saidBefore
	saidAfter
)

// orderOf tells it from the places the judge named. A correction (R2a) or a pasted review (R4) is the message at loc,
// after the agent's part, unless the ignored request is also at loc (instr); every other problem is about the answer to
// loc. Of a problem that came up more than once (locs), a message is after it only when the answer right before it is
// quoted: else it may be of another time than the one described.
func orderOf(rule, loc, instr string, locs []string, cites []cited, q string) quoteOrder {
	at, n, asked := msgNo(loc), msgNo(q), 0
	if drift.UserLoc(instr) && instr != loc {
		asked = msgNo(instr)
	}
	if at == 0 || n <= max(asked, at-1) {
		return saidBefore // or nothing to hold it against: shown without "then"
	}
	did := map[int]bool{} // the answers of the agent that are quoted
	for _, c := range cites {
		if speakerOf(c.loc) == ByAgent {
			did[msgNo(c.loc)] = true
		}
	}
	again := slices.ContainsFunc(locs, func(l string) bool { return l != loc })
	corrects := drift.UserLoc(loc) && (rule == "R4" && n > 1 || rule == "R2a" && at > 1 && instr != loc)
	switch {
	case corrects && rule == "R4", !again && (n > at && asked <= at || corrects):
		return saidAfter
	case n == at && corrects: // the first of several corrections, unless only the answer to it is quoted
		if !did[at] || did[n-1] {
			return saidAfter
		}
		return orderUnknown
	case n == at:
		if rule == "R6c" && !did[at] { // the claim may be from an earlier answer
			for k := range did {
				if k < at {
					return saidAfter
				}
			}
		}
		return saidBefore
	case did[n-1], rule != "R2a" && len(did) == 0 && n-1 == at:
		return saidAfter
	case rule != "R2a" && slices.Contains(locs, q):
		return saidBefore
	}
	return orderUnknown
}

// pickQuote is the quote to show: the first of the person's from after the agent's part (what they objected to), else
// from before it, else the first of another (-1: none); after says it is of the first sort.
func pickQuote(rule, loc, instr string, locs []string, cites []cited) (i int, after bool) {
	before, other := -1, -1
	for k, c := range cites {
		switch {
		case c.text == "": // no words to show
		case !drift.UserLoc(c.loc):
			if other < 0 {
				other = k
			}
		case c.notShown:
		default:
			switch orderOf(rule, loc, instr, locs, cites, c.loc) {
			case saidAfter:
				return k, true
			case saidBefore:
				if before < 0 {
					before = k
				}
			}
		}
	}
	if before < 0 {
		before = other
	}
	return before, false
}

// saidWhen is the label over the person's quote: "What you said then" only when it is known to be after the agent's
// part, "a message you sent" for a pasted review, whose words may be another's.
func (s *Story) saidWhen(e *Event) string {
	switch {
	case e.Rule == "R4":
		return s.T("you_sent")
	case e.After:
		return s.T("you_after")
	}
	return s.T("you_said")
}

func (e *Event) earlier(loc string) bool {
	at, n := msgNo(e.Loc), msgNo(loc)
	return n > 0 && (n < at || n == at && e.Rule != "R4")
}

type line6 struct {
	by          Speaker
	label, text string
}

// talk is a case in the order it happened: what was said before, what the agent did in the judge's words (cut to n
// characters), and what followed.
func (s *Story) talk(e *Event, n int) []line6 {
	in := line6{e.InstrBy(), s.T("you_said"), e.InstrQuote}
	if e.earlier(e.InstrLoc) {
		in.label = s.T("you_before")
	}
	in.label = s.saidBy(in.by, e.Rec.Tool, in.label)
	did := line6{ByJudge, s.T("agent_did"), ShortText(e.Summary, n)}
	q := line6{e.QuoteBy, s.saidBy(e.QuoteBy, e.Rec.Tool, s.saidWhen(e)), e.Quote}
	lines := []line6{in, q, did}
	switch {
	case SameWords(e.Quote, e.InstrQuote):
		lines = []line6{in, did}
	case q.by.notYours() || e.After: // a rule of a file was there before
		lines = []line6{in, did, q}
	case in.text != "" && in.by == ByUser && q.by == ByUser && e.earlier(e.InstrLoc) && e.earlier(e.QuoteLoc): // two from before it
		lines[1].label = in.label
		if msgNo(e.QuoteLoc) < msgNo(e.InstrLoc) {
			lines = []line6{lines[1], in, did}
		}
	}
	return filter(lines, func(l line6) bool { return l.text != "" })
}

// fixedByYou needs a correction of the person (R2a).
func (e *Event) fixedByYou() bool {
	return e.Resolution == "resolved" && e.Rule == "R2a" && e.After && e.QuoteBy == ByUser
}

func (s *Story) fixedLine(e *Event) string {
	switch e.Resolution {
	case "resolved":
		if e.fixedByYou() {
			return s.T("led.resolved.you")
		}
		return s.T("led.resolved")
	case "unresolved", "user_took_over":
		return s.T("led." + e.Resolution)
	}
	return s.T("led.unknown")
}

func marked(text string, by Speaker) string {
	if by == ByUser || by == ByFile {
		return "“" + text + "”"
	}
	return text
}

// skillLink is a skill the person picked in Codex, which the log keeps as a link to its file; they saw "$name".
var skillLink = regexp.MustCompile(`\[(\$[\w:.-]+)\]\([^()\n]*\)`)

// onlyCall is a message that only starts a skill or a command ("$name", "/name"): it asks for nothing that can be
// quoted as an instruction. linkPiece is the rest of a link whose beginning was cut off ("README.md) and [the page]").
var (
	onlyCall  = regexp.MustCompile(`^\s*(?:[$/][\w:.-]+\s*)+$`)
	linkPiece = regexp.MustCompile(`^[^\s()\[\]]+\.\w{1,5}(?:#[^\s()]*)?\)|^[^\[\]\n]*\]\(`)
)

// noQuote says a cited text says nothing to a reader on its own, so another quote of the problem is shown, or none.
func noQuote(q string) bool { return onlyCall.MatchString(q) || linkPiece.MatchString(q) }

var ruleSentenceEnd = regexp.MustCompile(`[.!?。！？]\s+`)

// cutMin is how long a cut quote must be to be looked up (characters): a short one can be part of another rule, which
// may say the opposite.
const cutMin = 20

// fromSentenceStart gives a rule quoted from the middle of a sentence its beginning, from the user-level instruction
// files as they are now. The rule may be from another file, so only a long quote is looked up and only a single place
// counts; otherwise a quote that plainly starts in mid-sentence gets "…".
func fromSentenceStart(quote string, files []string) string {
	first, _ := utf8.DecodeRuneInString(quote)
	if quote == "" || unicode.IsUpper(first) {
		return quote
	}
	head := map[string]bool{}
	if flat := collapse(quote); utf8.RuneCountInString(flat) >= cutMin {
		for _, f := range files {
			for _, p := range rawParagraphs(f) {
				for at := 0; ; {
					i := strings.Index(p[at:], flat)
					if i < 0 {
						break
					}
					i += at
					head[p[sentenceStart(p, i):i]] = true
					at = i + len(flat)
				}
			}
		}
	}
	if len(head) == 1 { // more than one: which place was quoted is not known
		for h := range head {
			h, _ = secrets.Masked(h)
			return h + quote
		}
	}
	if unicode.IsLower(first) {
		return "…" + quote
	}
	return quote
}

// sentenceStart is where the sentence that holds p[i:] starts; a stop before a lower-case letter ("e.g. a") ends none.
func sentenceStart(p string, i int) int {
	start := 0
	for _, m := range ruleSentenceEnd.FindAllStringIndex(p[:i], -1) {
		if r, _ := utf8.DecodeRuneInString(p[m[1]:]); !unicode.IsLower(r) {
			start = m[1]
		}
	}
	return start
}

// themeQuotes are up to n of the person's quotes that say the theme's request, one per event. Which words made the
// grouping step keep an event is not stored (drift.StatedIn), so its only quote counts, or of several the one that
// shares the most words with the label; two words when the event also cites a rule of a file, as that may be what was
// meant. A pasted review (R4) may be another's words and is never used.
func themeQuotes(label string, evs []*Event, n int) []string {
	want := themeWords(label)
	enough := min(2, len(want))
	seen := map[string]bool{}
	var sure, rest []string
	for _, e := range evs {
		if e.Rule == "R4" {
			continue
		}
		qs := e.said()
		best, hits := "", 0
		for _, q := range qs {
			if k := sharedWords(want, themeWords(q)); k > hits {
				best, hits = q, k
			}
		}
		mineOnly := e.InstrQuote == "" || e.InstrBy() == ByUser
		if hits == 0 && mineOnly && len(qs) == 1 {
			best = qs[0]
		}
		g := GroupKey(best)
		if best == "" || seen[g] || hits < enough && !mineOnly {
			continue
		}
		seen[g] = true
		if hits >= enough {
			sure = append(sure, best)
		} else {
			rest = append(rest, best)
		}
	}
	out := append(sure, rest...)
	return out[:min(n, len(out))]
}

// said are the person's confirmed quotes of the event: the earlier request that was ignored, then the evidence.
func (e *Event) said() []string {
	var out []string
	if e.InstrBy() == ByUser && e.InstrQuote != "" {
		out = append(out, e.InstrQuote)
	}
	for _, q := range e.mine {
		if !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	return out
}

// themeWords are the different words of 2 or more characters, 4 or more in Latin script (so not "the" or "for").
func themeWords(s string) []string {
	var out []string
	for _, w := range tokRe.FindAllString(Norm(s), -1) {
		if n := utf8.RuneCountInString(w); (n >= 4 || n >= 2 && !isLatin(w)) && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func isLatin(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.Is(unicode.Latin, r) || unicode.IsDigit(r)
}

// sharedWords counts the wanted words that have holds, by their beginning: endings differ between a label and a
// sentence ("수정", "수정하고").
func sharedWords(want, have []string) int {
	same := func(a, b string) bool {
		k := 2
		if isLatin(a) {
			k = 4
		}
		x, y := []rune(a), []rune(b)
		return len(x) >= k && len(y) >= k && string(x[:k]) == string(y[:k])
	}
	hit := 0
	for _, w := range want {
		if slices.ContainsFunc(have, func(h string) bool { return same(w, h) }) {
			hit++
		}
	}
	return hit
}

// secretFile matches a line about files or values that hold secrets. It is never offered as a standing rule: an
// instruction to copy or print one would leak it again in every session. A harmless line only loses its draft.
var secretFile = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`(?:^|\W)\.(?:env|npmrc|netrc|pypirc)\b`, `\benv (?:file|파일)`, `\.(?:pem|p12)\b`, `\bid_(?:rsa|ed25519)`, `\bauth\.json`,
	`credential`, `\bsecrets?\b`, `passw(?:or)?d`, `passphrase`, `\bjwt\b`, `\bkeychain\b`,
	`(?:api|access|secret|private|signing|encryption|ssh|auth)[ _-]?key`, `(?-i:[A-Z]_(?:KEY|TOKEN|SECRET|PASS)S?\b)`,
	`(?:auth|access|refresh|api|bearer|bot|login|_)[ _-]?tokens?\b`, `\b(?:the|your|my|our|any|every)(?: \w+)? tokens?\b`, `\btokens? (?:file|value)`,
	`service.?account`, `connection.?string`, `서비스 ?계정`, `연결 ?문자열`, `(?-i:\bPATs?\b)`, `계정 ?정보`, `비밀 ?(?:번호|값|키|파일|정보)`, `비번`, `패스워드`, `암호(?:[를은는가 ]|$)`, `시크릿`, `토큰 ?(?:[을를은이]|값|파일|키)`,
	`(?:인증|개인|API|액세스|환경 ?변수) ?(?:정보|파일|키|토큰)`, `키 ?파일`, `자격 ?증명`}, "|"))

func aboutSecrets(s string) bool { return secretFile.MatchString(s) }

// tempFolder matches the names of folders made for one task or chat: nothing the reader would know again. A word after
// "temp" makes it a project's name ("temp-converter").
var tempFolder = regexp.MustCompile(`(?i)^(?:chat-|[a-z]+-)?(?:scratch|tmp|temp|new[- ]chat|untitled)(?:[-_. ]?[0-9a-f]*[0-9][0-9a-f]*)?$|^[0-9a-f]{12,}$|^[0-9a-f]{8}-[0-9a-f]{4}-|^tmp\.`)

// mktempEnd is the random end of a folder made by mktemp ("work.aB3x"): two capitals after its first letter, or a
// capital and a digit with a letter behind it, so that "Shop.Tests", "site.v123" and "my.App2" stay names.
var mktempEnd = regexp.MustCompile(`\.(?:[A-Za-z0-9]{4}|[A-Za-z0-9]{6}|[A-Za-z0-9]{8}|[A-Za-z0-9]{10})$`)

func isTempFolder(name string) bool {
	if tempFolder.MatchString(name) {
		return true
	}
	end := strings.TrimPrefix(mktempEnd.FindString(name), ".")
	return end != "" && (twoCapitals.MatchString(end[1:]) || digitInside.MatchString(end) && strings.ToLower(end) != end)
}

var (
	twoCapitals = regexp.MustCompile(`[A-Z].*[A-Z]`)
	digitInside = regexp.MustCompile(`[0-9][A-Za-z]`)
)

package report

import (
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

// The advice on repeated failures asks for one standing rule ("stop after two failures in a row"). When the
// instruction file already has it, asking to paste it again is useless: the card then says so and how to enforce it.

// A sentence is the rule only when all of it, from its first word to its last, fits one of the shapes below: who
// fails, two failures, stopping, and at most reporting the cause. What may follow is a closed list, so a sentence that
// goes on, takes it back or has an exception never fits.
const (
	enWho   = `(?:(?:the |a |an |any |one |your )?(?:same )?(?:shell )?(?:commands?|steps?|(?:tool )?calls?|attempts?|approach|tests?|builds?|fix|tasks?|actions?|operations?|edits?|scripts?)|something|anything) `
	enTwice = `(?:(?:(?:you hit|you have|there are) )?(?:two|2) (?:consecutive |successive |straight )?(?:failures|failed (?:attempts|tries|runs))|` + enWho + `(?:fails|fail|failed|has failed) (?:twice|(?:two|2) times))(?: in a row)?(?: (?:of|on|with) the same (?:command|step|call|tool|test|build|task|action|approach|error))?`
	enTell  = ` and (?:report|explain|ask|tell)(?: (?:me|the|user|its|it|why|what|cause|reason|error|problem|failure|failed|happened|went|wrong|back|first|to|for|help|before|a|third|unchanged|attempt|trying|again)){0,10}`
	enDo    = `(?:always |please )?(?:stop|halt)(?: immediately| right away| at once)?`

	koWho    = `(?:(?:(?:같은|동일한) )?(?:명령|명령어|단계|작업|시도|테스트|빌드|방법|도구 호출)(?:이|가) )?`
	koTwice  = `(?:(?:연속(?:으로|해서)? ?)?(?:두|2) ?(?:번|회)(?: ?연속(?:으로|해서)?)?|연속(?:으로|해서)?) ?실패`
	koWhen   = `(?:하면|했으면|할 경우|하는 경우|한 (?:뒤|후)(?:에는|에)?),? `
	koEnd    = `(?:한다|하라|하세요|하십시오|합니다|하기|할 것|해|해라)?`
	koStop   = `(?:멈춘다|멈춰|멈춰라|멈추세요|멈추십시오|멈춥니다|멈추기|멈출 것|(?:중단|중지)` + koEnd + `)`
	koAnd    = `(?:멈추고|멈춘 (?:뒤|후)|(?:중단|중지)(?:하고|한 (?:뒤|후))),? `
	koReport = `(?:(?:먼저|바로|즉시|나에게|내게|사용자에게) )*(?:(?:실패 )?(?:원인|이유|상황)(?:을|를) )?(?:(?:먼저|바로|즉시|나에게|내게|사용자에게) )*(?:보고` + koEnd + `|설명` + koEnd + `|알린다|알려라|알리세요|묻는다|물어본다|물어보세요)`
	koNow    = `(?:(?:즉시|바로|곧바로|반드시|작업을|실행을|시도를|(?:다시|더) 시도하지 말고) )*`
)

var stopRules = []*regexp.Regexp{
	// "After two failures of the same command, stop and report the cause"
	regexp.MustCompile(`(?i)^(?:after|if|when|once) ` + enTwice + `, (?:then )?` + enDo + `(?:` + enTell + `|,? (?:and )?(?:do not|don['’]t|never) (?:retry|try again|keep trying))?$`),
	// "Stop and report the cause after two failures in a row"
	regexp.MustCompile(`(?i)^` + enDo + `(?:` + enTell + `)? (?:after|if|when|once) ` + enTwice + `$`),
	// "같은 명령이 두 번 연속 실패하면 멈추고 원인을 보고한다"
	regexp.MustCompile(`^` + koWho + koTwice + koWhen + koNow + `(?:` + koStop + `|` + koAnd + koReport + `)$`),
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
	fence       = regexp.MustCompile("^(`{3,}|~{3,})([^`]*)$")
	listMark    = regexp.MustCompile(`^(?:[-+*]|#+|[0-9]+[.)])\s+`)
	marks       = strings.NewReplacer("*", "", "`", "", "e.g.", "eg", "i.e.", "ie", "vs.", "vs")
	sentenceEnd = regexp.MustCompile(`[.!。](?:\s+|$)`) // not "?": a question is not a rule
)

// HasStopRule says whether an instruction file's text has the rule for certain: one sentence that is the line Leeway
// offers, or that says to stop after two failures or failures in a row, in English or Korean. It must open its
// paragraph or list item: after "Run make deploy." it may be about that step only. Any other wording counts as not
// there, and the line to paste is offered as before. What stands around the sentence is not understood: a heading or a
// later sentence that takes it back, or a list in which it is a step after another.
func HasStopRule(text string) bool {
	offered := map[string]bool{}
	for _, a := range builtinStopAdvice() {
		for _, l := range a.Instruction {
			offered[strings.TrimSuffix(l, ".")] = true
		}
	}
	return slices.ContainsFunc(paragraphs(text), func(p string) bool {
		x := sentenceEnd.Split(p, 2)[0]
		return offered[x] || slices.ContainsFunc(stopRules, func(re *regexp.Regexp) bool { return re.MatchString(x) })
	})
}

// paragraphs are rawParagraphs without the marks for bold and code.
func paragraphs(text string) []string {
	out := rawParagraphs(text)
	for i, p := range out {
		out[i] = collapse(marks.Replace(p))
	}
	return out
}

// rawParagraphs are the text's paragraphs, list items and headings, each on one line and without its list mark: a
// sentence may be wrapped over lines. Fenced and indented code blocks and comments are left out.
func rawParagraphs(text string) []string {
	var out []string
	open, code := false, "" // the last paragraph may go on; the fence of the code block we are in
	for _, raw := range strings.Split(htmlComment.ReplaceAllString(text, ""), "\n") {
		l := strings.TrimSpace(raw)
		mark := listMark.FindString(l)
		body := l[len(mark):]
		if m := fence.FindStringSubmatch(body); m != nil && (code == "" || strings.HasPrefix(m[1], code) && m[2] == "") {
			if open = false; code == "" {
				code = m[1]
			} else {
				code = ""
			}
			continue
		}
		indented := strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t")
		if l == "" || code != "" || indented && !open {
			open = false
			continue
		}
		body = collapse(body)
		if open && mark == "" {
			out[len(out)-1] += " " + body
		} else {
			out = append(out, body)
		}
		open = !strings.HasPrefix(mark, "#")
	}
	return out
}

// builtinStopAdvice is Leeway's own advice on repeated failures, per tool.
func builtinStopAdvice() map[string]advice.ToolAdvice {
	return advice.Builtin().Get("leak.let_repeat").Tools
}

// adviseStopRule replaces the advice of the repeated-failure habit for each tool whose file has the rule: enforce
// it, with no line to paste. Only Leeway's own advice is replaced: what the user wrote in advice.json stays.
func adviseStopRule(f *Finding, has map[string]bool) {
	if f.Habit != "let_repeat" {
		return
	}
	own := builtinStopAdvice()
	for i := range f.Advice {
		a := &f.Advice[i]
		if !has[a.Tool] || !reflect.DeepEqual(a.A, own[a.Tool]) {
			continue
		}
		f.RuleKept = append(f.RuleKept, a.Tool)
		a.A.Instruction, a.A.How = nil, nil // How is the file to paste it in
		a.A.Action = map[string]string{}
		for lang, t := range messages.Story {
			a.A.Action[lang] = t["rule_kept"]
		}
	}
}

// ruleMostlyKept says the tools whose file has the rule already (RuleKept) make at least half of the card's cost, or are
// all the tools on the card: ByTool also has the automated runs, of a tool the card may not name.
func (f *Finding) ruleMostlyKept() bool {
	kept, all := 0.0, 0.0
	for t, usd := range f.ByTool {
		all += usd
		if slices.Contains(f.RuleKept, t) {
			kept += usd
		}
	}
	return len(f.RuleKept) > 0 && (len(f.RuleKept) == len(f.Tools) || kept >= all/2)
}

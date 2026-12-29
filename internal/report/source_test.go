package report

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A report of one tool alone names no other tool in a source label, a link or a why line, on the findings and in the HTML,
// Markdown and terminal text (the detail panels list each tool's sources in full and are not checked).
func TestSourceLabelFollowsTool(t *testing.T) {
	t.Parallel()
	other := map[string]*regexp.Regexp{"codex": regexp.MustCompile(`Claude|code\.claude\.com|CLAUDE\.md`), "claude": regexp.MustCompile(`Codex|OpenAI|openai\.com|AGENTS\.md`), "agy": otherTools}
	reserved := ev{Loc: "U2", Rule: "R6a", Cause: "instruction_violation", Size: "major", Quote: "you pushed it"}
	for tool, bad := range other {
		var recs []py.Value
		for i, e := range []ev{reserved, falseDone("it was not done"), askedOnly("I only asked"), minor(leftOut("not what I meant", "")), brokeChat("keep the table", "again the table"), brokeFile("never use tabs", "tabs again"), minor(mistake("that is wrong"))} {
			recs = append(recs, recOf("a"+itoa(i), tool, "p", e), recOf("b"+itoa(i), tool, "p", e))
		}
		for _, lang := range []string{"en", "ko"} {
			s := newStory(Input{Records: recs, Lang: lang})
			lines := []string{s.Terminal("")}
			for _, f := range slices.Concat(s.Findings, s.Leftovers) {
				p := s.Plain(f)
				lines = append(lines, p.SrcName, p.SrcURL, p.Why)
			}
			shown := regexp.MustCompile(`>(?:Source|출처): ([^<]*)<|<p class="why">([^<]*)`).FindAllString(s.HTML(), -1)
			if len(shown) < 6 {
				t.Fatalf("%s %s: %d labels and why lines in the HTML", tool, lang, len(shown))
			}
			lines = append(lines, shown...)
			lines = append(lines, regexp.MustCompile(`\[([^\]]*)\]\((https?://[^)]*(?:docs|trychroma)[^)]*)\)`).FindAllString(s.Markdown(), -1)...)
			for _, l := range lines {
				if i := bad.FindStringIndex(l); i != nil {
					t.Errorf("%s-only report (%s): %q", tool, lang, l[max(0, i[0]-80):min(len(l), i[1]+60)])
				}
			}
		}
	}
	// habits: one tool gets that tool's source; several the neutral label, unless only one of them has a source of its own
	s := newStory(Input{})
	for _, h := range []string{"long_break", "mid_switch", "let_repeat", "no_map", "big_output", "automation", "screenshots"} {
		for _, tools := range [][]string{{"codex"}, {"claude"}, {"agy"}, {"claude", "codex"}, {"claude", "agy"}, {"codex", "agy"}, {"claude", "codex", "agy"}} {
			f := &Finding{Side: "leak", Habit: h, Tools: tools}
			Advise(f, advice.Builtin())
			p := s.Plain(f)
			if len(tools) == 1 {
				if m := other[tools[0]].FindString(p.SrcName + p.SrcURL + p.Why); m != "" {
					t.Errorf("%s, %s only: %q in %q / %q / %q", h, tools[0], m, p.SrcName, p.SrcURL, p.Why)
				}
			} else if !slices.Contains([]string{s.T("src_both"), s.T("src_mixed"), s.T("src_ours")}, p.SrcName) && !(len(p.Both) == 1 && p.SrcName == p.Both[0][0]) {
				t.Errorf("%s, %v: label %q", h, tools, p.SrcName)
			}
		}
	}
}

// An Antigravity CLI cost card is shown only where the catalogue has agy text (backed by its own docs): agy leaves a
// card's tools otherwise, and a card left with no tool is dropped. mid_switch is the one without agy text.
func TestAdvisedForAgy(t *testing.T) {
	t.Parallel()
	cat := advice.Builtin()
	fs := []*Finding{
		{AdviceID: "leak.let_repeat", Tools: []string{"agy"}},
		{AdviceID: "leak.automation", Tools: []string{"agy"}},
		{AdviceID: "leak.long_break", Tools: []string{"claude", "agy"}},
		{AdviceID: "leak.mid_switch", Tools: []string{"agy"}},
		{AdviceID: "leak.mid_switch", Tools: []string{"codex", "agy"}},
	}
	out := advisedForAgy(fs, cat)
	var got []string
	for _, f := range out {
		got = append(got, f.AdviceID+"="+strings.Join(f.Tools, "+"))
	}
	if strings.Join(got, ",") != "leak.let_repeat=agy,leak.automation=agy,leak.long_break=claude+agy,leak.mid_switch=codex" {
		t.Errorf("got %v", got)
	}
}

// agyCards are every card an Antigravity CLI finding can get, by plain key: drift kinds (a bare BROKE_CHAT has no
// repeated thing, so it is BROKE_CHAT_EX) and cost habits. ours marks the two whose why line is our own rule.
var agyCards = []struct {
	key  string
	f    Finding
	ours bool
}{
	{"RESERVED", Finding{Side: "drift", Kind: "RESERVED"}, false},
	{"FALSE_DONE", Finding{Side: "drift", Kind: "FALSE_DONE"}, false},
	{"ASKED_ONLY", Finding{Side: "drift", Kind: "ASKED_ONLY"}, false},
	{"BROKE_FILE", Finding{Side: "drift", Kind: "BROKE_FILE"}, false},
	{"BROKE_CHAT_EX", Finding{Side: "drift", Kind: "BROKE_CHAT"}, true},
	{"MISTAKE", Finding{Side: "drift", Kind: "MISTAKE"}, false},
	{"PROMPT", Finding{Side: "drift", Kind: "PROMPT"}, false},
	{"long_break", Finding{Side: "leak", Habit: "long_break", AdviceID: "leak.long_break"}, false},
	{"let_repeat", Finding{Side: "leak", Habit: "let_repeat", AdviceID: "leak.let_repeat"}, true},
	{"no_map", Finding{Side: "leak", Habit: "no_map", AdviceID: "leak.no_map"}, false},
	{"big_output", Finding{Side: "leak", Habit: "big_output", AdviceID: "leak.big_output"}, false},
	{"automation", Finding{Side: "leak", Habit: "automation", AdviceID: "leak.automation"}, false},
	{"screenshots", Finding{Side: "leak", Habit: "screenshots", AdviceID: "leak.screenshots"}, false},
}

// otherTools are names only Claude Code or Codex have: none may appear in an agy card's copy or source.
var otherTools = regexp.MustCompile(`Claude|CLAUDE\.md|code\.claude\.com|Codex|OpenAI|openai\.com|chatgpt\.com|trychroma|Chroma|/skill-doctor|/new\b`)

// Every card of an Antigravity CLI finding gets its why line from the Antigravity docs ("The Antigravity docs say
// ...", or our rule where the card says so), its source from the agy text in the catalogue, and never a Claude Code
// or Codex name, in English and Korean, on the card and on the detail panel's own advice line.
func TestAgyCardsUseAgyText(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		s := newStory(Input{Lang: lang})
		for _, c := range agyCards {
			f := c.f
			f.Tools = []string{"agy"}
			Advise(&f, s.M.Advice)
			if len(f.Advice) != 1 || f.Advice[0].Tool != "agy" {
				t.Fatalf("%s: no agy advice for %s", c.key, f.AdviceID)
			}
			p := s.Plain(&f)
			if Key(&f) != c.key && !(c.key == "BROKE_CHAT_EX" && Key(&f) == "BROKE_CHAT") {
				t.Fatalf("%s: key %s", c.key, Key(&f))
			}
			switch {
			case c.key == "let_repeat":
				if p.SrcName != s.T("src_ours") || p.Why != s.T("pl.let_repeat.why") {
					t.Errorf("%s %s: %q %q", lang, c.key, p.SrcName, p.Why)
				}
			case c.ours:
				if p.SrcName != s.T("src_ours") || p.Why != s.T("pl."+c.key+".why.agy") || !strings.Contains(p.Why, "Antigravity") {
					t.Errorf("%s %s: %q %q", lang, c.key, p.SrcName, p.Why)
				}
			default:
				lead := map[string]string{"en": "The Antigravity docs say ", "ko": "Antigravity 문서는 "}[lang]
				if _, ok := s.S["pl."+c.key+".why.agy"]; !ok || !strings.HasPrefix(p.Why, lead) {
					t.Errorf("%s %s: why %q", lang, c.key, p.Why)
				}
				if p.SrcName != map[string]string{"en": "Antigravity docs", "ko": "Antigravity 문서"}[lang] || !strings.HasPrefix(p.SrcURL, "https://antigravity.google/docs/") {
					t.Errorf("%s %s: source %q %q", lang, c.key, p.SrcName, p.SrcURL)
				}
				in := false // the linked page is one of the agy text's own sources
				for _, x := range f.Advice[0].A.Sources {
					in = in || x.URL == p.SrcURL
				}
				if !in {
					t.Errorf("%s %s: %s is not among the agy sources", lang, c.key, p.SrcURL)
				}
			}
			a := f.Advice[0]
			// the report's words: GEMINI.md is the "instruction file" (a "rule file" is one under .agents/rules/), and
			// agy starts a new "conversation"
			if lang == "ko" {
				for _, l := range []string{p.Action, p.Why, s.X.Action(a)} {
					if strings.Contains(l, "규칙 파일") || strings.Contains(l, "새 세션") {
						t.Errorf("ko %s: %q", c.key, l)
					}
				}
			}
			for _, l := range []string{p.Action, p.Why, p.SrcName, p.SrcURL, p.Hook, s.X.Action(a), s.X.How(a, plain)} {
				if m := otherTools.FindString(l); m != "" {
					t.Errorf("%s %s: %q in %q", lang, c.key, m, l)
				}
			}
		}
		// the shared lines that name a step agy does not have are replaced: "after two failed fixes", "compact";
		// and so are the titles that would say something other than the agy reason under them
		for _, k := range []string{"MISTAKE", "screenshots", "big_output", "FALSE_DONE"} {
			f := &Finding{Side: "drift", Kind: k, Tools: []string{"agy"}}
			if k == "screenshots" || k == "big_output" {
				f = &Finding{Side: "leak", Habit: k, AdviceID: "leak." + k, Tools: []string{"agy"}}
			}
			Advise(f, s.M.Advice)
			p := s.Plain(f)
			if p.Action == s.T("pl."+k+".action") {
				t.Errorf("%s %s: the shared action %q is kept for agy", lang, k, p.Action)
			}
		}
	}
}

// A card of two or three tools with agy: a neutral label, one source per tool that has one of its own, with agy's own page, and the HTML's one
// link is the first tool's page (never Claude Code's when Claude Code is not on the card).
func TestAgyMixedCards(t *testing.T) {
	t.Parallel()
	s := newStory(Input{})
	for _, c := range agyCards {
		for _, tools := range [][]string{{"claude", "agy"}, {"codex", "agy"}, {"claude", "codex", "agy"}} {
			f := c.f
			f.Tools = tools
			Advise(&f, s.M.Advice)
			p := s.Plain(&f)
			name := strings.Join(tools, "+")
			if c.key == "let_repeat" { // our measurement for every tool
				if p.SrcName != s.T("src_ours") {
					t.Errorf("%s %s: %q", c.key, name, p.SrcName)
				}
				continue
			}
			own := 0 // the tools with a source other than our own measurement
			for _, t := range tools {
				if t == "claude" || toolSrcs[t][c.key] != "ours" {
					own++
				}
			}
			if own > 1 && p.SrcName != s.T("src_both") && p.SrcName != s.T("src_mixed") || own == 1 && (len(p.Both) != 1 || p.SrcName != p.Both[0][0]) {
				t.Errorf("%s %s: label %q", c.key, name, p.SrcName)
			}
			if len(p.Both) != own {
				t.Fatalf("%s %s: sources %v", c.key, name, p.Both)
			}
			if own == 0 {
				continue
			}
			last := p.Both[len(p.Both)-1]
			if c.ours {
				if strings.Contains(last[1], "antigravity.google") {
					t.Errorf("%s %s: agy source %v", c.key, name, last)
				}
			} else if last[0] != "Antigravity docs" || !strings.HasPrefix(last[1], "https://antigravity.google/docs/") {
				t.Errorf("%s %s: agy source %v", c.key, name, last)
			}
			if tools[0] != "claude" && strings.Contains(p.SrcURL, "code.claude.com") {
				t.Errorf("%s %s: link %s", c.key, name, p.SrcURL)
			}
			for _, b := range p.Both[:len(p.Both)-1] {
				if strings.Contains(b[1], "antigravity.google") {
					t.Errorf("%s %s: agy page for another tool %v", c.key, name, b)
				}
			}
		}
	}
}

// Without agy text in the catalogue (a user's own advice.json, or mid_switch), an agy card names no source and gives
// no reason taken from another tool's docs: not "Leeway measurement", not the Claude Code docs. The cost card is not
// shown at all (TestAdvisedForAgy); a drift card keeps its action and hook. The HTML, Markdown and terminal show
// no empty "Source:" for it.
func TestAgyCardWithoutAgyText(t *testing.T) {
	t.Parallel()
	cat := advice.Builtin()
	for i := range cat.Entries {
		delete(cat.Entries[i].Tools, "agy")
	}
	s := newStory(Input{Advice: cat})
	for _, c := range agyCards {
		f := c.f
		f.Tools = []string{"agy"}
		Advise(&f, cat)
		p := s.Plain(&f)
		if p.SrcName != "" || p.SrcURL != "" || p.Why != "" || !p.NoSrc() || p.SrcMD("x") != "" || p.SrcText() != "" || s.srcA(p) != "" {
			t.Errorf("%s: %q %q %q", c.key, p.SrcName, p.SrcURL, p.Why)
		}
		if p.Action == "" {
			t.Errorf("%s: no action", c.key)
		}
		// with Claude Code on the card too, only Claude Code's source is listed
		f = c.f
		f.Tools = []string{"claude", "agy"}
		Advise(&f, cat)
		p = s.Plain(&f)
		if c.key != "let_repeat" && (len(p.Both) != 1 || strings.Contains(p.Both[0][1], "antigravity")) {
			t.Errorf("%s, claude+agy: %v", c.key, p.Both)
		}
	}
	// mid_switch in the built-in catalogue: no agy text
	f := &Finding{Side: "leak", Habit: "mid_switch", AdviceID: "leak.mid_switch", Tools: []string{"agy"}}
	Advise(f, advice.Builtin())
	if p := newStory(Input{}).Plain(f); !p.NoSrc() || p.Why != "" {
		t.Errorf("mid_switch: %q %q", p.SrcName, p.Why)
	}
	// rendered: an agy drift card without agy text, as the top fix
	var recs []py.Value
	for i := range 6 {
		recs = append(recs, recOf("a"+itoa(i), "agy", "p", falseDone("it was not done")))
	}
	st := newStory(Input{Records: recs, Advice: cat})
	if len(st.Top) == 0 || !st.Plain(st.Top[0]).NoSrc() {
		t.Fatalf("no agy top fix without a source: %v", sides(st.Top))
	}
	empty := regexp.MustCompile(`(?:Source|Sources)(?::\s*)?(?:</|\n|$)|Leeway measurement|code\.claude\.com|Claude Code docs`)
	shown := surfaces(st)
	shown["terminal"] = st.Terminal("") // with its line ends, where an empty label would stand
	for name, out := range shown {
		if i := empty.FindStringIndex(out); i != nil {
			t.Errorf("%s: %q", name, out[max(0, i[0]-120):min(len(out), i[1]+40)])
		}
	}
}

// The judge line names the model; for Antigravity CLI sessions it adds a note only for a judge not validated on
// them (agy with Gemini 4 Neon Medium and checked Claude Opus are; Codex models are not).
func TestAgyJudgeNote(t *testing.T) {
	t.Parallel()
	x := NewText("en")
	for tier, note := range map[string]bool{"agy:gemini-4-neon-medium": false, "claude:opus": false, "agy:gemini-4-neon-high": true, "codex:gpt-6.2-astra": true} {
		got := x.JudgedBy([]JudgeVerdicts{{Tool: "agy", Tier: tier}})
		if strings.Contains(got, "not validated") != note || !strings.HasPrefix(got, "Antigravity CLI · judged by ") {
			t.Errorf("%s: %q", tier, got)
		}
	}
}

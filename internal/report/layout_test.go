package report

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// A Korean word stays on the line of the sign before it, in the page's text only: not in a tag, a command or a text to
// copy.
func TestParticlesStayWithTheirSign(t *testing.T) {
	t.Parallel()
	has(t, "css", pageCSS, "no-break{white-space:nowrap}")
	for in, want := range map[string]string{
		`<p title="81%입니다">81%입니다 (검사)은</p>`:       `<p title="81%입니다">81<no-break>%입</no-break>니다 (검사<no-break>)은</no-break></p>`,
		`<pre class="qpre">(검사)은</pre>(검사)은`:       `<pre class="qpre">(검사)은</pre>(검사<no-break>)은</no-break>`,
		`<code><span>50%만</span></code> 50%만`:      `<code><span>50%만</span></code> 50<no-break>%만</no-break>`,
		`81% 입니다, 81</b>입니다, (a)b, 5%, style="5%"`: `81% 입니다, 81</b>입니다, (a)b, 5%, style="5%"`,
	} {
		if got := keepParticles(in); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}

// What someone wrote is in the report letter for letter, so that a copied quote or folder is found in the logs: no
// form of the report has a hidden character.
func TestNoHiddenCharacters(t *testing.T) {
	t.Parallel()
	const quote, instr, folder, file = "왜 50%만 (검사)은 100%입니다", "100%로 (모두)를 해 줘", "프로젝트(가)나", "규칙(가)나.md"
	for _, lang := range []string{"en", "ko"} {
		recs := append(judged(10, 0), recOf("a", "claude", folder, brokeChat(instr, quote)))
		s := setupStory(lang, leakReport(100, habit("long_break", 8, 1)), recs,
			SetupItem{Tool: "agy", Kind: "rulesize", N: 31000, Limit: 24000, Over: true, Project: folder, File: file, SeenAt: seen, Share: 0.29})
		h := s.HTML()
		for name, out := range map[string]string{"html": h, "md": s.Markdown(), "terminal": s.Terminal("")} {
			lacks(t, lang+" "+name, out, "\u2060", "\u200b", "\ufeff", "\u00ad", "\u00a0", "&nbsp;")
		}
		has(t, lang, h, "50<no-break>%만</no-break>") // the quote is kept together, too
		has(t, lang, html.UnescapeString(tagRe.ReplaceAllString(h, "")), quote, instr, folder, file)
	}
}

// A command breaks between its words: each is a piece of its own, and its text is the command.
func TestCommandsBreakAtSpaces(t *testing.T) {
	t.Parallel()
	const cmd = "agent-leeway drift --tool agy --since 30d"
	want := "<code><span>agent-leeway</span> <span>drift</span> <span>--tool</span> <span>agy</span> <span>--since</span> <span>30d</span></code>"
	for _, got := range []string{codeHTML(cmd), strings.TrimPrefix(CmdHTML("Run: "+cmd), "Run: ")} {
		if got != want || tagRe.ReplaceAllString(got, "") != cmd {
			t.Errorf("%q", got)
		}
	}
	if got := codeHTML("a<b"); got != "<code>a&lt;b</code>" {
		t.Errorf("one word: %q", got)
	}
}

// The name of a position dot is only seen on hover or focus: it lies over the page and must not be part of the link,
// which would then cover the buttons under it.
func TestPositionDotsCoverNothing(t *testing.T) {
	t.Parallel()
	has(t, "css", pageCSS, ".dots6 a span{position:absolute;")
	if !regexp.MustCompile(`\.dots6 a\{[^}]*;width:24px;`).MatchString(pageCSS) {
		t.Error("the link is not as wide as the dot")
	}
}

// Every fold that opens for printing (data-fold) has the arrow that says so.
func TestFoldsHaveAnArrow(t *testing.T) {
	t.Parallel()
	s := phoneStory("en", true)
	n := 0
	for _, m := range regexp.MustCompile(`(?s)<details data-fold[^>]*><summary>(.*?)</summary>`).FindAllStringSubmatch(s.HTML(), -1) {
		n++
		has(t, "a fold", m[1], `class="chev"`)
	}
	if n < len(sessionsWorstFirst(s.M)) || n == 0 {
		t.Errorf("%d folds", n)
	}
}

// "How sessions were checked" and "Privacy" say what was done for this report, in each state of the in-depth check.
func TestMethodSaysWhatWasDone(t *testing.T) {
	t.Parallel()
	agy := withVerdict(recOf("g", "agy", "p"), "as_intended")
	const none, own, chosen = "비용만 확인했습니다. 이 리포트에는 정밀 점검 결과가 아직 없습니다.", "각 도구의 모델이 정해진 기준에 따라", "Antigravity CLI 세션은 그 세션에 고른 판정 모델"
	const stayed, toOwn, toJudges = "이 페이지는 이 컴퓨터에서 만들었고", "각 도구의 모델로 보냈습니다", "판정 모델로 보냈습니다"
	for name, c := range map[string]struct {
		tool          string
		recs          []py.Value
		how, sentence string
	}{
		"not checked":            {"", nil, none, stayed},
		"not checked, agy only":  {"agy", nil, none, stayed},
		"checked, all or a part": {"", judged(12, 1), own, toOwn},
		"checked, some of agy":   {"", append(judged(12, 1), agy), chosen, toJudges},
		"checked, agy only":      {"agy", []py.Value{agy}, chosen, toJudges},
	} {
		rows := newStory(Input{Leak: leakReport(100, habit("long_break", 8, 1)), Records: c.recs, Tool: c.tool, Lang: "ko"}).MethodRows()
		has(t, name, rows[1][1], c.how)
		has(t, name, rows[3][1], c.sentence)
		if c.recs != nil { // true of a check of a part of the sessions, too
			has(t, name, rows[1][1], "점검한 세션은 ", "하나씩 읽었습니다.")
		}
	}
}

// A report without an in-depth check names the setup only when it shows some of it.
func TestMethodNamesWhatWasChecked(t *testing.T) {
	t.Parallel()
	skills := ccSkills(72, 22)
	for _, c := range []struct {
		tool, lang string
		items      []SetupItem
		want       string
	}{
		{"", "en", []SetupItem{skills}, "Only costs and settings were checked. This"},
		{"", "ko", []SetupItem{skills}, "비용과 설정만 확인했습니다. 이"},
		{"", "en", nil, "Only costs were checked. This"},
		{"codex", "ko", []SetupItem{skills}, "비용만 확인했습니다. 이"}, // the list is another tool's
	} {
		m := newModel(Input{Leak: leakReport(100, habit("long_break", 8, 1)), Tool: c.tool, Lang: c.lang})
		m.Setup = c.items
		s := NewStory(m)
		if got := s.MethodRows()[1][1]; !strings.HasPrefix(got, c.want) || strings.Contains(s.HTML(), `id="setup"`) != strings.Contains(got, map[string]string{"en": "settings", "ko": "설정"}[c.lang]) {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// The amounts by gap are left out of the page and the Markdown when no Antigravity CLI response was re-processed.
func TestNoEmptyGapRows(t *testing.T) {
	t.Parallel()
	for count, shown := range map[int]bool{0: false, 2: true} {
		R := leakReport(100, habit("long_break", 8, 1))
		R.Agy, R.AgyGaps = true, []leak.AgyGap{{Gap: "short", Count: count}, {Gap: "mid"}, {Gap: "long"}}
		s := storyOf(R, nil)
		for name, out := range files(s) {
			if strings.Contains(out, s.T("agy_gap.h")) != shown {
				t.Errorf("%s, %d responses: shown %v", name, count, !shown)
			}
		}
	}
}

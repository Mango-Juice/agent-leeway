package report

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/agysetup"
)

// The agy rows: per kind the candidate furthest over among the projects and the personal files, the other projects
// over the line in OverIn (your personal files as ~/.gemini); a kind nothing was read for has no row.
func TestBuildAgySetup(t *testing.T) {
	t.Parallel()
	home := filepath.Join("H", "me")
	a, b := filepath.Join("W", "a"), filepath.Join("W", "b")
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	scopes := []agysetup.Scope{
		{Project: "a", Root: a, Files: []agysetup.File{{Path: filepath.Join(a, "GEMINI.md"), Bytes: 24003}, {Path: filepath.Join(a, "AGENTS.md"), Bytes: 100}},
			Rules: []agysetup.Rule{{Path: filepath.Join(a, ".agents", "rules", "x.md"), Dropped: true}, {Path: filepath.Join(a, ".agents", "rules", "y.md")}}},
		{Project: "b", Root: b, Files: []agysetup.File{{Path: filepath.Join(b, "sub", "GEMINI.md"), Bytes: 30000}}},
		{Files: []agysetup.File{{Path: filepath.Join(home, ".gemini", "GEMINI.md"), Bytes: 26000}}},
	}
	got := BuildAgySetup(scopes, home, now)
	if len(got) != 2 {
		t.Fatalf("rows: %+v", got)
	}
	sz, fm := got[0], got[1]
	if sz.Kind != "rulesize" || sz.Project != "b" || sz.File != "sub/GEMINI.md" || !sz.Over || strings.Join(sz.OverIn, ",") != "~/.gemini,a" {
		t.Errorf("size: %+v", sz)
	}
	if fm.Kind != "rulefmt" || fm.N != 2 || fm.K != 1 || !fm.Over || fm.File != ".agents/rules/" || strings.Join(fm.Names, ",") != ".agents/rules/x.md" {
		t.Errorf("format: %+v", fm)
	}
	if g := BuildAgySetup(scopes[2:], home, now); len(g) != 1 || g[0].File != "~/.gemini/GEMINI.md" || g[0].Project != "" {
		t.Errorf("personal: %+v", g)
	}
	if BuildAgySetup(nil, home, now) != nil {
		t.Error("rows from nothing")
	}
}

// The files in rules/ not judged are said, from the same scope as the row's other counts; when no file was judged
// anywhere, the row says only those, summed over every scope. The counts name what they count (checked files).
func TestAgyRowsSayNotJudged(t *testing.T) {
	t.Parallel()
	home := filepath.Join("H", "me")
	a := filepath.Join("W", "a")
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	row := func(lang string, scopes []agysetup.Scope) setupRow {
		t.Helper()
		s := NewStory(setupModel(t, lang, nil, nil, BuildAgySetup(scopes, home, now)...))
		for _, r := range s.setupRows() {
			if strings.HasSuffix(r.Name, s.T("su.agy.rulefmt.name")) {
				return r
			}
		}
		t.Fatalf("%s: no format row", lang)
		return setupRow{}
	}
	both := []agysetup.Scope{
		{Project: "a", Root: a, Rules: []agysetup.Rule{{Path: filepath.Join(a, ".agents", "rules", "x.md"), Dropped: true}, {Path: filepath.Join(a, ".agents", "rules", "y.md")}}, Skipped: 2},
		{Skipped: 1},
	}
	if r := row("en", both); r.Value != "1 of 2 checked not read; 2 not checked" {
		t.Errorf("en: %q", r.Value)
	}
	if r := row("ko", both); r.Value != "확인한 2개 중 1개가 읽히지 않음, 2개는 확인 못 함" {
		t.Errorf("ko: %q", r.Value)
	}
	none := []agysetup.Scope{{Project: "a", Root: a, Skipped: 1}, {Skipped: 1}}
	if r := row("en", none); r.Value != "2 rule files, not checked" || r.State != "Not checked" || r.Over || r.Line != "" || r.stateLine(r.State) != "Not checked" {
		t.Errorf("en none: %+v", r)
	}
	if r := row("ko", none); r.Value != "규칙 파일 2개, 확인 못 함" || r.State != "확인 못 함" || r.Line != "" { // no line for files not checked
		t.Errorf("ko none: %+v", r)
	}
}

// A personal file over the line: its fix names the personal rules folder, and its details no project.
func TestAgyPersonalFix(t *testing.T) {
	t.Parallel()
	home := filepath.Join("H", "me")
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) // noon: the same date in any time zone
	items := BuildAgySetup([]agysetup.Scope{{Files: []agysetup.File{{Path: filepath.Join(home, ".gemini", "GEMINI.md"), Bytes: 30000}}}}, home, now)
	s := NewStory(setupModel(t, "en", nil, nil, items...))
	f := &Finding{Kind: "SETUP_RULESIZE", Setup: &items[0]}
	if do := s.T(s.setupKey(f, "do")); !strings.Contains(do, "`~/.gemini/config/rules/`") || strings.Contains(do, "`.agents/rules/`") {
		t.Errorf("do: %q", do)
	}
	if c := s.setupCount(f); c != "~/.gemini/GEMINI.md: 30,000+ bytes, read 2026-11-30" {
		t.Errorf("count: %q", c)
	}
}

// The bytes agy does not read: the count past 24,000, a lower bound like the count.
func TestOverBy(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]int{27017: 3017, 24001: 1, 24000: 0, 9000: 0} {
		x := SetupItem{Kind: "rulesize", N: n, Limit: 24000, Over: agysetup.File{Bytes: n}.Over()}
		if got := x.OverBy(); got != want {
			t.Errorf("%d: %d, want %d", n, got, want)
		}
	}
	if x := (SetupItem{Kind: "rulefmt", N: 30000, Limit: 24000, Over: true}); x.OverBy() != 0 {
		t.Error("format row over by bytes")
	}
	if x := (SetupItem{Kind: "rulesize", N: 30000, Limit: 24000}); x.OverBy() != 0 { // over is agysetup's to say
		t.Error("over by bytes on a row not over")
	}
}

// The cards read problem, reason, way: the size card names the bytes not read; the format card counts the files not
// read in its title (one file its own sentence) and shows the three lines to put in, in HTML and Markdown.
func TestAgyCards(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	a := filepath.Join("W", "a")
	size := SetupItem{Tool: "agy", Kind: "rulesize", N: 27017, Limit: 24000, Over: true, Project: "a", File: "GEMINI.md", SeenAt: now}
	one := SetupItem{Tool: "agy", Kind: "rulefmt", N: 3, K: 1, Over: true, Project: "a", File: ".agents/rules/", SeenAt: now, Names: []string{filepath.Join(a, "x.md")}}
	two := one
	two.K = 2
	for _, c := range []struct {
		lang string
		x    SetupItem
		kind string
		want []string
	}{
		{"ko", size, "SETUP_RULESIZE", []string{"GEMINI.md를 24,000바이트 아래로 줄이세요", "GEMINI.md의 끝부분 3,017바이트 이상이 읽히지 않고 있습니다."}},
		{"en", size, "SETUP_RULESIZE", []string{"Bring GEMINI.md under 24,000 bytes", "The last 3,017+ bytes of GEMINI.md are not being read."}},
		{"ko", two, "SETUP_RULEFMT", []string{"규칙 파일 2개 맨 위에 trigger를 적으세요", "a의 규칙 파일 2개가 읽히지 않고 있습니다."}},
		{"ko", one, "SETUP_RULEFMT", []string{"규칙 파일 맨 위에 trigger를 적으세요", "a의 규칙 파일 1개가 읽히지 않고 있습니다."}},
		{"en", two, "SETUP_RULEFMT", []string{"Put a trigger at the top of 2 rule files", "2 rule files in a are not being read."}},
		{"en", one, "SETUP_RULEFMT", []string{"Put a trigger at the top of the rule file", "1 rule file in a is not being read."}},
	} {
		x := c.x
		s := NewStory(setupModel(t, c.lang, nil, nil, x))
		f := &Finding{Kind: c.kind, Side: "setup", Setup: &x}
		p := s.setupPlain(f)
		if p.Action != c.want[0] || p.Hook != c.want[1] {
			t.Errorf("%s %s k=%d: %q / %q", c.lang, c.kind, x.K, p.Action, p.Hook)
		}
		ev, md := s.setupEvidence(f), strings.Join(s.setupFixMD(f), "\n")
		if strings.Contains(ev+md, "frontmatter") || strings.Contains(ev+md, "판정") {
			t.Errorf("%s %s: old words", c.lang, c.kind)
		}
		if !strings.Contains(ev, "<code>trigger: glob</code>") || !strings.Contains(md, "**"+s.T("more")+":**") {
			t.Errorf("%s %s: no glob how-to under Details", c.lang, c.kind)
		}
		if lines := "---\ntrigger: always_on\n---"; c.kind == "SETUP_RULEFMT" && (!strings.Contains(ev, `<pre style="font-family:var(--mono)">`+lines+"</pre>") || !strings.Contains(md, "```\n"+lines+"\n```")) {
			t.Errorf("%s: the three lines are not shown as lines:\n%s\n%s", c.lang, ev, md)
		}
	}
}

// A file name with Markdown's signs, control characters or a direction mark: the Markdown report escapes the signs
// in headings and paragraphs, its table cells once (as before), and every output shows each run of control or
// direction characters as one U+FFFD, so the name cannot read as another file's.
func TestAgyNamesEscaped(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	name := "big|<s>`q`*_~[x]&lt;\u202e\x07d\ne.md"
	items := []SetupItem{
		{Tool: "agy", Kind: "rulesize", N: 30000, Limit: 24000, Over: true, Project: "p", File: name, SeenAt: now, Share: 0.25},
		{Tool: "agy", Kind: "rulefmt", N: 1, K: 1, Over: true, Project: "p", File: ".agents/rules/", Names: []string{".agents/rules/" + name}, SeenAt: now, Share: 1},
	}
	s := NewStory(setupModel(t, "en", nil, nil, items...))
	md, h := s.Markdown(), s.HTML()
	term := s.setupFact(&Finding{Kind: "SETUP_RULESIZE", Setup: &items[0]})
	want := "big\\|&lt;s&gt;\\`q\\`\\*\\_\\~\\[x\\]&amp;lt;\uFFFDd\uFFFDe.md"
	if !strings.Contains(md, "#### Bring "+want+" under 24,000 bytes") {
		t.Errorf("heading not escaped:\n%s", md)
	}
	if !strings.Contains(md, ".agents/rules/"+want) {
		t.Errorf("names not escaped:\n%s", md)
	}
	// the table cell: escaped once by mq, not again ("\\|" would end the cell)
	if cell := "big\\|&lt;s&gt;'q'*_~[x]&lt;\uFFFDd\uFFFDe.md"; !strings.Contains(md, cell) || strings.Contains(md, "\\\\|") {
		t.Errorf("table cell:\n%s", md)
	}
	for out, txt := range map[string]string{"md": md, "html": h, "term": term} {
		if strings.ContainsAny(txt, "\u202e\x07") || !strings.Contains(txt, "\uFFFDd\uFFFDe.md") {
			t.Errorf("%s keeps a control or direction character, or drops its place:\n%s", out, txt)
		}
	}
	if strings.Contains(md, "<s>") || !strings.Contains(h, "big|&lt;s&gt;") {
		t.Error("a tag sign in the Markdown, or the HTML name changed")
	}
	if got := mdName(plainName("GEMINI.md")); got != "GEMINI.md" {
		t.Errorf("a plain name changed: %q", got)
	}
	// the format reason marks rules/ and trigger: as code in the HTML too
	if !strings.Contains(h, "A file in <code>rules/</code> is read only with a <code>trigger:</code> line") {
		t.Error("the format reason's code marks are missing in the HTML")
	}
}

package report

import (
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

var seen = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func ccSkills(n, k int) SetupItem {
	it := SetupItem{Tool: "claude", Kind: "skills", N: n, K: k, Over: k > 0, Project: "trail-planner", SeenAt: seen, Share: float64(k) / float64(n)}
	for i := 0; i < k; i++ {
		it.Names = append(it.Names, "skill-"+itoa(i))
	}
	return it
}

func ccInstr(lines int) SetupItem {
	return SetupItem{Tool: "claude", Kind: "instr", N: lines, Limit: 200, Over: lines > 200, Project: "trail-planner", File: "CLAUDE.md", SeenAt: seen,
		Share: float64(lines-200) / 200}
}

func cxAgents(bytes, limit int) SetupItem {
	return SetupItem{Tool: "codex", Kind: "instr", N: bytes, Limit: limit, Over: bytes >= limit, Project: "invoice-sync", SeenAt: seen}
}

// threeFixes give a firm in-depth finding, a measured habit and a likely finding, in this order.
func threeFixes() (*leak.Report, []py.Value) {
	recs := append(judged(10, 1), rec("a", falseDone("it was not done"), falseDone("still not done")), rec("b", falseDone("not done again")),
		withVerdict(rec("c", minor(askedOnly("I only asked"))), "minor_drift"), withVerdict(rec("d", minor(askedOnly("just answer"))), "minor_drift"))
	return leakReport(100, habit("long_break", 9, 3)), recs
}

// The setup rank: a setup fix comes after every firm or measured fix and before every likely or check one; at most one is
// in the top three; it is never Fix 1 while a behaviour fix exists; the fixes it displaces lead Other things worth fixing,
// which keeps its order otherwise. The first screen stays the same.
func TestSetupRanking(t *testing.T) {
	t.Parallel()
	R, recs := threeFixes()
	likely := []py.Value{recs[len(recs)-2], recs[len(recs)-1]}
	const firm, measured, asked = "drift:FALSE_DONE:firm", "leak:long_break:measured", "drift:ASKED_ONLY:likely"
	const skills, instr = "setup:SETUP_SKILLS:measured", "setup:SETUP_INSTR:measured"
	for name, c := range map[string]struct {
		R           *leak.Report
		recs        []py.Value
		items       []SetupItem
		top, others string
	}{
		"no setup fix":               {R, recs, nil, firm + "," + measured + "," + asked, ""},
		"within the line":            {R, recs, []SetupItem{ccSkills(41, 0), ccInstr(97), cxAgents(12000, AgentsMDDefault)}, firm + "," + measured + "," + asked, ""},
		"two setup fixes":            {R, recs, []SetupItem{ccSkills(72, 22), cxAgents(32772, AgentsMDDefault)}, firm + "," + measured + "," + skills, instr + "," + asked},
		"next to a likely fix":       {nil, append(judged(10, 0), likely...), []SetupItem{ccSkills(72, 22)}, asked + "," + skills, ""},
		"alone":                      {nil, judged(10, 0), []SetupItem{ccInstr(236)}, instr, ""},
		"a skill list before a file": {nil, judged(10, 0), []SetupItem{ccInstr(900), ccSkills(20, 1)}, skills, instr},
	} {
		s := setupStory("en", c.R, c.recs, c.items...)
		if top, others := strings.Join(sides(s.Top), ","), strings.Join(sides(s.Others()), ","); top != c.top || others != c.others {
			t.Errorf("%s:\n got %s | %s\nwant %s | %s", name, top, others, c.top, c.others)
		}
	}
	measured1, likely1, measured2, su := &Finding{Side: "leak", Level: "measured"}, &Finding{Side: "drift", Level: "likely"}, &Finding{Side: "leak", Level: "measured"}, &Finding{Side: "setup"}
	if top := withSetup([]*Finding{measured1, likely1, measured2}, []*Finding{su}); len(top) != 3 || top[2] != measured2 { // the axes alternate, so a likely fix can come first
		t.Errorf("a measured fix is pushed out: %v", sides(top))
	}
	for _, lang := range []string{"en", "ko"} {
		base, over := setupStory(lang, R, recs), setupStory(lang, R, recs, ccSkills(72, 22), ccInstr(260), cxAgents(32772, AgentsMDDefault))
		if firstScreen(over) != firstScreen(base) || strings.Count(over.HTML(), `<li class="over">`) != 3 {
			t.Errorf("%s: the first screen changed, or not three rows over", lang)
		}
	}
}

// A report of one tool alone never shows another tool's terms or sources (setup block, fixes, Markdown, terminal). Its
// setup fix names that tool's docs.
func TestSetupPerTool(t *testing.T) {
	t.Parallel()
	claude := []string{"Claude Code", "CLAUDE.md", "code.claude.com", "disable-model-invocation", "skill-doctor", "skillListingBudgetFraction", ".claude/"}
	codex := []string{"Codex", "AGENTS.md", "learn.chatgpt.com", "config.toml", "project_doc_max_bytes", "skills.config"}
	for _, lang := range []string{"en", "ko"} {
		for _, c := range []struct {
			items     []SetupItem
			has, lack []string
		}{
			{[]SetupItem{cxAgents(32772, AgentsMDDefault)}, []string{"Codex docs: Custom instructions with AGENTS.md", "Keep it small."}, claude},
			{[]SetupItem{ccSkills(72, 22), ccInstr(236)}, []string{"Claude Code docs: Extend Claude with skills", "skillListingBudgetFraction", "don't reduce its context cost"}, codex},
		} {
			s := setupStory(lang, &leak.Report{TotalUSD: 50, WindowStart: windowStart, WindowEnd: windowEnd}, nil, c.items...)
			out := surfaces(s)
			for form, end := range map[string]string{"html": `<div><h3>` + s.T("look_method"), "md": "### " + s.T("look_method"), "terminal": "\x00"} { // the method names every tool
				text, _, _ := strings.Cut(out[form], end)
				lacks(t, lang+" "+form, text, c.lack...)
			}
			has(t, lang, out["html"], c.has...)
			has(t, lang, out["md"], c.items[0].File)
		}
	}
}

// Within every line: the block shows quiet rows and no fix, the first screen and the terminal are as without it, and the
// Markdown table comes before the sessions.
func TestSetupWithinState(t *testing.T) {
	t.Parallel()
	R, recs := threeFixes()
	base, s := setupStory("en", R, recs), setupStory("en", R, recs, ccSkills(41, 0), ccInstr(97), cxAgents(12000, AgentsMDDefault))
	h := s.HTML()
	if strings.Count(h, `<li class="ok"><span class="ci" role="img" aria-label="Within">✓</span>`) != 3 {
		t.Error("within rows")
	}
	lacks(t, "html", h, `class="over"`, "f-setup-")
	if firstScreen(s) != firstScreen(base) || s.Terminal("") != base.Terminal("") {
		t.Error("the first screen or the terminal changed")
	}
	before, _, _ := strings.Cut(s.Markdown(), "### "+s.T("look_sess"))
	has(t, "md", before, "### Your setup")
}

// A report on one tool (--tool) shows the setup of that tool only.
func TestSetupOfTheToolAskedFor(t *testing.T) {
	t.Parallel()
	s := setupStory("en", nil, nil, ccSkills(41, 0), cxAgents(12000, AgentsMDDefault))
	for tool, want := range map[string]int{"": 2, "claude": 1, "codex": 1} {
		s.M.Tool = tool
		shown := s.setupShown()
		if len(shown) != want || tool != "" && shown[0].Tool != tool {
			t.Errorf("--tool %q: %d rows", tool, len(shown))
		}
	}
}

func obsAt(tool, project, cwd string, at time.Time, s logs.Setup) SetupObs {
	for _, p := range []*int64{&s.SkillsAt, &s.InstrAt, &s.AgentsAt} {
		if *p == 0 {
			*p = logs.NaT
		}
	}
	if s.Skills > 0 {
		s.SkillsAt = at.UnixNano()
	}
	if len(s.Instr) > 0 {
		s.InstrAt = at.UnixNano()
	}
	if s.AgentsBytes > 0 {
		s.AgentsAt = at.UnixNano()
	}
	return SetupObs{Tool: tool, Project: project, Cwd: cwd, S: s}
}

// Rows: the newest session per project, the worst project shown; "name-only" skills are not counted; the AGENTS.md
// line is the configured limit; Codex "at the limit" means the logged text reached it.
func TestBuildSetup(t *testing.T) {
	t.Parallel()
	d1, d2 := seen.AddDate(0, 0, -3), seen
	obs := []SetupObs{
		obsAt("claude", "a", "/w/a", d1, logs.Setup{Skills: 70, Bare: []string{"x", "y", "z"}}),                                                                 // privacy-ok: made-up path
		obsAt("claude", "a", "/w/a", d2, logs.Setup{Skills: 70, Bare: []string{"x", "y"}}),                                                                      // privacy-ok: made-up path
		obsAt("claude", "b", "/w/b", d1, logs.Setup{Skills: 40}),                                                                                                // privacy-ok: made-up path
		obsAt("claude", "b", "/w/b", d1, logs.Setup{Instr: []logs.InstrFile{{Path: "/w/b/CLAUDE.md", Lines: 120}, {Path: "/h/.claude/CLAUDE.md", Lines: 260}}}), // privacy-ok: made-up path
		obsAt("codex", "c", "/w/c", d2, logs.Setup{AgentsBytes: 20002, AgentsEndsNL: true}),                                                                     // privacy-ok: made-up path
	}
	got := BuildSetup(obs, SetupOpts{NameOnly: func(cwd string) map[string]bool { return map[string]bool{"y": cwd == "/w/a"} }, Home: "/h", // privacy-ok: made-up path
		Uses: claudeUses(map[string]int{"x": 5})})
	by := map[string]SetupItem{}
	for _, x := range got {
		by[x.Tool+"/"+x.Kind] = x
	}
	if x := by["claude/skills"]; x.Project != "a" || x.K != 1 || x.N != 70 || !x.Over || strings.Join(x.Names, ",") != "x" {
		t.Errorf("skills (newest per project, name-only left out): %+v", x)
	}
	if x := by["claude/instr"]; x.N != 260 || x.File != "~/.claude/CLAUDE.md" || !x.Over {
		t.Errorf("CLAUDE.md: %+v", x)
	}
	if x := by["codex/instr"]; x.Over || x.Limit != AgentsMDDefault {
		t.Errorf("AGENTS.md under the default: %+v", x)
	}
	got = BuildSetup(obs, SetupOpts{AgentsLimit: 20000})
	for _, x := range got {
		if x.Tool == "codex" && x.Kind == "instr" && (!x.Over || x.Limit != 20000) {
			t.Errorf("configured limit: %+v", x)
		}
	}
	if _, ok := by["codex/skills"]; ok {
		t.Error("the Codex skill list is not checked (a skill turned off looks the same as one left out)")
	}
	if len(BuildSetup(nil, SetupOpts{})) != 0 {
		t.Error("nothing read: no rows")
	}
}

// AGENTS.md at the limit only when the text reached it (cut mid-line, or separators past it); far past the
// limit means another limit was in force: no row.
func TestAgentsLimitRules(t *testing.T) {
	t.Parallel()
	row := func(bytes int, endsNL bool, limit int) (SetupItem, bool) {
		obs := []SetupObs{obsAt("codex", "c", "/w/c", seen, logs.Setup{AgentsBytes: bytes, AgentsEndsNL: endsNL})} // privacy-ok: made-up path
		for _, x := range BuildSetup(obs, SetupOpts{AgentsLimit: limit}) {
			if x.Tool == "codex" {
				return x, true
			}
		}
		return SetupItem{}, false
	}
	for _, c := range []struct {
		bytes  int
		endsNL bool
		over   bool
	}{
		{32766 + 2, true, false}, // two files 2 bytes under the limit, joined: not cut
		{32767, true, false},
		{32768, false, true},    // one file cut mid-line
		{32768 + 4, true, true}, // three files, cut
		{30000, false, false},
	} {
		x, ok := row(c.bytes, c.endsNL, 0)
		if !ok || x.Over != c.over {
			t.Errorf("%d bytes, newline %v: over %v (row %v)", c.bytes, c.endsNL, x.Over, ok)
		}
	}
	if _, ok := row(40000, false, 0); ok {
		t.Error("40,000 bytes cannot have been sent under a 32 KiB limit: the limit is not the one assumed, no row")
	}
	if x, ok := row(40002, true, 40000); !ok || !x.Over {
		t.Error("with the limit configured, 40,002 bytes is at the limit")
	}
}

// Your user-level CLAUDE.md counts once, not once per project; a project whose session loaded no CLAUDE.md
// of its own adds nothing.
func TestClaudeMDUserFileOnce(t *testing.T) {
	t.Parallel()
	u := logs.InstrFile{Path: "/h/.claude/CLAUDE.md", Type: "User", Lines: 260} // privacy-ok: made-up path
	obs := []SetupObs{
		obsAt("claude", "a", "/w/a", seen, logs.Setup{Instr: []logs.InstrFile{u, {Path: "/w/a/CLAUDE.md", Type: "Project", Lines: 50}}}),  // privacy-ok: made-up path
		obsAt("claude", "b", "/w/b", seen, logs.Setup{Instr: []logs.InstrFile{u}}),                                                        // privacy-ok: made-up path
		obsAt("claude", "c", "/w/c", seen, logs.Setup{Instr: []logs.InstrFile{u, {Path: "/w/c/CLAUDE.md", Type: "Project", Lines: 230}}}), // privacy-ok: made-up path
	}
	var x SetupItem
	for _, it := range BuildSetup(obs, SetupOpts{Home: "/h"}) { // privacy-ok: made-up path
		if it.Kind == "instr" {
			x = it
		}
	}
	if x.N != 260 || x.File != "~/.claude/CLAUDE.md" || x.Project != "" || strings.Join(x.OverIn, ",") != "c" {
		t.Errorf("%+v", x)
	}
	// only a project's AGENTS.md was loaded (no CLAUDE.md): no row from another file
	obs = []SetupObs{obsAt("claude", "a", "/w/a", seen, logs.Setup{Instr: []logs.InstrFile{{Path: "/w/a/CLAUDE.md", Type: "Project", Lines: 0}}})} // privacy-ok: made-up path
	for _, it := range BuildSetup(obs, SetupOpts{}) {
		if it.Kind == "instr" {
			t.Errorf("row from nothing: %+v", it)
		}
	}
}

// A project's CLAUDE.md is shown and your personal one is over the line too: the fix names that file, not a project
// without a name.
func TestPersonalFileOverPersonalIsNamed(t *testing.T) {
	t.Parallel()
	personal := logs.InstrFile{Path: "/h/.claude/CLAUDE.md", Type: "User", Lines: 260} // privacy-ok: made-up path
	project := func(name string, lines int) SetupObs {
		return obsAt("claude", name, "/w/"+name, seen, logs.Setup{Instr: []logs.InstrFile{personal, {Path: "/w/" + name + "/CLAUDE.md", Type: "Project", Lines: lines}}}) // privacy-ok: made-up path
	}
	for _, c := range []struct {
		lang, want string
		obs        []SetupObs
	}{
		{"en", "(shop) Your personal files over the line: ~/.claude/CLAUDE.md.", []SetupObs{project("shop", 400)}},
		{"ko", "(shop) 기준을 넘은 개인 파일: ~/.claude/CLAUDE.md.", []SetupObs{project("shop", 400)}},
		{"en", "Also over the line: blog. Your personal files over the line: ~/.claude/CLAUDE.md.", []SetupObs{project("shop", 400), project("blog", 230)}},
		{"ko", "기준을 넘은 다른 프로젝트: blog. 기준을 넘은 개인 파일: ~/.claude/CLAUDE.md.", []SetupObs{project("shop", 400), project("blog", 230)}},
	} {
		s := setupStory(c.lang, nil, nil, BuildSetup(c.obs, SetupOpts{Home: "/h"})...) // privacy-ok: made-up path
		for name, out := range files(s) {
			out = strings.ReplaceAll(out, `\~`, "~") // Markdown escapes it
			has(t, name, out, c.want)
			lacks(t, name, out, "the line: .", "프로젝트: .", ", .")
		}
	}
}

// The setup grids: the limit first, then what is over it; ten rows at most, and the caption says what a dot stands for.
func TestSetupDots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		it        SetupItem
		off, over int // -: over first
		cap       string
	}{
		{ccInstr(236), 20, 4, "Each dot is 10 lines."}, {ccInstr(6000), 4, 116, "Each dot is 50 lines."},
		{ccSkills(72, 22), 50, -22, "Each dot is one skill "}, {ccSkills(600, 599), 1, -119, "Each dot is 5 skills "},
		{cxAgents(400<<10, 400<<10), 0, 200, "Each dot is 2 KiB."},
		{SetupItem{Tool: "agy", Kind: "rulesize", N: 31000, Limit: 24000, Over: true, Project: "a", File: "GEMINI.md", SeenAt: seen}, 24, 7, "Each dot is 1,000 bytes."},
		{SetupItem{Tool: "agy", Kind: "rulesize", N: 600000, Limit: 24000, Over: true, Project: "a", File: "GEMINI.md", SeenAt: seen}, 5, 116, "Each dot is 5,000 bytes."},
	} {
		s := setupStory("en", nil, nil, c.it)
		v := s.setupViz(s.Setup[0])
		off, over := strings.Count(v, `"dot-off"`), strings.Count(v, "<circle")-strings.Count(v, `"dot-off"`)
		if off > 0 && strings.Index(v, `"dot-off"`) > strings.Index(v, `"f-agent_drift"`) {
			over = -over
		}
		if off != c.off || over != c.over || !strings.Contains(v, `<p class="cap">`+c.cap) {
			t.Errorf("%s %d: %d and %d dots, %s", c.it.Kind, c.it.N, off, over, v[strings.Index(v, `<p class="cap">`):])
		}
	}
}

// The cost card's reason when only a record of an older cause set exists: one line, in both languages.
func TestCostReasonCauseSet(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string][2]string{"en": {"one more cause", "Leaving screenshots in the conversation"}, "ko": {"원인을 하나 더", "스크린샷을 대화에 남겨 두기"}} {
		s := newStory(Input{Leak: leakReport(100, habit("screenshots", 3, 4)), Records: judged(10, 0), Lang: lang, Compare: &Compare{Hours: 720, CostWhy: "cmp_why_cost_causes"}})
		has(t, lang, s.T("cmp_why_cost_causes"), want[0])
		has(t, lang, files(s)["html"], s.T("cmp_why_cost_causes"), want[1])
	}
}

// Wording that must match the vendor pages, and Codex sources quoted as written.
func TestVendorWording(t *testing.T) {
	t.Parallel()
	en, ko := setupStory("en", nil, nil), setupStory("ko", nil, nil)
	for got, want := range map[string]string{
		en.T("su.codex.instr.line", "lim", 32):                     "nothing past 32 KiB in total is read",
		ko.T("su.codex.instr.line", "lim", 32):                     "합쳐서 32 KiB를 넘는 부분은 읽지 않음",
		ko.T("su.docs", "tool", "Codex"):                           "Codex 문서",
		ko.T("pl.SETUP_INSTR.term", "file", "CLAUDE.md", "n", 236): "CLAUDE.md: 236줄",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	claims := ""
	for _, s := range advice.Builtin().Get("leak.screenshots").Tools["codex"].Sources {
		claims += s.Claim + "\n"
	}
	has(t, "Codex sources", claims, "all previous input tokens for responses in the chain are billed as input tokens in the API.",
		"/compact | Summarize the visible chat to free tokens. | Use after long runs so Codex retains key points without blowing the context window.")
}

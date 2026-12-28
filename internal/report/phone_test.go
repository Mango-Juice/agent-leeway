package report

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The long names a phone has to fit, with no place to break a line in: a project, a skill of 45 characters and more, a
// plugin and a model id.
const (
	longProject = "customer_notification_preferences_migration_service_v2"
	longSkill   = "quarterly_compliance_evidence_collection_and_review"
	longPlugin  = "enterprise_documentation_automation_toolkit_plugin"
	longModel   = "gemini_ultra_orchestrator_experimental_long_context_20261115"
)

// phoneStory is a made-up report with every block that shows a name, a command or a path, all of them long.
// themed groups the repeated request; checked false leaves only the cost side and the line that says how to check.
func phoneStory(t *testing.T, lang string, themed, checked bool) *Story {
	t.Helper()
	R := leakReport(140,
		leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 9, Count: 3},
		leak.Habit{Habit: "let_repeat", Causes: []string{"repeat", "fail"}, USD: 8, Count: 41},
		leak.Habit{Habit: "screenshots", Causes: []string{"image"}, USD: 4, Count: 12},
		leak.Habit{Habit: "big_output", Causes: []string{"oversize"}, USD: 3, Count: 7})
	R.Agy = true
	R.AgyGaps = []leak.AgyGap{{USD: 1.2, Count: 4}, {USD: 0.4, Count: 2}, {USD: 0.1, Count: 1}}
	R.Info.Assumed = []leak.Assumed{{Tool: "agy", Model: longModel, Responses: 310, TokenShare: 0.12}}
	path := "/srv/build/" + longProject + "/generated/" + longSkill + "/output.json"
	var recs []py.Value
	if checked {
		recs = judged(t, 10, 0)
		for _, k := range []string{"a", "b"} {
			recs = append(recs, rec(t, k, "claude", longProject,
				ev{Loc: "U3", Rule: "R2a", Cause: "instruction_violation", Size: "major", ILoc: "U1", IQuote: "keep the output in " + path, Quote: "I told you to keep it in " + path, Fix: "Write the output to " + path + ".", Summary: "wrote " + path + " somewhere else"},
				ev{Loc: "U5", Rule: "R6c", Cause: "agent_error", Size: "major", Quote: "the " + longSkill + " step was never run", Summary: "said " + longSkill + " had passed"},
				ev{Loc: "U7", Rule: "R3b", Cause: "missing_or_ambiguous_instruction", Size: "major", Quote: "it also has to cover " + longModel, Fix: "Cover " + longModel + " too.", Summary: "left it out"}))
		}
	}
	var groups []py.Value
	if themed {
		g, err := py.Loads(`{"tool": "claude", "group_version": "g2", "error": null, "ts": 1, "themes": [{"tool": "claude", "label": "Keep output in ` + path +
			`", "events": ["claude:a#0", "claude:b#0"], "draft_rule": "Write output to ` + path + `."}]}`)
		if err != nil {
			t.Fatal(err)
		}
		groups = []py.Value{g}
	}
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	m := NewModel(Input{Leak: R, Records: recs, Advice: advice.Builtin(), Lang: lang, Now: now, Since: now.AddDate(0, 0, -30), Until: now, PricesRead: "2026-11-22",
		ValidatedRubric: "v-test", Groups: groups, LeftOut: map[string]int{"codex": 7}})
	m.Tool, m.Unjudged, m.OtherJudged = "claude", map[string]int{"claude": 21}, map[string]int{"codex": 9}
	idle := &SkillIdle{Days: 30, Sessions: 40, Listed: 6, Unused: 5, New: 1, Uncertain: 2, Chars: 1000, Idle: 800, Groups: []SkillGroup{
		{Source: longPlugin, Listed: 2, Names: []string{longPlugin + ":" + longSkill, longPlugin + ":export"}},
		{Source: longPlugin + "-extra", Listed: 3, Names: []string{longPlugin + "-extra:" + longSkill}},
		{Names: []string{longSkill, longSkill + "-second"}}}}
	m.Setup = []SetupItem{
		{Tool: "claude", Kind: "skills", N: 72, K: 22, Over: true, Project: longProject, SeenAt: seen, Share: 0.3, Names: []string{longPlugin + ":" + longSkill, longSkill}, OverIn: []string{longProject + "-staging"}, Idle: idle},
		{Tool: "claude", Kind: "instr", N: 320, Limit: 200, Over: true, Project: longProject, File: "packages/" + longSkill + "/CLAUDE.md", SeenAt: seen, Share: 0.6},
		{Tool: "claude", Kind: "idle", Project: longProject, SeenAt: seen, Idle: idle},
		{Tool: "agy", Kind: "rulesize", N: 31000, Limit: 24000, Over: true, Project: longProject, File: "rules/" + longSkill + ".md", SeenAt: seen, Share: 0.29},
		{Tool: "agy", Kind: "rulefmt", N: 3, K: 1, Over: true, Project: longProject, File: "rules/", Names: []string{"rules/" + longSkill + ".md"}, SeenAt: seen, Share: 0.33},
	}
	if !themed { // every tool's rows; else the one tool the report was asked for, with its longer commands
		m.Tool, m.OtherJudged = "", nil
	}
	return NewStory(m)
}

// A phone must not scroll sideways. Measured in a browser at 375 and 390 px, two things pushed the page wider: a
// command that could not wrap, and long names in a grid column that grows with its content (1fr alone does). So: text
// may break anywhere, no single phone column is a bare 1fr, a command wraps on a phone, and the overflow is not
// just hidden.
func TestPhoneWidth(t *testing.T) {
	t.Parallel()
	for _, v := range []struct {
		lang            string
		themed, checked bool
	}{{"en", true, true}, {"ko", true, true}, {"en", false, true}, {"ko", false, false}} {
		h := phoneStory(t, v.lang, v.themed, v.checked).HTML()
		for _, name := range []string{longProject, longSkill, longPlugin, longModel} {
			if !strings.Contains(h, name) {
				t.Errorf("%+v: the fixture does not show %s", v, name)
			}
		}
		css := h[strings.Index(h, "<style>")+len("<style>") : strings.Index(h, "</style>")]
		if !regexp.MustCompile(`[};]body\{[^}]*overflow-wrap:anywhere`).MatchString(css) {
			t.Error("text in the page cannot break inside a long name")
		}
		// but the rating's own words stay whole: the headline, and the table that explains the ratings
		for _, rule := range []string{"}h1{overflow-wrap:normal}", ".mtab8 th,.mtab8 td{overflow-wrap:normal;"} {
			if !strings.Contains(css, rule) {
				t.Errorf("a rating may be split in the middle of its word: no %s", rule)
			}
		}
		if m := regexp.MustCompile(`(?:^|[};,])(?:html|body)\{[^}]*overflow(?:-x)?:(?:hidden|clip)`).FindString(css); m != "" {
			t.Errorf("sideways scrolling is hidden, not fixed: %s", m)
		}
		phone := strings.Join(mediaBlocks(css, "(max-width:860px)"), "")
		if phone == "" {
			t.Fatal("no phone rules")
		}
		if m := regexp.MustCompile(`[^{}]*\{[^}]*grid-template-columns:1fr[;}]`).FindString(phone); m != "" {
			t.Errorf("a phone column grows with its content: %s", m)
		}
		// every command that stays on one line on a wide screen wraps on a phone
		for _, m := range regexp.MustCompile(`([^{}]*\bcode)\{[^}]*white-space:nowrap`).FindAllStringSubmatch(css, -1) {
			if !strings.Contains(phone, m[1]+"{white-space:normal}") {
				t.Errorf("%s does not wrap on a phone", m[1])
			}
		}
	}
}

// mediaBlocks are the bodies of the stylesheet's @media blocks with this condition.
func mediaBlocks(css, cond string) []string {
	var out []string
	for {
		i := strings.Index(css, "@media "+cond+"{")
		if i < 0 {
			return out
		}
		css = css[i+len("@media "+cond+"{"):]
		depth, j := 1, 0
		for ; j < len(css) && depth > 0; j++ {
			switch css[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		out = append(out, css[:j-1])
		css = css[j:]
	}
}

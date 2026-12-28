package report

import (
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// texts are the report in each form as one line of plain words, by form.
func texts(m *Model) map[string]string {
	out := map[string]string{}
	page, _ := HTML(m)
	for form, s := range map[string]string{"terminal": Terminal(m, "", ""), "Markdown": Markdown(m), "HTML": page} {
		out[form] = strings.Join(strings.Fields(s), " ")
	}
	return out
}

func modelIn(lang string, recs ...py.Value) *Model {
	return NewModel(Input{Records: recs, Advice: advice.Builtin(), Lang: lang, Now: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC),
		Since: time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), PricesRead: "2026-11-22", ValidatedRubric: testRubric})
}

// Problems that rest only on today's instruction files are not counted, and every form of the report says how many.
func TestProblemsLeftOutAreSaid(t *testing.T) {
	t.Parallel()
	record := func(key, left string) py.Value {
		r := rec(t, key, "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "q"})
		if left != "" {
			v, err := py.Loads(left)
			if err != nil {
				t.Fatal(err)
			}
			r.O.Set(drift.LeftOutField, v)
		}
		return r
	}
	const small = `{"loc":"U1","rule":"R2a","corrected_at":[],"size":"minor","size_reason":"none"}`
	const serious = `{"loc":"U2","rule":"R2a","corrected_at":[],"size":"minor","size_reason":"different_work"}` // the reason decides, as for the others
	for _, c := range []struct {
		lang, want string
		left       []string
	}{
		{"en", "3 problems (1 serious) were left out: they rest only on your instruction files as they are now", []string{"[" + small + "," + serious + "]", "[" + small + "]"}},
		{"ko", "문제 3건(그중 크게 엇나간 것 1건)은 뺐습니다", []string{"[" + small + "," + serious + "]", "[" + small + "]"}},
		{"en", "1 problem was left out: it rests only", []string{"[" + small + "]", ""}},
		{"ko", "문제 1건은 뺐습니다", []string{"[" + small + "]", ""}},
		{"en", "", []string{"[]", ""}},
		{"ko", "", []string{"[]", ""}},
	} {
		m := modelIn(c.lang, record("a", c.left[0]), record("b", c.left[1]))
		if m.J != 2 || len(drifts(m)) != 1 || drifts(m)[0].Maj != 2 {
			t.Errorf("%s: the ones left out count as problems", c.want)
		}
		for form, s := range texts(m) {
			if c.want != "" && !strings.Contains(s, c.want) {
				t.Errorf("%s lacks %q", form, c.want)
			}
			if c.want == "" && (strings.Contains(s, "left out: ") || strings.Contains(s, "뺐습니다")) {
				t.Errorf("%s speaks of problems left out, and there is none", form)
			}
		}
	}
}

// Under the session list the line stands right after the sentence that counts its sessions, as these are the ones the
// problems were left out of; without such problems nothing is there.
func TestProblemsLeftOutUnderTheSessionList(t *testing.T) {
	t.Parallel()
	const left = `[{"loc":"U1","rule":"R2a","corrected_at":[],"size":"minor","size_reason":"none"}]`
	for lang, want := range map[string]string{"en": "1 problem was left out: it rests only", "ko": "문제 1건은 뺐습니다. 지금의 지침 파일에만"} {
		for _, field := range []string{left, "[]"} {
			r := rec(t, "a", "claude", "p", ev{Loc: "U1", Rule: "R2a", Cause: "agent_error", Size: "major", Quote: "q"})
			v, err := py.Loads(field)
			if err != nil {
				t.Fatal(err)
			}
			r.O.Set(drift.LeftOutField, v)
			m := modelIn(lang, r)
			s := NewStory(m)
			page, _ := HTML(m)
			for form, c := range map[string][2]string{"HTML": {page, `<p class="lsub">` + E(s.sessLead()) + `</p><p class="lsub">` + want},
				"Markdown": {Markdown(m), "### " + s.T("look_sess") + "\n\n" + s.sessLead() + "\n\n" + want}} {
				if strings.Contains(c[0], c[1]) != (field == left) || !strings.Contains(c[0], s.sessLead()) && !strings.Contains(c[0], E(s.sessLead())) {
					t.Errorf("%s, %s, left out %s: the line is under the list's sentence %v", lang, form, field, strings.Contains(c[0], c[1]))
				}
			}
		}
	}
}

// A judge measured with one version of the rules is not said to be measured with another. What it judged with its own
// version, or by a rubric of the user's own, says nothing of it.
func TestJudgeNotMeasuredWithTheRules(t *testing.T) {
	t.Parallel()
	const v21, v22 = "v2.1-cf92779d+t3", drift.CurrentRules
	for _, c := range []struct {
		tier, tool, source string
		vers               []string
		want               bool
	}{
		{"claude:opus", "claude", "bundled", []string{v21}, false},
		{"claude:opus", "claude", "bundled", []string{v22}, true},
		{"claude:opus", "claude", "bundled", []string{v21, v22}, true},
		{"claude:opus", "claude", "custom", []string{"v2.2-12345678+t4"}, false},
		{"claude:claude-opus-5-6", "claude", "bundled", []string{v21, v22}, false},
		{"codex:gpt-6.2-astra", "codex", "bundled", []string{v21, v22}, false},
		{config.JudgeDefault["agy"], "agy", "bundled", []string{v22}, true},
	} {
		var recs []py.Value
		for i, v := range c.vers {
			r := rec(t, string(rune('a'+i)), c.tool, "p")
			for k, x := range map[string]string{"tier": c.tier, "rubric_version": v, "rubric_source": c.source} {
				r.O.Set(k, py.String(x))
			}
			recs = append(recs, r)
		}
		for lang, note := range map[string]string{"en": "(accuracy with rules v2.2 not measured yet)", "ko": "(규칙집 v2.2로는 정확도를 아직 재지 않음)"} {
			for form, s := range texts(modelIn(lang, recs...)) {
				if form != "terminal" && strings.Contains(s, note) != c.want {
					t.Errorf("%s, %s, %v: %q shown %v, want %v", form, c.tier, c.vers, note, !c.want, c.want)
				}
				if strings.Contains(s, "(accuracy not measured yet)") || strings.Contains(s, "(정확도는 아직 재지 않음)") {
					t.Errorf("%s: %s passed its tests", form, c.tier)
				}
			}
		}
	}
}

// An unedited copy of the earlier bundled rubric is called what it is, also in records that say "custom".
func TestCopyOfTheEarlierRubric(t *testing.T) {
	t.Parallel()
	of := func(ver string) py.Value {
		r := rec(t, "a", "claude", "p")
		r.O.Set("rubric_source", py.String("custom"))
		r.O.Set("rubric_version", py.String(ver))
		return r
	}
	for lang, want := range map[string][2]string{"en": {"unedited copy of the earlier bundled one (v2.1)", "your edited rubric"}, "ko": {"이전 기본 규칙집(v2.1)을 고치지 않은 복사본", "직접 고친 규칙집"}} {
		for ver, copied := range map[string]bool{"v2.1-cf92779d+t4": true, "v2.1-12345678+t4": false} {
			m := modelIn(lang, of(ver))
			m.NoteRules(ver, "cmd")
			for form, s := range texts(m) {
				if strings.Contains(s, want[0]) != copied || strings.Contains(s, want[1]) == copied {
					t.Errorf("%s, %s, %s: copy %v, edited %v", lang, form, ver, strings.Contains(s, want[0]), strings.Contains(s, want[1]))
				}
			}
		}
		m := modelIn(lang, of("v2.1-cf92779d+t4")) // the bundled rules are in use again
		m.NoteRules(drift.CurrentRules, "cmd")
		for form, s := range texts(m) {
			if strings.Contains(s, want[0]) || strings.Contains(s, want[1]) {
				t.Errorf("%s, %s: results of the copy, and the bundled rubric in use", lang, form)
			}
		}
	}
}

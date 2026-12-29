package report

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Sessions of another tool that were not judged are named on every surface with the flag, below the first screen.
func TestOtherToolsLeftOut(t *testing.T) {
	t.Parallel()
	s := newStory(Input{Records: judged(5, 1), LeftOut: map[string]int{"codex": 7}})
	for name, out := range surfaces(s) {
		has(t, name, out, "Not checked in depth: 7 Codex sessions.", "--tool all")
	}
	lacks(t, "first screen", firstScreen(s), "--tool all")
}

// The message says what is true of the sessions without a result: not checked yet, or checked before and waiting for a new
// check, which every surface says.
func TestNotCheckedYet(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		lang               string
		unjudged, outdated int
		want               string
	}{
		{"en", 3, 0, " 3 are not checked yet."}, {"en", 3, 2, " 3 have no in-depth result yet."}, {"en", 1, 0, " 1 is not checked yet."},
		{"ko", 3, 0, " 세션 3개는 아직 확인하지 않았습니다."}, {"ko", 3, 2, " 세션 3개는 아직 정밀 점검 결과가 없습니다."}, {"ko", 1, 0, " 세션 1개는 아직 확인하지 않았습니다."},
	} {
		for _, checked := range []int{0, 2} {
			m := newModel(Input{Records: judged(checked, 0), Lang: c.lang, Unjudged: map[string]int{"codex": c.unjudged}})
			m.Outdated = map[string]int{"codex": c.outdated}
			s := NewStory(m)
			if l := s.PartsLine(); checked > 0 && !strings.HasSuffix(l, c.want) {
				t.Errorf("%+v: %q", c, l)
			}
			if c.lang == "en" && c.outdated > 0 {
				for name, out := range surfaces(s) {
					has(t, name, out, "3 Codex sessions in this period. Of all of these, 2 were checked before, but Leeway now reads their logs more accurately, so they need a new check.")
				}
			}
		}
	}
}

// Sessions that went on after their check are counted in one line, and only when there are any.
func TestSessionsThatWentOnAreSaid(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string][3]string{
		"en": {"after its check", "1 checked session went on after its check.", "2 checked sessions went on after their check."},
		"ko": {"이어진 세션이", "이어진 세션이 1개 있습니다.", "이어진 세션이 2개 있습니다."},
	} {
		for n, line := range want {
			m := newModel(Input{Records: judged(2, 0), Lang: lang})
			m.WentOn = n
			for name, out := range surfaces(NewStory(m)) {
				if strings.Contains(out, line) != (n > 0) {
					t.Errorf("%s, %s, %d sessions: %q", lang, name, n, line)
				}
			}
		}
	}
}

// Problems that rest only on today's instruction files are not counted, and every form of the report says how many; under
// the session list right after the sentence that counts its sessions.
func TestProblemsLeftOutAreSaid(t *testing.T) {
	t.Parallel()
	small := map[string]any{"loc": "U1", "rule": "R2a", "corrected_at": []string{}, "size": "minor", "size_reason": "none"}
	serious := map[string]any{"loc": "U2", "rule": "R2a", "corrected_at": []string{}, "size": "minor", "size_reason": "different_work"} // the reason decides, as for the others
	type left = []map[string]any
	for _, c := range []struct {
		lang, want string
		a, b       left
	}{
		{"en", "3 problems (1 serious) were left out: they rest only on your instruction files as they are now", left{small, serious}, left{small}},
		{"ko", "문제 3건(그중 크게 엇나간 것 1건)은 뺐습니다", left{small, serious}, left{small}},
		{"en", "1 problem was left out: it rests only", left{small}, left{}},
		{"ko", "문제 1건은 뺐습니다", left{small}, left{}},
		{"en", "", left{}, left{}},
		{"ko", "", left{}, left{}},
	} {
		s := newStory(Input{Records: []py.Value{set(rec("a", mistake("q")), drift.LeftOutField, c.a), set(rec("b", mistake("q")), drift.LeftOutField, c.b)}, Lang: c.lang})
		if s.M.J != 2 || s.finding("MISTAKE").Maj != 2 {
			t.Errorf("%s: the ones left out count as problems", c.want)
		}
		for name, out := range surfaces(s) {
			if c.want == "" {
				lacks(t, name, out, "left out: ", "뺐습니다")
			} else {
				has(t, name, out, c.want)
			}
		}
		if c.want != "" {
			has(t, "html", files(s)["html"], `<p class="lsub">`+s.sessLead()+`</p><p class="lsub">`+c.want)
			has(t, "md", s.Markdown(), "### "+s.T("look_sess")+"\n\n"+s.sessLead()+"\n\n"+c.want)
		}
	}
}

// An unedited copy of the earlier bundled rubric is called what it is, also in records that say "custom".
func TestCopyOfTheEarlierRubric(t *testing.T) {
	t.Parallel()
	const copied, edited = "v2.1-cf92779d+t4", "v2.1-12345678+t4"
	for lang, says := range map[string][2]string{"en": {"unedited copy of the earlier bundled one (v2.1)", "your edited rubric"}, "ko": {"이전 기본 규칙집(v2.1)을 고치지 않은 복사본", "직접 고친 규칙집"}} {
		for _, c := range []struct {
			judged, inUse  string
			copied, edited bool
		}{{copied, copied, true, false}, {edited, edited, false, true}, {copied, drift.CurrentRules, false, false}} {
			m := newModel(Input{Records: []py.Value{set(rec("a"), "rubric_source", "custom", "rubric_version", c.judged)}, Lang: lang})
			m.NoteRules(c.inUse, "cmd")
			for form, out := range surfaces(NewStory(m)) {
				if strings.Contains(out, says[0]) != c.copied || strings.Contains(out, says[1]) != c.edited {
					t.Errorf("%s, %s, %+v: copy %v, edited %v", lang, form, c, strings.Contains(out, says[0]), strings.Contains(out, says[1]))
				}
			}
		}
	}
}

package report

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
)

// Only a sentence that clearly is the rule counts; the line Leeway itself offers to paste is one, in both languages.
func TestHasStopRule(t *testing.T) {
	t.Parallel()
	yes := []string{
		"- After two consecutive failures of the same command, stop and report the cause.",
		"If a build fails twice, stop.",
		"# Rules\r\n\r\nStop after two failures.\r\n",
		"두 번 실패하면 멈춘다.",
		"연속으로 실패하면 멈추고 원인을 보고한다.",
		"2번 실패하면 멈춘다.",
		"Stop after 2 failures.",
		"If the same command fails two times, stop and tell me.",
		"Stop after two failed attempts.",
		"After two consecutive failures, stop and do not retry.",
		"1. **Stop** when the same command fails twice in a row.",
		"When a command fails twice, halt immediately and ask me.",
		"After two consecutive failures of the same command, stop and explain why before a third unchanged\n  attempt.",
		"- Be brief.\n- After two failures in a row, stop. Then wait for me.",
		"```\nmake lint\n```\nStop after two failures.",
		"2회 실패하면 중단한다.",
		"두 번 실패하면 다시 시도하지 말고 멈춰라",
		"같은 명령이 두 번 연속 실패하면 멈추고 원인을 보고하세요.",
	}
	for tool, a := range advice.Builtin().Get("leak.let_repeat").Tools {
		if len(a.Instruction) < 2 {
			t.Errorf("%s: no line to paste in both languages", tool)
		}
		for _, l := range a.Instruction {
			yes = append(yes, l)
		}
	}
	for _, s := range yes {
		if !HasStopRule(s) {
			t.Errorf("not found: %q", s)
		}
	}
	for _, s := range []string{
		"",
		"Report failures.",
		"Run the tests twice.",
		"Never hide a failure.\nCheck names twice.", // two lines
		"The failover runs twice a day.",
		"Stop when a command keeps failing.",
		"실패하면 보고한다.\n두 번 확인한다.",
		"Retry failed uploads twice.",
		"If a test fails, run it twice.",
		"If a test fails twice, mark it flaky and continue.",
		"Do not stop after two failures; keep trying.",
		"Don't stop after two failures.",
		"두 번 실패해도 멈추지 말고 다른 방법을 찾는다.",
		"실패하면 두 번 더 시도하고 보고한다.",
		"연속으로 실패해도 계속 진행하고 보고한다.",
		"5번 연속 실패하면 멈춘다.",
		"연속 세 번 실패하면 멈춘다.",
		"두 번째 인자가 없으면 실패로 보고한다.",
		"Report test failures; run the linter twice.",
		"When a deploy fails, stop. Check the config twice.",
		"실패한 테스트를 연속으로 보고한다.",
		"연속 배포에서 실패한 항목을 보고한다.",
		"Stop after three failures; check logs twice.",
		"Stop only after more than two failures.",
		"Stop after more than two failures.",
		"Stop after at least two failures.",
		"3번 실패하면 멈추고 두 번 확인한다.",
		"세 번 연속 실패하면 멈춘다.",
		"12번 실패하면 멈춘다.",
		"You don't have to stop after two failures.",
		"두 번 실패해도 중단 없이 진행한다.",
		"두 번 실패하면 중단 없이 진행한다.",
		"두 번 실패하면 멈추지 않는다.",
		"두 번 실패는 보고할 필요 없다.",
		"After two failures, wait 5 minutes and try again, then report.",
		"After two failures, stop and try again.",
		"If login fails twice, stop the server.",
		"If tests fail twice, open a bug report.",
		"If the build fails twice, try another approach and report it.",
		"Stop the server after two failures.",
		"두 번 실패하면 서버를 중지한다.",
		"두 번 실패하면 멈추고 다시 시도한다.",
		"두 번 실패하면 중단할 필요는 없다.",
		"두 번 실패하면 멈출 필요 없다.",
		"두 번 실패하면 중단해서는 안 된다.",
		"두 번 실패하면 중단해도 된다.",
		"두 번 실패하면 원인을 보고할 필요 없다.",
		"두 번 실패하면 중단하기 전에 한 번 더 시도한다.",
		"두 번 실패하면 멈추기보다 다른 방법을 찾는다.",
		"두 번 실패하면 멈춘 서버를 재시작한다.",
		"두 번 실패하면 멈추고, 다시 시도한다.",
		"두 번 실패하면 멈추고 한 번 더 시도한다.",
		"두 번 실패하면 원인을 보고하고 진행한다.",
		"연속으로 실패하면 중단하고 다음 작업으로 넘어간다.",
		"열 번 연속 실패하면 멈춘다.",
		"3차례 연속 실패하면 멈춘다.",
		"여러 번 연속 실패하면 멈춘다.",
		"열 두 번 실패하면 멈춘다.",
		"아무것도 두 번 실패하지 않으면 멈춘다.",
		"After two failures, stop and use another approach.",
		"After two failures, stop there and move on to the next task.",
		"After two failures, stop, then attempt it again.",
		"After two failures, stop and re-run with -v.",
		"If the linter fails twice, stop and commit anyway.",
		"Stop after two failures, but keep going in CI.",
		"Stop after two failures, but not for flaky tests.",
		"Stop after two failures; but keep going in CI.",
		"Stop after two failures unless it is a flaky test.",
		"If the API request failed twice, halt and return 503.",
		"Stop after fixing two failures.",
		"Once you have fixed two failures, stop.",
		"Stop when you have found two failures.",
		"After thirty two failures, stop.",
		"If nothing fails twice, stop.",
		"If it never failed twice, stop.",
		"Run `make deploy`. If it fails twice, stop and ask me.",
		"배포를 실행한다. 두 번 실패하면 멈춘다.",
		"After two failed attempts with the same password, stop.",
		"Stop after two failures on the same card.",
		"````\n```\nStop after two failures.\n```\n````",
		"~~~\n```\nStop after two failures.\n```\n~~~",
		"```make lint```\n\n```\nStop after two failures.\n```",
		"- ```\n  make\n  ```\n\n```\nStop after two failures.\n```",
		"Example of a bad rule:\n\n    Stop after two failures.",
		strings.TrimSuffix(builtinStopAdvice()["claude"].Instruction["en"], ".") + ", except in CI.",
		"연속으로 실패하면 원인을 보고한다.",
		"After two failures of the same command, stop\nand try another approach.",
		"After two failures, stop\nunless the test is known to be flaky.",
		"Do not\nstop after two failures.",
		"두 번 실패하면 멈춘다\n는 규칙은 쓰지 않는다.",
		"If the user fails twice, stop.",
		"If login fails twice, stop and tell the user why.",
		"결제가 2회 실패하면 중지하고 사용자에게 알린다.",
		"Do not add your own limits, e.g. stop after two failures.",
		"Stop after two failures? No, keep trying.",
		"```\nStop after two failures.\n```",
		"<!--\n- Stop after two failures.\n-->",
		"1. Run `make deploy`.\n2. If it fails twice, stop and ask me.",
	} {
		if HasStopRule(s) {
			t.Errorf("found in %q", s)
		}
	}
}

// With the rule in every tool's file nothing asks to write or paste it; with it in one tool's file only that tool's
// advice changes, and the card asks for the rule only when more than half of its cost is of tools without it.
func TestStopRuleAlreadyThere(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ko"} {
		build := func(has map[string]bool) (*Model, *Story, *Finding) {
			R := leakReport(100, leak.Habit{Habit: "let_repeat", Causes: []string{"repeat", "fail"}, USD: 9, Count: 3},
				leak.Habit{Habit: "long_break", Causes: []string{"expiry"}, USD: 3, Count: 1})
			m := NewModel(Input{Leak: R, Advice: advice.Builtin(), Lang: lang, StopRule: has})
			s := NewStory(m)
			return m, s, s.Leak[0]
		}
		paste := advice.Builtin().Get("leak.let_repeat").Tools["claude"].Instruction[lang]
		_, s, f := build(nil)
		if len(f.Tools) != 2 || s.Plain(f).Action != s.T("pl.let_repeat.action") {
			t.Fatalf("%s: without the rule: tools %v", lang, f.Tools)
		}
		_, s, f = build(map[string]bool{"claude": true})
		if s.Plain(f).Action != s.T("pl.let_repeat.action") || s.Plain(f).Why != s.T("pl.let_repeat.why") || s.X.Action(f.Advice[0]) != s.T("rule_kept") || s.X.Action(f.Advice[1]) == s.T("rule_kept") {
			t.Errorf("%s: rule in one file: %+v", lang, s.Plain(f))
		}
		if md := s.Markdown(); strings.Count(md, s.T("rule_kept")) != 1 || !strings.Contains(md, "**Claude Code:** "+s.T("rule_kept")) {
			t.Errorf("%s: Markdown with the rule in one file", lang)
		}
		_, s2, f2 := build(map[string]bool{"codex": true}) // three quarters of the cost
		if p := s2.Plain(f2); p.Action != s2.T("pl.let_repeat.action.kept") || p.Why != s2.T("pl.let_repeat.why.kept.one", "tools", "Codex") || s2.X.Action(f2.Advice[0]) == s2.T("rule_kept") {
			t.Errorf("%s: rule in the file of the tool with most of the cost: %+v", lang, p)
		}
		if a := s.X.Action(s.Leak[1].Advice[0]); s.Leak[1].Habit != "long_break" || a == s.T("rule_kept") {
			t.Errorf("%s: another habit's advice changed: %q", lang, a)
		}
		m, s, f := build(map[string]bool{"claude": true, "codex": true})
		if p := s.Plain(f); p.Action != s.T("pl.let_repeat.action.kept") || !strings.HasPrefix(p.Why, map[string]string{"en": "The instruction files of Claude Code and Codex already have this rule, ", "ko": "Claude Code와 Codex의 지침 파일에 이미 있는 규칙인데도 "}[lang]) {
			t.Errorf("%s: rule in both files: %+v", lang, p)
		}
		for name, out := range map[string]string{"md": s.Markdown(), "html": s.HTML(), "leak": TerminalLeak(m)} {
			if strings.Contains(out, paste) || strings.Contains(out, s.T("pl.let_repeat.action")) {
				t.Errorf("%s %s still asks for the rule", lang, name)
			}
		}
		for _, a := range f.Advice {
			if len(a.A.How) != 0 {
				t.Errorf("%s: %s: still points at the file to paste in: %v", lang, a.Tool, a.A.How)
			}
		}
		if !strings.Contains(s.HTML(), E(s.T("rule_kept"))) {
			t.Errorf("%s: the card does not say the rule is there", lang)
		}
	}
	if a := advice.Builtin().Get("leak.let_repeat").Tools["claude"]; a.Instruction["en"] == "" {
		t.Error("the catalogue was changed")
	}
}

// Half of the cost is enough, and a tool with too little of it to be on the card counts too.
func TestStopRuleByCost(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		usd  map[string]float64
		auto string // the tool whose cost is all of automated runs
		kept bool
		why  string
	}{
		"automated, not named":  {map[string]float64{"claude": 4, "codex": 6}, "codex", true, "The instruction file of Claude Code already has this rule, "},
		"half":                  {map[string]float64{"claude": 2, "codex": 2}, "", true, "The instruction file of Claude Code already has this rule, "},
		"less":                  {map[string]float64{"claude": 2, "codex": 2.1}, "", false, ""},
		"one tool on the card":  {map[string]float64{"claude": 2}, "", true, "The instruction file of Claude Code already has this rule, "},
		"less with a small one": {map[string]float64{"claude": 2, "codex": 1.9, "agy": 0.2}, "", false, ""},
	} {
		R := leakReport(100, leak.Habit{Habit: "let_repeat", Causes: []string{"repeat", "fail"}, USD: 9, Count: 3})
		R.Sessions = nil
		for tool, usd := range c.usd {
			share := 0.0
			if tool == c.auto {
				share = 1
			}
			R.Sessions = append(R.Sessions, leak.SessionLeak{Key: tool + ":s", Tool: tool, ByCause: map[string]float64{"repeat": usd}, AutoShare: share})
		}
		s := NewStory(NewModel(Input{Leak: R, Advice: advice.Builtin(), Lang: "en", StopRule: map[string]bool{"claude": true}}))
		if p := s.Plain(s.Leak[0]); (p.Action == s.T("pl.let_repeat.action.kept")) != c.kept || !strings.HasPrefix(p.Why, c.why) {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// Advice of the user's own catalogue stays as they wrote it, even when it is Leeway's with one part changed.
func TestStopRuleLeavesOtherAdvice(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*advice.ToolAdvice){
		"action": func(a *advice.ToolAdvice) { a.Action = map[string]string{"en": "Use our wrapper."} },
		"line": func(a *advice.ToolAdvice) {
			a.Instruction = map[string]string{"en": "Stop after two failures, then run scripts/triage.sh."}
		},
		"how": func(a *advice.ToolAdvice) { a.How = []string{"make install-hook"} },
	} {
		own := builtinStopAdvice()["claude"]
		change(&own)
		f := &Finding{Side: "leak", Habit: "let_repeat", Tools: []string{"claude"}, Advice: []ToolAdvice{{Tool: "claude", A: own}}}
		adviseStopRule(f, map[string]bool{"claude": true})
		if len(f.RuleKept) > 0 || !reflect.DeepEqual(f.Advice[0].A, own) {
			t.Errorf("%s: %+v", name, f.Advice[0].A)
		}
	}
}

// The rule that `leak`'s hint quotes is one Leeway recognises, so a user who pastes it is not told to add it again.
func TestHintQuotesAKnownRule(t *testing.T) {
	t.Parallel()
	_, rest, _ := strings.Cut(messages.Habits["let_repeat"][1], `"`)
	rule, _, ok := strings.Cut(rest, `"`)
	if !ok || !HasStopRule(rule) {
		t.Errorf("the hint's rule is not recognised: %q", rule)
	}
}

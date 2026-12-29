package report

import (
	"fmt"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// LeftOutLines name the tools whose sessions were not judged, with the flag that includes them, and, in a report asked
// for one tool, say that the other tool's results are kept out of it.
func (s *Story) LeftOutLines() []string {
	var out []string
	for _, t := range config.ToolNames() {
		if n := s.M.LeftOut[t]; n > 0 {
			out = append(out, s.T("unjudged", "n", n, "tool", s.X.Tool(t), "flag", "agent-leeway drift --tool all"))
		}
	}
	for _, t := range config.ToolNames() {
		if n := s.M.OtherJudged[t]; n > 0 && s.M.Tool != "" {
			out = append(out, s.T("other_judged", "this", s.X.Tool(s.M.Tool), "n", n, "tool", s.X.Tool(t), "cmd", "agent-leeway report --tool "+t))
		}
	}
	if n := s.M.WentOn; n > 0 {
		out = append(out, s.T("went_on", "n", n))
	}
	return out
}

// earlierRulesLine says how many of the checked sessions were judged with earlier rules, "" when all or none were.
func (s *Story) earlierRulesLine() string {
	m := s.M
	if m.Rules.N == 0 {
		return ""
	}
	return s.T("earlier_rules", "n", m.Rules.N, "of", len(m.Records), "v", m.Rules.Names, "cmd", m.EarlierCmd)
}

// ruleLeftLine says how many problems were found and not counted, as nobody knows whether their rule stood then.
func (s *Story) ruleLeftLine() string {
	if s.M.RuleLeft == 0 {
		return ""
	}
	serious := ""
	if s.M.RuleLeftSerious > 0 {
		serious = s.T("rule_left_serious", "m", s.M.RuleLeftSerious)
	}
	return s.T("rule_left", "n", s.M.RuleLeft, "serious", serious)
}

// leftOutShown goes under the judges' results. With nothing judged, the line above says already that the sessions are
// not checked and how to do it.
func (s *Story) leftOutShown() []string {
	left := ""
	if s.DriftRun() || s.outdated() > 0 {
		left = s.NotJudgedLine()
	}
	return said(append(append([]string{s.earlierRulesLine()}, s.LeftOutLines()...), left)...)
}

// NotJudgedLine counts the asked-for tools' sessions with no judged result and gives the dry run (nothing is sent). It
// ends the terminal summary so an agent sees it.
func (s *Story) NotJudgedLine() string {
	n, list := s.unjudged()
	if n == 0 {
		return ""
	}
	cmd := "agent-leeway drift --dry-run"
	if s.M.Tool != "" {
		cmd += " --tool " + s.M.Tool
	} else {
		for t, k := range s.M.Unjudged {
			if k == n { // all of one tool
				cmd += " --tool " + t
			}
		}
	}
	again := ""
	if n := s.outdated(); n > 0 {
		again = s.T("nj_again", "n", n)
	}
	return s.T("not_judged", "list", list, "x", again, "cmd", fmt.Sprintf("%s --since %dd", cmd, s.days()))
}

// costOnlyLine says that the overall rating is the cost rating alone, and why ("" when it is not).
func (s *Story) costOnlyLine() string {
	switch {
	case s.St.Cost == "na" || s.St.Drift != "na":
		return ""
	case s.DriftRun():
		return s.T("rating_cost_few")
	}
	return s.T("rating_cost_only")
}

// DriftRun says whether any session was judged; without it the rating rests on cost only.
func (s *Story) DriftRun() bool { return s.M.J > 0 }

// unjudged is the asked-for tools' sessions with no judged result, and them in words ("176 Codex sessions").
func (s *Story) unjudged() (int, string) {
	n := 0
	var parts []string
	for _, t := range config.ToolNames() {
		if k := s.M.Unjudged[t]; k > 0 {
			n += k
			parts = append(parts, s.T("nj_one", "n", k, "tool", s.X.Tool(t)))
		}
	}
	return n, s.join(parts, ", ", ", ")
}

// outdated is how many of them have a result of a log that Leeway reads otherwise now (Model.Outdated).
func (s *Story) outdated() int {
	n := 0
	for t := range s.M.Unjudged {
		n += s.M.Outdated[t]
	}
	return n
}

// PartsLine is line ① of the agent's message, printed by the tool so it is relayed word for word: what the check
// did not cover ("" when all are checked).
func (s *Story) PartsLine() string {
	n, _ := s.unjudged()
	if n == 0 {
		return ""
	}
	if s.M.J > 0 {
		key := "parts_some"
		before := s.outdated()
		for t := range s.M.Unjudged {
			before += s.M.CheckedBefore[t]
		}
		if before > 0 { // some of them were checked before
			key = "parts_again"
		}
		return s.T(key, "j", s.M.J, "n", n)
	}
	return s.T("parts")
}

// AskLine is line ⑤, the last of the agent's message: whether to run the in-depth check ("" when all are checked).
func (s *Story) AskLine() string {
	n, _ := s.unjudged()
	if n == 0 {
		return ""
	}
	q := s.T("ask_none")
	if s.agyChoose() {
		q = s.T("ask_agy_off")
	} else if s.M.J > 0 {
		q = s.T("ask_some")
	}
	return q + " " + s.T("ask_time")
}

func (s *Story) NoneFact() string {
	if n, list := s.unjudged(); n > 0 {
		return s.T("drift_none_n", "list", list)
	}
	return s.T("drift_none_fact")
}

// noneCmd is the line that says how to run the in-depth check, the command wrapped by wrap (escaped first by esc).
func (s *Story) noneCmd(esc, wrap func(string) string) string {
	c, key := s.DriftCmd(), "drift_none_cmd"
	if s.agyChoose() { // no judge chosen for Antigravity CLI sessions: the command chooses one
		key = "drift_none_cmd_agy"
	}
	return strings.Replace(esc(s.T(key, "cmd", c)), esc(c), wrap(c), 1)
}

// agyChoose says the report is about Antigravity CLI sessions and no judge is chosen for them (off by default): the
// report's command then chooses one.
func (s *Story) agyChoose() bool { return s.M.Tool == "agy" && s.M.AgyOff }

// agySuggested is the judge the report's command chooses for Antigravity CLI sessions; the message
// drift_none_cmd_agy names the others ("or agy=codex, agy=agy").
const agySuggested = "agy=claude"

func (s *Story) DriftCmd() string {
	cmd := fmt.Sprintf(" --since %dd", s.days())
	if s.M.Tool != "" {
		cmd = " --tool " + s.M.Tool + cmd
	}
	if s.agyChoose() {
		cmd += " --model " + agySuggested
	}
	return "agent-leeway drift" + cmd
}

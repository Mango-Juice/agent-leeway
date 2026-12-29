package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// DefaultMaxSessions is how many of the most recent sessions a drift run judges unless --max-sessions says otherwise
// (0 = all): enough events to see which causes dominate, and still a light first check-up.
const DefaultMaxSessions = 50

// AgyDefaultMaxSessions is the same for Antigravity CLI sessions, judged on the user's own agy plan: one 5-hour agy
// window holds about 47 of them. In a run of several tools it caps the agy sessions among the DefaultMaxSessions.
const AgyDefaultMaxSessions = 30

// EstimateLines is the estimate shown before judging; todo are the items not judged yet.
func EstimateLines(items []Item, done map[string]bool, rubricVer string, st Settings, budget float64) (lines []string, todo []Item, total float64) {
	type agg struct {
		n   int
		usd float64
	}
	by := map[string]*agg{}
	var tiers []string
	for _, it := range items {
		if IsDone(done, it.Key, it.Tier, rubricVer, st) {
			continue
		}
		todo = append(todo, it)
		if by[it.Tier] == nil {
			by[it.Tier] = &agg{}
			tiers = append(tiers, it.Tier)
		}
		by[it.Tier].n++
		by[it.Tier].usd += it.EstUSD
	}
	if len(items) != len(todo) {
		lines = append(lines, py.Fill(messages.Drift["resumed"], "n", len(items)-len(todo)))
	}
	for _, t := range tiers {
		if _, priced := config.JudgeUSD(t, config.Usage{}); !priced && config.MeasuredUSDPerSession(t) == 0 {
			lines = append(lines, py.Fill(messages.Drift["est_unpriced"], "tier", t, "n", by[t].n))
			continue
		}
		ref := ""
		if r := config.MeasuredUSDPerSession(RecordTier(t, "")); r != 0 {
			ref = py.Fill(messages.Drift["est_ref"], "ref", r)
		} else if !strings.HasPrefix(t, "agy:") { // agy judges on its plan: est_total_agy says what its amount means
			ref = messages.Drift["est_no_ref"]
		}
		lines = append(lines, py.Fill(messages.Drift["est_line"], "tier", t, "n", by[t].n, "usd", by[t].usd, "ref", ref))
		total += by[t].usd
	}
	bud := ""
	if budget > 0 {
		bud = py.Fill(messages.Drift["est_budget"], "b", budget)
	}
	s, key := split(todo), "est_total"
	switch {
	case s.mixed() && total > 0:
		key = "est_total_mixed"
	case s.onlyAgy():
		key = "est_total_agy"
	}
	lines = append(lines, py.Fill(messages.Drift[key], "usd", total, "cli", s.cli(), "a", s.usd, "b", s.agyUSD, "budget", bud))
	return lines, todo, total
}

// BudgetFit is how many of the items, in judging order, fit within the budget by their estimates. A forecast: the run
// checks again before each call with the actual cost of finished calls.
func BudgetFit(todo []Item, budget float64) int {
	sum := 0.0
	for i, it := range todo {
		sum += it.EstUSD
		if budget > 0 && sum > budget+1e-9 {
			return i
		}
	}
	return len(todo)
}

// PlanLines is the pre-run summary: how many sessions were selected, how many will be judged (one call each) and what
// that means on a subscription and with an API key, then one line per limit that cuts the run. total is the number of
// sessions selected before --max-sessions; maxSessions 0 means no such limit.
func PlanLines(total, pending, maxSessions int, todo []Item, budget float64) []string {
	m := BudgetFit(todo, budget)
	usd, priced := 0.0, true
	for _, it := range todo[:m] {
		usd += it.EstUSD
		priced = priced && it.EstUSD > 0 // else no price row and no measured cost for its model
	}
	s, key := split(todo[:m]), "plan_line"
	switch {
	case !priced: // plan-usage wording only, no dollar figure
		key = "plan_line_unpriced"
	case s.onlyAgy(): // the dollars are a list-price conversion only
		key = "plan_line_agy"
	case s.mixed(): // agy's part apart: it has no API-key path
		key, usd = "plan_line_mixed", s.usd
	}
	lines := []string{py.Fill(messages.Drift[key], "n", total, "m", m, "k", s.n, "cli", s.cli(), "usd", usd, "a", s.agyN, "ausd", s.agyUSD)}
	if maxSessions > 0 && pending > maxSessions {
		lines = append(lines, py.Fill(messages.Drift["cut_max"], "k", maxSessions, "total", pending))
	}
	if m < len(todo) {
		lines = append(lines, py.Fill(messages.Drift["cut_budget"], "b", budget, "m", m, "todo", len(todo)))
	}
	return lines
}

// judgeSplit is a run's sessions by who pays: the Claude Code and Codex CLIs (plan usage or an API key) and agy
// itself (the agy plan's usage only).
type judgeSplit struct {
	n, agyN       int
	usd, agyUSD   float64
	claude, codex bool
}

func split(items []Item) judgeSplit {
	var s judgeSplit
	for _, it := range items {
		if strings.HasPrefix(it.Tier, "agy:") {
			s.agyN++
			s.agyUSD += it.EstUSD
			continue
		}
		s.n++
		s.usd += it.EstUSD
		s.claude = s.claude || strings.HasPrefix(it.Tier, "claude:")
		s.codex = s.codex || strings.HasPrefix(it.Tier, "codex:")
	}
	return s
}

func (s judgeSplit) mixed() bool { return s.n > 0 && s.agyN > 0 }

func (s judgeSplit) onlyAgy() bool { return s.n == 0 && s.agyN > 0 }

// cli names the other judges' CLIs: "Claude Code", "Codex" or both.
func (s judgeSplit) cli() string {
	switch {
	case s.claude && s.codex:
		return messages.Drift["cli_both"]
	case s.codex:
		return messages.Tool["codex"]
	}
	return messages.Tool["claude"]
}

// WriteInputs writes, for each session, exactly what its judge would read on stdin, and the system prompt,
// into dir (created private). Nothing is sent. Returns the number of sessions written.
func WriteInputs(dir string, items []Item, rb *Rubric) (int, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	write := func(name, text string) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(py.ReplaceSurrogates(text, "\uFFFD")), 0o600)
	}
	if err := write("system-prompt.md", BuildSystem(rb.Body, rb.Settings)); err != nil {
		return 0, err
	}
	for i, it := range items {
		key := it.Key
		if _, id, ok := strings.Cut(key, ":"); ok {
			key = py.Tail(id, 12)
		}
		name := fmt.Sprintf("%03d-%s-%s.txt", i+1, it.Tool, safeName.ReplaceAllString(key, "_"))
		if err := write(name, Stdin(it.Tier, it.Body)); err != nil {
			return i, err
		}
	}
	return len(items), nil
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

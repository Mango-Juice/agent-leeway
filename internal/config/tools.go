package config

// Tool is one coding agent whose logs Leeway reads, with the ways the agents differ in what Leeway does with them.
// The order of Tools is the order every list, count and report shows them in.
type Tool struct {
	Name     string // as in session keys, --tool and --model: claude, codex, agy
	Company  string // whom a judge call through this agent's CLI goes to (named when another agent's sessions go there)
	Optional bool   // its logs are read only when its folder exists or is set (the Antigravity CLI)
	Grouped  bool   // after judging, the grouping step groups its sessions' problems (not yet for the Antigravity CLI)
	Recorded bool   // a numbers-only record of each check is kept for later comparisons (not for the Antigravity CLI)
}

// Tools are the agents, in their fixed order: Claude Code, Codex, Antigravity CLI.
var Tools = []Tool{
	{Name: "claude", Company: "Anthropic", Grouped: true, Recorded: true},
	{Name: "codex", Company: "OpenAI", Grouped: true, Recorded: true},
	{Name: "agy", Company: "Google", Optional: true},
}

func toolNames(keep func(Tool) bool) []string {
	var out []string
	for _, t := range Tools {
		if keep(t) {
			out = append(out, t.Name)
		}
	}
	return out
}

// ToolNames are every agent's name, in order.
func ToolNames() []string { return toolNames(func(Tool) bool { return true }) }

// ReadTools are the agents whose logs are read: all of them, or without the optional ones when their logs are not.
func ReadTools(optionalRead bool) []string {
	return toolNames(func(t Tool) bool { return optionalRead || !t.Optional })
}

// GroupedTools are the agents whose judged problems the grouping step groups.
func GroupedTools() []string { return toolNames(func(t Tool) bool { return t.Grouped }) }

// RecordedTools are the agents whose checks leave a record for later comparisons.
func RecordedTools() []string { return toolNames(func(t Tool) bool { return t.Recorded }) }

// ToolRank is an agent's place in the order; a name that is no agent's comes after all of them.
func ToolRank(name string) int {
	for i, t := range Tools {
		if t.Name == name {
			return i
		}
	}
	return len(Tools)
}

// ToolCompany is whom a judge call through that agent's CLI goes to ("" for a name that is no agent's).
func ToolCompany(name string) string {
	for _, t := range Tools {
		if t.Name == name {
			return t.Company
		}
	}
	return ""
}

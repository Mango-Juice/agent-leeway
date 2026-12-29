package report

import (
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
)

// claudeSrc names, per plain key, the source (srcs) the plain why line rests on; "ours" is our own measurement.
var claudeSrc = map[string]string{
	"ASKED_ONLY": "plan", "BROKE_CHAT": "memory", "BROKE_CHAT_EX": "best", "BROKE_CHAT_TH": "memory",
	"BROKE_FILE": "best", "FALSE_DONE": "best", "MISTAKE": "best", "PROMPT": "best", "RESERVED": "perm",
	"automation": "caching", "big_output": "rot", "let_repeat": "ours", "long_break": "caching",
	"mid_switch": "caching", "no_map": "best", "screenshots": "costs",
}

var srcs = map[string][2]string{
	"memory":  {"Claude Code docs", "https://code.claude.com/docs/en/memory.md"},
	"caching": {"Claude Code docs", "https://code.claude.com/docs/en/prompt-caching.md"},
	"perm":    {"Claude Code docs", "https://code.claude.com/docs/en/permissions.md"},
	"best":    {"Claude Code docs", "https://code.claude.com/docs/en/best-practices.md"},
	"plan":    {"Claude Code docs", "https://code.claude.com/docs/en/permission-modes.md"},
	"costs":   {"Claude Code docs", "https://code.claude.com/docs/en/costs.md"},
	"rot":     {"Chroma study", "https://www.trychroma.com/research/context-rot"},
}

// setSource sets where a card's reason is from. A Codex or Antigravity CLI finding rests on that tool's own source in
// the advice catalogue, never on the Claude Code docs.
func (s *Story) setSource(x *Plain, f *Finding, k string) {
	src := claudeSrc[k]
	x.SrcName, x.SrcURL = s.T("src_ours"), docsURL()
	if v, ok := srcs[src]; ok {
		x.SrcName, x.SrcURL = s.docsName(v[0]), v[1]
	}
	switch {
	case len(f.Tools) == 1 && f.Tools[0] != "claude":
		x.SrcName, x.SrcURL = s.toolSource(f, k, f.Tools[0])
		if x.NoSrc() {
			x.Why = "" // the catalogue has no text for this tool: no reason taken from another tool's docs
		}
	case len(f.Tools) > 1 && src != "ours":
		for _, t := range f.Tools {
			if t == "claude" {
				x.Both = append(x.Both, [2]string{x.SrcName, x.SrcURL})
			} else if name, url := s.toolSource(f, k, t); name != "" && toolSrcs[t][k] != "ours" {
				// a tool without catalogue text names no source, nor does one whose only ground is our rule of thumb: the
				// why line is from the other tool's docs
				x.Both = append(x.Both, [2]string{name, url})
			}
		}
		if len(x.Both) > 0 {
			x.SrcURL = x.Both[0][1] // the one link of the HTML card
		}
		switch { // "Official docs" only when all the tools' advice rests on official docs
		case len(x.Both) == 1:
			x.SrcName = x.Both[0][0]
		case slices.ContainsFunc(f.Advice, func(a ToolAdvice) bool { return a.A.Basis != "official" }):
			x.SrcName = s.T("src_mixed")
		default:
			x.SrcName = s.T("src_both")
		}
	}
}

// codexSrc names, per plain key, the Codex source the Codex why line rests on (a part of its title in the advice
// catalogue); "ours" is our own measurement or rule of thumb.
var codexSrc = map[string]string{
	"ASKED_ONLY": "Prompting", "BROKE_CHAT": "AGENTS.md", "BROKE_CHAT_TH": "AGENTS.md",
	"BROKE_FILE": "Hooks", "PROMPT": "Best practices", "BROKE_CHAT_EX": "ours", "FALSE_DONE": "Prompting",
	"MISTAKE": "Prompting", "RESERVED": "Rules", "automation": "Prompt caching", "long_break": "Prompt caching",
	"mid_switch": "ours", "big_output": "Context Rot", "let_repeat": "ours", "no_map": "Pricing", "screenshots": "Conversation state",
}

// agySrc is the same for the Antigravity CLI. mid_switch has none: its docs say nothing about a model switch and the
// cache.
var agySrc = map[string]string{
	"ASKED_ONLY": "execution mode", "BROKE_CHAT": "Prompting", "BROKE_CHAT_TH": "Prompting",
	"BROKE_FILE": "Verification", "PROMPT": "Prompting", "BROKE_CHAT_EX": "ours", "FALSE_DONE": "Prompting",
	"MISTAKE": "Prompting", "RESERVED": "Agent permissions", "automation": "Headless", "long_break": "Context windows",
	"big_output": "Context windows", "let_repeat": "ours", "no_map": "Context windows", "screenshots": "Compact command",
}

var toolSrcs = map[string]map[string]string{"codex": codexSrc, "agy": agySrc}

// toolSource is the short name and link of the source behind a tool's why line; nothing when the catalogue has no text
// for the tool on this card, or the text lists no source.
func (s *Story) toolSource(f *Finding, k, tool string) (string, string) {
	i := slices.IndexFunc(f.Advice, func(a ToolAdvice) bool { return a.Tool == tool })
	if i < 0 {
		return "", ""
	}
	want, srcs := toolSrcs[tool][k], f.Advice[i].A.Sources
	if want == "ours" {
		return s.T("src_ours"), docsURL()
	}
	if len(srcs) == 0 {
		return "", ""
	}
	x := srcs[max(0, slices.IndexFunc(srcs, func(x advice.Source) bool { return strings.Contains(x.Title, want) }))]
	return s.shortSource(x.Title), x.URL
}

// shortSource is "Codex docs" for "Codex docs: Prompting", and a study's name for a study.
func (s *Story) shortSource(title string) string {
	if strings.HasPrefix(title, "Leeway") {
		return s.T("src_ours")
	}
	head, tail, ok := strings.Cut(title, ": ")
	if !ok {
		return title
	}
	if strings.HasSuffix(head, "docs") {
		return s.docsName(head)
	}
	return tail
}

// docsName is a vendor's docs named in the reader's language; any other source name is kept.
func (s *Story) docsName(name string) string {
	if vendor, ok := strings.CutSuffix(name, " docs"); ok {
		return s.T("su.docs", "tool", vendor)
	}
	return name
}

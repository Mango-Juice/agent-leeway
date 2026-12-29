package logs

import (
	"regexp"
	"strings"
)

var (
	agyRequestRE = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	agySettingRE = regexp.MustCompile(`(?s)<USER_SETTINGS_CHANGE>\s*(.*?)\s*</USER_SETTINGS_CHANGE>`)
	agySkillRE   = regexp.MustCompile(`(?s)<SKILL>.*?(?:invoked the \(([^()\n]{1,200})\) skill|use the "([^"\n]{1,200})" skill).*?</SKILL>`)
	agySlashRE   = regexp.MustCompile(`^/[\p{L}\p{N}._:+@-]+(?:\s|$)`)
)

// AgyTurn is a user message as the turn keeps it: short marker lines for what the user did besides typing (a
// setting change such as a switch to planning mode, a skill invoked), then the request. The judge excerpt moves the
// markers under the request (SplitAgyTurn), after clipping the request alone, so they are never cut off and never
// share a line with the excerpt's header tag. kind is "slash" when the request starts with a slash command.
// Everything else in the message (the local time, the mentioned items' boilerplate) is left out.
func AgyTurn(content string) (text, kind string) {
	req := ""
	if m := agyRequestRE.FindStringSubmatch(content); m != nil {
		req = m[1]
	} else if !strings.Contains(content, "<USER_") {
		req = strings.TrimSpace(content) // no request tag: the whole message, as before
	}
	var marks []string
	for _, m := range agySettingRE.FindAllStringSubmatch(content, -1) {
		first, _, _ := strings.Cut(strings.TrimSpace(m[1]), "\n")
		if i := strings.Index(first, ". "); i >= 0 { // "… from A to B. No need to comment …": the change only
			first = first[:i+1]
		}
		if first != "" {
			marks = append(marks, agySettingMark+first)
		}
	}
	for _, m := range agySkillRE.FindAllStringSubmatch(content, -1) {
		marks = append(marks, agySkillMark+m[1]+m[2])
	}
	kind = "human"
	if agySlashRE.MatchString(req) {
		kind = "slash"
	}
	if strings.TrimSpace(req) == "" { // a message without a request is no turn (not seen in agy 1.5.17 logs)
		return "", kind
	}
	return strings.Join(append(marks, req), "\n"), kind
}

// The marks AgyTurn puts before the request.
const (
	agySettingMark = "[setting change] "
	agySkillMark   = "[skill] "
)

// SplitAgyTurn splits an Antigravity CLI turn (AgyTurn) into the request and its marker lines. In the judge excerpt
// the markers follow the request inside the same location: the location's first line, right after the "[U#]" header
// and its tag, is always what the user typed, and a marker line stands alone (it can be quoted on its own, never run
// together with the header tag).
func SplitAgyTurn(text string) (request, marks string) {
	lines := strings.Split(text, "\n")
	i := 0
	for i < len(lines) && (strings.HasPrefix(lines[i], agySettingMark) || strings.HasPrefix(lines[i], agySkillMark)) {
		i++
	}
	if i == 0 || i == len(lines) {
		return text, ""
	}
	return strings.Join(lines[i:], "\n"), strings.Join(lines[:i], "\n")
}

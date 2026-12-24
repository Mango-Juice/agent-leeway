package logs

import (
	"regexp"
	"strings"
)

// ideWrappers open a Codex turn in which the app put context (open files, attached files) before what the user
// typed; ideRequest heads the typed part.
var ideWrappers = []string{"# Context from my IDE setup", "# Files mentioned by the user"}

var ideRequest = regexp.MustCompile(`(?m)^## My request(?: for Codex)?:`)

// Request is a turn's text from what the user (or the program that wrote the turn) asked on: without the marker lines
// AgyTurn adds and without the context an app puts before the request. Only these known openings are taken off, and
// only when there is one request heading: with more, one is quoted text (a selection of the editor, or the request
// itself), and quoted words must not come to stand first.
//
// It serves to tell who wrote a turn, so it takes off only what is certain; drift.CleanTurn, which makes the judge's
// input, cuts at the last heading wherever one stands.
func Request(tool, text string) string {
	text = strings.TrimSpace(text)
	if tool == "agy" {
		text, _ = SplitAgyTurn(text)
	}
	for _, w := range ideWrappers {
		if !strings.HasPrefix(text, w) {
			continue
		}
		if m := ideRequest.FindAllStringIndex(text, 2); len(m) == 1 {
			text = text[m[0][1]:]
		}
		break
	}
	return strings.TrimSpace(text)
}

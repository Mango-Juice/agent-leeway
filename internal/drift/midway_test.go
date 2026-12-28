package drift

import (
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// A Codex message that came in the middle of a task is marked for the judge as Claude Code's are, and the mark is
// explained once. Its judgments from before the mark stand: they read the message, and nothing untrue.
func TestMessageInTheMiddleOfATaskIsMarked(t *testing.T) {
	f := convo("a", 0, "U:a 1 U:b 2 U:c 3")
	f.Turns[1].Midway = true
	f.Turns[2].Midway, f.Turns[2].Text = true, `<send_user_message_question_reply>{"question":"Which one?","answer":"the first"}</send_user_message_question_reply>`
	tb := pipeline.FromFiles([]*logs.File{f})
	tb.Build()
	text := NewRenderer(tb).Session("claude:a", false).Text
	if strings.Count(text, midwayNote) != 1 || !strings.Contains(text, "[U2]"+midwayMark+" b") || strings.Contains(text, "[U1]"+midwayMark) {
		t.Errorf("marks:\n%s", text)
	}
	if _, answer, _ := strings.Cut(text, "[U3]"); strings.Contains(strings.SplitN(answer, "\n", 2)[0], midwayMark) {
		t.Errorf("an answer the agent waited for is marked:\n%s", text)
	}
	c := NewCopies(tb)
	if _, changed := c.changed["claude:a"]; changed {
		t.Error("judgments made without the mark are given up")
	}
}

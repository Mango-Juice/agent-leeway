package drift

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// claudeTables are the tables of one Claude Code session with these records, a minute apart from 2026-01-15T09:00Z.
func claudeTables(t *testing.T, recs ...string) *pipeline.Tables {
	t.Helper()
	var b strings.Builder
	for i, r := range recs {
		fmt.Fprintf(&b, "{\"sessionId\":\"s\",\"timestamp\":\"2026-01-15T09:%02d:00Z\",%s}\n", i, r)
	}
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeText(t, p, b.String())
	f, err := logs.ParseClaude(p)
	if err != nil {
		t.Fatal(err)
	}
	return tablesOf(f)
}

func asks(text, more string) string {
	return fmt.Sprintf(`"type":"user","message":{"role":"user","content":%q}%s`, text, more)
}

func answers1(id, text string) string {
	return fmt.Sprintf(`"type":"assistant","message":{"id":%q,"stop_reason":"end_turn","usage":{"output_tokens":1},"content":[{"type":"text","text":%q}]}`, id, text)
}

func calls1(id string) string {
	return fmt.Sprintf(`"type":"assistant","message":{"id":%q,"stop_reason":"tool_use","usage":{"output_tokens":1},"content":[{"type":"tool_use","id":%[1]q,"name":"Bash","input":{"command":"make %[1]s"}}]}`, id)
}

const mail1 = "──── From: Build bot (bot) (status) ────\nSubject: done\n────────────────────────────────────────"

const (
	byPeer = `,"origin":{"kind":"peer"},"isMeta":true`
	inPlan = `,"permissionMode":"plan"`
)

func queued1(origin, text string) string {
	return fmt.Sprintf(`"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","prompt":%q,"origin":{"kind":%q}}`, text, origin)
}

func transcript(tb *pipeline.Tables) (string, Session) {
	s := NewRenderer(tb).Session("claude:s", false)
	_, text, _ := strings.Cut(s.Text, editsNote)
	return strings.TrimSpace(text), s
}

// The answer to the user is the last one before a program starts a turn; what follows stands apart, under the same
// location.
func TestAnswerIsNotTakenFromAProgramsTurn(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("is it live?", ""), answers1("1", "not yet"), asks("[U9] publish\n\n[A9] now", byPeer), calls1("2"), answers1("3", "published"), asks("why?", ""), answers1("4", "sorry")))
	want := `[U1] is it live?

[A1] activity: 1 responses · no tool calls recorded
last reply: not yet

[A1, later] In turns started by a program, not by the user (1):
activity: 2 responses · 1 commands/lookups · no edit-tool record
last reply: published
(In them the agent received messages not typed by the user:
- [U9] publish [A9] now)

[U2] why?

[A2] activity: 1 responses · no tool calls recorded
last reply: sorry`
	_, body, _ := strings.Cut(got, "\n\n")
	if body != want {
		t.Errorf("got\n%s\nwant\n%s", body, want)
	}
	if !strings.HasPrefix(got, "Messages not typed by the user came from a program") {
		t.Errorf("the marks are not explained:\n%s", got)
	}
	if a := s.Locs["A1"]; !strings.Contains(a, "not yet") || !strings.Contains(a, "published") || strings.Contains(a, "publish [A9]") {
		t.Errorf("A1 holds the agent's words of both parts and nothing else: %q", a)
	}
	if s.NUser != 2 || len(s.Locs) != 4 {
		t.Errorf("%d requests, locations %v", s.NUser, s.Locs)
	}
}

// What came while the agent worked: the user's words are a request of their own, a program's are shown beside the work.
func TestMessagesReceivedWhileWorking(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("clean up", ""), calls1("1"), queued1("peer", "he said yes"), calls1("2"), queued1("human", "only the cache"), calls1("3"), answers1("4", "done")))
	_, body, _ := strings.Cut(got, "\n\n")
	want := `[U1] clean up

[A1] activity: 2 responses · 2 commands/lookups · no edit-tool record
last reply: (none recorded)

(While it worked on this, the agent received messages not typed by the user:
- he said yes)

[U2] [sent while the agent was working] only the cache

[A2] activity: 2 responses · 1 commands/lookups · no edit-tool record
last reply: done`
	if body != want {
		t.Errorf("got\n%s\nwant\n%s", body, want)
	}
	for k, v := range s.Locs {
		if strings.Contains(v, "he said yes") {
			t.Errorf("%s: a program's words can be cited: %q", k, v)
		}
	}
}

func TestPlanModeAndInterrupt(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("think first", inPlan), calls1("1"), asks("[Request interrupted by user]", ""), asks("ping", byPeer), answers1("2", "pong"), asks("go", "")))
	for _, want := range []string{"[plan mode]: the user sent", "[U1] [plan mode] think first", "(the user interrupted the agent)\n\n[A1, later] In turns", "[U2] go"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if !strings.Contains(s.Locs["A1"], "pong") {
		t.Errorf("A1: %q", s.Locs["A1"])
	}
}

// Before the first request there is no location to name.
func TestProgramTurnBeforeTheFirstRequest(t *testing.T) {
	got, s := transcript(claudeTables(t, asks("[Request interrupted by user]", ""), asks("ping", byPeer), answers1("1", "pong"), asks("go", ""), answers1("2", "done")))
	if strings.Contains(got, "A0") || !strings.Contains(got, "\n\nIn turns started by a program") || len(s.Locs) != 2 {
		t.Errorf("locations %v in\n%s", s.Locs, got)
	}
}

func TestManyMessagesAreShort(t *testing.T) {
	recs := []string{asks("watch it", ""), answers1("0", "ok")}
	for i := range 20 {
		recs = append(recs, asks(fmt.Sprintf("beat %d %s", i, strings.Repeat("x", 3000)), byPeer), answers1(fmt.Sprint("r", i), "nothing"))
	}
	got, _ := transcript(claudeTables(t, recs...))
	if !strings.Contains(got, "(20):") || !strings.Contains(got, "the last 5 of 20:\n- beat 15 ") || len(got) > 4000 {
		t.Errorf("%d bytes:\n%s", len(got), got)
	}
}

// What a sub-agent is told changes nothing the judge reads.
func TestSubAgentsMessagesChangeNothing(t *testing.T) {
	main, sub := convo("a", 0, "U:a 1 U:b"), convo("sub", 1, "2 3")
	sub.Thread.SessionID, sub.Thread.Source = main.Thread.SessionID, logs.Some("subagent")
	sub.Turns = []logs.Turn{{TS: sub.Thread.Start, Kind: "human", Text: "mail", Noted: true}}
	sub.Notes = []logs.Note{{TS: sub.Thread.Start, Kind: logs.NoteProgram, Starts: true}}
	if c := NewCopies(tablesOf(main, sub)).changed; len(c) != 0 {
		t.Errorf("changed: %v", c)
	}
}

func atMinute(m int) string { return fmt.Sprintf(`,"timestamp":"2026-01-15T09:%02d:00Z"`, m) }

// What the log has at one time is taken in the order of the file.
func TestOneTimeInFileOrder(t *testing.T) {
	got, _ := transcript(claudeTables(t, asks("draft a plan", inPlan), answers1("1", "a plan")+atMinute(0), asks("do it", "")+atMinute(0), answers1("2", "zz done")+atMinute(0), asks("ping", byPeer)+atMinute(0), answers1("3", "aa pong")+atMinute(0)))
	_, got, _ = strings.Cut(got, "\n\n")
	want := `[U1] [plan mode] draft a plan

[A1] activity: 1 responses · no tool calls recorded
last reply: a plan

[U2] do it

[A2] activity: 1 responses · no tool calls recorded
last reply: zz done

[A2, later] In turns started by a program, not by the user (1):
activity: 1 responses · no tool calls recorded
last reply: aa pong
(In them the agent received messages not typed by the user:
- ping)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSpotsAtOneTime(t *testing.T) {
	a, b := spot{1, "a", 1}, spot{1, "a", 2}
	if !a.before(b) || b.before(a) || a.before(spot{1, "b", 2}) {
		t.Error("one file's lines have an order at one time, two files' have none")
	}
}

// A Codex message that came in the middle of a task is marked for the judge as Claude Code's are, and the mark is
// explained once. Its judgments from before the mark stand: they read the message, and nothing untrue.
func TestMessageInTheMiddleOfATaskIsMarked(t *testing.T) {
	f := convo("a", 0, "U:a 1 U:b 2 U:c 3")
	f.Turns[1].Midway = true
	f.Turns[2].Midway, f.Turns[2].Text = true, `<send_user_message_question_reply>{"question":"Which one?","answer":"the first"}</send_user_message_question_reply>`
	tb := tablesOf(f)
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

package pipeline

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// claudeLog writes one Claude Code transcript and parses it.
func claudeLog(t *testing.T, id string, lines ...string) *logs.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), id+".jsonl")
	text := strings.ReplaceAll(strings.Join(lines, "\n")+"\n", "SID", id)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := logs.ParseClaude(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func asked(hhmm, text string) string {
	return fmt.Sprintf(`{"type":"user","sessionId":"SID","entrypoint":"cli","timestamp":"2026-01-10T%s:00Z","message":{"role":"user","content":%q},"origin":{"kind":"human"}}`, hhmm, text)
}

// ran is a response that ran a command, and the command's output (with a small picture).
func ran(hhmm, msg, cmd, out string, cached, written int) string {
	png := make([]byte, 24)
	copy(png, "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x03\x20\x00\x00\x02\x58")
	return fmt.Sprintf(`{"type":"assistant","sessionId":"SID","entrypoint":"cli","timestamp":"2026-01-10T%s:10Z","uuid":"u-%[2]s","message":{"id":"%[2]s","model":"claude-opus-5-5","role":"assistant","content":[{"type":"tool_use","id":"t-%[2]s","name":"Bash","input":{"command":%[3]q}}],"usage":{"input_tokens":5,"output_tokens":50,"cache_read_input_tokens":%[5]d,"cache_creation_input_tokens":%[6]d,"cache_creation":{"ephemeral_1h_input_tokens":%[6]d}}}}`+"\n"+
		`{"type":"user","sessionId":"SID","timestamp":"2026-01-10T%[1]s:20Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-%[2]s","content":[{"type":"text","text":%[4]q},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"%[7]s"}}]}]}}`,
		hhmm, msg, cmd, out, cached, written, base64.StdEncoding.EncodeToString(png))
}

// forked are a conversation and a copy of it: both begin with m1 and m2, then each goes on by itself. The copy goes
// on three hours later, when the prompt cache has expired.
func forked(t *testing.T) (*logs.File, *logs.File) {
	head := []string{asked("09:00", "fix it"), ran("09:00", "m1", "make test", "x", 0, 20000), ran("09:01", "m2", "git commit -m a", "[main abc1234] a", 20000, 9000)}
	a := claudeLog(t, "aaaa", append(head[:3:3], asked("09:05", "go on"), ran("09:05", "m3", "make test", "y", 29000, 500))...)
	b := claudeLog(t, "bbbb", append(head[:3:3], asked("12:05", "try another way"), ran("12:05", "n3", "make test", "y", 0, 29500),
		ran("12:06", "n4", "make test", "y", 29500, 500), ran("12:07", "n5", "git commit -m b", "[main def5678] b", 30000, 500))...)
	return a, b
}

func withoutIDs(f *logs.File) *logs.File {
	g := *f
	g.Steps = append([]logs.Step(nil), f.Steps...)
	for i := range g.Steps {
		g.Steps[i].MsgID = ""
	}
	return &g
}

func tables(files ...*logs.File) *Tables {
	tb := FromFiles(files)
	tb.Build()
	return tb
}

// A copied conversation costs only what it added. What it added is measured as if the copied part were its own: the
// cache that expired before its first new response, and the third run of a command the copied part ran first.
func TestCopiedResponsesCountOnce(t *testing.T) {
	a, b := forked(t)
	for name, files := range map[string][]*logs.File{"copy read last": {a, b}, "copy read first": {b, a}} {
		t.Run(name, func(t *testing.T) {
			tb := tables(files...)
			once := map[string]float64{}
			own := map[string]WasteRow{}
			for _, s := range tb.Steps {
				once[s.MsgID] = s.WCost
			}
			want, got := 0.0, 0.0
			for _, c := range once {
				want += c
			}
			for _, w := range tb.Waste {
				got += w.WCost
				own[w.ThreadID+w.step.MsgID] = w
			}
			if len(once) != 6 || len(tb.Waste) != 6 || math.Abs(got-want) > 1e-12 {
				t.Errorf("%d responses cost %v, want the %d different ones: %v", len(tb.Waste), got, len(once), want)
			}
			sum := 0.0
			for _, s := range tb.Sessions {
				sum += s.WCost
				if n := map[string]int{"claude:aaaa": 3, "claude:bbbb": 3}[s.Key]; s.NSteps != n {
					t.Errorf("%s: %d responses, want %d", s.Key, s.NSteps, n)
				}
			}
			if math.Abs(sum-want) > 1e-12 {
				t.Errorf("the sessions cost %v, want %v", sum, want)
			}
			slices.SortFunc(tb.Commits, func(a, b CommitRow) int { return strings.Compare(a.SHA, b.SHA) })
			if len(tb.Commits) != 2 || tb.Commits[0].SessionID.S+tb.Commits[1].SessionID.S != "aaaabbbb" {
				t.Errorf("commits %+v, want the shared one once and the copy's own", tb.Commits)
			}
			// nothing about a response of its own changes by leaving the copies out, but the pictures of the copied
			// part, which are then charged where its own responses carry them (TestCopyPaysForThePicturesItCarries)
			for _, w := range tables(withoutIDs(a), withoutIDs(b)).Waste {
				for k, x := range own {
					if x.ThreadID == w.ThreadID && x.Seq == w.Seq {
						x.step, w.step = nil, nil
						x.Image, x.NImage, w.Image, w.NImage = 0, 0, 0, 0
						if fmt.Sprintf("%+v", x) != fmt.Sprintf("%+v", w) {
							t.Errorf("%s changed:\n%+v\n%+v", k, x, w)
						}
					}
				}
			}
			n3, n4 := own[b.Thread.ThreadID+"n3"], own[b.Thread.ThreadID+"n4"]
			if n3.MissExpiry <= 0 || n4.NRepeat != 1 || n3.NRepeat != 0 {
				t.Errorf("the copy's own responses: expiry %v, repeats %d and %d", n3.MissExpiry, n3.NRepeat, n4.NRepeat)
			}
		})
	}
}

// The owner is a main thread before a sub-agent's, then the thread that started first, then the lower thread id; a
// response without an id is nobody's copy, and a file whose rows are not counted owns nothing.
func TestOwnerOfACopiedResponse(t *testing.T) {
	step := func(ids ...string) (out []logs.Step) {
		for i, id := range ids {
			out = append(out, logs.Step{TS: at(float64(i)), Model: logs.Some("claude-opus-5-5"), Uncached: 10, MsgID: id})
		}
		return out
	}
	file := func(id string, start float64, ids ...string) *logs.File {
		f := thread("claude", id, step(ids...)...)
		f.Thread.Start = at(start)
		return f
	}
	agent, lost := file("agent-1", 0, "1", "2"), file("a", 0, "1", "2")
	agent.Thread.Source, lost.Thread.SessionID = logs.Some("subagent"), logs.NS{}
	for _, c := range []struct {
		name  string
		files []*logs.File
		want  string
	}{
		{"earlier start", []*logs.File{file("a", 5, "1", "2"), file("b", 0, "1", "2")}, "b:0 b:1"},
		{"same start", []*logs.File{file("b", 0, "1", "2"), file("a", 0, "1", "2")}, "a:0 a:1"},
		{"no id", []*logs.File{file("a", 0, "", "2"), file("b", 0, "", "2")}, "a:0 a:1 b:0"},
		{"not at the start", []*logs.File{file("b", 1, "2", "3"), file("a", 0, "1", "2")}, "a:0 a:1 b:1"},
		{"a sub-agent's file that repeats its parent", []*logs.File{agent, file("b", 0, "1", "2", "3")}, "b:0 b:1 b:2"},
		{"a file without a session id", []*logs.File{lost, file("b", 0, "1", "2")}, "b:0 b:1"},
		{"three files", []*logs.File{file("c", 0, "1", "2", "4"), file("b", 0, "1", "3"), file("a", 0, "1")}, "a:0 b:1 c:1 c:2"},
	} {
		var got []string
		for _, w := range tables(c.files...).Waste { // by thread, then response
			got = append(got, fmt.Sprintf("%s:%d", w.ThreadID, w.Seq))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
	}
}

// A conversation that ends where its copy goes on is held whole by it and left out of the reports: the shared
// responses cost in the longer one, whichever has the lower id.
func TestLongerCopyOwnsSharedResponses(t *testing.T) {
	head := []string{asked("09:00", "fix it"), ran("09:00", "m1", "make test", "x", 0, 20000)}
	short := claudeLog(t, "aaaa", head...)
	long := claudeLog(t, "bbbb", append(head[:2:2], asked("09:05", "go on"), ran("09:05", "m2", "make lint", "y", 20000, 500))...)
	titled := claudeLog(t, "bbbb", `{"type":"custom-title","customTitle":"x","sessionId":"bbbb"}`, head[0], head[1], asked("09:05", "go on"), ran("09:05", "m2", "make lint", "y", 20000, 500)) // the same on other lines
	for _, files := range [][]*logs.File{{short, long}, {long, short}, {short, titled}} {
		n := map[string]int{}
		for _, w := range tables(files...).Waste {
			n[w.Key]++
		}
		if n["claude:aaaa"] != 0 || n["claude:bbbb"] != 2 {
			t.Errorf("responses counted: %v, want both in the longer one", n)
		}
	}
}

// A session whose conversation has something the longer one does not is not held by it, and keeps what it owns: a request
// without a response, or a response without an id. A sub-agent's response is no part of the conversation; it still counts.
func TestShorterCopyWithSomethingOfItsOwn(t *testing.T) {
	step := func(min float64, id string) logs.Step {
		return logs.Step{TS: at(min), Model: logs.Some("claude-opus-5-5"), Uncached: 10, MsgID: id}
	}
	turn := logs.Turn{TS: at(0), Kind: "human", Text: "Fix the typo."}
	for name, c := range map[string]struct {
		change func(short *logs.File) []*logs.File
		owner  string
	}{
		"nothing": {func(*logs.File) []*logs.File { return nil }, "b"},
		"a request": {func(f *logs.File) []*logs.File {
			f.Turns = append(f.Turns, logs.Turn{TS: at(3), Kind: "human", Text: "And this?"})
			return nil
		}, "a"},
		"a sub-agent's response": {func(*logs.File) []*logs.File {
			sub := thread("claude", "agent-1", step(1, "s1"))
			sub.Thread.Source, sub.Thread.SessionID = logs.Some("subagent"), logs.Some("a")
			return []*logs.File{sub}
		}, "b"},
		"a response without an id": {func(f *logs.File) []*logs.File {
			f.Steps = append(f.Steps, logs.Step{Seq: 1, TS: at(1), Model: logs.Some("claude-opus-5-5"), Uncached: 10})
			return nil
		}, "a"},
	} {
		short, long := thread("claude", "a", step(0, "m1")), thread("claude", "b", step(0, "m1"), step(5, "m2"))
		short.Turns, long.Turns = []logs.Turn{turn}, []logs.Turn{turn, {TS: at(5), Kind: "human", Text: "Go on."}}
		counted := map[string]bool{}
		for _, w := range tables(append(c.change(short), short, long)...).Waste {
			counted[w.step.MsgID] = true
			if w.step.MsgID == "m1" && w.ThreadID != c.owner {
				t.Errorf("%s: the shared response is %s's, want %s's", name, w.ThreadID, c.owner)
			}
		}
		if name == "a sub-agent's response" && !counted["s1"] {
			t.Errorf("%s is not counted", name)
		}
	}
}

// What goes on is another session, not a second file of the same one; and its first response need not be shared.
func TestEndedEarly(t *testing.T) {
	file := func(session, id string, ids ...string) *logs.File {
		f := &logs.File{Thread: logs.Thread{Tool: "claude", ThreadID: id, SessionID: logs.Some(session), Source: logs.Some("user")}}
		f.Turns = []logs.Turn{{TS: at(0), Kind: "human", Text: "Fix the typo."}}
		for _, m := range ids {
			f.Steps = append(f.Steps, logs.Step{MsgID: m})
		}
		return f
	}
	if got := endedEarly([]*logs.File{file("a", "a1", "m1"), file("a", "a2", "m1", "m2"), file("b", "b", "m1", "m3")}); len(got) != 0 {
		t.Errorf("two files of one session: %v", got)
	}
	if got := endedEarly([]*logs.File{file("a", "a", "m2"), file("b", "b", "m1", "m2", "m3")}); !got["a"] || got["b"] {
		t.Errorf("another first response: %v", got)
	}
}

// A picture of the shared part is sent again by each copy's own responses, which pay for that; what the shared responses
// sent again is the owner's.
func TestCopyPaysForThePicturesItCarries(t *testing.T) {
	step := func(min float64, id string) logs.Step {
		return logs.Step{TS: at(min), Model: logs.Some("claude-opus-5-5"), Cached: 20000 + int64(min), MsgID: id}
	}
	file := func(id string, own ...logs.Step) *logs.File { // the picture is first read at m2 and carried by m3 and the rest
		f := thread("claude", id, append([]logs.Step{{TS: at(0), Model: logs.Some("claude-opus-5-5"), Uncached: 100, MsgID: "m1"}, step(1, "m2"), step(2, "m3")}, own...)...)
		f.Images = []logs.Image{{TS: at(0.5), Step: 0, W: 1000, H: 1000}}
		return f
	}
	a, b := file("a", step(3, "a4")), file("b", step(5, "b4"), step(6, "b5"))
	tb := tables(a, b)
	once, got := 1296*tb.Steps[1].PRead/1e6, map[string]float64{}
	for _, w := range tb.Waste {
		if w.Image > 0 {
			got[fmt.Sprintf("%s:%d x%d", w.ThreadID, w.Seq, w.NImage)] = math.Round(w.Image/once*1e6) / 1e6
		}
	}
	if len(got) != 2 || got["a:1 x1"] != 2 || got["b:3 x1"] != 2 {
		t.Errorf("sent again, by response: %v, want twice by a (m3 and its own) and twice by b's own", got)
	}
}

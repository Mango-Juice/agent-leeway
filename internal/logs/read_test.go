package logs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func TestReadLinesLongCRLFPartialInvalid(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("가", 3_000_000) // 9 MB line: a fixed-size scanner would fail here
	body := `{"a":1}` + "\r\n" + `{"t":"` + big + `"}` + "\n" + "[1]\n" + "not json\n" + "\n" + `{"b":"x` + "\xff" + `y"}` + "\n" + `{"partial":`
	p := filepath.Join(dir, "x.jsonl")
	writeFile(t, p, []byte(body))
	var st Stats
	var got []py.Value
	if err := ReadLines(p, &st, func(v py.Value) { got = append(got, v) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 { // {"a"}, {"t"}, {"b"}
		t.Fatalf("got %d values", len(got))
	}
	if py.Len(got[1].Get("t").S) != 3_000_000 {
		t.Errorf("long line: %d code points", py.Len(got[1].Get("t").S))
	}
	if got[2].Get("b").S != "x�y" {
		t.Errorf("invalid UTF-8 should become U+FFFD: %q", got[2].Get("b").S)
	}
	if st.Broken != 2 || st.Blank != 1 || st.NotObject != 1 {
		t.Errorf("stats %+v", st)
	}
}

func TestZstdAndTwins(t *testing.T) {
	dir := t.TempDir()
	plain := []byte(`{"timestamp":"2026-01-01T00:00:00Z","type":"session_meta","payload":{"id":"x"}}` + "\n")
	z := zst(t, plain)
	writeFile(t, filepath.Join(dir, "s", "2026", "rollout-a.jsonl.zst"), z)
	writeFile(t, filepath.Join(dir, "s", "2026", "rollout-b.jsonl"), plain)
	writeFile(t, filepath.Join(dir, "s", "2026", "rollout-b.jsonl.zst"), z)
	writeFile(t, filepath.Join(dir, "s", ".hidden", "rollout-c.jsonl"), plain)
	writeFile(t, filepath.Join(dir, "arch", "rollout-a.jsonl"), plain) // already seen in sessions
	writeFile(t, filepath.Join(dir, "arch", "rollout-d.jsonl"), plain)
	srcs := Discover(Discovery{CodexDirs: []string{filepath.Join(dir, "s"), filepath.Join(dir, "arch")}})
	var names []string
	for _, s := range srcs {
		names = append(names, filepath.Base(s.Path))
	}
	if strings.Join(names, ",") != "rollout-a.jsonl.zst,rollout-b.jsonl,rollout-d.jsonl" {
		t.Fatalf("discovered %v", names)
	}
	var st Stats
	n := 0
	if err := ReadLines(srcs[0].Path, &st, func(py.Value) { n++ }); err != nil || n != 1 {
		t.Fatalf("zstd read: %v %d", err, n)
	}
}

// A Codex thread that goes on in other files is read whole when one of them is recent enough; no other old file is.
func TestCodexThreadIsReadWhole(t *testing.T) {
	const a, b, own = "01a00000-0000-7000-8000-00000000000a", "01a00000-0000-7000-8000-00000000000b", "01a00000-0000-7000-8000-0000000000ff"
	dir := t.TempDir()
	old, now := time.Unix(1_700_000_000, 0), time.Unix(1_760_000_000, 0)
	for name, at := range map[string]time.Time{"rollout-2026-01-01T00-00-00-" + a: old, "rollout-2026-01-02T00-00-00-" + a + "_" + own: now,
		"rollout-2026-01-03T00-00-00-" + b: old, "rollout-old": old, "rollout-recent": now} {
		p := filepath.Join(dir, name+".jsonl")
		writeFile(t, p, []byte("{}\n"))
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, s := range Discover(Discovery{CodexDirs: []string{dir}, SinceEpoch: 1_750_000_000}) {
		got = append(got, strings.TrimSuffix(filepath.Base(s.Path), ".jsonl"))
	}
	if want := "rollout-2026-01-01T00-00-00-" + a + " rollout-2026-01-02T00-00-00-" + a + "_" + own + " rollout-recent"; strings.Join(got, " ") != want {
		t.Errorf("read %v", got)
	}
}

func TestParseTime(t *testing.T) {
	cases := map[string]int64{
		"2026-01-10T09:00:00Z":           1768035600e9,
		"2026-01-10T09:00:00.5Z":         1768035600e9 + 5e8,
		"2026-01-10T09:00:00.5z":         1768035600e9 + 5e8,
		"2026-01-10T18:00:00+09:00":      1768035600e9,
		"2026-01-10T09:00:00":            1768035600e9,
		"2026-01-10T09:00:00.123456789Z": 1768035600e9 + 123456789,
		"garbage":                        NaT,
		"2026-02-30T00:00:00Z":           NaT,
	}
	for s, want := range cases {
		if got := ParseTime(s); got != want {
			t.Errorf("ParseTime(%q) = %d, want %d", s, got, want)
		}
	}
}

// Long paths (over 260 characters), non-ASCII names and spaces are read on every OS.
func TestLongNonASCIIPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "사용자 Ünïcode name", ".claude", "projects")
	deep := root
	for range 12 {
		deep = filepath.Join(deep, "a folder with spaces and 한글 "+strings.Repeat("x", 12))
	}
	p := filepath.Join(deep, "s.jsonl")
	writeFile(t, p, []byte(user("hi there")+"\r\n"))
	if len(p) < 300 {
		t.Fatalf("path is only %d characters", len(p))
	}
	srcs := Discover(Discovery{ClaudeDir: root})
	if len(srcs) != 1 {
		t.Fatalf("found %d files", len(srcs))
	}
	if f := parse(t, ParseClaude, srcs[0].Path); len(f.Turns) != 1 || f.Turns[0].Text != "hi there" {
		t.Fatalf("%+v", f)
	}
}

func TestOversizedLineAndHugeNumbersAreContained(t *testing.T) {
	old := MaxLine
	MaxLine = 1 << 20
	defer func() { MaxLine = old }()
	p := filepath.Join(t.TempDir(), "x.jsonl")
	writeFile(t, p, []byte(`{"a":1}`+"\n"+`{"t":"`+strings.Repeat("x", 3<<20)+`"}`+"\n"+`{"b":2}`+"\n"))
	var st Stats
	n := 0
	if err := ReadLines(p, &st, func(py.Value) { n++ }); err != nil || n != 2 || st.Broken != 1 {
		t.Fatalf("n %d broken %d err %v", n, st.Broken, err)
	}
	if v, _ := py.Loads(`1e30`); tokenCount(v) != maxTokens {
		t.Errorf("1e30 -> %d", tokenCount(v))
	}
	if v, _ := py.Loads(`-1e30`); tokenCount(v) > 0 {
		t.Error("negative clamp")
	}
}

// The unknown record types are listed by tool (Claude Code, Codex, Antigravity CLI, then others), then by type,
// whatever order they were met in.
func TestUnknownKindsOrder(t *testing.T) {
	want := []string{"claude:a", "claude:b", "codex:mystery_record", "agy:NEW_STEP_KIND", "agy:z", "zzz:x"}
	for i := range 50 {
		var s Stats
		for _, k := range []string{"zzz:x", "agy:z", "codex:mystery_record", "claude:b", "agy:NEW_STEP_KIND", "claude:a"} {
			s.unknown(k)
		}
		var all Stats
		all.Add(s)
		if got := all.UnknownKinds(); !slices.Equal(got, want) {
			t.Fatalf("run %d: %v", i, got)
		}
	}
}

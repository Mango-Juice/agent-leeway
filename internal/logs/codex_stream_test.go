package logs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// counts is what a Codex file gives: steps, turns, events, broken and blank lines, lines that are no object, unknown
// kinds, token_usage_records without a token_count.
type counts [8]int

func countsOf(f *File) counts {
	st := f.Stats
	return counts{len(f.Steps), len(f.Turns), len(f.Events), st.Broken, st.Blank, st.NotObject, len(st.Unknown), st.UsageOnlyNew}
}

// Odd files, plain and compressed: broken, blank and invalid lines, a value that is not an object, an empty file, a
// last line cut or without its newline, an oversized line, an unknown record type, a broken .zst, a .zst cut short;
// a file whose own session_meta starts its history at an ordinal (the cache events before it are the parent's and
// left out, which only the first pass can know); token_count with and without token_usage_record.
func TestCodexOddFiles(t *testing.T) {
	text := func(records ...string) string { return strings.Join(records, "\n") + "\n" }
	good := text(codexMeta(codexID, ""), codexModel("gpt-6.2-astra"), codexAsks("fix it"), codexUsage(10, 10))
	usage := codexRec("token_usage_record", `{"input_tokens":5}`)
	long := text(codexOutputOf("c", js(strings.Repeat("x", 6<<20))))
	own := text(at(1, codexModel("a")), at(2, codexModel("b")), at(3, codexMeta(codexID, `,"subagent_history_start_ordinal":4`)),
		at(4, codexModel("c")), at(5, codexModel("d")), at(6, codexModel("e")))
	old := MaxLine
	defer func() { MaxLine = old }()
	for _, c := range []struct {
		name, body string
		want       counts
		max        int
	}{
		{"empty", "", counts{}, 0},
		{"good", good, counts{1, 1, 0, 0, 0, 0, 0, 0}, 0},
		{"broken lines", good + "{not json\n\n   \n[1,2]\n\"text\"\n" + `{"type":"brand_new_kind","payload":{}}` + "\n", counts{1, 1, 0, 1, 2, 2, 1, 0}, 0},
		{"cut", good + `{"timestamp":"2026-11-20T10:00:05Z","type":"event_msg","payload":{"type":"tok`, counts{1, 1, 0, 1, 0, 0, 0, 0}, 0},
		{"crlf", strings.ReplaceAll(good, "\n", "\r\n"), counts{1, 1, 0, 0, 0, 0, 0, 0}, 0},
		{"a long line", good + long + good, counts{1, 2, 0, 0, 0, 0, 0, 0}, 0},
		{"an oversized line", good + long + good, counts{1, 2, 0, 1, 0, 0, 0, 0}, 1 << 20},
		{"no final newline", strings.TrimSuffix(good, "\n"), counts{1, 1, 0, 0, 0, 0, 0, 0}, 0},
		{"its own history", own, counts{0, 0, 2, 0, 0, 0, 0, 0}, 0},
		{"both kinds of usage", text(usage, codexUsage(10, 10)), counts{1, 0, 0, 0, 0, 0, 0, 0}, 0},
		{"usage records only", text(usage), counts{0, 0, 0, 0, 0, 0, 0, 1}, 0},
	} {
		MaxLine = old
		if c.max > 0 {
			MaxLine = c.max
		}
		p := filepath.Join(t.TempDir(), codexName)
		writeFile(t, p, []byte(c.body))
		writeFile(t, p+".zst", zst(t, []byte(c.body)))
		for _, q := range []string{p, p + ".zst"} {
			if f, err := ParseCodex(q); err != nil || countsOf(f) != c.want {
				t.Errorf("%s%s: %v %v, want %v", c.name, filepath.Ext(q), err, f, c.want)
			}
		}
	}
	full := zst(t, []byte(good))
	for _, b := range [][]byte{[]byte("not zstd at all"), full[:len(full)-7]} {
		p := filepath.Join(t.TempDir(), codexName+".zst")
		writeFile(t, p, b)
		if _, err := ParseCodex(p); err == nil {
			t.Error("a broken .zst was read")
		}
	}
}

// A session being written grows between the two passes: the second pass stops where the first did, so the result
// is the file as the first pass saw it (a cut last line included). Both passes read the same open file, so a file
// moved, deleted or replaced by name in between reads as it was. A file rewritten in place with other content is
// read again; rewritten every time, it is an error, never a mix of two contents.
func TestCodexStreamFileChanges(t *testing.T) {
	dir := t.TempDir()
	line := func(ts, text string) string {
		return `{"timestamp":"` + ts + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + text + `"}]}}` + "\n"
	}
	head := `{"timestamp":"2026-11-20T10:00:00Z","type":"session_meta","payload":{"id":"thread-g","cwd":"/w","source":"cli"}}` + "\n" + line("2026-11-20T10:00:01Z", "one") // privacy-ok: made-up path
	cut := `{"timestamp":"2026-11-20T10:00:02Z","type":"response_item","payload":{"type":"mess`
	for _, ext := range []string{".jsonl", ".jsonl.zst"} {
		p := filepath.Join(dir, "rollout-2026-11-20T10-00-00-thread-g"+ext)
		enc := func(s string) []byte {
			if ext == ".jsonl" {
				return []byte(s)
			}
			return zst(t, []byte(s))
		}
		byName := func(s string) { // a new file under the same name
			tmp := p + ".tmp"
			_ = os.WriteFile(tmp, enc(s), 0o600)
			_ = os.Rename(tmp, p)
		}
		parsed := func(q string) *File { // the file as it is, undisturbed
			f, err := ParseCodex(q)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
		inPlace := func(s string) { _ = os.WriteFile(p, enc(s), 0o600) } // truncated and rewritten, same file
		run := func(name string, start string, between func(), want *File) {
			t.Helper()
			byName(start)
			if want == nil {
				want = parsed(p)
			}
			betweenPasses = func(string) { between() }
			got, err := ParseCodex(p)
			betweenPasses = nil
			if err != nil || got == nil {
				t.Errorf("%s %s: %v", ext, name, err)
				return
			}
			got.Thread.File = want.Thread.File
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: %d turns, want %d", ext, name, len(got.Turns), len(want.Turns))
			}
		}
		if ext == ".jsonl" { // grows: appended to, as Codex writes a session
			run("grown", head+cut, func() {
				f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
				f.WriteString(`sage","role":"user","content":[{"type":"input_text","text":"two"}]}}` + "\n" + line("2026-11-20T10:00:03Z", "three"))
				f.Close()
			}, nil)
		}
		run("replaced by name", head, func() {
			byName(strings.Replace(head, `"text":"one"`, `"text":"uno"`, 1) + line("2026-11-20T10:00:04Z", "other"))
		}, nil)
		run("moved away", head, func() { _ = os.Rename(p, p+".moved") }, nil)
		run("deleted", head, func() { _ = os.Remove(p) }, nil)
		// rewritten in place once, longer, as long or shorter: read again, the result is the new content
		uno := strings.Replace(head, `"text":"one"`, `"text":"uno"`, 1)
		for _, next := range []string{uno + line("2026-11-20T10:00:04Z", "other"), uno, head[:len(head)/2] + "\n"} {
			byName(next)
			want := parsed(p)
			calls := 0
			run("rewritten in place", head, func() {
				if calls++; calls == 1 {
					inPlace(next)
				}
			}, want)
		}
		// rewritten in place at every read: an error
		byName(head)
		n := 0
		betweenPasses = func(string) { n++; inPlace(strings.Replace(head, `"one"`, `"`+strings.Repeat("z", n)+`"`, 1)) }
		_, err := ParseCodex(p)
		betweenPasses = nil
		if !errors.Is(err, errChanged) {
			t.Errorf("%s rewritten always: %v", ext, err)
		}
	}
}

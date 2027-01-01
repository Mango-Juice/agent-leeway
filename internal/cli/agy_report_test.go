package cli

import (
	"encoding/binary"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
)

// The report counts Antigravity CLI sessions as a third tool when its logs are read: judged results (agy's own
// judge) are shown after Claude Code and Codex, the unjudged line names agy, and a report for agy alone says what it
// read.
func TestAgyReport(t *testing.T) {
	agyEnv(t)
	if _, _, term := reportOf(t); !strings.Contains(term, "Antigravity CLI") || !strings.Contains(term, "agent-leeway drift --dry-run --since 30d") {
		t.Fatalf("report before judging: %s", term)
	}
	mustRun(t, "drift", "--tool", "all", "--yes", "--no-grouping", "--model", "agy=agy")
	md, _, term := reportOf(t)
	c, a := strings.Index(flat(term), "Claude Code · judged by"), strings.Index(flat(term), "Antigravity CLI · judged by Gemini 4 Neon Medium")
	if c < 0 || a < c || strings.Contains(term, "not validated") {
		t.Errorf("judge lines: %s", term)
	}
	for _, note := range []string{"Claude Code, Codex and Antigravity CLI logs on this computer", "for Antigravity CLI sessions the judge chosen for them (agy itself", "Each judge is calibrated differently"} {
		if !strings.Contains(md, note) {
			t.Errorf("no %q in the method notes", note)
		}
	}
	md, _, js := reportOf(t, "--tool", "agy", "--json")
	if !strings.Contains(js, `"agy": {`) || strings.Contains(js, `"claude"`) || !strings.Contains(md, "Antigravity CLI logs on this computer") || !strings.Contains(md, "Antigravity CLI · judged by Gemini 4 Neon Medium") {
		t.Errorf("--tool agy: %s\n%s", js, md)
	}
}

// The report asked for Antigravity CLI sessions ends with the question of which way to check them, and its JSON
// says the judging is off; with a judge chosen it says which, and the question is the usual one. A report for
// Claude Code keeps its usual question and has no agy_judge field.
func TestAgyOffReport(t *testing.T) {
	agyEnv(t)
	type js struct {
		AgyJudge string `json:"agy_judge"`
		Last     string `json:"message_last"`
	}
	get := func(args ...string) js {
		t.Helper()
		out, _ := mustRun(t, append([]string{"report", "--out", t.TempDir(), "--json"}, args...)...)
		var v js
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := get("--tool", "agy"); v.AgyJudge != "off" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_agy_off"]) {
		t.Errorf("--tool agy: %+v", v)
	}
	if v := get("--tool", "agy", "--lang", "ko"); !strings.HasPrefix(v.Last, messages.Story["ko"]["ask_agy_off"]) {
		t.Errorf("--tool agy ko: %+v", v)
	}
	if v := get("--tool", "agy", "--model", "agy=claude"); v.AgyJudge != "claude" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool agy, agy=claude: %+v", v)
	}
	writeSettings(t, `{"judge": {"agy": "agy"}}`)
	if v := get("--tool", "agy"); v.AgyJudge != "agy" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool agy, settings agy: %+v", v)
	}
	writeSettings(t, "{}")
	if v := get("--tool", "claude"); v.AgyJudge != "" || !strings.HasPrefix(v.Last, messages.Story["en"]["ask_none"]) {
		t.Errorf("--tool claude: %+v", v)
	}
}

// The report's card for Antigravity CLI sessions not checked yet: with judging off it shows the command that
// chooses a way (--model agy=claude, or agy=codex, agy=agy) in the terminal summary, the Markdown and the HTML;
// with a judge chosen in settings.json it shows the usual command. `--model agy=` names no model: off in the JSON.
func TestAgyOffReportCard(t *testing.T) {
	agyEnv(t)
	card := func(lang string) map[string]string {
		t.Helper()
		md, html, term := reportOf(t, "--tool", "agy", "--lang", lang)
		return map[string]string{"terminal": flat(term), "markdown": md, "html": noSpans(html)}
	}
	want := map[string]string{"en": "(or agy=codex, agy=agy)", "ko": "(또는 agy=codex, agy=agy)"}
	for _, lang := range []string{"en", "ko"} {
		for name, s := range card(lang) {
			if !strings.Contains(s, "agent-leeway drift --tool agy --since 30d --model agy=claude") || !strings.Contains(s, want[lang]) {
				t.Errorf("%s %s: no command choosing a way", lang, name)
			}
		}
	}
	agyOptIn(t)
	for name, s := range card("en") {
		if strings.Contains(s, "--model agy=claude") || !strings.Contains(s, "agent-leeway drift --tool agy --since 30d") ||
			!strings.Contains(s, "it shows what it would send and asks first") {
			t.Errorf("chosen in settings, %s: not the usual command", name)
		}
	}
	writeSettings(t, "{}")
	out, _, _ := run(t, "report", "--tool", "agy", "--out", t.TempDir(), "--json", "--model", "agy=")
	if !strings.Contains(out, `"agy_judge": "off"`) {
		t.Errorf("--model agy=: %s", out)
	}
}

// agySetupFixture writes the fixture conversation with the workspace agy stored for it (its conversation database)
// set to a real folder of the test, and that folder's rule files: a GEMINI.md past 24,000 bytes and, in
// .agents/rules/, one rule agy drops beside one it loads. Its commands ran in a subfolder, src/, whose own GEMINI.md
// and rules agy never reads: they must not be read either. Every file carries a marker that must never reach a
// report or the cache.
const agySetupMark = "RULE-TEXT-MARK-51c2"

func agySetupFixture(t *testing.T, bad bool) (proj string) {
	t.Helper()
	root := t.TempDir()
	proj = filepath.Join(root, "trail-planner")
	brain := filepath.Join(root, "brain")
	p := copyFixture(t, brain, fixConv)
	writeFile(t, p, strings.ReplaceAll(readFile(t, p), `"CommandLine":"pytest -q"`, `"CommandLine":"pytest -q","Cwd":"`+filepath.ToSlash(filepath.Join(proj, "src"))+`"`))
	t.Setenv("LEEWAY_AGY_DIR", brain)
	agyStoredWorkspace(t, root, fixConv, proj)
	files := map[string]string{
		"GEMINI.md":                  agySetupMark + "\n" + lines100(90),
		"src/GEMINI.md":              lines100(400),
		"src/.agents/rules/other.md": "# not read\n",
		".agents/rules/ok.md":        "---\ntrigger: always_on\n---\n" + agySetupMark + "\n",
		".agents/rules/README.md":    "# " + agySetupMark + "\n",
	}
	if bad {
		files["GEMINI.md"] = agySetupMark + "\n" + lines100(270)
		files[".agents/rules/style.md"] = "# Style " + agySetupMark + "\n"
	}
	for name, text := range files {
		writeFile(t, filepath.Join(proj, filepath.FromSlash(name)), text)
	}
	return proj
}

// lines100 is n lines of 100 bytes.
func lines100(n int) string { return strings.Repeat(strings.Repeat("x", 99)+"\n", n) }

// agyStoredWorkspace writes a conversation database holding the workspace's file URI the way agy stores it (the
// first field of the first workspace entry and field 7 of the conversation's metadata record).
func agyStoredWorkspace(t *testing.T, root, conv, ws string) {
	t.Helper()
	s := filepath.ToSlash(ws)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	uri := "file://" + (&url.URL{Path: s}).EscapedPath()
	field := func(tag byte, s string) string {
		return string(binary.AppendUvarint([]byte{tag}, uint64(len(s)))) + s
	}
	writeFile(t, filepath.Join(root, "conversations", conv+".db"), "SQLite format 3\x00…"+field(0x0a, field(0x0a, uri)+field(0x12, uri))+field(0x3a, uri)+"…")
}

// The Antigravity CLI rows end to end: over the line, the size and format rows and their fixes, in en and ko, in the
// Markdown, the HTML, the terminal and --json; within it, the quiet rows and no fix. No rule text reaches the
// reports, the terminal or the cache.
func TestAgySetupRows(t *testing.T) {
	tmp := fixtureEnv(t)
	agySetupFixture(t, true)
	want := map[string][]string{
		"en": {"Antigravity CLI · Rule file size", "GEMINI.md: 27,020+ bytes", "Antigravity CLI · Rule file format", "1 of 2 checked not read", "Not loaded",
			"The Antigravity CLI rows count the files as they are now", "Bring GEMINI.md under 24,000 bytes", "Put a trigger at the top of the rule file",
			"Not loaded: .agents/rules/style.md.", "https://antigravity.google/docs/rules.md"},
		"ko": {"Antigravity CLI · 규칙 파일 크기", "GEMINI.md 27,020바이트 이상", "Antigravity CLI · 규칙 파일 형식", "확인한 2개 중 1개가 읽히지 않음", "읽히지 않음",
			"Antigravity CLI 줄은 로그가 아니라", "GEMINI.md를 24,000바이트 아래로 줄이세요", "규칙 파일 맨 위에 trigger를 적으세요",
			"읽히지 않는 파일: .agents/rules/style.md.", "확인한 규칙 파일 2개 중 1개, "},
	}
	for _, lang := range []string{"en", "ko"} {
		md, html, term := reportOf(t, "--tool", "agy", "--lang", lang)
		if strings.Contains(md+html, "src/") || strings.Contains(md+html, "other.md") {
			t.Errorf("%s: a subfolder of the workspace was read", lang)
		}
		if strings.Contains(md+html+term, " KB") {
			t.Errorf("%s: a size in KB (it shows in bytes, as the 24,000-byte line does)", lang)
		}
		if strings.Contains(html, `href="#f-setup-rulefmt-agy"`) {
			t.Errorf("%s: the row links to a card that is among the first three fixes", lang)
		}
		for _, w := range want[lang] {
			if !strings.Contains(md, w) && !strings.Contains(html, w) {
				t.Errorf("%s: missing %q", lang, w)
			}
		}
		if lang == "ko" {
			block := html[strings.Index(html, `id="setup"`):]
			block = block[:strings.Index(block, "</ul></div>")]
			if !strings.Contains(html, "리포트를 만들 때 파일에서 센 값") || harsh(block) {
				t.Errorf("ko: badge or words")
			}
		}
		if !strings.Contains(term, map[string]string{"en": "1 rule file is not read", "ko": "규칙 파일 1개가 읽히지 않음"}[lang]) &&
			!strings.Contains(term, map[string]string{"en": "the last 3,020+ bytes of GEMINI.md are not read", "ko": "GEMINI.md의 끝부분 3,020바이트 이상이 읽히지 않음"}[lang]) {
			t.Errorf("%s: terminal has no setup fix: %s", lang, term)
		}
		for name, s := range map[string]string{"md": md, "html": html, "terminal": term} {
			if strings.Contains(s, agySetupMark) {
				t.Errorf("%s %s: rule text in the output", lang, name)
			}
		}
	}
	if md, _, js := reportOf(t, "--tool", "agy", "--json"); !strings.Contains(md, "Rule file format") || strings.Contains(js, agySetupMark) {
		t.Errorf("--json: %s", js)
	}
	_ = filepath.Walk(tmp, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || strings.Contains(p, "trail-planner") {
			return nil
		}
		if b, _ := os.ReadFile(p); strings.Contains(string(b), agySetupMark) {
			t.Errorf("rule text in %s", p)
		}
		return nil
	})
}

func TestAgySetupWithin(t *testing.T) {
	fixtureEnv(t)
	agySetupFixture(t, false)
	md, html, _ := reportOf(t, "--tool", "agy", "--lang", "ko")
	for _, w := range []string{"가장 큰 파일 9,020바이트 이상 (GEMINI.md)", "확인한 1개 읽힘", "한도 안", "모두 읽힘", "맨 위에 trigger 줄이 있음"} {
		if !strings.Contains(md, w) {
			t.Errorf("missing %q", w)
		}
	}
	if strings.Contains(html, "f-setup-rulefmt") || strings.Contains(html, "f-setup-rulesize") || strings.Contains(md, "읽히지 않음") {
		t.Error("a fix within the line")
	}
}

// No row without agy sessions in the report: "agy": false (the logs are not read), --tool claude, and a home with
// rule files but no agy logs. The personal files under ~/.gemini are not read either.
func TestAgySetupOff(t *testing.T) {
	fixtureEnv(t)
	agySetupFixture(t, true)
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".gemini", "config", "rules", "bad.md"), "# no frontmatter\n")
	check := func(name string, args ...string) {
		t.Helper()
		md, html, _ := reportOf(t, args...)
		if strings.Contains(md+html, "Rule file format") || strings.Contains(md+html, "Rule file size") || strings.Contains(md+html, "now, not the logs") {
			t.Errorf("%s: agy setup rows", name)
		}
	}
	check("--tool claude", "--tool", "claude")
	t.Setenv("LEEWAY_AGY_DIR", "")
	writeSettings(t, `{"agy": false}`)
	check(`"agy": false`)
	writeSettings(t, `{}`)
	check("no agy logs")
}

// Only the workspace agy stored counts: without it a project has no rows of its own, though the folder its commands
// ran in is known.
func TestAgySetupNeedsStoredWorkspace(t *testing.T) {
	fixtureEnv(t)
	agySetupFixture(t, true)
	if err := os.RemoveAll(filepath.Join(filepath.Dir(os.Getenv("LEEWAY_AGY_DIR")), "conversations")); err != nil {
		t.Fatal(err)
	}
	if md, _, _ := reportOf(t, "--tool", "agy"); strings.Contains(md, "Rule file format") || strings.Contains(md, "Rule file size") {
		t.Error("rows without a stored workspace")
	}
}

// A project's folder is the workspace agy stored for its newest session that has one, however many newer ones have none
// (as privacy says), and for the session itself, not for a sub-agent that sorts before it; it is read from the database
// beside the session's own folder, also in an Orca home. A project with none known has no rows.
func TestAgySetupWorkspace(t *testing.T) {
	fixtureEnv(t)
	root := t.TempDir()
	proj, other := filepath.Join(root, "p"), filepath.Join(root, "other")
	for _, d := range []string{proj, other} {
		writeFile(t, filepath.Join(d, ".git", "HEAD"), "")
	}
	writeFile(t, filepath.Join(proj, "GEMINI.md"), lines100(300))
	home := filepath.Dir(orcaBrain(orcaHome1))
	agyStoredWorkspace(t, home, "a-child", other)
	agyStoredWorkspace(t, home, "c4", proj) // only the oldest of four sessions has one
	tb := &pipeline.Tables{}
	var chosen []drift.Selected
	for _, c := range []string{"a-child", "c1", "c2", "c3", "c4", "q1"} { // newest first; q is another project
		session := c
		if c == "a-child" {
			session = "c4"
		} else {
			chosen = append(chosen, drift.Selected{Key: "agy:" + c, Tool: "agy", Project: c[:1]})
		}
		tb.Threads = append(tb.Threads, logs.Thread{Tool: "agy", ThreadID: c, SessionID: logs.Some(session), File: agyTranscript(filepath.Join(home, "brain"), c)})
	}
	items := agySetup(tb, chosen, time.Now())
	if len(items) != 1 || items[0].Kind != "rulesize" || items[0].Project != "c" || items[0].N != 30000 {
		t.Fatalf("rows: %+v", items)
	}
}

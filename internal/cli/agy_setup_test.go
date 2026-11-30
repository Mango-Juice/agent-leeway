package cli

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agySetupFixture writes the fixture conversation with the workspace agy stored for it (its conversation database)
// set to a real folder of the test, and that folder's rule files: a GEMINI.md past 24,000 bytes and, in
// .agents/rules/, one rule agy drops beside one it loads. Its commands ran in a subfolder, src/, whose own GEMINI.md
// and rules agy never reads: they must not be read either. Every file carries a marker that must never reach a
// report or the cache.
const agySetupMark = "RULE-TEXT-MARK-51c2"

func agySetupFixture(t *testing.T, bad bool) (proj string) {
	t.Helper()
	src, err := os.ReadFile(repo("testdata", "logs", "agy", "brain", "7a9e0000-0000-4000-8000-00000000a001", ".system_generated", "logs", "transcript_full.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	proj = filepath.Join(root, "trail-planner")
	tr := filepath.ToSlash(filepath.Join(proj, "src"))
	brain := filepath.Join(root, "brain", "7a9e0000-0000-4000-8000-00000000a001", ".system_generated", "logs")
	_ = os.MkdirAll(brain, 0o755)
	if err := os.WriteFile(filepath.Join(brain, "transcript_full.jsonl"), []byte(strings.ReplaceAll(string(src), `"CommandLine":"pytest -q"`, `"CommandLine":"pytest -q","Cwd":"`+tr+`"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEEWAY_AGY_DIR", filepath.Join(root, "brain"))
	agyStoredWorkspace(t, root, "7a9e0000-0000-4000-8000-00000000a001", proj)
	files := map[string]string{
		"src/GEMINI.md":              strings.Repeat(strings.Repeat("y", 99)+"\n", 400),
		"src/.agents/rules/other.md": "# not read\n",
		".agents/rules/ok.md":        "---\ntrigger: always_on\n---\n" + agySetupMark + "\n",
		".agents/rules/README.md":    "# " + agySetupMark + "\n",
	}
	if bad {
		files["GEMINI.md"] = agySetupMark + "\n" + strings.Repeat(strings.Repeat("x", 99)+"\n", 270)
		files[".agents/rules/style.md"] = "# Style " + agySetupMark + "\n"
	} else {
		files["GEMINI.md"] = agySetupMark + "\n" + strings.Repeat(strings.Repeat("x", 99)+"\n", 90)
	}
	for p, s := range files {
		f := filepath.Join(proj, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return proj
}

// agyStoredWorkspace writes a conversation database holding the workspace's file URI the way agy stores it (the
// first field of the first workspace entry and field 7 of the conversation's metadata record).
func agyStoredWorkspace(t *testing.T, root, conv, ws string) {
	t.Helper()
	s := filepath.ToSlash(ws)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	uri := "file://" + (&url.URL{Path: s}).EscapedPath()
	str := func(tag byte, s string) []byte {
		b := []byte{tag}
		for n := len(s); ; n >>= 7 {
			if n < 0x80 {
				b = append(b, byte(n))
				break
			}
			b = append(b, byte(n&0x7f|0x80))
		}
		return append(b, s...)
	}
	entry := string(append(str(0x0a, uri), str(0x12, uri)...))
	b := append([]byte("SQLite format 3\x00…"), str(0x0a, entry)...)
	b = append(append(b, str(0x3a, uri)...), "…"...)
	_ = os.MkdirAll(filepath.Join(root, "conversations"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "conversations", conv+".db"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func agyReportFiles(t *testing.T, dir string) (md, html string) {
	t.Helper()
	for _, ext := range []string{".md", ".html"} {
		fs, _ := filepath.Glob(filepath.Join(dir, "*"+ext))
		if len(fs) != 1 {
			t.Fatalf("%s files: %v", ext, fs)
		}
		b, _ := os.ReadFile(fs[0])
		if ext == ".md" {
			md = string(b)
		} else {
			html = string(b)
		}
	}
	return md, html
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
		dir := filepath.Join(t.TempDir(), "r")
		term, errs, rc := run(t, "report", "--tool", "agy", "--lang", lang, "--out", dir)
		if rc != 0 {
			t.Fatalf("%s: rc %d %s", lang, rc, errs)
		}
		md, html := agyReportFiles(t, dir)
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
		for name, s := range map[string]string{"md": md, "html": html, "terminal": term, "stderr": errs} {
			if strings.Contains(s, agySetupMark) {
				t.Errorf("%s %s: rule text in the output", lang, name)
			}
		}
	}
	jdir := t.TempDir()
	out, _, rc := run(t, "report", "--tool", "agy", "--out", jdir, "--json")
	md, _ := agyReportFiles(t, jdir)
	if rc != 0 || !strings.Contains(md, "Rule file format") || strings.Contains(out, agySetupMark) {
		t.Errorf("--json: rc %d", rc)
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
	dir := filepath.Join(t.TempDir(), "r")
	if _, errs, rc := run(t, "report", "--tool", "agy", "--lang", "ko", "--out", dir); rc != 0 {
		t.Fatalf("rc %d %s", rc, errs)
	}
	md, html := agyReportFiles(t, dir)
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
	g := filepath.Join(os.Getenv("HOME"), ".gemini", "config", "rules")
	_ = os.MkdirAll(g, 0o755)
	_ = os.WriteFile(filepath.Join(g, "bad.md"), []byte("# no frontmatter\n"), 0o644)
	check := func(name string, args ...string) {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "r")
		if _, errs, rc := run(t, append([]string{"report", "--out", dir}, args...)...); rc != 0 {
			t.Fatalf("%s: rc %d %s", name, rc, errs)
		}
		md, html := agyReportFiles(t, dir)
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

// Only the workspace agy stored counts: a project whose conversation database is gone has no rows of its own, even
// though the folder its commands ran in is known.
func TestAgySetupNeedsStoredWorkspace(t *testing.T) {
	fixtureEnv(t)
	agySetupFixture(t, true)
	_ = os.RemoveAll(filepath.Join(filepath.Dir(os.Getenv("LEEWAY_AGY_DIR")), "conversations"))
	dir := filepath.Join(t.TempDir(), "r")
	if _, errs, rc := run(t, "report", "--tool", "agy", "--out", dir); rc != 0 {
		t.Fatalf("rc %d %s", rc, errs)
	}
	md, _ := agyReportFiles(t, dir)
	if strings.Contains(md, "Rule file format") || strings.Contains(md, "Rule file size") {
		t.Errorf("rows without a stored workspace")
	}
}

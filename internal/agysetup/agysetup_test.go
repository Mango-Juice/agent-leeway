package agysetup

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func fm(lines ...string) string { return "---\n" + strings.Join(lines, "\n") + "\n---\nbody\n" }

func lines(n, width int) string { return strings.Repeat(strings.Repeat("x", width-1)+"\n", n) }

const on = "---\ntrigger: always_on\n---\n"

// A rules/ file and what the report says of it: each case is said (a or b) or not, one subtest per case.
var formatSaid = []struct{ name, text string }{
	{"(a) a title, no frontmatter", "# Rule\nUse zod.\n"},
	{"(a) prose, no frontmatter", "Use zod for validation.\n"},
	{"(a) Korean prose, no frontmatter", "검증에는 zod를 쓴다.\n"},
	{"(a) blank lines, then a title", "\n\n# Rule\n"},
	{"(b) no trigger key", fm("description: d")},
	{"(b) trigger in capitals is another key", fm("Trigger: always_on")},
	{"(b) camelCase alwaysOn", fm("trigger: alwaysOn")},
	{"(b) camelCase modelDecision", fm("trigger: modelDecision", "description: d")},
	{"(b) Always_On", fm("trigger: Always_On")},
	{"(b) always-on", fm("trigger: always-on")},
	{"(b) a sentence", fm("trigger: always on")},
	{"(b) no body", "---\ntrigger: alwaysOn\n---"},
}

var formatNotSaid = []struct {
	name, text string
	want       Kind
}{
	{"always_on", fm("trigger: always_on"), Loaded},
	{"model_decision", fm("trigger: model_decision", "description: Use when writing SQL migrations"), Loaded},
	{"glob", fm("trigger: glob", "globs: src/x.go"), Loaded},
	{"manual", fm("trigger: manual"), Loaded},
	{"trailing spaces after the value", fm("trigger: always_on  "), Loaded},
	// any shape not fully understood: not judged
	{"BOM", "\ufeff" + fm("trigger: always_on"), Unknown},
	{"BOM, no frontmatter", "\ufeff# Rule\n", Unknown},
	{"CRLF", "---\r\ntrigger: always_on\r\n---\r\nbody\r\n", Unknown},
	{"CRLF, bad trigger", "---\r\ntrigger: alwaysOn\r\n---\r\nbody\r\n", Unknown},
	{"blank lines before ---", "\n\n" + fm("trigger: alwaysOn"), Unknown},
	{"spaces before ---", "  ---\ntrigger: alwaysOn\n---\n", Unknown},
	{"--- with a trailing tab", "---\t\ntrigger: alwaysOn\n---\n", Unknown},
	{"closing --- with a tab", "---\ntrigger: alwaysOn\n---\t\nbody\n", Unknown},
	{"closing ...", "---\ntrigger: alwaysOn\n...\nbody\n", Unknown},
	{"not closed", "---\ntrigger: alwaysOn\nbody\n", Unknown},
	{"only ---", "---\n", Unknown},
	{"blank line in the frontmatter", fm("trigger: alwaysOn", "", "description: d"), Unknown},
	{"comment line", fm("# c", "trigger: alwaysOn"), Unknown},
	{"comment after the value", fm("trigger: always # on"), Unknown},
	{"empty trigger", fm("trigger:", "description: d"), Unknown},
	{"empty trigger, blank line, indented value", "---\ntrigger:\n\n  always_on\n---\nb\n", Unknown},
	{"empty trigger, comment line, indented value", "---\ntrigger:\n# c\n  always_on\n---\nb\n", Unknown},
	{"value on an indented line", fm("trigger: always", "  _on"), Unknown},
	{"no space after the colon", fm("trigger:alwaysOn"), Unknown},
	{"tab after the colon", fm("trigger:\talwaysOn"), Unknown},
	{"space before the colon", fm("trigger : alwaysOn"), Unknown},
	{"quoted key", fm(`"trigger": always_on`), Unknown},
	{"escaped key", fm(`"\x74rigger": manual`), Unknown},
	{"double quoted value", fm(`trigger: "alwaysOn"`), Unknown},
	{"single quoted value", fm(`trigger: 'alwaysOn'`), Unknown},
	{"empty quotes", fm(`trigger: ""`), Unknown},
	{"quote inside", fm(`trigger: always"_on`), Unknown},
	{"list", fm("trigger: [always_on]"), Unknown},
	{"map", fm("trigger: {a: b}"), Unknown},
	{"block", fm("trigger: |", "  always_on"), Unknown},
	{"anchor", fm("trigger: &t always_on"), Unknown},
	{"alias", fm("trigger: *t"), Unknown},
	{"tag", fm("trigger: !!str always_on"), Unknown},
	{"twice", fm("trigger: always_on", "trigger: manual"), Unknown},
	{"other key twice", fm("trigger: alwaysOn", "description: a", "description: b"), Unknown},
	{"value starting with -", fm("trigger: alwaysOn", "description: - x"), Unknown},
	{"value starting with ]", fm("trigger: alwaysOn", "description: ]x"), Unknown},
	{"value starting with ?", fm("trigger: alwaysOn", "description: ? x"), Unknown},
	{"value starting with ,", fm("trigger: alwaysOn", "description: ,x"), Unknown},
	{"colon in a value", fm("trigger: alwaysOn", "description: a: b"), Unknown},
	{"unquoted star", fm("trigger: glob", "globs: *.go"), Unknown},
	{"merge key", fm("<<: x"), Unknown},
	{"key starting with -", fm("-x: y", "trigger: alwaysOn"), Unknown},
	{"key with a digit", fm("trigger2: x"), Unknown},
	{"non-breaking space", fm("trigger:\u00a0alwaysOn"), Unknown},
	{"zero-width space before the key", fm("\u200btrigger: alwaysOn"), Unknown},
	{"fullwidth colon", fm("trigger： alwaysOn"), Unknown},
	{"TOML", "+++\ntrigger = \"always_on\"\n+++\n", Unknown},
	{"four dashes", "----\ntrigger: alwaysOn\n----\n", Unknown},
	{"JSON", "{\"trigger\": \"always_on\"}\n", Unknown},
	{"HTML comment first", "<!-- c -->\n" + fm("trigger: always_on"), Unknown},
	{"YAML directive", "%YAML 1.2\n---\ntrigger: always_on\n---\n", Unknown},
	{"zero-width space first", "\u200b# Rule\n", Unknown},
	{"not UTF-8", "\xff# Rule\n", Unknown},
	{"blank only", "\n  \n", Unknown},
}

func TestFormatSaid(t *testing.T) {
	t.Parallel()
	for _, c := range formatSaid {
		t.Run(c.name, func(t *testing.T) {
			if got := Judge([]byte(c.text)).Kind; got != Dropped {
				t.Errorf("%d, want dropped", got)
			}
		})
	}
}

func TestFormatNotSaid(t *testing.T) {
	t.Parallel()
	for _, c := range formatNotSaid {
		t.Run(c.name, func(t *testing.T) {
			if got := Judge([]byte(c.text)).Kind; got != c.want {
				t.Errorf("%d, want %d", got, c.want)
			}
		})
	}
}

// oracle is the two said cases written again apart from Judge, from the package comment's words: a property test
// checks that Judge never says Dropped (or Loaded) outside them.
var (
	simplestRe = regexp.MustCompile("^---\n((?:[A-Za-z_][A-Za-z_-]*: +[^\\s#:\\[\\]{}|>&*!%@`'\"\\\\,?-][^\n#:\\[{|>&*!%@`'\"\\\\\t\r]*\n)*)---(?:\n|$)")
	pairRe     = regexp.MustCompile(`^([A-Za-z_-]+): +(.*?) *$`)
)

func oracle(b []byte) (dropped, loaded bool) {
	s := string(b)
	if !utf8.ValidString(s) || strings.HasPrefix(s, "\ufeff") {
		return false, false
	}
	if m := simplestRe.FindStringSubmatch(s); m != nil {
		keys, trig, has := map[string]bool{}, "", false
		for _, l := range strings.Split(strings.TrimSuffix(m[1], "\n"), "\n") {
			if l == "" {
				continue
			}
			for _, r := range l {
				if unicode.IsControl(r) || !unicode.IsPrint(r) && r != ' ' {
					return false, false
				}
			}
			p := pairRe.FindStringSubmatch(l)
			if p == nil || keys[p[1]] {
				return false, false
			}
			keys[p[1]] = true
			if p[1] == "trigger" {
				trig, has = p[2], true
			}
		}
		ok := has && (trig == "always_on" || trig == "model_decision" || trig == "glob" || trig == "manual")
		return !ok, ok
	}
	if s == "---" || strings.HasPrefix(s, "---\n") {
		return false, false
	}
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			r, _ := utf8.DecodeRuneInString(t)
			return r == '#' || unicode.IsLetter(r) || r < utf8.RuneSelf && unicode.IsDigit(r), false
		}
	}
	return false, false
}

func checkOracle(t *testing.T, b []byte) {
	t.Helper()
	v := Judge(b)
	d, l := oracle(b)
	if v.Kind == Dropped && !d {
		t.Fatalf("dropped outside (a) and (b): %q", b)
	}
	if v.Kind == Loaded && !l {
		t.Fatalf("loaded outside the simplest shape: %q", b)
	}
}

// Whatever the bytes, Judge says Dropped only in case (a) or (b), and Loaded only for the simplest shape with a known
// trigger. Random files are made from pieces that sit near the edges of those shapes (a fixed seed: the same files on
// every run).
func TestJudgeOnlyInTheSaidCases(t *testing.T) {
	t.Parallel()
	pieces := []string{"---", "\n", "\r", "\t", " ", "  ", "trigger", "Trigger", ": ", ":", "always_on", "alwaysOn", "glob",
		"manual", "model_decision", "description", "globs", "#", "\"", "'", "[", "]", "{", "-", "?", ",", "|", "&", "*", "\\",
		"\ufeff", "\u00a0", "\u200b", "a", "Use zod", "가", "1", "...", "+++", "%", "@[x](y.md)", "\xff", "<<"}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 200000; i++ {
		var b strings.Builder
		if rng.Intn(2) == 0 {
			b.WriteString("---\n")
		}
		for n := rng.Intn(14); n > 0; n-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		checkOracle(t, []byte(b.String()))
	}
	for _, c := range formatSaid {
		if d, _ := oracle([]byte(c.text)); !d {
			t.Errorf("oracle disagrees on said case %q", c.name)
		}
	}
}

func FuzzJudge(f *testing.F) {
	for _, c := range formatSaid {
		f.Add([]byte(c.text))
	}
	for _, c := range formatNotSaid {
		f.Add([]byte(c.text))
	}
	f.Fuzz(func(t *testing.T, b []byte) { checkOracle(t, b) })
}

type tree map[string]string

func (tr tree) write(t *testing.T, root string) {
	t.Helper()
	for p, s := range tr {
		f := filepath.Join(root, filepath.FromSlash(p))
		if strings.HasSuffix(p, "/") {
			if err := os.MkdirAll(f, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func scan1(t *testing.T, tr tree) (Scope, string, bool) {
	t.Helper()
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	tr.write(t, proj)
	_ = os.MkdirAll(proj, 0o755)
	for _, sc := range Scan([]Dir{{"proj", proj}}, home) {
		if sc.Project == "proj" {
			return sc, proj, true
		}
	}
	return Scope{}, proj, false
}

func sizeOf(sc Scope, rel, proj string) (File, bool) {
	for _, f := range sc.Files {
		if f.Path == filepath.Join(proj, filepath.FromSlash(rel)) {
			return f, true
		}
	}
	return File{}, false
}

// The size check, said and not said: over only when the file's own bytes, counted low, are past 24,000.
func TestSizeSaid(t *testing.T) {
	t.Parallel()
	said := []struct {
		name string
		tr   tree
		file string
	}{
		{"GEMINI.md 26,000 bytes", tree{"GEMINI.md": lines(260, 100)}, "GEMINI.md"},
		{"AGENTS.md 24,003 bytes", tree{"AGENTS.md": lines(240, 100) + "xxx"}, "AGENTS.md"},
		{"AGENTS.md 24,001 bytes", tree{"AGENTS.md": lines(240, 100) + "x"}, "AGENTS.md"},
		{"always_on rule, body 24,001", tree{".agents/rules/a.md": on + lines(240, 100) + "x"}, ".agents/rules/a.md"},
		{"always_on rule, body 26,000", tree{".agents/rules/a.md": on + lines(260, 100)}, ".agents/rules/a.md"},
		{"glob rule, body 26,000", tree{".agents/rules/a.md": "---\ntrigger: glob\nglobs: src/x.go\n---\n" + lines(260, 100)}, ".agents/rules/a.md"},
		{"Korean, counted in bytes", tree{"GEMINI.md": strings.Repeat("가나다라마바사아자차\n", 900)}, "GEMINI.md"},
		{"BOM and CRLF, over without them", tree{"GEMINI.md": "\ufeff" + strings.Repeat(strings.Repeat("x", 98)+"\r\n", 260)}, "GEMINI.md"},
	}
	for _, c := range said {
		t.Run(c.name, func(t *testing.T) {
			sc, proj, ok := scan1(t, c.tr)
			f, found := sizeOf(sc, c.file, proj)
			if !ok || !found || !f.Over() {
				t.Errorf("not over: %+v %v", f, found)
			}
		})
	}
}

func TestSizeNotSaid(t *testing.T) {
	t.Parallel()
	notSaid := []struct {
		name string
		tr   tree
		file string
	}{
		{"24,000 bytes", tree{"AGENTS.md": lines(240, 100)}, "AGENTS.md"},
		{"23,999 bytes", tree{"AGENTS.md": lines(239, 100) + strings.Repeat("x", 99)}, "AGENTS.md"},
		{".agents/GEMINI.md (the docs disagree on it)", tree{".agents/GEMINI.md": lines(300, 100)}, ".agents/GEMINI.md"},
		{".agents/AGENTS.md (the docs disagree on it)", tree{".agents/AGENTS.md": lines(300, 100)}, ".agents/AGENTS.md"},
		{"body 24,000 plus a frontmatter", tree{".agents/rules/a.md": on + lines(240, 100)}, ".agents/rules/a.md"},
		{"CRLF: carriage returns not counted", tree{"GEMINI.md": strings.Repeat(strings.Repeat("x", 98)+"\r\n", 242)}, "GEMINI.md"},
		{"over only by include lines", tree{"GEMINI.md": strings.Repeat("@[x](e.md)\n", 3000), "e.md": ""}, "GEMINI.md"},
		{"include with spaces in the path", tree{"GEMINI.md": strings.Repeat("@[some label](my e.md)\n", 1200)}, "GEMINI.md"},
		{"over only with an included file", tree{"GEMINI.md": "@[x](big.md)\n", "big.md": lines(300, 100)}, "GEMINI.md"},
		{"manual rule (never loaded by the CLI)", tree{".agents/rules/a.md": "---\ntrigger: manual\n---\n" + lines(300, 100)}, ".agents/rules/a.md"},
		{"model_decision rule (read on demand)", tree{".agents/rules/a.md": "---\ntrigger: model_decision\ndescription: d\n---\n" + lines(300, 100)}, ".agents/rules/a.md"},
		{"dropped rule", tree{".agents/rules/a.md": lines(300, 100)}, ".agents/rules/a.md"},
		{"rule with a YAML error elsewhere", tree{".agents/rules/a.md": "---\ntrigger: always_on\ndescription: ]x\n---\n" + lines(300, 100)}, ".agents/rules/a.md"},
		{"rule with a key twice", tree{".agents/rules/a.md": "---\ntrigger: always_on\ndescription: a\ndescription: b\n---\n" + lines(300, 100)}, ".agents/rules/a.md"},
		{"rule with no space after the colon", tree{".agents/rules/a.md": "---\ntrigger:always_on\n---\n" + lines(300, 100)}, ".agents/rules/a.md"},
		{"agents.md in lower case", tree{"agents.md": lines(300, 100)}, "agents.md"},
		{"Gemini.md", tree{"Gemini.md": lines(300, 100)}, "Gemini.md"},
		{"a subfolder's AGENTS.md", tree{"src/AGENTS.md": lines(300, 100)}, "src/AGENTS.md"},
		{"_agents folder", tree{"_agents/GEMINI.md": lines(300, 100)}, "_agents/GEMINI.md"},
	}
	for _, c := range notSaid {
		t.Run(c.name, func(t *testing.T) {
			sc, proj, _ := scan1(t, c.tr)
			if f, found := sizeOf(sc, c.file, proj); found && f.Over() {
				t.Errorf("over: %+v", f)
			}
		})
	}
}

func rulesOf(sc Scope, proj string) map[string]bool {
	m := map[string]bool{}
	for _, r := range sc.Rules {
		rel, _ := filepath.Rel(proj, r.Path)
		m[filepath.ToSlash(rel)] = r.Dropped
	}
	return m
}

// Which files in rules/ are looked at: lower-case .md files directly inside, less README.md, AGENTS.md, GEMINI.md,
// hidden and empty files; .agent/rules/ only without .agents/. Files not judged are counted.
func TestRulesJudged(t *testing.T) {
	t.Parallel()
	sc, proj, _ := scan1(t, tree{
		".agents/rules/ok.md":        on + "x\n",
		".agents/rules/bad.md":       "# no frontmatter\n",
		".agents/rules/odd.md":       "---\ntrigger: alwaysOn\r\n---\n",
		".agents/rules/README.md":    "# about these rules\n",
		".agents/rules/readme.md":    "# about\n",
		".agents/rules/AGENTS.md":    "always\n",
		".agents/rules/GEMINI.md":    "always\n",
		".agents/rules/upper.MD":     "# no\n",
		".agents/rules/notes.txt":    "# no\n",
		".agents/rules/.hidden.md":   "# no\n",
		".agents/rules/empty.md":     "",
		".agents/rules/blank.md":     "\n \n",
		".agents/rules/sub/deep.md":  "# deep\n",
		".agents/rules/README.MD.md": "# named README but not README\n",
		".agent/rules/legacy.md":     "# legacy beside .agents: not judged\n",
	})
	got := rulesOf(sc, proj)
	want := map[string]bool{".agents/rules/ok.md": false, ".agents/rules/bad.md": true, ".agents/rules/README.MD.md": true}
	if len(got) != len(want) || sc.Skipped != 1 {
		t.Errorf("judged %v (skipped %d), want %v and 1", got, sc.Skipped, want)
	}
	for k, v := range want {
		if d, ok := got[k]; !ok || d != v {
			t.Errorf("%s: %v %v, want dropped %v", k, d, ok, v)
		}
	}
	sc, proj, _ = scan1(t, tree{".agent/rules/legacy.md": "# legacy\n"})
	if got := rulesOf(sc, proj); !got[".agent/rules/legacy.md"] {
		t.Errorf(".agent/rules alone: %v", got)
	}
}

// A rules.json anywhere agy reads manifests (any level up to the repository root, any of the four folder names, the
// personal ~/.gemini/config/) leaves the project, and the personal files, unjudged; so does a personal folder named
// by the repository's .gemini/config.json, or such a file that cannot be read.
func TestManifestsLeaveOut(t *testing.T) {
	t.Parallel()
	bad := tree{".git/": "", "sub/.agents/rules/style.md": "# no frontmatter\n", "sub/GEMINI.md": lines(300, 100)}
	cases := []struct {
		name  string
		extra tree
		home  tree
	}{
		{"rules.json at the repository root", tree{".agents/rules.json": `{"exclude":["style.md"]}`}, nil},
		{"rules.json beside the rules", tree{"sub/.agents/rules.json": `{}`}, nil},
		{"rules.json in .agent/", tree{".agent/rules.json": `{}`}, nil},
		{"rules.json in _agents/", tree{"_agents/rules.json": `{}`}, nil},
		{"rules.json in _agent/", tree{"sub/_agent/rules.json": `{}`}, nil},
		{"personal rules.json", nil, tree{".gemini/config/rules.json": `{"exclude":["style.md"]}`}},
		{"personal folder in the repository", tree{".gemini/config.json": `{"personal_customization_dir": "people/me"}`, "people/me/.agents/": ""}, nil},
		{"config.json that is not JSON", tree{".gemini/config.json": `{`}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			proj := filepath.Join(home, "proj")
			bad.write(t, proj)
			c.extra.write(t, proj)
			c.home.write(t, home)
			tree{".gemini/GEMINI.md": lines(300, 100)}.write(t, home)
			for _, sc := range Scan([]Dir{{"proj", filepath.Join(proj, "sub")}}, home) {
				t.Errorf("judged: %+v", sc)
			}
		})
	}
	// a config.json without a personal folder, or naming one that is not there, changes nothing
	for _, cfg := range []string{`{}`, `{"personal_customization_dir": "people/nobody-here"}`} {
		home := t.TempDir()
		proj := filepath.Join(home, "proj")
		bad.write(t, proj)
		tree{".gemini/config.json": cfg}.write(t, proj)
		if sc := Scan([]Dir{{"proj", filepath.Join(proj, "sub")}}, home); len(sc) != 1 || len(sc[0].Rules) != 1 {
			t.Errorf("%s: %+v", cfg, sc)
		}
	}
}

// Links: a rule file linked to a file inside its folder is judged by the file it names; a link out of the folder,
// or a broken one, is not judged.
func TestRuleLinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	tree{".agents/rules/x/": "", "shared/bad.md": "# no frontmatter\n", "shared/ok.md": on}.write(t, proj)
	outside := filepath.Join(home, "elsewhere.md")
	_ = os.WriteFile(outside, []byte("# no frontmatter\n"), 0o644)
	r := filepath.Join(proj, ".agents", "rules")
	_ = os.Symlink(filepath.Join(proj, "shared", "bad.md"), filepath.Join(r, "in-bad.md"))
	_ = os.Symlink(filepath.Join(proj, "shared", "ok.md"), filepath.Join(r, "in-ok.md"))
	_ = os.Symlink(outside, filepath.Join(r, "out.md"))
	_ = os.Symlink(filepath.Join(proj, "gone.md"), filepath.Join(r, "broken.md"))
	sc := Scan([]Dir{{"proj", proj}}, home)
	got := rulesOf(sc[0], proj)
	if len(got) != 2 || !got[".agents/rules/in-bad.md"] || got[".agents/rules/in-ok.md"] {
		t.Errorf("links: %v", got)
	}
}

// An unreadable file is passed over, not called dropped.
func TestUnreadable(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("file modes")
	}
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	tree{".agents/rules/locked.md": "# no frontmatter\n", "GEMINI.md": lines(300, 100)}.write(t, proj)
	for _, p := range []string{filepath.Join(proj, ".agents", "rules", "locked.md"), filepath.Join(proj, "GEMINI.md")} {
		_ = os.Chmod(p, 0)
		defer os.Chmod(p, 0o644)
	}
	got := Scan([]Dir{{"proj", proj}}, home)[0]
	if len(got.Rules) != 0 || len(got.Files) != 0 {
		t.Errorf("unreadable files judged: %+v", got)
	}
}

// The folders read: the workspace folder up to the repository root (.git a folder or a worktree's file), the
// folder alone outside a repository, never above home; a folder no longer there is passed over.
func TestWalkUp(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	tree{
		"repo/.git/":                "",
		"repo/GEMINI.md":            lines(300, 100),
		"repo/svc/api/":             "",
		"repo/svc/AGENTS.md":        lines(10, 100),
		"wt/.git":                   "gitdir: elsewhere\n",
		"wt/a/":                     "",
		"plain/GEMINI.md":           lines(300, 100),
		"plain/sub/":                "",
		"GEMINI.md":                 lines(300, 100),
		".gemini/GEMINI.md":         lines(3, 100),
		".gemini/config/rules/r.md": "# no frontmatter\n",
	}.write(t, home)
	levels, root := walkUp(filepath.Join(home, "repo", "svc", "api"), home)
	if len(levels) != 3 || root != filepath.Join(home, "repo") {
		t.Errorf("repo: %v %s", levels, root)
	}
	if levels, root := walkUp(filepath.Join(home, "wt", "a"), home); len(levels) != 2 || root != filepath.Join(home, "wt") {
		t.Errorf("worktree: %v %s", levels, root)
	}
	if levels, _ := walkUp(filepath.Join(home, "plain", "sub"), home); len(levels) != 1 {
		t.Errorf("no repository: %v", levels)
	}
	// a repository above home is not a repository root for a folder under home
	above := t.TempDir()
	tree{".git/": "", "me/proj/": ""}.write(t, above)
	if levels, root := walkUp(filepath.Join(above, "me", "proj"), filepath.Join(above, "me")); len(levels) != 1 || root != filepath.Join(above, "me", "proj") {
		t.Errorf("walked above home: %v %s", levels, root)
	}
	sc := Scan([]Dir{{"api", filepath.Join(home, "repo", "svc", "api")}, {"sub", filepath.Join(home, "plain", "sub")}, {"gone", filepath.Join(home, "gone")}}, home)
	if len(sc) != 3 || sc[0].Project != "api" || sc[1].Project != "sub" || sc[2].Project != "" {
		t.Fatalf("scopes: %+v", sc)
	}
	if len(sc[0].Files) != 2 || len(sc[1].Files) != 0 {
		t.Errorf("files: %+v / %+v", sc[0].Files, sc[1].Files)
	}
	if g := sc[2]; len(g.Files) != 1 || len(g.Rules) != 1 || !g.Rules[0].Dropped {
		t.Errorf("personal: %+v", g)
	}
}

// AGENTS.md and GEMINI.md count only when named exactly so (agents.md, Gemini.md: nothing, even where the file
// system ignores case), and the four files the docs disagree on are not counted: .agents/AGENTS.md,
// .agents/GEMINI.md, ~/.gemini/config/AGENTS.md and ~/.gemini/config/GEMINI.md.
func TestInstructionFilesCounted(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	tree{"agents.md": lines(300, 100), "Gemini.md": lines(300, 100), ".agents/AGENTS.md": lines(300, 100), ".agents/GEMINI.md": lines(300, 100)}.write(t, proj)
	tree{".gemini/config/AGENTS.md": lines(300, 100), ".gemini/config/GEMINI.md": lines(300, 100), ".gemini/AGENTS.md": lines(10, 100)}.write(t, home)
	sc := Scan([]Dir{{"proj", proj}}, home)
	if len(sc) != 2 || len(sc[0].Files) != 0 {
		t.Fatalf("project files counted: %+v", sc)
	}
	if g := sc[1]; len(g.Files) != 1 || g.Files[0].Path != filepath.Join(home, ".gemini", "AGENTS.md") {
		t.Errorf("personal: %+v", g)
	}
}

// The bounds hold: at most maxDirs workspace folders, at most maxOpens files opened (the rest not judged).
func TestBounds(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	var dirs []Dir
	for i := 0; i < maxDirs+1; i++ {
		p := filepath.Join(home, fmt.Sprintf("p%03d", i))
		tr := tree{"x/": ""}
		if i < 11 {
			tr = tree{}
			for j := 0; j < maxRulesFiles; j++ {
				tr[fmt.Sprintf(".agents/rules/r%03d.md", j)] = "# no frontmatter\n"
			}
		}
		tr.write(t, p)
		dirs = append(dirs, Dir{fmt.Sprint(i), p})
	}
	sc := Scan(dirs, home)
	judged, skipped := 0, 0
	for _, x := range sc {
		judged += len(x.Rules)
		skipped += x.Skipped
	}
	if len(sc) != maxDirs || judged != maxOpens || skipped != 11*maxRulesFiles-maxOpens {
		t.Errorf("scopes %d, judged %d, skipped %d", len(sc), judged, skipped)
	}
}

// Plugin rules are not read: only the folders listed above, never ~/.gemini/config/plugins/.
func TestPluginRulesLeftOut(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	tree{
		".gemini/config/plugins/p/rules/bad.md":    "# no frontmatter\n",
		".gemini/config/plugins/p/rules/GEMINI.md": lines(300, 100),
		".gemini/config/plugins/p/AGENTS.md":       lines(300, 100),
	}.write(t, home)
	if sc := Scan(nil, home); len(sc) != 0 {
		t.Errorf("plugin files read: %+v", sc)
	}
}

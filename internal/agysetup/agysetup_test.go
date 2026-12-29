package agysetup

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func lines(n, width int) string { return strings.Repeat(strings.Repeat("x", width-1)+"\n", n) }

const (
	on    = "---\ntrigger: always_on\n---\n"
	aRule = ".agents/rules/a.md"
)

var big = lines(300, 100) // past agy's limit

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

// project is a home folder holding the project "proj" with these files.
func project(t *testing.T, tr tree) (home, proj string) {
	t.Helper()
	home = t.TempDir()
	proj = filepath.Join(home, "proj")
	tr.write(t, proj)
	return home, proj
}

// scan is what is read for that project.
func scan(t *testing.T, tr tree) (Scope, string) {
	t.Helper()
	home, proj := project(t, tr)
	return Scan([]Dir{{"proj", proj}}, home)[0], proj
}

// The size check: over only when the file's own bytes, counted low, are past 24,000.
func TestSize(t *testing.T) {
	t.Parallel()
	rule := func(text string) tree { return tree{aRule: text} }
	for _, c := range []struct {
		name string
		tr   tree
		file string
		over bool
	}{
		{"GEMINI.md 26,000 bytes", tree{"GEMINI.md": lines(260, 100)}, "GEMINI.md", true},
		{"AGENTS.md 24,003 bytes", tree{"AGENTS.md": lines(240, 100) + "xxx"}, "AGENTS.md", true},
		{"AGENTS.md 24,001 bytes", tree{"AGENTS.md": lines(240, 100) + "x"}, "AGENTS.md", true},
		{"always_on rule, body 24,001", rule(on + lines(240, 100) + "x"), aRule, true},
		{"always_on rule, body 26,000", rule(on + lines(260, 100)), aRule, true},
		{"glob rule, body 26,000", rule("---\ntrigger: glob\nglobs: src/x.go\n---\n" + lines(260, 100)), aRule, true},
		{"Korean, counted in bytes", tree{"GEMINI.md": strings.Repeat("가나다라마바사아자차\n", 900)}, "GEMINI.md", true},
		{"BOM and CRLF, over without them", tree{"GEMINI.md": "\ufeff" + strings.Repeat(strings.Repeat("x", 98)+"\r\n", 260)}, "GEMINI.md", true},
		{"24,000 bytes", tree{"AGENTS.md": lines(240, 100)}, "AGENTS.md", false},
		{"23,999 bytes", tree{"AGENTS.md": lines(239, 100) + strings.Repeat("x", 99)}, "AGENTS.md", false},
		{"body 24,000 plus a frontmatter", rule(on + lines(240, 100)), aRule, false},
		{"CRLF: carriage returns not counted", tree{"GEMINI.md": strings.Repeat(strings.Repeat("x", 98)+"\r\n", 242)}, "GEMINI.md", false},
		{"over only by include lines", tree{"GEMINI.md": strings.Repeat("@[x](e.md)\n", 3000), "e.md": ""}, "GEMINI.md", false},
		{"include with spaces in the path", tree{"GEMINI.md": strings.Repeat("@[some label](my e.md)\n", 1200)}, "GEMINI.md", false},
		{"over only with an included file", tree{"GEMINI.md": "@[x](big.md)\n", "big.md": big}, "GEMINI.md", false},
		{"manual rule (never loaded by the CLI)", rule("---\ntrigger: manual\n---\n" + big), aRule, false},
		{"model_decision rule (read on demand)", rule("---\ntrigger: model_decision\ndescription: d\n---\n" + big), aRule, false},
		{"dropped rule", rule(big), aRule, false},
		{"rule with a YAML error elsewhere", rule("---\ntrigger: always_on\ndescription: ]x\n---\n" + big), aRule, false},
		{"rule with a key twice", rule("---\ntrigger: always_on\ndescription: a\ndescription: b\n---\n" + big), aRule, false},
		{"rule with no space after the colon", rule("---\ntrigger:always_on\n---\n" + big), aRule, false},
		{"a subfolder's AGENTS.md", tree{"src/AGENTS.md": big}, "src/AGENTS.md", false},
		{"_agents folder", tree{"_agents/GEMINI.md": big}, "_agents/GEMINI.md", false},
	} {
		sc, proj := scan(t, c.tr)
		over := false
		for _, f := range sc.Files {
			over = over || f.Over() && f.Path == filepath.Join(proj, filepath.FromSlash(c.file))
		}
		if over != c.over {
			t.Errorf("%s: over %v, want %v: %+v", c.name, over, c.over, sc.Files)
		}
	}
}

// rulesOf are the rules judged, by path, and whether agy drops them.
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
	sc, proj := scan(t, tree{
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
	want := map[string]bool{".agents/rules/ok.md": false, ".agents/rules/bad.md": true, ".agents/rules/README.MD.md": true}
	if got := rulesOf(sc, proj); !maps.Equal(got, want) || sc.Skipped != 1 {
		t.Errorf("judged %v (skipped %d), want %v and 1", got, sc.Skipped, want)
	}
	sc, proj = scan(t, tree{".agent/rules/legacy.md": "# legacy\n"})
	if got := rulesOf(sc, proj); !got[".agent/rules/legacy.md"] {
		t.Errorf(".agent/rules alone: %v", got)
	}
}

// A rules.json anywhere agy reads manifests (any level up to the repository root, any of the four folder names, the
// personal ~/.gemini/config/) leaves the project, and the personal files, unjudged; so does a personal folder named
// by the repository's .gemini/config.json, or such a file that cannot be read.
func TestManifestsLeaveOut(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		project, home tree
		left          bool
	}{
		{"rules.json at the repository root", tree{".agents/rules.json": `{"exclude":["style.md"]}`}, nil, true},
		{"rules.json beside the rules", tree{"sub/.agents/rules.json": `{}`}, nil, true},
		{"rules.json in .agent/", tree{".agent/rules.json": `{}`}, nil, true},
		{"rules.json in _agents/", tree{"_agents/rules.json": `{}`}, nil, true},
		{"rules.json in _agent/", tree{"sub/_agent/rules.json": `{}`}, nil, true},
		{"personal rules.json", nil, tree{".gemini/config/rules.json": `{"exclude":["style.md"]}`}, true},
		{"personal folder in the repository", tree{".gemini/config.json": `{"personal_customization_dir": "people/me"}`, "people/me/.agents/": ""}, nil, true},
		{"config.json that is not JSON", tree{".gemini/config.json": `{`}, nil, true},
		{"config.json without a personal folder", tree{".gemini/config.json": `{}`}, nil, false},
		{"a personal folder that is not there", tree{".gemini/config.json": `{"personal_customization_dir": "people/nobody-here"}`}, nil, false},
	} {
		home, proj := project(t, tree{".git/": "", "sub/.agents/rules/style.md": "# no frontmatter\n", "sub/GEMINI.md": big})
		c.project.write(t, proj)
		c.home.write(t, home)
		tree{".gemini/GEMINI.md": big}.write(t, home)
		sc := Scan([]Dir{{"proj", filepath.Join(proj, "sub")}}, home)
		if c.left && len(sc) != 0 || !c.left && (len(sc) != 2 || len(sc[0].Rules) != 1) {
			t.Errorf("%s: %+v", c.name, sc)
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
	home, proj := project(t, tree{".agents/rules/x/": "", "shared/bad.md": "# no frontmatter\n", "shared/ok.md": on})
	tree{"elsewhere.md": "# no frontmatter\n"}.write(t, home)
	for name, target := range map[string]string{"in-bad.md": "shared/bad.md", "in-ok.md": "shared/ok.md", "out.md": "../elsewhere.md", "broken.md": "gone.md"} {
		if err := os.Symlink(filepath.Join(proj, target), filepath.Join(proj, ".agents", "rules", name)); err != nil {
			t.Fatal(err)
		}
	}
	got := rulesOf(Scan([]Dir{{"proj", proj}}, home)[0], proj)
	if !maps.Equal(got, map[string]bool{".agents/rules/in-bad.md": true, ".agents/rules/in-ok.md": false}) {
		t.Errorf("links: %v", got)
	}
}

// An unreadable file is passed over, not called dropped.
func TestUnreadable(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("file modes")
	}
	home, proj := project(t, tree{".agents/rules/locked.md": "# no frontmatter\n", "GEMINI.md": big})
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
		"repo/GEMINI.md":            big,
		"repo/svc/api/":             "",
		"repo/svc/AGENTS.md":        lines(10, 100),
		"wt/.git":                   "gitdir: elsewhere\n",
		"wt/a/":                     "",
		"plain/GEMINI.md":           big,
		"plain/sub/":                "",
		"GEMINI.md":                 big,
		".gemini/GEMINI.md":         lines(3, 100),
		".gemini/config/rules/r.md": "# no frontmatter\n",
	}.write(t, home)
	above := t.TempDir() // a repository above home is not a repository root for a folder under home
	tree{".git/": "", "me/proj/": ""}.write(t, above)
	for _, c := range []struct {
		dir, home string
		levels    int
		root      string
	}{
		{filepath.Join(home, "repo", "svc", "api"), home, 3, filepath.Join(home, "repo")},
		{filepath.Join(home, "wt", "a"), home, 2, filepath.Join(home, "wt")},
		{filepath.Join(home, "plain", "sub"), home, 1, filepath.Join(home, "plain", "sub")},
		{filepath.Join(above, "me", "proj"), filepath.Join(above, "me"), 1, filepath.Join(above, "me", "proj")},
	} {
		if levels, root := walkUp(c.dir, c.home); len(levels) != c.levels || root != c.root {
			t.Errorf("%s: %v %s, want %d levels to %s", c.dir, levels, root, c.levels, c.root)
		}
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
	home, proj := project(t, tree{"agents.md": big, "Gemini.md": big, ".agents/AGENTS.md": big, ".agents/GEMINI.md": big})
	tree{".gemini/config/AGENTS.md": big, ".gemini/config/GEMINI.md": big, ".gemini/AGENTS.md": lines(10, 100)}.write(t, home)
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
	for i := range maxDirs + 1 {
		p := filepath.Join(home, fmt.Sprintf("p%03d", i))
		tr := tree{"x/": ""}
		if i < 11 {
			tr = tree{}
			for j := range maxRulesFiles {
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
		".gemini/config/plugins/p/rules/GEMINI.md": big,
		".gemini/config/plugins/p/AGENTS.md":       big,
	}.write(t, home)
	if sc := Scan(nil, home); len(sc) != 0 {
		t.Errorf("plugin files read: %+v", sc)
	}
}

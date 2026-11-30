// Package agysetup reads the Antigravity CLI (agy) rule files a report checks in "Your setup": each file's size,
// and whether a file in rules/ starts with a trigger agy knows. It reads files when the report is made and keeps
// only paths, byte counts and one verdict per file: no text leaves this package.
//
// It says a thing only about a file whose shape it fully understands, in a folder nothing can rearrange; anything
// else is left out. A missed note is cheap, a wrong one is not. The only cases said:
//   - size: a file agy loads whose own bytes, counted low (no carriage returns, no line holding an include), are
//     past 24,000 (agy, seen with agy plugin validate, counts bytes as they are, so a low count past it is cut);
//   - format: a file in rules/ of shape (a) or (b) in Judge.
package agysetup

import (
	"bytes"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Limit is agy's per-file limit: "Antigravity truncates any single rule file that exceeds 24,000 bytes (after
// expanding @[label](path) includes)" (Antigravity docs: Rules).
const Limit = 24000

// Bounds on what one report reads, so a slow or huge folder cannot hold the report up: past them a file or folder
// is simply not read.
const (
	maxFileBytes  = 1 << 20 // a file larger than this is not read
	maxRulesFiles = 200     // files read per rules/ folder (in name order)
	maxLevels     = 32      // folders walked up from a workspace folder
	maxDirs       = 100     // workspace folders scanned per report
	maxOpens      = 2000    // files opened per report
)

// File is one rule file agy loads, with its size.
type File struct {
	Path  string // absolute
	Bytes int    // counted low: no carriage returns, no line holding an include (the file holds at least this many)
}

// Over says the file is past agy's limit: agy counts the bytes as they are, and Bytes is never more than that.
func (f File) Over() bool { return f.Bytes > Limit }

// Rule is one file in a rules/ folder that could be judged.
type Rule struct {
	Path    string
	Dropped bool
}

// Scope is what was read for one project (its workspace folder up to the repository root) or, with Project "", for
// your personal files under ~/.gemini.
type Scope struct {
	Project string
	Root    string // the folder paths are shown relative to ("" for the personal files: shown under ~)
	Files   []File // instruction files and loaded rule files, with their size
	Rules   []Rule // rules/ files judged
	Skipped int    // rules/ files not judged
}

// Dir is one project's workspace folder, as agy stored it.
type Dir struct{ Project, Path string }

// agentsDirs are the folder names agy reads customizations from: .agents/ and the three older names the docs say it
// also recognizes.
var agentsDirs = []string{".agents", ".agent", "_agents", "_agent"}

// Scan reads the personal files under home/.gemini and, for each workspace folder that still exists, the files from
// it up to its repository root. A project with a rules.json manifest anywhere on that walk, or with a personal
// folder in its repository, is left out whole, as is one whose repository's .gemini/config.json cannot be read. When
// any project is left out so, the personal files are too (a manifest's exclude list or a personal folder may reach
// them), and everything when ~/.gemini/config/ holds a manifest. The personal scope comes last and only when
// something is in it.
//
// The instruction files counted are AGENTS.md and GEMINI.md in each folder and directly in ~/.gemini: the docs list
// .agents/AGENTS.md, .agents/GEMINI.md, ~/.gemini/config/AGENTS.md and ~/.gemini/config/GEMINI.md on one page and
// not on another, so those four are not counted.
func Scan(dirs []Dir, home string) []Scope {
	r := &reader{}
	var out []Scope
	// a personal manifest's exclude list applies in every project: then nothing is judged
	if home != "" && hasManifest(filepath.Join(home, ".gemini", "config")) {
		return nil
	}
	leftOut := false
	for i, d := range dirs {
		if i >= maxDirs {
			break
		}
		if fi, err := os.Stat(d.Path); err != nil || !fi.IsDir() {
			continue
		}
		levels, root := walkUp(d.Path, home)
		skip := false
		for _, lv := range levels {
			for _, a := range agentsDirs {
				if hasManifest(filepath.Join(lv, a)) {
					skip = true
				}
			}
		}
		if p, ok := personalDir(root); !ok || p != "" && exists(p) {
			skip = true // a personal folder overrides the project's own items by name
		}
		if skip {
			leftOut = true
			continue
		}
		sc := Scope{Project: d.Project, Root: root}
		for _, lv := range levels {
			r.instr(&sc, lv)
			// .agents/rules/ and its legacy name .agent/rules/ (the docs name both); the legacy folder only when there
			// is no .agents/ beside it, as which one wins is not documented
			if isDir(filepath.Join(lv, ".agents")) {
				r.rules(&sc, filepath.Join(lv, ".agents", "rules"), lv)
			} else if isDir(filepath.Join(lv, ".agent")) {
				r.rules(&sc, filepath.Join(lv, ".agent", "rules"), lv)
			}
		}
		out = append(out, sc)
	}
	if home != "" && !leftOut {
		g := filepath.Join(home, ".gemini")
		sc := Scope{}
		r.instr(&sc, g)
		r.rules(&sc, filepath.Join(g, "config", "rules"), g)
		if len(sc.Files) > 0 || len(sc.Rules) > 0 || sc.Skipped > 0 {
			out = append(out, sc)
		}
	}
	return out
}

// hasManifest says a folder holds a rules.json (any entry of that name: a broken one may still be read by agy).
func hasManifest(dir string) bool { return exists(filepath.Join(dir, "rules.json")) }

// personalDir is the personal folder a repository's .gemini/config.json names ("personal_customization_dir", with
// {user} as agy fills it), "" when there is no such file or key. ok is false when the file is there but cannot be
// read as that: the project is not judged then.
func personalDir(root string) (string, bool) {
	p := filepath.Join(root, ".gemini", "config.json")
	if !exists(p) {
		return "", true
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) > maxFileBytes {
		return "", false
	}
	var c map[string]json.RawMessage
	if json.Unmarshal(b, &c) != nil {
		return "", false
	}
	raw, ok := c["personal_customization_dir"]
	if !ok {
		return "", true
	}
	var dir string
	if json.Unmarshal(raw, &dir) != nil || dir == "" {
		return "", false
	}
	if strings.Contains(dir, "{user}") {
		u := os.Getenv("USER")
		if runtime.GOOS == "windows" {
			u = os.Getenv("USERNAME")
		}
		if u == "" {
			if cu, err := user.Current(); err == nil {
				u = filepath.Base(cu.Username)
			}
		}
		if u == "" {
			return "", false
		}
		dir = strings.ReplaceAll(dir, "{user}", u)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, filepath.FromSlash(dir))
	}
	return dir, true
}

// walkUp is the folders agy reads from a workspace folder: up to the repository root (a folder holding .git, a
// folder or a worktree's file), or the folder alone outside a repository. It never goes above home, and gives up
// after maxLevels. root is the top folder (the base for the paths shown).
func walkUp(dir, home string) (levels []string, root string) {
	dir = filepath.Clean(dir)
	homeC := ""
	if home != "" {
		homeC = filepath.Clean(home)
	}
	var up []string
	for d, n := dir, 0; n < maxLevels; n++ {
		up = append(up, d)
		if exists(filepath.Join(d, ".git")) {
			return up, d
		}
		p := filepath.Dir(d)
		if p == d || d == homeC {
			break
		}
		d = p
	}
	return []string{dir}, dir
}

// within says p is base or inside it.
func within(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

type reader struct{ opens int }

// read is a file's bytes when it can be judged: a regular file (a link only to a file inside base), at most
// maxFileBytes. ok false: not judged.
func (r *reader) read(p, base string) ([]byte, bool) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil, false
		}
		b, err := filepath.EvalSymlinks(base)
		if err != nil || !within(t, b) {
			return nil, false // a link out of its folder: agy may not follow it
		}
		if fi, err = os.Stat(t); err != nil {
			return nil, false
		}
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxFileBytes || r.opens >= maxOpens {
		return nil, false
	}
	r.opens++
	b, err := os.ReadFile(p)
	if err != nil || len(b) > maxFileBytes {
		return nil, false
	}
	return b, true
}

// instr reads the instruction files in dir (AGENTS.md, GEMINI.md: no frontmatter, always loaded), whole. Only an
// entry named exactly so counts: on a file system that ignores case, opening AGENTS.md would also find agents.md,
// which agy may not read. A link is followed only within dir (read).
func (r *reader) instr(sc *Scope, dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if n := e.Name(); n == "AGENTS.md" || n == "GEMINI.md" {
			p := filepath.Join(dir, n)
			if b, ok := r.read(p, dir); ok {
				sc.Files = append(sc.Files, File{Path: p, Bytes: size(b)})
			}
		}
	}
}

// rules reads one rules/ folder: its .md files directly inside (agy's own extension, lower case), less README.md
// (agy's checker skips it) and AGENTS.md or GEMINI.md (always-on files in a plugin's rules/, not documented for a
// workspace's), hidden files and empty ones. A file judged Loaded counts for size when its trigger puts it in the
// CLI's prompt (always_on, glob): a manual rule is never loaded by the CLI ("The Antigravity CLI doesn't support
// rule mentions") and a model_decision rule is read by the agent on demand.
func (r *reader) rules(sc *Scope, dir, base string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".md") || strings.HasPrefix(n, ".") {
			continue
		}
		switch strings.ToLower(n) {
		case "readme.md", "agents.md", "gemini.md":
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) > maxRulesFiles {
		sc.Skipped += len(names) - maxRulesFiles
		names = names[:maxRulesFiles]
	}
	for _, n := range names {
		p := filepath.Join(dir, n)
		b, ok := r.read(p, base)
		if !ok {
			sc.Skipped++
			continue
		}
		if len(bytes.TrimSpace(b)) == 0 {
			continue
		}
		v := Judge(b)
		switch v.Kind {
		case Unknown:
			sc.Skipped++
		case Dropped:
			sc.Rules = append(sc.Rules, Rule{Path: p, Dropped: true})
		case Loaded:
			sc.Rules = append(sc.Rules, Rule{Path: p})
			if v.Trigger == "always_on" || v.Trigger == "glob" {
				sc.Files = append(sc.Files, File{Path: p, Bytes: size(b[v.BodyAt:])})
			}
		}
	}
}

// size is a body's bytes counted low: a byte order mark, carriage returns and every line holding "@[" (an include, which agy replaces
// with the included file's text, maybe shorter) left out. A file over only because of what it includes is missed.
func size(b []byte) int {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	n := 0
	for _, l := range bytes.SplitAfter(b, []byte("\n")) {
		if bytes.Contains(l, []byte("@[")) {
			continue
		}
		n += len(l) - bytes.Count(l, []byte("\r"))
	}
	return n
}

package messages

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every message key is used somewhere in the product code: as a string literal, or built from a literal prefix
// and a name that is itself a string of the code ("pl."+kind+".why", with kind one of the code's kinds), a literal
// suffix ("."+"agy") or a fmt pattern ("m_rows.%d.1"). A key nobody reads would only be translated for nothing.
// The check is generous (a literal anywhere counts), so it misses a key whose name happens to be another string
// of the code (a prefix family's name that is a kind elsewhere, for instance); it never fails on a key that is read.
func TestEveryKeyIsUsed(t *testing.T) {
	t.Parallel()
	fset, root := token.NewFileSet(), filepath.Join("..", "..")
	parse := func(p string) *ast.File {
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	lits := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch n := filepath.Base(p); {
		case err != nil:
			return err
		case d.IsDir() && p != root && (n == "testdata" || n == "messages" || strings.HasPrefix(n, ".")):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go"):
			return nil
		}
		ast.Inspect(parse(p), func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				s, _ := strconv.Unquote(l.Value)
				lits[s] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// a key reached through a user's own data file rather than the bundled one: a basis an advice.json in the settings
	// folder may give (the bundled catalogue has no "study")
	lits["basis_study"] = true
	var prefixes, suffixes []string
	var patterns []*regexp.Regexp
	names := map[string]bool{} // the strings of the code and of the bundled data files, in lower case
	for l := range lits {
		names[strings.ToLower(l)] = true
		part := len(l) >= 2 && len(l) < 40 && !strings.Contains(l, " ")
		switch {
		case strings.Contains(l, "%d") && len(l) < 60:
			patterns = append(patterns, regexp.MustCompile("^"+strings.ReplaceAll(regexp.QuoteMeta(l), "%d", "[0-9]+")+"$"))
		case part && strings.ContainsAny(l[len(l)-1:], "._"):
			prefixes = append(prefixes, l)
		case part && strings.ContainsAny(l[:1], "._"):
			suffixes = append(suffixes, l)
		}
	}
	data, _ := filepath.Glob(filepath.Join(root, "internal", "assets", "*.json"))
	for _, f := range data {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`"([^"\\]*)"`).FindAllStringSubmatch(string(b), -1) {
			names[strings.ToLower(m[1])] = true
		}
	}
	// named says a prefix family's name is one the code can make: one of the names, maybe with a literal prefix or suffix
	// of its own ("SETUP_"+"instr", level+"_d"), or a number
	named := func(seg string) bool {
		if _, err := strconv.Atoi(seg); err == nil || names[strings.ToLower(seg)] {
			return true
		}
		for l := range lits {
			if len(l) < 2 || len(l) >= len(seg) {
				continue
			}
			if r, ok := strings.CutPrefix(seg, l); ok && names[strings.ToLower(r)] {
				return true
			}
			if r, ok := strings.CutSuffix(seg, l); ok && names[strings.ToLower(r)] {
				return true
			}
		}
		return false
	}
	whole := func(k string) bool {
		return lits[k] || slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(k) })
	}
	used := func(k string) bool {
		return whole(k) || slices.ContainsFunc(prefixes, func(p string) bool {
			rest, ok := strings.CutPrefix(k, p)
			seg, _, _ := strings.Cut(rest, ".")
			return ok && named(seg) // "pl.NEVER_USED.why" is not used
		}) || slices.ContainsFunc(suffixes, func(s string) bool {
			rest, ok := strings.CutSuffix(k, s)
			return ok && whole(rest)
		})
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		ast.Inspect(parse(f), func(n ast.Node) bool {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				k, isKey := kv.Key.(*ast.BasicLit)
				_, isText := kv.Value.(*ast.BasicLit)
				if isKey && isText && k.Kind == token.STRING {
					if key, _ := strconv.Unquote(k.Value); !used(key) {
						t.Errorf("%s: key %q is not used", fset.Position(k.Pos()), key)
					}
				}
			}
			return true
		})
	}
}

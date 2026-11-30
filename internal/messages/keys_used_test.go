package messages

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every message key is used somewhere in the product code: as a string literal, or built from a literal prefix
// and a name that is itself a string of the code ("pl."+kind+".why", with kind one of the code's kinds), a literal
// suffix ("."+"agy") or a fmt pattern ("m_rows.%d.1"). A key nobody reads would only be translated for nothing.
// The check is generous (a literal anywhere counts), so it misses a key whose name happens to be another string
// of the code (a prefix family's name that is a kind elsewhere, for instance); it never fails on a key that is read.
var digits = regexp.MustCompile(`^[0-9]+$`)

func TestEveryKeyIsUsed(t *testing.T) {
	t.Parallel()
	lits := map[string]bool{}
	root := filepath.Join("..", "..")
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() && (info.Name() == "testdata" || info.Name() == "messages" || strings.HasPrefix(info.Name(), ".")) && p != root {
			return filepath.SkipDir
		}
		if info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var s scanner.Scanner
		fs := token.NewFileSet()
		s.Init(fs.AddFile(p, -1, len(src)), src, nil, 0)
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok == token.STRING {
				if u, err := strconv.Unquote(lit); err == nil {
					lits[u] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var prefixes, suffixes []string
	var patterns []*regexp.Regexp
	for l := range lits {
		switch {
		case strings.Contains(l, "%d") && len(l) < 60:
			patterns = append(patterns, regexp.MustCompile("^"+strings.ReplaceAll(regexp.QuoteMeta(l), "%d", "[0-9]+")+"$"))
		case len(l) >= 2 && len(l) < 40 && !strings.Contains(l, " ") && strings.ContainsAny(l[len(l)-1:], "._"):
			prefixes = append(prefixes, l)
		case len(l) >= 2 && len(l) < 40 && !strings.Contains(l, " ") && strings.ContainsAny(l[:1], "._"):
			suffixes = append(suffixes, l)
		}
	}
	// named says a prefix family's name is one the code can make: a string of the code or of the bundled data
	// files (a kind, a habit, a basis), maybe with a literal prefix or suffix of its own ("SETUP_"+"instr",
	// level+"_d"), compared without case, or a number
	lower := map[string]bool{}
	for l := range lits {
		lower[strings.ToLower(l)] = true
	}
	data, _ := filepath.Glob(filepath.Join(root, "internal", "assets", "*.json"))
	for _, f := range data {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case string:
				lower[strings.ToLower(x)] = true
			case []any:
				for _, y := range x {
					walk(y)
				}
			case map[string]any:
				for k, y := range x {
					lower[strings.ToLower(k)] = true
					walk(y)
				}
			}
		}
		walk(v)
	}
	named := func(seg string) bool {
		if digits.MatchString(seg) {
			return true
		}
		cands := []string{seg}
		for l := range lits {
			if len(l) >= 2 && len(l) < len(seg) {
				if r, ok := strings.CutPrefix(seg, l); ok {
					cands = append(cands, r)
				}
				if r, ok := strings.CutSuffix(seg, l); ok {
					cands = append(cands, r)
				}
			}
		}
		for _, c := range cands {
			if lower[strings.ToLower(c)] {
				return true
			}
		}
		return false
	}
	whole := func(k string) bool {
		if lits[k] {
			return true
		}
		for _, p := range patterns {
			if p.MatchString(k) {
				return true
			}
		}
		return false
	}
	// keys reached through a user's own data file rather than the bundled one: a basis an advice.json in the
	// settings folder may give (advice.go: official | study | ours | heuristic; the bundled catalogue has no "study")
	userData := map[string]bool{"basis_study": true}
	used := func(k string) bool {
		if whole(k) || userData[k] {
			return true
		}
		for _, p := range prefixes {
			// a prefix family ("pl."+kind+".why") counts only when the name after the prefix is itself a string
			// of the code (a kind, a habit, a state) or a number: "pl.NEVER_USED.why" is not used
			if rest, ok := strings.CutPrefix(k, p); ok {
				seg, _, _ := strings.Cut(rest, ".")
				if named(seg) {
					return true
				}
			}
		}
		for _, s := range suffixes {
			if strings.HasSuffix(k, s) && whole(strings.TrimSuffix(k, s)) {
				return true
			}
		}
		return false
	}
	files, _ := filepath.Glob("*.go")
	fs := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			k, ok := kv.Key.(*ast.BasicLit)
			if _, isText := kv.Value.(*ast.BasicLit); !ok || k.Kind != token.STRING || !isText {
				return true
			}
			if key, _ := strconv.Unquote(k.Value); !used(key) {
				t.Errorf("%s: key %q is not used", fs.Position(k.Pos()), key)
			}
			return true
		})
	}
}

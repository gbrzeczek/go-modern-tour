// Package complharness measures completion quality. It turns valid programs
// into completion requests by deleting code at many points, records the
// identifier that was there, and scores a server's answers by whether that
// identifier comes first (top-1) or among the first five (top-5).
//
// The same cases are sent to lsplite (through Server.Handle, as the editor
// does) and to real gopls, which serves as the oracle.
package complharness

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go-modernized-tour/analysis/lsplite"
)

// Kind classifies how a case was cut out of the program.
type Kind string

const (
	// Ident: the tail of an identifier is deleted (the first len/2 bytes
	// stay as the typed prefix); the rest of the file is intact.
	KindIdent Kind = "ident"
	// SelectorPkg: the tail of the name after `pkg.` is deleted, keeping a
	// prefix as for Ident (`fmt.Pri|("x")`).
	KindSelectorPkg Kind = "selector-pkg"
	// SelectorField: the same for a field or method name after `x.`.
	KindSelectorField Kind = "selector-field"
	// CallArg: a whole call argument is deleted; the expected identifier is
	// the one the argument starts with (`f(|, y)` for `f(x.a, y)` wants x).
	KindCallArg Kind = "call-arg"
	// LineTailIdent: as Ident, but everything after the cursor up to the end
	// of the line is deleted too, so the statement is unfinished.
	LineTailIdent Kind = "linetail-ident"
	// LineTailSelector: the cursor is right after a `.` and the rest of the
	// line is gone (`fmt.|`), the classic mid-edit completion.
	LineTailSelector Kind = "linetail-selector"
)

// Kinds lists every kind in report order.
var Kinds = []Kind{KindIdent, KindSelectorPkg, KindSelectorField, KindCallArg, LineTailIdent, LineTailSelector}

// Case is one completion request: Text with the cursor at Offset.
type Case struct {
	File     string // corpus-relative name
	Kind     Kind
	Text     string // edited program
	Offset   int    // cursor, byte offset into Text
	Pos      lsplite.Position
	Expected string // identifier the program had at the cursor
}

// ID identifies a case by file, kind and cursor (1-based line:UTF-16 column
// in the edited text).
func (c Case) ID() string {
	return fmt.Sprintf("%s:%d:%d:%s", c.File, c.Pos.Line+1, c.Pos.Character+1, c.Kind)
}

// Generate cuts completion cases out of src, a valid program. imp resolves
// its imports; it is needed to tell package selectors from field selectors
// and declarations from uses. The result is deterministic, sorted by
// position then kind.
func Generate(file, src string, imp types.Importer) []Case {
	a := lsplite.Check(src, imp)
	if a.File == nil || a.Info == nil {
		return nil
	}
	pos := func(n ast.Node) (int, int) {
		return a.Fset.Position(n.Pos()).Offset, a.Fset.Position(n.End()).Offset
	}
	lineEnd := func(o int) int {
		if i := strings.IndexByte(src[o:], '\n'); i >= 0 {
			return o + i
		}
		return len(src)
	}

	var cases []Case
	seen := map[string]bool{}
	add := func(kind Kind, text string, cursor int, expected string) {
		c := Case{File: file, Kind: kind, Text: text, Offset: cursor, Pos: lsplite.PositionOf(text, cursor), Expected: expected}
		if !seen[c.ID()] {
			seen[c.ID()] = true
			cases = append(cases, c)
		}
	}

	var stack []ast.Node
	ast.Inspect(a.File, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		var parent ast.Node
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		stack = append(stack, n)

		switch n := n.(type) {
		case *ast.Ident:
			if n.Name == "_" || a.Info.Uses[n] == nil {
				return true // declarations, package clause, blank
			}
			start, end := pos(n)
			if sel, ok := parent.(*ast.SelectorExpr); ok && sel.Sel == n {
				kind := KindSelectorField
				if x, ok := sel.X.(*ast.Ident); ok {
					if _, isPkg := a.Info.Uses[x].(*types.PkgName); isPkg {
						kind = KindSelectorPkg
					}
				}
				cursor := start + len(n.Name)/2
				add(kind, src[:cursor]+src[end:], cursor, n.Name)
				add(LineTailSelector, src[:start]+src[lineEnd(start):], start, n.Name)
				return true
			}
			cursor := start + len(n.Name)/2
			add(KindIdent, src[:cursor]+src[end:], cursor, n.Name)
			add(LineTailIdent, src[:cursor]+src[lineEnd(start):], cursor, n.Name)
		case *ast.CallExpr:
			for _, arg := range n.Args {
				head := headIdent(arg)
				if head == nil || head.Name == "_" || a.Info.Uses[head] == nil {
					continue
				}
				start, end := pos(arg)
				add(KindCallArg, src[:start]+src[end:], start, head.Name)
			}
		}
		return true
	})
	sort.SliceStable(cases, func(i, j int) bool {
		if cases[i].Offset != cases[j].Offset {
			return cases[i].Offset < cases[j].Offset
		}
		return cases[i].Kind < cases[j].Kind
	})
	return cases
}

// headIdent returns the identifier an expression starts with, or nil when it
// starts with something else (a literal, an operator, a keyword).
func headIdent(e ast.Expr) *ast.Ident {
	switch e := e.(type) {
	case *ast.Ident:
		return e
	case *ast.SelectorExpr:
		return headIdent(e.X)
	case *ast.CallExpr:
		return headIdent(e.Fun)
	case *ast.IndexExpr:
		return headIdent(e.X)
	case *ast.IndexListExpr:
		return headIdent(e.X)
	case *ast.SliceExpr:
		return headIdent(e.X)
	case *ast.TypeAssertExpr:
		return headIdent(e.X)
	case *ast.BinaryExpr:
		return headIdent(e.X)
	case *ast.CompositeLit:
		if e.Type != nil {
			return headIdent(e.Type)
		}
	}
	return nil
}

// Program is one corpus file.
type Program struct {
	Name string // stable name used in case IDs
	Src  string
}

// Corpus returns the fast corpus: the lesson programs and lsplite's valid
// test programs. root is the analysis module directory.
func Corpus(root string) ([]Program, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var out []Program
	for _, pattern := range []string{"../web/src/content/code/*.go", "lsplite/testdata/valid/*.go"} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			rel, _ := filepath.Rel(filepath.Join(root, ".."), f)
			p, err := readProgram(filepath.ToSlash(rel), f)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no corpus programs under %s", root)
	}
	return out, nil
}

// TourCorpus returns every .go file of the real Tour (x/website
// _content/tour), named "tour/<relative path>".
func TourCorpus(dir string) ([]Program, error) {
	var out []Program
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		p, err := readProgram("tour/"+filepath.ToSlash(rel), path)
		out = append(out, p)
		return err
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("no .go files under %s", dir)
	}
	return out, err
}

func readProgram(name, path string) (Program, error) {
	b, err := os.ReadFile(path)
	return Program{Name: name, Src: string(b)}, err
}

// GenerateAll generates the cases of every program, in corpus order.
func GenerateAll(progs []Program, imp types.Importer) []Case {
	var out []Case
	for _, p := range progs {
		out = append(out, Generate(p.Name, p.Src, imp)...)
	}
	return out
}

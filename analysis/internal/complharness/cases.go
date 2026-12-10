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
	"go/token"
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
	// When the argument is a field chain, the whole chain (x.a, as deep
	// completion offers it) counts too.
	KindCallArg Kind = "call-arg"
	// LineTailIdent: as Ident, but everything after the cursor up to the end
	// of the line is deleted too, so the statement is unfinished. If the
	// identifier starts a field chain (x in x.f.g), the chain counts too.
	LineTailIdent Kind = "linetail-ident"
	// LineTailSelector: the cursor is right after a `.` and the rest of the
	// line is gone (`fmt.|`), the classic mid-edit completion.
	LineTailSelector Kind = "linetail-selector"
	// Keyword: a statement keyword at the start of its line is cut to its
	// first len/2 bytes (at least one) and the rest of the line is gone
	// (`\tre|` for return).
	KindKeyword Kind = "keyword"
	// Deep: a chain of field selections from a variable (`i.w`, `p.a.b`)
	// is replaced by the first half of its last field name; the expected
	// label is the whole chain, as gopls's deep completion offers it.
	KindDeep Kind = "deep"
	// CallSnippet: the name of a called function or method is cut as in
	// LineTailIdent (the call's parentheses are gone too). A hit also needs
	// the item to insert the call: its insert text must start with `name(`.
	KindCallSnippet Kind = "call-snippet"
	// Unimported: an import spec is removed and, at a use of the package
	// (`pkg.Name`), the name is cut as in SelectorPkg. A hit also needs the
	// item to add the import of that very path (math/rand, not crypto/rand).
	KindUnimported Kind = "unimported"
	// UnimportedPkg: the same removal, and the package name of the use is
	// cut instead (`str|.ToUpper`); a hit is the package name with its
	// import.
	KindUnimportedPkg Kind = "unimported-pkg"
)

// Kinds lists every kind in report order.
var Kinds = []Kind{KindIdent, KindSelectorPkg, KindSelectorField, KindCallArg, LineTailIdent, LineTailSelector, KindKeyword, KindDeep, KindCallSnippet, KindUnimported, KindUnimportedPkg}

// NeedsUnimported reports whether a kind is about packages that aren't
// imported; gopls answers those only with completeUnimported on.
func (k Kind) NeedsUnimported() bool { return k == KindUnimported || k == KindUnimportedPkg }

// Case is one completion request: Text with the cursor at Offset.
type Case struct {
	File     string // corpus-relative name
	Kind     Kind
	Text     string // edited program
	Offset   int    // cursor, byte offset into Text
	Pos      lsplite.Position
	Expected string // identifier the program had at the cursor
	Also     string // another label that counts as a hit (call-arg: the whole field chain)
	Import   string // unimported kinds: the path the item must import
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
	addCase := func(c Case) {
		if !seen[c.ID()] {
			seen[c.ID()] = true
			cases = append(cases, c)
		}
	}
	add := func(kind Kind, text string, cursor int, expected string) {
		addCase(Case{File: file, Kind: kind, Text: text, Offset: cursor, Pos: lsplite.PositionOf(text, cursor), Expected: expected})
	}

	lineStartBlank := func(o int) bool {
		ls := strings.LastIndexByte(src[:o], '\n') + 1
		return strings.TrimSpace(src[ls:o]) == ""
	}
	keyword := func(p token.Pos, kw string) {
		start := a.Fset.Position(p).Offset
		if !lineStartBlank(start) {
			return // e.g. the if of "} else if"
		}
		cursor := start + max(len(kw)/2, 1)
		add(KindKeyword, src[:cursor]+src[lineEnd(start):], cursor, kw)
	}

	// Unimported kinds: remove each import spec in turn and cut the uses of
	// its package.
	for _, is := range a.File.Imports {
		if is.Name != nil {
			continue // renamed, blank or dot imports
		}
		pn, ok := a.Info.Implicits[is].(*types.PkgName)
		if !ok {
			continue
		}
		start, end := pos(is)
		start, end = specLines(src, start, end)
		noImport := src[:start] + src[end:]
		shift := func(o int) int { return o - (end - start) }
		var uses []*ast.Ident
		for id, obj := range a.Info.Uses {
			if obj == pn {
				uses = append(uses, id)
			}
		}
		sort.Slice(uses, func(i, j int) bool { return uses[i].Pos() < uses[j].Pos() })
		for _, id := range uses {
			x, _ := pos(id)
			sel := selectorOf(a.File, id)
			if sel == nil {
				continue
			}
			s, e := pos(sel.Sel)
			s, e, x = shift(s), shift(e), shift(x)
			cursor := s + len(sel.Sel.Name)/2
			text := noImport[:cursor] + noImport[e:]
			addCase(Case{File: file, Kind: KindUnimported, Text: text, Offset: cursor, Pos: lsplite.PositionOf(text, cursor),
				Expected: sel.Sel.Name, Import: pn.Imported().Path()})
			cursor = x + max(len(id.Name)/2, 1)
			text = noImport[:cursor] + noImport[x+len(id.Name):]
			addCase(Case{File: file, Kind: KindUnimportedPkg, Text: text, Offset: cursor, Pos: lsplite.PositionOf(text, cursor),
				Expected: id.Name, Import: pn.Imported().Path()})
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
			text := src[:cursor] + src[lineEnd(start):]
			c := Case{File: file, Kind: LineTailIdent, Text: text, Offset: cursor, Pos: lsplite.PositionOf(text, cursor), Expected: n.Name}
			// With the rest of the line gone, completing the whole field
			// chain n starts (n.f.g) is right too.
			var chain ast.Expr = n
			for i := len(stack) - 2; i >= 0; i-- {
				sel, ok := stack[i].(*ast.SelectorExpr)
				if !ok || sel.X != chain {
					break
				}
				chain = sel
			}
			if chain != ast.Expr(n) && fieldChain(a.Info, chain) {
				c.Also = types.ExprString(chain)
			}
			addCase(c)
		case *ast.IfStmt:
			keyword(n.If, "if")
		case *ast.ForStmt:
			keyword(n.For, "for")
		case *ast.RangeStmt:
			keyword(n.For, "for")
		case *ast.SwitchStmt:
			keyword(n.Switch, "switch")
		case *ast.TypeSwitchStmt:
			keyword(n.Switch, "switch")
		case *ast.SelectStmt:
			keyword(n.Select, "select")
		case *ast.ReturnStmt:
			keyword(n.Return, "return")
		case *ast.GoStmt:
			keyword(n.Go, "go")
		case *ast.DeferStmt:
			keyword(n.Defer, "defer")
		case *ast.BranchStmt:
			keyword(n.TokPos, n.Tok.String())
		case *ast.DeclStmt:
			if gd, ok := n.Decl.(*ast.GenDecl); ok {
				keyword(gd.TokPos, gd.Tok.String())
			}
		case *ast.SelectorExpr:
			if outer, ok := parent.(*ast.SelectorExpr); ok && outer.X == n {
				return true // only the whole chain
			}
			if call, ok := parent.(*ast.CallExpr); ok && call.Fun == n {
				return true
			}
			if fieldChain(a.Info, n) {
				start, end := pos(n)
				prefix := n.Sel.Name[:max(len(n.Sel.Name)/2, 1)]
				add(KindDeep, src[:start]+prefix+src[end:], start+len(prefix), types.ExprString(n))
			}
		case *ast.CallExpr:
			var name *ast.Ident
			switch fun := n.Fun.(type) {
			case *ast.Ident:
				name = fun
			case *ast.SelectorExpr:
				name = fun.Sel
			}
			if name != nil {
				switch a.Info.Uses[name].(type) {
				case *types.Func, *types.Builtin:
					start, _ := pos(name)
					cursor := start + len(name.Name)/2
					add(KindCallSnippet, src[:cursor]+src[lineEnd(start):], cursor, name.Name)
				}
			}
			for _, arg := range n.Args {
				head := headIdent(arg)
				if head == nil || head.Name == "_" || a.Info.Uses[head] == nil {
					continue
				}
				start, end := pos(arg)
				text := src[:start] + src[end:]
				c := Case{File: file, Kind: KindCallArg, Text: text, Offset: start, Pos: lsplite.PositionOf(text, start), Expected: head.Name}
				if fieldChain(a.Info, arg) {
					c.Also = types.ExprString(arg)
				}
				addCase(c)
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

// specLines widens an import spec's span to its whole line when it is alone
// on it, and to its whole declaration when it is `import "x"`.
func specLines(src string, start, end int) (int, int) {
	ls := strings.LastIndexByte(src[:start], '\n') + 1
	le := strings.IndexByte(src[end:], '\n')
	if le < 0 {
		le = len(src)
	} else {
		le += end + 1
	}
	before := strings.TrimSpace(src[ls:start])
	if before == "import" {
		return ls, le // import "x"
	}
	if before == "" && strings.TrimSpace(src[end:le]) == "" {
		return ls, le
	}
	return start, end
}

// selectorOf returns the selector expression whose X is id, or nil.
func selectorOf(f *ast.File, id *ast.Ident) *ast.SelectorExpr {
	var found *ast.SelectorExpr
	ast.Inspect(f, func(n ast.Node) bool {
		if found != nil || n == nil || n.Pos() > id.Pos() || n.End() < id.End() {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.X == id {
			found = sel
		}
		return true
	})
	return found
}

// fieldChain reports whether e is x.f or x.f.g... with every selection a
// field and x a variable (not a package).
func fieldChain(info *types.Info, e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		sel := info.Selections[e]
		if sel == nil || sel.Kind() != types.FieldVal {
			return false
		}
		if id, ok := e.X.(*ast.Ident); ok {
			v, ok := info.Uses[id].(*types.Var)
			return ok && !v.IsField()
		}
		return fieldChain(info, e.X)
	}
	return false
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
	for _, pattern := range []string{"../web/src/content/code/*/*.go", "lsplite/testdata/valid/*.go"} {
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

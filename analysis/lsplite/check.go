package lsplite

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// sizes match the Playground (linux/amd64), where programs run.
var sizes = types.SizesFor("gc", "amd64")

// Analysis is the result of checking one file. Fields after Diagnostics may be
// partial when the file has errors; later features (completion, hover) use them.
type Analysis struct {
	Src         string
	Diagnostics []Diagnostic
	Fset        *token.FileSet
	File        *ast.File
	Pkg         *types.Package
	Info        *types.Info
}

// Fix is a quick fix attached to a diagnostic (sent as Diagnostic.Data).
type Fix struct {
	Title string     `json:"title"`
	Edits []TextEdit `json:"edits"`
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type diagnosticData struct {
	Fixes []Fix `json:"fixes,omitempty"`
}

// Check parses and, when imp is non-nil, type-checks src as a main package.
// Like the compiler, it reports only syntax errors when there are any; the
// type information is still computed so editor features keep working.
func Check(src string, imp types.Importer) *Analysis {
	a := &Analysis{Src: src, Diagnostics: []Diagnostic{}, Fset: token.NewFileSet()}
	f, err := parser.ParseFile(a.Fset, "main.go", src, parser.AllErrors|parser.ParseComments|parser.SkipObjectResolution)
	a.File = f
	if list, ok := err.(scanner.ErrorList); ok {
		for _, e := range list {
			start := e.Pos.Offset
			a.add(start, widen(src, start), "syntax", e.Msg, nil)
		}
	}
	if imp == nil || f == nil {
		return a
	}
	syntaxErrors := len(a.Diagnostics) > 0

	a.Info = &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Implicits:  map[ast.Node]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Scopes:     map[ast.Node]*types.Scope{},
		Instances:  map[*ast.Ident]types.Instance{},
	}
	conf := types.Config{
		Importer: imp,
		Sizes:    sizes,
		Error: func(err error) {
			te, ok := err.(types.Error)
			if !ok || syntaxErrors {
				return
			}
			a.addTypeError(te)
		},
	}
	a.Pkg, _ = conf.Check("main", a.Fset, []*ast.File{f}, a.Info)
	if !syntaxErrors {
		a.checkFuncBodies()
	}
	return a
}

// checkFuncBodies reports body-less functions. go/types accepts them (the body
// could be in assembly) but a single-file program cannot provide one, and the
// compiler rejects them.
func (a *Analysis) checkFuncBodies() {
	for _, decl := range a.File.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body == nil {
			start := a.offset(fd.Name.Pos())
			a.add(start, a.offset(fd.Name.End()), "compiler", "missing function body", nil)
		}
	}
}

func (a *Analysis) add(start, end int, source, msg string, fixes []Fix) {
	d := Diagnostic{
		Range:    Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)},
		Severity: 1,
		Source:   source,
		Message:  msg,
	}
	if len(fixes) > 0 {
		d.Data = &diagnosticData{Fixes: fixes}
	}
	a.Diagnostics = append(a.Diagnostics, d)
}

func (a *Analysis) offset(p token.Pos) int {
	if !p.IsValid() {
		return 0
	}
	off := a.Fset.Position(p).Offset
	return min(max(off, 0), len(a.Src))
}

func (a *Analysis) addTypeError(te types.Error) {
	// Start where the compiler reports the error; take the end of the
	// offending expression from go/types when it lies after that.
	start := a.offset(te.Pos)
	end := identEnd(a.Src, start)
	if _, e, ok := errorSpan(te); ok && a.offset(e) > end {
		end = a.offset(e)
	}
	var fixes []Fix
	if unusedImport.MatchString(te.Msg) {
		if spec := a.importSpecAt(te.Pos); spec != nil {
			start, end = a.offset(spec.Pos()), a.offset(spec.End())
			fixes = a.removeImportFix(spec)
		}
	}
	a.add(start, end, "compiler", te.Msg, fixes)
}

var unusedImport = regexp.MustCompile(`^".*" imported( as \w+)? and not used$`)

// errorSpan reads the unexported start/end positions that go/types records
// for most errors (the same technique gopls uses). ok is false if the fields
// are missing in this Go version.
func errorSpan(te types.Error) (start, end token.Pos, ok bool) {
	v := reflect.ValueOf(te)
	s, e := v.FieldByName("go116start"), v.FieldByName("go116end")
	if !s.IsValid() || !e.IsValid() || s.Kind() != reflect.Int || e.Kind() != reflect.Int {
		return 0, 0, false
	}
	return token.Pos(s.Int()), token.Pos(e.Int()), true
}

// identEnd returns the end of the identifier or token at off, or widens by
// one character so a zero-width error stays visible.
func identEnd(src string, off int) int {
	end := off
	for end < len(src) {
		r, size := utf8.DecodeRuneInString(src[end:])
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			break
		}
		end += size
	}
	if end == off {
		return widen(src, off)
	}
	return end
}

func widen(src string, off int) int {
	if off < len(src) && src[off] != '\n' {
		_, size := utf8.DecodeRuneInString(src[off:])
		return off + size
	}
	return off
}

// importSpecAt returns the import spec containing pos, or nil.
func (a *Analysis) importSpecAt(pos token.Pos) *ast.ImportSpec {
	for _, is := range a.File.Imports {
		if is.Pos() <= pos && pos <= is.End() {
			return is
		}
	}
	return nil
}

// removeImportFix deletes an import spec: the whole line when the spec is
// alone on it, and the whole declaration when it is the only spec.
func (a *Analysis) removeImportFix(is *ast.ImportSpec) []Fix {
	start, end := a.offset(is.Pos()), a.offset(is.End())
	for _, decl := range a.File.Decls {
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.IMPORT && len(gd.Specs) == 1 && gd.Specs[0] == is {
			start, end = a.offset(gd.Pos()), a.offset(gd.End())
		}
	}
	start, end = a.lineSpan(start, end)
	path, _ := strconv.Unquote(is.Path.Value)
	return []Fix{{
		Title: "Remove unused import \"" + path + "\"",
		Edits: []TextEdit{{Range: Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)}}},
	}}
}

// lineSpan widens [start,end) to whole lines when nothing but whitespace (or a
// trailing comment) shares them, and also swallows one blank line if the
// span is surrounded by blank lines. Otherwise it returns the span unchanged.
func (a *Analysis) lineSpan(start, end int) (int, int) {
	src := a.Src
	ls := strings.LastIndexByte(src[:start], '\n') + 1
	le := strings.IndexByte(src[end:], '\n')
	if le < 0 {
		le = len(src)
	} else {
		le += end + 1
	}
	before := src[ls:start]
	after := strings.TrimSpace(strings.TrimSuffix(src[end:le], "\n"))
	if strings.TrimSpace(before) != "" || (after != "" && !strings.HasPrefix(after, "//")) {
		return start, end
	}
	blankBefore := ls >= 2 && src[ls-2] == '\n'
	if blankBefore && strings.HasPrefix(src[le:], "\n") {
		le++
	}
	return ls, le
}

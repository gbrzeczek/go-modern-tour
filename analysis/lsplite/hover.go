package lsplite

import (
	"encoding/json"
	"go/ast"
	"go/doc/comment"
	"go/format"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/types/objectpath"

	"go-modernized-tour/analysis/docindex"
)

// Hover is the result of textDocument/hover.
type Hover struct {
	Contents MarkupContent `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
}

// maxHoverMethods caps the methods listed under a type.
const maxHoverMethods = 30

// SetDocs installs one package's doc file (see package docindex).
func (s *Server) SetDocs(data []byte) error {
	p, err := docindex.Read(data)
	if err != nil {
		return err
	}
	s.pkgDocs[p.Path] = p
	return nil
}

// DocsNeeded tells the transport which package's doc file the request msg
// needs and the server doesn't have yet ("" if none). The worker fetches
// it and calls SetDocs before handing msg to Handle, so docs load the
// first time a package is hovered, not up front. Each path is asked for
// once (the file may not exist).
func (s *Server) DocsNeeded(msg string) string {
	var req struct {
		Method string `json:"method"`
		Params struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
		} `json:"params"`
	}
	if json.Unmarshal([]byte(msg), &req) != nil || s.imp == nil {
		return ""
	}
	uri := req.Params.TextDocument.URI
	src := s.docs[uri]
	off := OffsetOf(src, req.Params.Position)
	var obj types.Object
	switch req.Method {
	case "textDocument/hover":
		a := s.analyses[uri]
		if a == nil || a.Src != src || a.Info == nil {
			return ""
		}
		_, obj = objectAt(a, off)
	case "textDocument/signatureHelp":
		if _, _, o := callAt(src, off, s.imp, s.analyses[uri]); o != nil {
			obj = o
		}
	default:
		return ""
	}
	path := docPath(obj)
	if path == "" || s.pkgDocs[path] != nil || s.docsAsked[path] {
		return ""
	}
	s.docsAsked[path] = true
	return path
}

// DocsPrefetch returns the doc files worth loading in the background (they
// aren't loaded or asked for yet): the packages the open documents import,
// and the builtin docs. Completion items carry docs only from loaded files
// (see complete), so the worker calls this after each edit and fetches
// what it lists without holding up requests. Each path is listed once.
func (s *Server) DocsPrefetch() []string {
	if s.imp == nil {
		return nil
	}
	var paths []string
	want := func(path string) {
		if path != "" && s.pkgDocs[path] == nil && !s.docsAsked[path] {
			s.docsAsked[path] = true
			paths = append(paths, path)
		}
	}
	want(docindex.Builtin)
	for uri := range s.docs {
		if a := s.analyses[uri]; a != nil && a.Pkg != nil {
			for _, p := range a.Pkg.Imports() {
				want(p.Path())
			}
		}
	}
	sort.Strings(paths)
	return paths
}

// docPath is the doc file that documents obj: its package's, builtin's for
// predeclared objects, or the imported package's for a package name.
func docPath(obj types.Object) string {
	switch obj := obj.(type) {
	case nil:
		return ""
	case *types.PkgName:
		return obj.Imported().Path()
	}
	if obj.Pkg() == nil {
		return docindex.Builtin
	}
	if obj.Pkg().Name() == "main" {
		return "" // the user's own: docs come from the syntax tree
	}
	return obj.Pkg().Path()
}

func (s *Server) hover(uri string, pos Position) *Hover {
	src := s.docs[uri]
	a := s.analyses[uri]
	if a == nil || a.Src != src || a.Info == nil {
		return nil
	}
	return HoverAt(a, OffsetOf(src, pos), s.docFor)
}

// HoverAt describes the object at byte offset off of a's source: its
// declaration as Go code, its documentation (docs, for objects outside the
// user's package; from the syntax tree for the user's own) and a
// pkg.go.dev link for exported objects of other packages.
func HoverAt(a *Analysis, off int, docs func(*Analysis, types.Object) string) *Hover {
	node, obj := objectAt(a, off)
	if obj == nil {
		return nil
	}
	var b strings.Builder
	b.WriteString("```go\n")
	b.WriteString(declString(a, obj))
	b.WriteString("\n```")
	if d := docs(a, obj); d != "" {
		b.WriteString("\n\n")
		b.WriteString(d)
	}
	if url, text := docURL(obj); url != "" {
		b.WriteString("\n\n[`" + text + "` on pkg.go.dev](" + url + ")")
	}
	start, end := a.offset(node.Pos()), a.offset(node.End())
	return &Hover{
		Contents: MarkupContent{Kind: "markdown", Value: b.String()},
		Range:    &Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)},
	}
}

// objectAt returns the identifier (or import path) at off and the object it
// denotes, or nil.
func objectAt(a *Analysis, off int) (ast.Node, types.Object) {
	if a.File == nil || a.Info == nil {
		return nil, nil
	}
	tf := a.Fset.File(a.File.Pos())
	if tf == nil {
		return nil, nil
	}
	// At the end of an identifier (the cursor just after it) it still counts.
	for _, o := range []int{off, off - 1} {
		if o < 0 || o > tf.Size() {
			continue
		}
		pos := tf.Pos(o)
		path, _ := astutil.PathEnclosingInterval(a.File, pos, pos)
		if len(path) == 0 {
			continue
		}
		switch n := path[0].(type) {
		case *ast.Ident:
			if obj := a.Info.Uses[n]; obj != nil {
				return n, obj
			}
			if obj := a.Info.Defs[n]; obj != nil {
				return n, obj
			}
			if len(path) > 1 {
				if is, ok := path[1].(*ast.ImportSpec); ok && is.Name == n {
					return n, a.Info.Implicits[is]
				}
			}
		case *ast.BasicLit:
			if len(path) > 1 {
				if is, ok := path[1].(*ast.ImportSpec); ok {
					if obj := a.Info.Implicits[is]; obj != nil {
						return n, obj
					}
					if is.Name != nil {
						return n, a.Info.Defs[is.Name]
					}
				}
			}
		}
	}
	return nil, nil
}

// declString renders obj as a Go declaration, qualified relative to the
// user's package for objects of other packages.
func declString(a *Analysis, obj types.Object) string {
	qual := nameQualifier(a.Pkg)
	switch obj := obj.(type) {
	case *types.PkgName:
		return "package " + obj.Imported().Name() + " // import " + strconv.Quote(obj.Imported().Path())
	case *types.Builtin:
		if obj.Pkg() != nil { // unsafe
			return "func unsafe." + obj.Name() + unsafeSignatures[obj.Name()]
		}
		if sig, ok := builtinSignatures[obj.Name()]; ok {
			return "func " + obj.Name() + sig
		}
		return "func " + obj.Name()
	case *types.TypeName:
		return typeDecl(a, obj)
	case *types.Func:
		if recv := obj.Signature().Recv(); recv != nil {
			return methodString(obj, qual)
		}
	case *types.Const:
		return types.ObjectString(obj, qual) + " = " + obj.Val().String()
	case *types.Nil:
		return "var nil Type"
	}
	return types.ObjectString(obj, qual)
}

// methodString renders a method as `func (T) M(x int) error`.
func methodString(fn *types.Func, qual types.Qualifier) string {
	sig := fn.Signature()
	recv := ""
	if r := sig.Recv(); r != nil {
		recv = "(" + types.TypeString(r.Type(), qual) + ") "
	}
	return "func " + recv + fn.Name() + strings.TrimPrefix(types.TypeString(sig, qual), "func")
}

// typeDecl renders a type declaration, gofmt-formatted, with the declared
// methods below it. Types of other packages are shown as they are declared
// there (unqualified), without their unexported fields and methods.
func typeDecl(a *Analysis, obj *types.TypeName) string {
	qual := nameQualifier(a.Pkg)
	foreign := obj.Pkg() != nil && obj.Pkg() != a.Pkg
	if foreign {
		qual = nameQualifier(obj.Pkg())
	}
	name := obj.Name()
	if obj.IsAlias() {
		return "type " + name + " = " + types.TypeString(types.Unalias(obj.Type()), qual)
	}
	named, _ := obj.Type().(*types.Named)
	tparams := ""
	if named != nil && named.TypeParams().Len() > 0 {
		var ps []string
		for i := range named.TypeParams().Len() {
			tp := named.TypeParams().At(i)
			ps = append(ps, tp.Obj().Name()+" "+types.TypeString(tp.Constraint(), qual))
		}
		tparams = "[" + strings.Join(ps, ", ") + "]"
	}
	src := "type " + name + tparams + " " + typeLiteral(obj.Type().Underlying(), qual, foreign)
	if out, err := format.Source([]byte(src)); err == nil {
		src = string(out)
	}
	if named == nil || types.IsInterface(named) {
		return src
	}
	var methods []string
	for i := range named.NumMethods() {
		m := named.Method(i)
		if foreign && !m.Exported() {
			continue
		}
		if len(methods) == maxHoverMethods {
			methods = append(methods, "// ...")
			break
		}
		methods = append(methods, methodString(m, qual))
	}
	if len(methods) > 0 {
		src += "\n\n" + strings.Join(methods, "\n")
	}
	return src
}

// nameQualifier qualifies other packages' names by package name (not path:
// pic.Show, not golang.org/x/tour/pic.Show).
func nameQualifier(self *types.Package) types.Qualifier {
	return func(p *types.Package) string {
		if p == self {
			return ""
		}
		return p.Name()
	}
}

// typeLiteral renders a struct or interface type one member per line (for
// gofmt to align); other types as types.TypeString does. With foreign, a
// struct's unexported fields are left out and noted.
func typeLiteral(t types.Type, qual types.Qualifier, foreign bool) string {
	var lines []string
	switch t := t.(type) {
	case *types.Struct:
		filtered := false
		for i := range t.NumFields() {
			f := t.Field(i)
			if foreign && !f.Exported() {
				filtered = true
				continue
			}
			line := types.TypeString(f.Type(), qual)
			if !f.Embedded() {
				line = f.Name() + " " + line
			}
			if tag := t.Tag(i); tag != "" {
				line += " " + strconv.Quote(tag)
			}
			lines = append(lines, line)
		}
		if filtered {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, "// contains filtered or unexported fields")
		}
		if len(lines) == 0 {
			return "struct{}"
		}
		return "struct {\n\t" + strings.Join(lines, "\n\t") + "\n}"
	case *types.Interface:
		for i := range t.NumEmbeddeds() {
			lines = append(lines, types.TypeString(t.EmbeddedType(i), qual))
		}
		for i := range t.NumExplicitMethods() {
			m := t.ExplicitMethod(i)
			if foreign && !m.Exported() {
				continue
			}
			lines = append(lines, m.Name()+strings.TrimPrefix(types.TypeString(m.Type(), qual), "func"))
		}
		if len(lines) == 0 {
			return "interface{}"
		}
		return "interface {\n\t" + strings.Join(lines, "\n\t") + "\n}"
	}
	return types.TypeString(t, qual)
}

// unsafeSignatures are the signatures of the unsafe package's functions, as
// its documentation writes them.
var unsafeSignatures = map[string]string{
	"Alignof":    "(x ArbitraryType) uintptr",
	"Offsetof":   "(x ArbitraryType) uintptr",
	"Sizeof":     "(x ArbitraryType) uintptr",
	"Add":        "(ptr Pointer, len IntegerType) Pointer",
	"Slice":      "(ptr *ArbitraryType, len IntegerType) []ArbitraryType",
	"SliceData":  "(slice []ArbitraryType) *ArbitraryType",
	"String":     "(ptr *byte, len IntegerType) string",
	"StringData": "(str string) *byte",
}

// docURL returns the pkg.go.dev page of an object of another package (or a
// predeclared one) and the name to show for it.
func docURL(obj types.Object) (url, text string) {
	if pn, ok := obj.(*types.PkgName); ok {
		return docindex.BaseURL + "/" + pn.Imported().Path(), pn.Imported().Path()
	}
	if obj.Pkg() == nil {
		if obj.Parent() != types.Universe {
			return "", ""
		}
		return docindex.BaseURL + "/builtin#" + obj.Name(), obj.Name()
	}
	if obj.Pkg().Name() == "main" || !obj.Exported() {
		return "", ""
	}
	anchor := obj.Name()
	if obj.Pkg() != types.Unsafe && obj.Parent() != obj.Pkg().Scope() {
		// A method or field: Type.Name, the type from its objectpath.
		op, err := objectpath.For(obj)
		if err != nil {
			return "", ""
		}
		root, _, _ := strings.Cut(string(op), ".")
		if !token.IsExported(root) {
			return "", ""
		}
		anchor = root + "." + obj.Name()
	}
	return docindex.BaseURL + "/" + obj.Pkg().Path() + "#" + anchor, obj.Pkg().Name() + "." + anchor
}

// docFor returns the Markdown documentation of obj, or "".
func (s *Server) docFor(a *Analysis, obj types.Object) string {
	if obj == nil {
		return ""
	}
	if pn, ok := obj.(*types.PkgName); ok {
		if p := s.pkgDocs[pn.Imported().Path()]; p != nil {
			return p.Docs[""]
		}
		return ""
	}
	if obj.Pkg() == a.Pkg || (obj.Pkg() != nil && obj.Pkg().Name() == "main") {
		return userDoc(a, obj)
	}
	if obj.Pkg() == nil || obj.Pkg() == types.Unsafe {
		// Predeclared (or unsafe): keyed by name.
		path := docindex.Builtin
		if obj.Pkg() == types.Unsafe {
			path = "unsafe"
		}
		if p := s.pkgDocs[path]; p != nil {
			return p.Docs[obj.Name()]
		}
		return ""
	}
	p := s.pkgDocs[obj.Pkg().Path()]
	if p == nil {
		return ""
	}
	op, err := objectpath.For(obj)
	if err != nil {
		return ""
	}
	return p.Docs[string(op)]
}

// userDoc renders the doc comment of an object declared in the user's file,
// found in the syntax tree. Doc links to the user's own names stay plain
// text; links to imported packages point to pkg.go.dev.
func userDoc(a *Analysis, obj types.Object) string {
	if !obj.Pos().IsValid() || a.File == nil {
		return ""
	}
	path, _ := astutil.PathEnclosingInterval(a.File, obj.Pos(), obj.Pos())
	var cg *ast.CommentGroup
outer:
	for i, n := range path {
		switch n := n.(type) {
		case *ast.Field:
			cg = n.Doc
			if cg == nil {
				cg = n.Comment
			}
		case *ast.FuncDecl:
			cg = n.Doc
		case *ast.TypeSpec:
			cg = n.Doc
			if cg == nil && i+1 < len(path) {
				if gd, ok := path[i+1].(*ast.GenDecl); ok && len(gd.Specs) == 1 {
					cg = gd.Doc
				}
			}
		case *ast.ValueSpec:
			cg = n.Doc
			if cg == nil {
				cg = n.Comment
			}
			if cg == nil && i+1 < len(path) {
				if gd, ok := path[i+1].(*ast.GenDecl); ok {
					cg = gd.Doc
				}
			}
		case *ast.AssignStmt, *ast.BlockStmt, *ast.File:
			// A local declared with := or not in a declaration: no doc.
		default:
			continue
		}
		break outer
	}
	if cg == nil {
		return ""
	}
	imports := map[string]string{}
	for _, is := range a.File.Imports {
		if pn, ok := a.Info.Implicits[is].(*types.PkgName); ok {
			imports[pn.Name()] = pn.Imported().Path()
		} else if is.Name != nil {
			if pn, ok := a.Info.Defs[is.Name].(*types.PkgName); ok {
				imports[pn.Name()] = pn.Imported().Path()
			}
		}
	}
	scope := a.Pkg.Scope()
	p := &comment.Parser{
		LookupPackage: func(name string) (string, bool) {
			path, ok := imports[name]
			return path, ok
		},
		LookupSym: func(recv, name string) bool {
			if recv == "" {
				return scope.Lookup(name) != nil
			}
			tn, ok := scope.Lookup(recv).(*types.TypeName)
			if !ok {
				return false
			}
			m, _, _ := types.LookupFieldOrMethod(tn.Type(), true, a.Pkg, name)
			return m != nil
		},
	}
	return docindex.Markdown(cg.Text(), p, "")
}

package gendata

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/objectpath"

	"go-modernized-tour/analysis/docindex"
)

// packageDocs collects the doc comments of a package's exported objects
// (functions, types, methods, fields, interface methods, variables and
// constants) and of the package itself, as Markdown keyed by objectpath.
// Objects only reachable through unexported types are left out.
func packageDocs(p *packages.Package) (*docindex.Package, error) {
	dp, err := doc.NewFromFiles(p.Fset, p.Syntax, p.PkgPath, doc.PreserveAST)
	if err != nil {
		return nil, err
	}
	parser := dp.Parser()
	out := &docindex.Package{Path: p.PkgPath, Docs: map[string]string{}}
	if dp.Doc != "" {
		out.Docs[""] = docindex.Markdown(dp.Doc, parser, p.PkgPath)
	}
	add := func(id *ast.Ident, cg *ast.CommentGroup) {
		if cg == nil || !id.IsExported() {
			return
		}
		obj := p.TypesInfo.Defs[id]
		if obj == nil {
			return
		}
		op, err := objectpath.For(obj)
		if err != nil {
			return
		}
		if root, _, _ := strings.Cut(string(op), "."); !token.IsExported(root) {
			return // a method or field of an unexported type
		}
		if md := docindex.Markdown(cg.Text(), parser, p.PkgPath); md != "" {
			out.Docs[string(op)] = md
		}
	}
	for _, f := range p.Syntax {
		if strings.HasSuffix(p.Fset.File(f.Pos()).Name(), "_test.go") {
			continue
		}
		eachDoc(f, add)
	}
	return out, nil
}

// eachDoc calls add for every named declaration in f with its doc comment
// (or, for fields and specs without one, the trailing line comment, and for
// a declaration's only spec, the declaration's doc).
func eachDoc(f *ast.File, add func(*ast.Ident, *ast.CommentGroup)) {
	fields := func(n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if fl, ok := n.(*ast.Field); ok {
				cg := fl.Doc
				if cg == nil {
					cg = fl.Comment
				}
				for _, name := range fl.Names {
					add(name, cg)
				}
			}
			return true
		})
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			add(d.Name, d.Doc)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					cg := s.Doc
					if cg == nil && len(d.Specs) == 1 {
						cg = d.Doc
					}
					add(s.Name, cg)
					fields(s.Type)
				case *ast.ValueSpec:
					cg := s.Doc
					if cg == nil {
						cg = s.Comment
					}
					if cg == nil {
						cg = d.Doc
					}
					for _, name := range s.Names {
						add(name, cg)
					}
				}
			}
		}
	}
}

// docsByName collects the docs of the builtin or unsafe package, keyed by
// plain name: their objects are not in any package that objectpath could
// name (types.Universe, types.Unsafe).
func docsByName(path string) (*docindex.Package, error) {
	fset := token.NewFileSet()
	file := filepath.Join(runtime.GOROOT(), "src", path, path+".go")
	f, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	// Collect first: go/doc drops the unexported (predeclared) names.
	texts := map[string]string{}
	eachDoc(f, func(id *ast.Ident, cg *ast.CommentGroup) {
		if cg != nil {
			texts[id.Name] = cg.Text()
		}
	})
	dp, err := doc.NewFromFiles(fset, []*ast.File{f}, path, doc.AllDecls)
	if err != nil {
		return nil, err
	}
	parser := dp.Parser()
	out := &docindex.Package{Path: path, Docs: map[string]string{}}
	if dp.Doc != "" {
		out.Docs[""] = docindex.Markdown(dp.Doc, parser, path)
	}
	for name, text := range texts {
		out.Docs[name] = docindex.Markdown(text, parser, path)
	}
	return out, nil
}

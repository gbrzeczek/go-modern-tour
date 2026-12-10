package lsplite

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"go-modernized-tour/analysis/importindex"
)

// SetImportIndex installs the auto-import index (see package importindex)
// and republishes diagnostics, which may now carry "add import" fixes.
func (s *Server) SetImportIndex(data []byte) error {
	ix, err := importindex.Read(data)
	if err != nil {
		return err
	}
	s.index = ix
	for uri := range s.docs {
		s.publishDiagnostics(uri)
	}
	return nil
}

// importEdit returns the edit that adds `import "path"` to a's file, placed
// the way gofmt and goimports would keep it: in sorted order inside an
// import block, standard library first and other paths in a group after
// it; a single import becomes a block. Offsets refer to a.Src and to src,
// which must agree before limit (completion repairs the text only after the
// cursor). ok is false if the edit would land after limit.
func importEdit(a *Analysis, src string, limit int, path string) (TextEdit, bool) {
	quoted := strconv.Quote(path)
	var decls []*ast.GenDecl
	for _, d := range a.File.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
			decls = append(decls, gd)
		}
	}
	edit := func(start, end int, text string) (TextEdit, bool) {
		if end > limit || end > len(src) {
			return TextEdit{}, false
		}
		return TextEdit{Range: Range{Start: PositionOf(src, start), End: PositionOf(src, end)}, NewText: text}, true
	}
	lineEndOf := func(off int) int {
		if i := strings.IndexByte(src[off:], '\n'); i >= 0 {
			return off + i
		}
		return len(src)
	}
	std := isStd(path)

	if len(decls) == 0 {
		// After the package clause.
		at := lineEndOf(a.offset(a.File.Name.End()))
		return edit(at, at, "\n\nimport "+quoted)
	}
	for _, gd := range decls {
		if !gd.Lparen.IsValid() {
			continue
		}
		// Inside the first block.
		if len(gd.Specs) == 0 {
			return edit(a.offset(gd.Lparen), a.offset(gd.Rparen)+1, "(\n\t"+quoted+"\n)")
		}
		var lastSame, firstOther *ast.ImportSpec
		for _, sp := range gd.Specs {
			is := sp.(*ast.ImportSpec)
			p, _ := strconv.Unquote(is.Path.Value)
			if isStd(p) != std {
				if firstOther == nil {
					firstOther = is
				}
				continue
			}
			if p > path {
				// Before the first of its group that sorts after it.
				ls := a.lineStart(a.offset(is.Pos()))
				return edit(ls, ls, a.indentAt(is)+quoted+"\n")
			}
			lastSame = is
		}
		switch {
		case lastSame != nil:
			// After the last of its group.
			at := lineEndOf(a.offset(lastSame.End()))
			return edit(at, at, "\n"+a.indentAt(lastSame)+quoted)
		case std:
			// The first standard library import: a group before the others.
			ls := a.lineStart(a.offset(firstOther.Pos()))
			return edit(ls, ls, a.indentAt(firstOther)+quoted+"\n\n")
		default:
			// The first other import: a group after the standard library.
			last := gd.Specs[len(gd.Specs)-1].(*ast.ImportSpec)
			at := lineEndOf(a.offset(last.End()))
			return edit(at, at, "\n\n"+a.indentAt(last)+quoted)
		}
	}
	if len(decls) == 1 && len(decls[0].Specs) == 1 {
		// import "fmt" → import (\n\t"fmt"\n\t"strings"\n)
		gd := decls[0]
		is := gd.Specs[0].(*ast.ImportSpec)
		old := a.Src[a.offset(is.Pos()):a.offset(is.End())]
		p, _ := strconv.Unquote(is.Path.Value)
		var specs string
		switch {
		case isStd(p) != std && std:
			specs = "\t" + quoted + "\n\n\t" + old
		case isStd(p) != std:
			specs = "\t" + old + "\n\n\t" + quoted
		case p > path:
			specs = "\t" + quoted + "\n\t" + old
		default:
			specs = "\t" + old + "\n\t" + quoted
		}
		return edit(a.offset(gd.Pos()), a.offset(gd.End()), "import (\n"+specs+"\n)")
	}
	// Several single imports: one more after the last.
	at := lineEndOf(a.offset(decls[len(decls)-1].End()))
	return edit(at, at, "\nimport "+quoted)
}

// isStd reports whether path looks like a standard library path (no dot in
// its first element), as goimports groups them.
func isStd(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func (a *Analysis) lineStart(off int) int {
	return strings.LastIndexByte(a.Src[:off], '\n') + 1
}

// indentAt returns the whitespace before n on its line ("\t" if something
// else precedes it).
func (a *Analysis) indentAt(n ast.Node) string {
	off := a.offset(n.Pos())
	ls := a.lineStart(off)
	if ws := a.Src[ls:off]; strings.TrimSpace(ws) == "" {
		return ws
	}
	return "\t"
}

// addImportFixes attaches "Add import" quick fixes to "undefined: pkg"
// diagnostics where pkg is used as a qualifier (pkg.Name) and names one or
// more importable packages, most common first.
func (s *Server) addImportFixes(a *Analysis) {
	if s.index == nil || a.File == nil {
		return
	}
	for i, d := range a.Diagnostics {
		name, ok := strings.CutPrefix(d.Message, "undefined: ")
		if !ok || d.Data != nil {
			continue
		}
		end := OffsetOf(a.Src, d.Range.End)
		if !strings.HasPrefix(a.Src[end:], ".") {
			continue
		}
		var fixes []Fix
		for _, p := range s.index.ByName(name) {
			if e, ok := importEdit(a, a.Src, len(a.Src), p.Path); ok {
				fixes = append(fixes, Fix{Title: "Add import " + strconv.Quote(p.Path), Edits: []TextEdit{e}})
			}
		}
		if len(fixes) > 0 {
			a.Diagnostics[i].Data = &diagnosticData{Fixes: fixes}
		}
	}
}

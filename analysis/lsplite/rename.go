package lsplite

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
)

// Rename (textDocument/rename, textDocument/prepareRename) renames an
// object of the user's file and every reference to it. What else must
// change with it:
//
//   - a type that is embedded somewhere: the embedded field's name (s.T);
//     renaming the embedded field renames the type;
//   - a method: the methods with that name of the file's interfaces that
//     the receiver type implements and of the other types that implement
//     those interfaces, so that satisfaction is kept;
//   - a type switch variable (switch x := v.(type)): the variable of every
//     clause;
//   - an imported package's name: the import gets (or loses) a name.
//
// Rejected: built-in objects, objects of other packages, main and init,
// names already declared in the same scope or imported, fields and methods
// colliding with another of the same type (also promoted ones). Then the
// renamed file is type-checked again and every identifier must resolve to
// the same object as before: a renamed reference that would resolve to
// another object (the new name is declared in a scope in between) is
// shadowed, another reference that would now resolve to the renamed object
// is hidden by it. A rename that adds type errors (it breaks the
// implementation of an interface of another package, say) is rejected
// with the first one.

// RenameError is a rename that is not possible; the message says why.
type RenameError struct{ Msg string }

func (e *RenameError) Error() string { return e.Msg }

func renameErrorf(format string, args ...any) error {
	return &RenameError{Msg: fmt.Sprintf(format, args...)}
}

// PrepareRename returns the range of the identifier at off and its name,
// or why it can't be renamed.
func PrepareRename(a *Analysis, off int) (Range, string, error) {
	id, obj, err := renameTarget(a, off)
	if err != nil {
		return Range{}, "", err
	}
	_ = obj
	return a.rangeOf(id), id.Name, nil
}

// Rename returns the edits that rename the object at byte offset off of a's
// source to newName. imp type-checks the result.
func Rename(a *Analysis, off int, newName string, imp types.Importer) ([]TextEdit, error) {
	if !token.IsIdentifier(newName) {
		return nil, renameErrorf("%q is not a valid identifier", newName)
	}
	if newName == "_" {
		return nil, renameErrorf("cannot rename to the blank identifier")
	}
	_, obj, err := renameTarget(a, off)
	if err != nil {
		return nil, err
	}
	if obj.Name() == newName {
		return []TextEdit{}, nil
	}
	targets := a.renameSet(obj)
	if err := a.checkDeclConflicts(targets, newName); err != nil {
		return nil, err
	}

	// The edits: every identifier denoting a target.
	edits := map[int]TextEdit{} // by start offset
	add := func(n ast.Node, text string) {
		start, end := a.offset(n.Pos()), a.offset(n.End())
		edits[start] = TextEdit{Range: Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)}, NewText: text}
	}
	for id, o := range a.Info.Defs {
		if o != nil && targets[origin(o)] {
			add(id, newName)
		}
	}
	for id, o := range a.Info.Uses {
		if targets[origin(o)] {
			add(id, newName)
		}
	}
	// A type switch variable is declared by an identifier go/types records
	// no object for (each clause has its own).
	ast.Inspect(a.File, func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSwitchStmt); ok {
			if as, ok := ts.Assign.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(ts.Body.List) > 0 {
				if o := a.Info.Implicits[ts.Body.List[0]]; o != nil && targets[o] {
					add(as.Lhs[0], newName)
				}
			}
		}
		return true
	})
	for n, o := range a.Info.Implicits {
		pn, ok := o.(*types.PkgName)
		if !ok || !targets[pn] {
			continue
		}
		// The import itself: name it, or drop a name that becomes the
		// package's own.
		is := n.(*ast.ImportSpec)
		switch {
		case is.Name == nil && newName != pn.Imported().Name():
			start := a.offset(is.Path.Pos())
			edits[start] = TextEdit{Range: Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, start)}, NewText: newName + " "}
		case is.Name != nil && newName == pn.Imported().Name():
			start, end := a.offset(is.Name.Pos()), a.offset(is.Path.Pos())
			edits[start] = TextEdit{Range: Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)}}
		}
	}
	for id, o := range a.Info.Defs {
		// A named import (x "fmt"): Defs holds its PkgName.
		if pn, ok := o.(*types.PkgName); ok && targets[pn] && newName == pn.Imported().Name() {
			start, end := a.offset(id.Pos()), a.offset(id.End())
			for end < len(a.Src) && a.Src[end] == ' ' {
				end++
			}
			edits[start] = TextEdit{Range: Range{Start: PositionOf(a.Src, start), End: PositionOf(a.Src, end)}}
		}
	}
	list := make([]TextEdit, 0, len(edits))
	starts := make([]int, 0, len(edits))
	for start := range edits {
		starts = append(starts, start)
	}
	sort.Ints(starts)
	for _, start := range starts {
		list = append(list, edits[start])
	}
	if err := a.checkResolution(list, targets, obj, newName, imp); err != nil {
		return nil, err
	}
	return list, nil
}

// renameTarget returns the identifier at off and the object to rename, or
// why it can't be renamed.
func renameTarget(a *Analysis, off int) (*ast.Ident, types.Object, error) {
	node, obj := objectAt(a, off)
	id, ok := node.(*ast.Ident)
	if !ok {
		if ts := a.typeSwitchVarAt(off); ts != nil {
			return ts.id, ts.objs[0], nil
		}
		return nil, nil, renameErrorf("no identifier to rename here")
	}
	if obj == nil {
		return nil, nil, renameErrorf("no identifier to rename here")
	}
	obj = origin(obj)
	if v, ok := obj.(*types.Var); ok && v.Embedded() {
		// The embedded field is named after its type: rename the type.
		tn := embeddedTypeName(v)
		if tn == nil || tn.Pkg() != a.Pkg {
			return nil, nil, renameErrorf("cannot rename the embedded field %s: its type is declared in another package", v.Name())
		}
		obj = tn
	}
	switch {
	case obj.Pkg() == nil:
		return nil, nil, renameErrorf("cannot rename the built-in %s", obj.Name())
	case obj.Pkg() != a.Pkg:
		if _, ok := obj.(*types.PkgName); !ok {
			return nil, nil, renameErrorf("cannot rename %s: it is declared in package %s", obj.Name(), obj.Pkg().Path())
		}
	}
	if fn, ok := obj.(*types.Func); ok && fn.Parent() == a.Pkg.Scope() && (fn.Name() == "main" || fn.Name() == "init") {
		return nil, nil, renameErrorf("cannot rename the %s function: the program needs it", fn.Name())
	}
	if pn, ok := obj.(*types.PkgName); ok && (pn.Name() == "." || pn.Name() == "_") {
		return nil, nil, renameErrorf("cannot rename a %s import", pn.Name())
	}
	return id, obj, nil
}

// origin maps an object of an instantiated generic type or function to its
// declaration.
func origin(o types.Object) types.Object {
	switch o := o.(type) {
	case *types.Func:
		return o.Origin()
	case *types.Var:
		return o.Origin()
	}
	return o
}

func embeddedTypeName(v *types.Var) *types.TypeName {
	t := types.Unalias(v.Type())
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	if n, ok := t.(*types.Named); ok {
		return n.Origin().Obj()
	}
	return nil
}

type typeSwitchVar struct {
	id   *ast.Ident
	objs []types.Object // one per clause
}

// typeSwitchVarAt returns the symbolic variable of `switch x := v.(type)`
// when off is on its declaration (go/types defines one per clause, not
// at x).
func (a *Analysis) typeSwitchVarAt(off int) *typeSwitchVar {
	var found *typeSwitchVar
	ast.Inspect(a.File, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSwitchStmt)
		if !ok || found != nil {
			return found == nil
		}
		as, ok := ts.Assign.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 {
			return true
		}
		id, ok := as.Lhs[0].(*ast.Ident)
		if !ok || off < a.offset(id.Pos()) || off > a.offset(id.End()) {
			return true
		}
		tv := &typeSwitchVar{id: id}
		for _, s := range ts.Body.List {
			if o := a.Info.Implicits[s]; o != nil {
				tv.objs = append(tv.objs, o)
			}
		}
		if len(tv.objs) > 0 {
			found = tv
		}
		return false
	})
	return found
}

// renameSet returns every object that must be renamed with obj.
func (a *Analysis) renameSet(obj types.Object) map[types.Object]bool {
	set := map[types.Object]bool{obj: true}
	// A type switch variable: all clauses' variables.
	if v, ok := obj.(*types.Var); ok {
		for n, o := range a.Info.Implicits {
			if o == obj {
				if cc, ok := n.(*ast.CaseClause); ok {
					for _, other := range a.typeSwitchObjects(cc) {
						set[other] = true
					}
				}
			}
		}
		_ = v
	}
	// A type: the embedded fields named after it.
	if tn, ok := obj.(*types.TypeName); ok {
		for _, o := range a.Info.Defs {
			if v, ok := o.(*types.Var); ok && v.Embedded() && embeddedTypeName(v) == tn {
				set[v] = true
			}
		}
	}
	// A method: keep interface satisfaction among the file's types.
	if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() != nil {
		var named []*types.TypeName
		for _, name := range a.Pkg.Scope().Names() {
			if tn, ok := a.Pkg.Scope().Lookup(name).(*types.TypeName); ok && !tn.IsAlias() {
				named = append(named, tn)
			}
		}
		work := []*types.Func{fn}
		for len(work) > 0 {
			m := work[0]
			work = work[1:]
			for _, it := range named {
				iface, ok := it.Type().Underlying().(*types.Interface)
				if !ok {
					continue
				}
				im := methodNamed(iface, m.Name())
				if im == nil {
					continue
				}
				coupled := im == m // m is this interface's method
				recv := m.Signature().Recv().Type()
				if !coupled && !types.IsInterface(recv) {
					coupled = implements(recv, iface)
				}
				if !coupled {
					continue
				}
				// The interface's method, and that of every type of the
				// file implementing the interface.
				var more []*types.Func
				more = append(more, im)
				for _, ct := range named {
					if types.IsInterface(ct.Type()) {
						continue
					}
					if implements(ct.Type(), iface) {
						if cm, _, _ := types.LookupFieldOrMethod(ct.Type(), true, a.Pkg, m.Name()); cm != nil {
							if f, ok := cm.(*types.Func); ok && f.Pkg() == a.Pkg {
								more = append(more, f)
							}
						}
					}
				}
				for _, f := range more {
					f = f.Origin()
					if !set[f] {
						set[f] = true
						work = append(work, f)
					}
				}
			}
		}
	}
	return set
}

func methodNamed(iface *types.Interface, name string) *types.Func {
	for i := range iface.NumMethods() {
		if m := iface.Method(i); m.Name() == name {
			return m
		}
	}
	return nil
}

// implements reports whether T or *T implements iface.
func implements(t types.Type, iface *types.Interface) bool {
	if iface.NumMethods() == 0 {
		return false // everything does: no coupling
	}
	return types.Implements(t, iface) || types.Implements(types.NewPointer(t), iface)
}

func (a *Analysis) typeSwitchObjects(cc *ast.CaseClause) []types.Object {
	var out []types.Object
	ast.Inspect(a.File, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSwitchStmt)
		if !ok {
			return true
		}
		for _, s := range ts.Body.List {
			if s == cc {
				for _, s := range ts.Body.List {
					if o := a.Info.Implicits[s]; o != nil {
						out = append(out, o)
					}
				}
				return false
			}
		}
		return true
	})
	return out
}

// checkDeclConflicts rejects names already declared where a target is:
// in the same scope (or, for package-level names, among the imports), or
// as a field or method of the same type.
func (a *Analysis) checkDeclConflicts(targets map[types.Object]bool, newName string) error {
	fileScope := a.Info.Scopes[a.File]
	for t := range targets {
		if _, ok := t.(*types.PkgName); ok {
			// An import's name lives in the file scope: no package-level
			// name may have it.
			if o := a.Pkg.Scope().Lookup(newName); o != nil {
				return renameErrorf("cannot rename %s to %s: it would conflict with %s", t.Name(), newName, a.describe(o))
			}
			if o := fileScope.Lookup(newName); o != nil {
				return renameErrorf("cannot rename %s to %s: it would conflict with %s", t.Name(), newName, a.describe(o))
			}
			continue
		}
		if v, ok := t.(*types.Var); ok && v.IsField() {
			if st := a.structOf(v); st != nil {
				if o, _, _ := types.LookupFieldOrMethod(st, true, a.Pkg, newName); o != nil {
					return renameErrorf("cannot rename field %s to %s: %s already has %s", v.Name(), newName, types.TypeString(st, types.RelativeTo(a.Pkg)), a.describe(o))
				}
			}
			continue
		}
		if fn, ok := t.(*types.Func); ok && fn.Signature().Recv() != nil {
			recv := fn.Signature().Recv().Type()
			if o, _, _ := types.LookupFieldOrMethod(recv, true, a.Pkg, newName); o != nil && !targets[origin(o)] {
				return renameErrorf("cannot rename method %s to %s: %s already has %s", fn.Name(), newName, types.TypeString(deref(recv), types.RelativeTo(a.Pkg)), a.describe(o))
			}
			continue
		}
		scope := t.Parent()
		if scope == nil {
			continue
		}
		if o := scope.Lookup(newName); o != nil && !targets[o] {
			return renameErrorf("cannot rename %s to %s: %s is already declared in the same scope", t.Name(), newName, a.describe(o))
		}
		if scope == a.Pkg.Scope() {
			if o := fileScope.Lookup(newName); o != nil {
				return renameErrorf("cannot rename %s to %s: it would conflict with %s", t.Name(), newName, a.describe(o))
			}
		}
	}
	return nil
}

// structOf returns the (named, if there is one) struct type declaring field
// v in the user's file.
func (a *Analysis) structOf(v *types.Var) types.Type {
	var found types.Type
	check := func(t types.Type) bool {
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return false
		}
		for i := range st.NumFields() {
			if st.Field(i) == v {
				found = t
				return true
			}
		}
		return false
	}
	for _, name := range a.Pkg.Scope().Names() {
		if tn, ok := a.Pkg.Scope().Lookup(name).(*types.TypeName); ok && check(tn.Type()) {
			return found
		}
	}
	for _, tv := range a.Info.Types {
		if tv.Type != nil && check(tv.Type) {
			return found
		}
	}
	return nil
}

// describe names an object and where it is declared.
func (a *Analysis) describe(o types.Object) string {
	kind := "the name"
	switch o := o.(type) {
	case *types.Var:
		kind = "variable"
		if o.IsField() {
			kind = "field"
		}
	case *types.Func:
		kind = "function"
		if o.Signature().Recv() != nil {
			kind = "method"
		}
	case *types.TypeName:
		kind = "type"
	case *types.Const:
		kind = "constant"
	case *types.PkgName:
		kind = "import"
	case *types.Label:
		kind = "label"
	}
	s := kind + " " + o.Name()
	if o.Pkg() == a.Pkg && o.Pos().IsValid() {
		p := a.Fset.Position(o.Pos())
		s += fmt.Sprintf(" (line %d)", p.Line)
	}
	return s
}

// checkResolution type-checks the renamed source and makes sure every
// identifier denotes what it did before.
func (a *Analysis) checkResolution(edits []TextEdit, targets map[types.Object]bool, obj types.Object, newName string, imp types.Importer) error {
	type edit struct{ start, end, delta int }
	var es []edit
	var b strings.Builder
	last := 0
	for _, e := range edits {
		start, end := OffsetOf(a.Src, e.Range.Start), OffsetOf(a.Src, e.Range.End)
		b.WriteString(a.Src[last:start])
		b.WriteString(e.NewText)
		last = end
		es = append(es, edit{start, end, len(e.NewText) - (end - start)})
	}
	b.WriteString(a.Src[last:])
	// shift maps an offset of the old source that is not inside an edit to
	// the new source.
	shift := func(off int) int {
		d := 0
		for _, e := range es {
			if e.start < off {
				d += e.delta
			}
		}
		return off + d
	}
	n := Check(b.String(), imp)
	if n.File == nil || n.Info == nil || len(n.Diagnostics) > 0 && n.Diagnostics[0].Source == "syntax" {
		return renameErrorf("cannot rename %s to %s: the result does not parse", obj.Name(), newName)
	}
	newIdents := map[int]types.Object{}
	for id, o := range n.Info.Defs {
		if o != nil {
			newIdents[n.offset(id.Pos())] = o
		}
	}
	for id, o := range n.Info.Uses {
		newIdents[n.offset(id.Pos())] = o // a use wins over a def (embedded fields)
	}
	declAt := func(o types.Object, an *Analysis) int {
		return an.offset(o.Pos())
	}
	same := func(old, nw types.Object) bool {
		old, nw = origin(old), origin(nw)
		if targets[old] {
			return nw.Name() == newName && declAt(nw, n) == shift(declAt(old, a))
		}
		if opn, ok := old.(*types.PkgName); ok {
			npn, ok := nw.(*types.PkgName)
			return ok && npn.Imported().Path() == opn.Imported().Path() && npn.Name() == opn.Name()
		}
		if old.Pkg() == a.Pkg && old.Pos().IsValid() {
			return nw.Pkg() == n.Pkg && nw.Name() == old.Name() && declAt(nw, n) == shift(declAt(old, a))
		}
		return old == nw // another package's or a predeclared object
	}
	type ref struct {
		id  *ast.Ident
		obj types.Object
	}
	var refs []ref
	for id, o := range a.Info.Uses {
		refs = append(refs, ref{id, o})
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].id.Pos() < refs[j].id.Pos() })
	for _, r := range refs {
		at := a.offset(r.id.Pos())
		nw := newIdents[shift(at)]
		if nw == nil || same(r.obj, nw) {
			continue
		}
		line := a.Fset.Position(r.id.Pos()).Line
		if targets[origin(r.obj)] {
			return renameErrorf("cannot rename %s to %s: the reference on line %d would refer to %s instead (it is shadowed there)",
				obj.Name(), newName, line, n.describe(nw))
		}
		return renameErrorf("cannot rename %s to %s: it would hide %s, referenced on line %d",
			obj.Name(), newName, a.describe(r.obj), line)
	}
	if errs, was := typeErrors(n), typeErrors(a); len(errs) > len(was) {
		return renameErrorf("cannot rename %s to %s: %s", obj.Name(), newName, firstNew(errs, was))
	}
	return nil
}

func typeErrors(a *Analysis) []string {
	var out []string
	for _, d := range a.Diagnostics {
		if d.Source != "syntax" {
			out = append(out, d.Message)
		}
	}
	return out
}

// firstNew returns the first of errs not in was (by message), or the first.
func firstNew(errs, was []string) string {
	seen := map[string]int{}
	for _, e := range was {
		seen[e]++
	}
	for _, e := range errs {
		if seen[e] > 0 {
			seen[e]--
			continue
		}
		return e
	}
	return errs[0]
}

func (a *Analysis) rangeOf(n ast.Node) Range {
	return Range{Start: PositionOf(a.Src, a.offset(n.Pos())), End: PositionOf(a.Src, a.offset(n.End()))}
}

// prepareRename serves textDocument/prepareRename.
func (s *Server) prepareRename(uri string, pos Position) (any, *rpcError) {
	a, err := s.current(uri)
	if err != nil {
		return nil, err
	}
	r, name, e := PrepareRename(a, OffsetOf(a.Src, pos))
	if e != nil {
		return nil, &rpcError{Code: requestFailed, Message: e.Error()}
	}
	return map[string]any{"range": r, "placeholder": name}, nil
}

// rename serves textDocument/rename.
func (s *Server) rename(uri string, pos Position, newName string) (any, *rpcError) {
	a, err := s.current(uri)
	if err != nil {
		return nil, err
	}
	edits, e := Rename(a, OffsetOf(a.Src, pos), newName, s.imp)
	if e != nil {
		return nil, &rpcError{Code: requestFailed, Message: e.Error()}
	}
	return map[string]any{"changes": map[string][]TextEdit{uri: edits}}, nil
}

// requestFailed is LSP's RequestFailed error code.
const requestFailed = -32803

// current returns the type-checked analysis of the document's current text.
func (s *Server) current(uri string) (*Analysis, *rpcError) {
	a := s.analyses[uri]
	if a == nil || a.Src != s.docs[uri] || a.Info == nil || s.imp == nil {
		return nil, &rpcError{Code: requestFailed, Message: "the type information is not ready yet"}
	}
	for _, d := range a.Diagnostics {
		if d.Source == "syntax" {
			return nil, &rpcError{Code: requestFailed, Message: "cannot rename while the file has syntax errors (line " + strconv.Itoa(d.Range.Start.Line+1) + ")"}
		}
	}
	return a, nil
}

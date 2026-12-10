package lsplite

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/types/typeutil"

	"go-modernized-tour/analysis/importindex"
	"go-modernized-tour/analysis/internal/fuzzy"
)

// Completion follows gopls (internal/golang/completion) closely enough that
// its rankings are comparable, which internal/complharness measures:
// candidates are scored stdScore, multiplied by highScore when their type
// matches the type expected at the cursor, adjusted by the same small factors
// as gopls, multiplied by the fuzzy match score of the typed prefix, and
// sorted by score, then label. See docs/PLAN.md (phase 4).

const (
	lowScore  = 0.01
	stdScore  = 1.0
	highScore = 10.0
)

// LSP CompletionItemKind values.
const (
	kindMethod    = 2
	kindFunction  = 3
	kindField     = 5
	kindVariable  = 6
	kindInterface = 8
	kindModule    = 9
	kindKeyword   = 14
	kindStruct    = 22
	kindConstant  = 21
	kindClass     = 7
)

// maxItems caps the response; the editor only shows the top few anyway.
const maxItems = 100

type candidate struct {
	obj         types.Object // nil for keywords
	label       string
	score       float64
	path        []types.Object // deep completion: objects selected before obj
	invoked     uint64         // bit i: path[i] is called, as in a.f().g
	addressable bool
	unimported  *unimported // obj is nil: a package or member to import
}

// unimported is a candidate from a package the file doesn't import yet.
type unimported struct {
	pkg *importindex.Package
	sym *importindex.Symbol // nil for the package name itself
}

// maxDeepItems is how many deep candidates (a.b) are kept, as in gopls.
const maxDeepItems = 3

// maxSearched bounds the deep search (gopls bounds it by time instead).
const maxSearched = 20000

// CompletionOptions are the client's capabilities that change the items.
type CompletionOptions struct {
	Snippets bool               // complete calls as name(|) when the client supports snippets
	Imports  *importindex.Index // offer members of packages not imported yet (nil: don't)
	// Docs returns an object's Markdown documentation, or "" (nil: none).
	// The first maxDocItems items get its first paragraph.
	Docs func(*Analysis, types.Object) string
}

// maxDocItems is how many items (best first) carry documentation: the
// editor shows the docs of the selected item, which is nearly always one
// of the first few, and every doc adds to the response.
const maxDocItems = 10

// maxDocLen caps one item's documentation (bytes, cut at a word).
const maxDocLen = 500

// synopsis is the first paragraph of Markdown documentation, at most
// maxDocLen bytes: gopls also sends a synopsis rather than the whole doc.
func synopsis(md string) string {
	md = strings.TrimSpace(md)
	if i := strings.Index(md, "\n\n"); i >= 0 {
		md = md[:i]
	}
	if len(md) > maxDocLen {
		cut := strings.LastIndexAny(md[:maxDocLen], " \n")
		if cut < maxDocLen/2 {
			cut = maxDocLen
			for cut > 0 && !utf8.RuneStart(md[cut]) {
				cut--
			}
		}
		md = strings.TrimRight(md[:cut], " \n") + " …"
	}
	return md
}

// completer holds the state of one completion request.
type completer struct {
	a         *Analysis
	pos       token.Pos             // cursor
	path      []ast.Node            // innermost first; path[0] is the identifier at the cursor
	ident     *ast.Ident            // identifier being completed (may be the placeholder)
	expr      ast.Expr              // ident, or the selector expression whose Sel is ident
	exp       types.Type            // expected type at the cursor, nil if unknown
	want      func(types.Type) bool // a coarser expectation when exp is nil
	member    string                // the selector after the cursor: x.member
	index     *importindex.Index    // auto-import, may be nil
	imp       types.Importer
	inType    bool             // the cursor is where a type is expected
	constr    *types.Interface // ... a type argument with this constraint
	typeWant  types.Type       // ... this type, known from the context (p = make([]▮, n))
	inDecl    bool             // ... directly in a type declaration
	matcher   *fuzzy.Matcher
	prefix    string // typed part of the identifier
	assignees int    // x, y := ▮ or var x, y = ▮: the number of variables
	items     []candidate
	seen      map[string]bool
	queue     []candidate // top-level candidates for deepSearch
	deep      [maxDeepItems]float64
}

// Complete returns the completion items at byte offset off of src, best
// first. last, if non-nil, is a check of src that can be reused.
func Complete(src string, off int, imp types.Importer, last *Analysis, opts CompletionOptions) []CompletionItem {
	items := []CompletionItem{}
	if imp == nil {
		return items
	}
	off = min(max(off, 0), len(src))
	start := off
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(src[:start])
		if !isIdentRune(r) {
			break
		}
		start -= size
	}
	end := off
	for end < len(src) {
		r, size := utf8.DecodeRuneInString(src[end:])
		if !isIdentRune(r) {
			break
		}
		end += size
	}
	if start < off && unicode.IsDigit(rune(src[start])) {
		return items // a number literal
	}
	// Call parentheses already follow: don't insert another pair.
	hasParens := strings.HasPrefix(src[end:], "(")

	// Mid-edit recovery (a): with nothing typed yet, insert a placeholder
	// identifier so that `fmt.|` or `f(|)` parse as `fmt._` and `f(_)`.
	text := src
	if start == end {
		text = src[:off] + "_" + src[off:]
		end = off + 1
	}
	// Mid-edit recovery (b): close what the unfinished line left open.
	text = repairLine(text, off, end)
	a := last
	if a == nil || a.Src != text || a.Info == nil {
		a = Check(text, imp)
	}
	if a.File == nil || a.Info == nil || a.Pkg == nil {
		return items
	}
	tf := a.Fset.File(a.File.Pos())
	if tf == nil {
		return items
	}
	c := &completer{
		a:       a,
		pos:     tf.Pos(off),
		matcher: fuzzy.NewMatcher(src[start:off]),
		prefix:  src[start:off],
		seen:    map[string]bool{},
		index:   opts.Imports,
		imp:     imp,
	}
	if c.inCommentOrString() {
		return items
	}
	path, _ := astutil.PathEnclosingInterval(a.File, tf.Pos(start), tf.Pos(end))
	if len(path) == 0 {
		return items
	}
	id, ok := path[0].(*ast.Ident)
	if !ok || id.Pos() != tf.Pos(start) {
		return items // not on an identifier (e.g. a keyword, or code the parser dropped)
	}
	c.path, c.ident, c.expr = path, id, id

	if sel, ok := path[1].(*ast.SelectorExpr); ok && sel.Sel == id {
		c.expr = sel
		c.inType = c.typePosition(1)
		if !c.inType {
			c.exp = c.expectedType(1)
		}
		c.selector(sel)
		c.deepSearch()
	} else if kv, ok := path[1].(*ast.KeyValueExpr); ok && kv.Key == id && c.structLit(2) != nil {
		// A field name in a struct literal: only the fields.
		c.structFields(c.structLit(2))
	} else if c.inType = c.typePosition(0); c.inType {
		c.lexical()
		c.deepSearch()
		c.unimportedPackages()
		if c.constr == nil {
			c.typeKeywords()
		}
	} else {
		c.exp = c.expectedType(0)
		c.lexical()
		c.deepSearch()
		c.unimportedPackages()
		c.keywords()
	}

	sort.SliceStable(c.items, func(i, j int) bool {
		if c.items[i].score != c.items[j].score {
			return c.items[i].score > c.items[j].score
		}
		return c.items[i].label < c.items[j].label
	})
	if len(c.items) > maxItems {
		c.items = c.items[:maxItems]
	}
	qual := types.RelativeTo(a.Pkg)
	imports := map[string][]TextEdit{} // by path
	for i, cand := range c.items {
		item := CompletionItem{Label: cand.label, Kind: kindKeyword, SortText: fmt.Sprintf("%05d", i)}
		if u := cand.unimported; u != nil {
			edits, ok := imports[u.pkg.Path]
			if !ok {
				if e, ok := importEdit(a, src, off, u.pkg.Path); ok {
					edits = []TextEdit{e}
				}
				imports[u.pkg.Path] = edits
			}
			if edits == nil {
				continue
			}
			item.AdditionalTextEdits = edits
			item.Kind, item.Detail = kindModule, strconvQuote(u.pkg.Path)
			if cand.obj != nil {
				item.Kind = itemKind(cand.obj)
				item.Detail = detail(cand.obj, qual) + " (from " + strconvQuote(u.pkg.Path) + ")"
				if opts.Snippets && !hasParens {
					if args, ok := callArgs(cand.obj); ok {
						item.InsertText, item.InsertTextFormat = cand.label+args, snippetFormat
					}
				}
			} else if s := u.sym; s != nil {
				item.Kind = symbolKind(s.Kind)
				item.Detail = "(from " + strconvQuote(u.pkg.Path) + ")"
				if opts.Snippets && !hasParens {
					switch s.Kind {
					case importindex.Func:
						item.InsertText, item.InsertTextFormat = cand.label+"(${1:})", snippetFormat
					case importindex.FuncNoArg:
						item.InsertText, item.InsertTextFormat = cand.label+"()", snippetFormat
					}
				}
			}
		} else if cand.obj != nil {
			item.Kind = itemKind(cand.obj)
			item.Detail = detail(cand.obj, qual)
			if opts.Snippets && !hasParens {
				if args, ok := callArgs(cand.obj); ok {
					item.InsertText, item.InsertTextFormat = cand.label+args, snippetFormat
				}
			}
		}
		if cand.obj != nil && opts.Docs != nil && len(items) < maxDocItems {
			if d := synopsis(opts.Docs(a, cand.obj)); d != "" {
				item.Documentation = &MarkupContent{Kind: "markdown", Value: d}
			}
		}
		items = append(items, item)
	}
	return items
}

func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (c *completer) inCommentOrString() bool {
	for _, cg := range c.a.File.Comments {
		if cg.Pos() < c.pos && c.pos <= cg.End() {
			// The end of a line comment is still inside it; a block comment
			// ends after "*/".
			last := cg.List[len(cg.List)-1]
			if strings.HasPrefix(last.Text, "/*") && c.pos == cg.End() {
				return false
			}
			return true
		}
	}
	inLit := false
	ast.Inspect(c.a.File, func(n ast.Node) bool {
		if inLit || n == nil || n.Pos() > c.pos || n.End() < c.pos {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Pos() < c.pos && c.pos < lit.End() {
			inLit = true
		}
		return true
	})
	return inLit
}

// add scores a candidate against the expected type and the typed prefix and
// records it if the prefix matches.
// enqueue records a top-level candidate; deepSearch scores it and searches
// its members. Names already seen (shadowed ones) are skipped.
func (c *completer) enqueue(obj types.Object, score float64, addressable bool) {
	name := obj.Name()
	if name == "_" || c.seen[name] {
		return
	}
	c.seen[name] = true
	c.queue = append(c.queue, candidate{obj: obj, score: score, addressable: addressable})
}

// deepSearch scores the queued candidates and, breadth first, the fields,
// methods and package members reachable from them (a.b, a.b.c, f().x), as
// gopls's deep completion does. Only the best maxDeepItems deep
// candidates are kept.
func (c *completer) deepSearch() {
	queue := c.queue
	seen := map[types.Object]bool{}
	searched := 0
	for len(queue) > 0 {
		var next []candidate
	outer:
		for _, cand := range queue {
			obj := cand.obj
			if len(cand.path) == 0 {
				if seen[obj] {
					continue
				}
				seen[obj] = true
			}
			if !c.accessible(obj) && obj.Pkg() != nil {
				continue
			}
			if c.inType {
				switch obj.(type) {
				case *types.TypeName, *types.PkgName:
				default:
					continue // only types fit; don't search values for them
				}
			}
			for _, o := range cand.path {
				if o == obj {
					continue outer // a cycle
				}
			}
			c.addCandidate(cand)
			if c.prefix == "" {
				continue // no deep candidate can be offered (see addCandidate)
			}
			if len(cand.path) > 0 {
				if _, ok := cand.path[0].(*types.PkgName); ok {
					continue // chains through a package stop at its members
				}
			}
			if searched++; searched > maxSearched {
				continue
			}
			if _, ok := obj.(*types.TypeName); ok || obj.Type() == nil {
				continue
			}
			if v, ok := obj.(*types.Var); ok && v.Embedded() {
				continue // its fields are already among its parent's
			}
			path := append(slices.Clip(cand.path), obj)
			enq := func(invoked uint64) func(types.Object, float64, bool) {
				return func(o types.Object, score float64, addressable bool) {
					next = append(next, candidate{obj: o, score: score, path: path, invoked: invoked, addressable: addressable})
				}
			}
			if sig, ok := obj.Type().Underlying().(*types.Signature); ok && sig.Params().Len() == 0 && sig.Results().Len() == 1 {
				// f() returning one value: search across the call.
				c.methodsAndFields(sig.Results().At(0).Type(), false, enq(cand.invoked|1<<len(cand.path)))
			}
			if pn, ok := obj.(*types.PkgName); ok {
				scope := pn.Imported().Scope()
				for _, name := range scope.Names() {
					if o := scope.Lookup(name); o.Exported() {
						enq(cand.invoked)(o, stdScore, false)
					}
				}
			} else {
				c.methodsAndFields(obj.Type(), cand.addressable, enq(cand.invoked))
			}
		}
		queue = next
	}
}

// addCandidate scores a candidate against the expected type and the typed
// prefix and records it if the prefix matches.
func (c *completer) addCandidate(cand candidate) {
	obj, score := cand.obj, cand.score
	matched := false
	if c.inType {
		// Only types (and packages, which may qualify one) fit here; any
		// type counts as a match.
		switch obj.(type) {
		case *types.TypeName:
			matched = (c.constr == nil || types.Satisfies(obj.Type(), c.constr)) &&
				(c.typeWant == nil || types.Identical(obj.Type(), c.typeWant))
		case *types.PkgName:
		default:
			return
		}
	} else {
		matched = c.matches(obj)
	}
	if n := c.assignees; n > 0 && !matched {
		// x, y := f▮: a function whose results can't fill the left side
		// ranks lower (gopls does the same).
		if sig, ok := obj.Type().Underlying().(*types.Signature); ok && sig.Results().Len() != n {
			score /= 2
		}
	}
	if matched {
		score *= highScore
		if t := obj.Type(); !c.inType && isUntyped(t) && !types.Identical(t, c.exp) && obj.Parent() != types.Universe {
			score *= 0.75
		}
	}
	// Prefer fields and variables over method calls.
	if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() != nil {
		score *= 0.9
	}
	// Prefer the package's own unexported objects.
	if !obj.Exported() && obj.Parent() != types.Universe {
		score *= 1.1
	}
	if len(cand.path) == 0 {
		if m := c.matcher.Score(obj.Name()); m > 0 {
			c.items = append(c.items, candidate{obj: obj, label: obj.Name(), score: score * float64(m), unimported: cand.unimported})
		}
		return
	}
	// Deep: lower the score with depth, name it by its path, and keep it
	// only if it is among the best deep candidates so far.
	penalty := 0.0
	var label strings.Builder
	for i, o := range cand.path {
		penalty++
		if !o.Exported() {
			penalty -= 0.1
		}
		if _, ok := o.Type().Underlying().(*types.Signature); ok {
			penalty += 0.1
		}
		label.WriteString(o.Name())
		if cand.invoked&(1<<i) != 0 {
			label.WriteString("()")
		}
		label.WriteByte('.')
	}
	label.WriteString(obj.Name())
	score -= score * penalty / 10
	// Unlike gopls, offer a.b only when the typed prefix matches b but not
	// a: "Na" offers t.Name, while "err" (errors.As), "ti" (time.April),
	// "m" (math.Max) or nothing typed (math.Abs in math.Sqrt(▮)) would
	// only push the plain candidates down. On the real Tour this keeps
	// gopls's deep hits and loses fewer plain ones.
	if c.matcher.Score(obj.Name()) <= 0 || c.matcher.Score(cand.path[0].Name()) > 0 {
		return
	}
	// Chains through a package stop at its members: time.Now().Format for
	// "f" or image.Black.Convert for "c" are rarely what is meant.
	if _, ok := cand.path[0].(*types.PkgName); ok && len(cand.path) > 1 {
		return
	}
	m := c.matcher.Score(label.String())
	if m <= 0 || !c.isHighScore(score*float64(m)) {
		return
	}
	c.items = append(c.items, candidate{obj: obj, label: label.String(), score: score * float64(m)})
}

// isHighScore reports whether score is among the best maxDeepItems deep
// scores seen so far, and records it if so.
func (c *completer) isHighScore(score float64) bool {
	for i, s := range c.deep {
		if score <= s {
			continue
		}
		copy(c.deep[i+1:], c.deep[i:len(c.deep)-1])
		c.deep[i] = score
		return true
	}
	return false
}

// callArgs returns the snippet that completes a call to obj: "(${1:})", or
// "()" for a function without parameters (gopls's format without
// placeholders).
func callArgs(obj types.Object) (string, bool) {
	switch obj := obj.(type) {
	case *types.Func:
		if obj.Signature().Params().Len() == 0 {
			return "()", true
		}
		return "(${1:})", true
	case *types.Builtin:
		if obj.Pkg() != nil {
			return "", false // unsafe.Sizeof and friends: gopls offers no snippet
		}
		return "(${1:})", true
	}
	return "", false
}

func (c *completer) addScored(label string, obj types.Object, score float64) {
	m := c.matcher.Score(label)
	if m <= 0 {
		return
	}
	c.items = append(c.items, candidate{obj: obj, label: label, score: score * float64(m)})
}

// selector completes x.|: package members, or fields and methods.
func (c *completer) selector(sel *ast.SelectorExpr) {
	if id, ok := sel.X.(*ast.Ident); ok {
		if pn, ok := c.a.Info.Uses[id].(*types.PkgName); ok {
			scope := pn.Imported().Scope()
			for _, name := range scope.Names() {
				if obj := scope.Lookup(name); obj.Exported() {
					c.enqueue(obj, stdScore, false)
				}
			}
			return
		}
	}
	tv, ok := c.a.Info.Types[sel.X]
	if !ok || tv.Type == nil || !validType(tv.Type) {
		if id, ok := sel.X.(*ast.Ident); ok && c.undefined(id) {
			c.unimportedMembers(id.Name)
		}
		return
	}
	c.methodsAndFields(tv.Type, tv.Addressable(), c.enqueue)
}

// undefined reports whether id names nothing in scope at the cursor.
func (c *completer) undefined(id *ast.Ident) bool {
	if c.a.Info.Uses[id] != nil || c.a.Info.Defs[id] != nil {
		return false
	}
	scope := c.a.Pkg.Scope().Innermost(c.pos)
	if scope == nil {
		scope = c.a.Pkg.Scope()
	}
	_, obj := scope.LookupParent(id.Name, c.pos)
	return obj == nil
}

// unimportedMembers completes pkg.▮ when no pkg is in scope: the members of
// the importable packages named pkg, each with the edit that imports it.
// The packages are decoded from the type data (once; the importer keeps
// them), so their members are scored like those of an imported package,
// expected type included. Packages sharing the name rank by how common
// they are (math/rand before crypto/rand): the most common at full score,
// the others lower in proportion to their use, down to half. gopls
// (completeUnimported) scores these by the typed prefix alone and lists
// same-name packages by path.
func (c *completer) unimportedMembers(name string) {
	pkgs := c.index.ByName(name)
	for _, p := range pkgs {
		weight := 1.0
		if top := pkgs[0].Uses; top > 0 {
			weight = 0.5 + 0.5*float64(p.Uses)/float64(top)
		}
		u := &unimported{pkg: p}
		if pkg, err := c.imp.Import(p.Path); err == nil {
			scope := pkg.Scope()
			for _, name := range scope.Names() {
				if obj := scope.Lookup(name); obj.Exported() {
					if c.inType {
						if _, ok := obj.(*types.TypeName); !ok {
							continue // only types fit
						}
					}
					c.addCandidate(candidate{obj: obj, score: stdScore * weight, unimported: u})
				}
			}
			continue
		}
		// Not in the type data (it should be): the index's names alone.
		for i := range p.Symbols {
			sym := p.Symbol(i)
			if c.inType && !strings.ContainsRune("tsi", rune(sym.Kind)) {
				continue
			}
			if m := c.matcher.Score(sym.Name); m > 0 {
				c.items = append(c.items, candidate{label: sym.Name, score: stdScore * weight * float64(m),
					unimported: &unimported{pkg: p, sym: &sym}})
			}
		}
	}
}

// maxUnimportedPackages is how many package names are offered for import,
// as in gopls.
const maxUnimportedPackages = 5

// unimportedPackages offers the names of importable packages that start with
// the typed prefix and that nothing in scope hides, with the edit that
// imports them. As in gopls, nothing is offered without a prefix, at most
// five, scored (1 + 0.1×7)/2 (gopls's score for a standard library
// package); here also weighted by how common the package is, and, as for
// names in scope, × 10 when the package has the member that follows
// (`rand|.Intn` wants math/rand, which has Intn; crypto/rand hasn't).
func (c *completer) unimportedPackages() {
	if c.index == nil || c.prefix == "" {
		return
	}
	var pkgs []*importindex.Package
	for _, p := range c.index.Packages {
		if strings.HasPrefix(p.Name, c.prefix) && !c.seen[p.Name] {
			pkgs = append(pkgs, p)
		}
	}
	sort.SliceStable(pkgs, func(i, j int) bool {
		if pkgs[i].Uses != pkgs[j].Uses {
			return pkgs[i].Uses > pkgs[j].Uses
		}
		return pkgs[i].Path < pkgs[j].Path
	})
	maxUses := float64(c.index.MaxUses())
	for _, p := range pkgs[:min(len(pkgs), maxUnimportedPackages)] {
		score := (stdScore + .1*7) / 2 * (0.5 + 0.5*float64(p.Uses)/maxUses)
		if c.member != "" && p.Has(c.member) {
			score *= highScore // x.Name with x being completed: x has Name
		}
		if m := c.matcher.Score(p.Name); m > 0 {
			c.items = append(c.items, candidate{label: p.Name, score: score * float64(m), unimported: &unimported{pkg: p}})
		}
	}
}

func symbolKind(k byte) int {
	switch k {
	case importindex.Func, importindex.FuncNoArg:
		return kindFunction
	case importindex.Const:
		return kindConstant
	case importindex.Struct:
		return kindStruct
	case importindex.Interface:
		return kindInterface
	case importindex.Type:
		return kindClass
	}
	return kindVariable
}

func strconvQuote(s string) string { return `"` + s + `"` }

func (c *completer) methodsAndFields(typ types.Type, addressable bool, add func(types.Object, float64, bool)) {
	var mset *types.MethodSet
	if addressable && !types.IsInterface(typ) && !isPointer(typ) {
		mset = types.NewMethodSet(types.NewPointer(typ))
	} else {
		mset = types.NewMethodSet(typ)
	}
	for i := range mset.Len() {
		if obj := mset.At(i).Obj(); c.accessible(obj) {
			add(obj, stdScore, addressable || isPointer(typ))
		}
	}
	eachField(typ, func(v *types.Var) {
		if c.accessible(v) {
			add(v, stdScore-0.01, addressable || isPointer(typ))
		}
	})
}

func (c *completer) accessible(obj types.Object) bool {
	return obj.Exported() || obj.Pkg() == c.a.Pkg
}

// eachField calls fn for every field of a struct type T, including promoted
// ones (as gopls does: breadth is not considered, the first name wins).
func eachField(T types.Type, fn func(*types.Var)) {
	var seen typeutil.Map
	var visit func(T types.Type)
	visit = func(T types.Type) {
		if p, ok := types.Unalias(T).(*types.Pointer); ok {
			T = p.Elem()
		}
		st, ok := T.Underlying().(*types.Struct)
		if !ok || seen.At(st) != nil {
			return
		}
		for i := range st.NumFields() {
			f := st.Field(i)
			fn(f)
			if f.Anonymous() {
				seen.Set(st, true)
				visit(f.Type())
			}
		}
	}
	visit(T)
}

// structLit returns the struct composite literal at path[i], if any.
func (c *completer) structLit(i int) *types.Struct {
	if i >= len(c.path) {
		return nil
	}
	lit, ok := c.path[i].(*ast.CompositeLit)
	if !ok {
		return nil
	}
	st, _ := deref(c.a.Info.TypeOf(lit)).Underlying().(*types.Struct)
	return st
}

func (c *completer) structFields(st *types.Struct) {
	for i := range st.NumFields() {
		if f := st.Field(i); c.accessible(f) {
			c.addScored(f.Name(), f, stdScore*highScore)
			c.seen[f.Name()] = true
		}
	}
}

// lexical completes an identifier from the scopes around the cursor,
// innermost first; outer scopes rank slightly lower.
func (c *completer) lexical() {
	var scopes []*types.Scope
	for _, n := range c.path {
		switch node := n.(type) {
		case *ast.FuncDecl:
			n = node.Type
		case *ast.FuncLit:
			n = node.Type
		}
		scopes = append(scopes, c.a.Info.Scopes[n])
	}
	scopes = append(scopes, c.a.Pkg.Scope(), types.Universe)

	lhs := map[token.Pos]bool{}
	for _, id := range enclosingDeclLHS(c.path) {
		lhs[id.Pos()] = true
	}
	inConst := c.inConstDecl()
	for i, scope := range scopes {
		if scope == nil {
			continue
		}
		for _, name := range scope.Names() {
			declScope, obj := scope.LookupParent(name, c.pos)
			if declScope != scope || lhs[obj.Pos()] || c.seen[name] {
				continue
			}
			if obj == c.a.Info.Defs[c.ident] {
				continue // the identifier being written
			}
			if name == "iota" && obj.Parent() == types.Universe && !inConst {
				continue
			}
			score := stdScore
			for range i {
				score *= .99
			}
			if name == "nil" && obj.Parent() == types.Universe {
				score /= 2
			}
			_, isVar := obj.(*types.Var)
			c.enqueue(obj, score, isVar)
		}
	}
}

func enclosingDeclLHS(path []ast.Node) []*ast.Ident {
	for _, n := range path {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				return nil
			}
			var ids []*ast.Ident
			for _, e := range n.Lhs {
				if id, ok := e.(*ast.Ident); ok {
					ids = append(ids, id)
				}
			}
			return ids
		case *ast.ValueSpec:
			return n.Names
		case ast.Stmt, ast.Decl:
			return nil
		}
	}
	return nil
}

func (c *completer) inConstDecl() bool {
	for _, n := range c.path {
		if gd, ok := n.(*ast.GenDecl); ok && gd.Tok == token.CONST {
			return true
		}
	}
	return false
}

// keywords adds statement keywords when the identifier starts a statement.
func (c *completer) keywords() {
	if len(c.path) < 2 {
		return
	}
	switch n := c.path[1].(type) {
	case *ast.BlockStmt, *ast.ExprStmt:
	case *ast.CaseClause:
		if !n.Colon.IsValid() || c.pos <= n.Colon {
			return
		}
	case *ast.CommClause:
		if !n.Colon.IsValid() || c.pos <= n.Colon {
			return
		}
	default:
		return
	}
	kw := func(score float64, words ...string) {
		for _, w := range words {
			if !c.seen[w] {
				c.seen[w] = true
				c.addScored(w, nil, score)
			}
		}
	}
	for i, n := range c.path[1:] {
		switch n := n.(type) {
		case *ast.CaseClause:
			if c.pos > n.Colon {
				kw(stdScore, "break")
				if i+3 < len(c.path) {
					if _, ok := c.path[i+3].(*ast.SwitchStmt); ok {
						kw(stdScore, "fallthrough")
					}
				}
			}
		case *ast.CommClause:
			if c.pos > n.Colon {
				kw(stdScore, "break")
			}
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			if !hasDefault(n) {
				kw(highScore, "case", "default")
			}
		case *ast.ForStmt, *ast.RangeStmt:
			kw(stdScore, "break", "continue")
		case *ast.FuncDecl:
			if n.Body != nil && c.pos > n.Body.Lbrace {
				kw(stdScore, "defer", "return", "for", "go", "switch", "select", "if", "else", "var", "const", "goto", "type")
			}
		}
	}
}

func hasDefault(n ast.Node) bool {
	var body *ast.BlockStmt
	switch n := n.(type) {
	case *ast.SwitchStmt:
		body = n.Body
	case *ast.TypeSwitchStmt:
		body = n.Body
	case *ast.SelectStmt:
		body = n.Body
	}
	if body == nil {
		return false
	}
	for _, s := range body.List {
		switch s := s.(type) {
		case *ast.CaseClause:
			if s.List == nil {
				return true
			}
		case *ast.CommClause:
			if s.Comm == nil {
				return true
			}
		}
	}
	return false
}

// typePosition reports whether path[i] stands where a type is expected:
// a declaration's type, a composite literal's type, an element type, a
// type argument, a type assertion or a type switch case.
func (c *completer) typePosition(i int) bool {
	e := c.path[i]
	// Inside a type literal ([]▮, map[K]▮, chan ▮, *▮): how to get from the
	// literal's type to the one at the cursor, innermost step first.
	var steps []func(types.Type) types.Type
	inLit := false
	want := func(j int) {
		// The literal is the type of path[j] (a make/new call or a
		// composite literal): what that is expected to be gives the type
		// at the cursor.
		t := c.inferType(j)
		for k := len(steps) - 1; k >= 0 && t != nil; k-- {
			t = steps[k](t)
		}
		c.typeWant = t
	}
	for j := i + 1; j < len(c.path); j++ {
		switch p := c.path[j].(type) {
		case *ast.Field:
			return p.Type == e
		case *ast.ValueSpec:
			return p.Type == e
		case *ast.TypeSpec:
			c.inDecl = p.Type == e
			return p.Type == e
		case *ast.CompositeLit:
			if p.Type == e {
				want(j)
				return true
			}
			return inLit
		case *ast.ArrayType:
			if p.Elt != e {
				return false
			}
			steps = append(steps, elemOf)
			e, inLit = p, true
		case *ast.MapType:
			if p.Key == e {
				steps = append(steps, keyOf)
			} else {
				steps = append(steps, elemOf)
			}
			e, inLit = p, true
		case *ast.ChanType:
			steps = append(steps, elemOf)
			e, inLit = p, true
		case *ast.Ellipsis:
			return true
		case *ast.CallExpr:
			// make([]▮, n), new(▮)
			if id, ok := ast.Unparen(p.Fun).(*ast.Ident); ok && len(p.Args) > 0 && p.Args[0] == e {
				if b, ok := c.a.Info.Uses[id].(*types.Builtin); ok && (b.Name() == "make" || b.Name() == "new") {
					if b.Name() == "new" {
						steps = append(steps, elemOf)
					}
					want(j)
					return true
				}
			}
			return inLit
		case *ast.TypeAssertExpr:
			return p.Type == e
		case *ast.IndexExpr:
			if p.Index == e && c.isGeneric(p.X) {
				c.constr = c.constraint(p.X, 0)
				return true
			}
			return inLit
		case *ast.IndexListExpr:
			if k := indexOf(p.Indices, e.(ast.Expr)); k >= 0 && c.isGeneric(p.X) {
				c.constr = c.constraint(p.X, k)
				return true
			}
			return inLit
		case *ast.CaseClause:
			if j+2 < len(c.path) && indexOf(p.List, e.(ast.Expr)) >= 0 {
				_, ok := c.path[j+2].(*ast.TypeSwitchStmt)
				return ok
			}
			return inLit
		case *ast.StarExpr:
			steps = append(steps, elemOf)
			e = p // a type if the pointer type is one
		case *ast.ParenExpr:
			e = p
		case *ast.UnaryExpr:
			if p.Op != token.TILDE {
				return inLit
			}
			e = p
		case *ast.BinaryExpr:
			if p.Op != token.OR {
				return inLit
			}
			e = p // a union, in a constraint if the parent is a type
		case *ast.SelectorExpr:
			if p.Sel != e {
				return inLit
			}
			e = p
		default:
			return inLit
		}
	}
	return inLit
}

// elemOf is the element type of a slice, array, pointer, channel or map.
func elemOf(t types.Type) types.Type {
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Pointer:
		return u.Elem()
	case *types.Chan:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	}
	return nil
}

func keyOf(t types.Type) types.Type {
	if m, ok := t.Underlying().(*types.Map); ok {
		return m.Key()
	}
	return nil
}

// isGeneric reports whether x is a generic type or function, so that x[...]
// is an instantiation.
func (c *completer) isGeneric(x ast.Expr) bool {
	tv, ok := c.a.Info.Types[x]
	if !ok {
		return false
	}
	switch t := types.Unalias(tv.Type).(type) {
	case *types.Named:
		return tv.IsType() && t.TypeParams().Len() > 0
	case *types.Signature:
		return t.TypeParams().Len() > 0
	}
	return false
}

// constraint returns the constraint of the k-th type parameter of the
// generic type or function x.
func (c *completer) constraint(x ast.Expr, k int) *types.Interface {
	var tps *types.TypeParamList
	switch t := types.Unalias(c.a.Info.Types[x].Type).(type) {
	case *types.Named:
		tps = t.TypeParams()
	case *types.Signature:
		tps = t.TypeParams()
	}
	if tps == nil || k >= tps.Len() {
		return nil
	}
	it, _ := tps.At(k).Constraint().Underlying().(*types.Interface)
	return it
}

// typeKeywords adds the keywords that start a type literal.
func (c *completer) typeKeywords() {
	structIntf, funcChanMap := stdScore, highScore
	if c.inDecl {
		structIntf, funcChanMap = highScore, stdScore
	}
	for _, w := range []string{"struct", "interface"} {
		c.seen[w] = true
		c.addScored(w, nil, structIntf)
	}
	for _, w := range []string{"func", "chan", "map"} {
		c.seen[w] = true
		c.addScored(w, nil, funcChanMap)
	}
}

// matches reports whether obj, or the single result of calling it, is
// assignable to the expected type. Type and package names never match a
// value position.
func (c *completer) matches(obj types.Object) bool {
	if c.member != "" {
		// x.member with x being completed: x must have that member.
		if pn, ok := obj.(*types.PkgName); ok {
			return pn.Imported().Scope().Lookup(c.member) != nil
		}
	}
	switch obj.(type) {
	case *types.TypeName, *types.PkgName, *types.Label, *types.Builtin:
		return false
	}
	t := obj.Type()
	if t == nil || !validType(t) {
		return false
	}
	ok := func(t types.Type) bool {
		switch {
		case c.exp != nil:
			return types.AssignableTo(t, c.exp)
		case c.want != nil:
			return c.want(t)
		case c.member != "":
			m, _, _ := types.LookupFieldOrMethod(t, true, c.a.Pkg, c.member)
			return m != nil
		}
		return false
	}
	if ok(t) {
		return true
	}
	if sig, isSig := t.Underlying().(*types.Signature); isSig && sig.Results().Len() == 1 {
		return ok(sig.Results().At(0).Type())
	}
	return false
}

// expectedType infers the type wanted at path[i] (the expression being
// completed) from its parent. The empty interface counts as unknown: every
// candidate matches it.
func (c *completer) expectedType(i int) types.Type {
	t := c.inferType(i)
	if t == nil || !validType(t) {
		return nil
	}
	if it, ok := t.Underlying().(*types.Interface); ok && it.Empty() {
		return nil
	}
	if tp, ok := t.(*types.TypeParam); ok {
		// A generic parameter: match the kind of its core type (a map for
		// maps.Keys), since nothing is assignable to the parameter itself.
		if core := coreType(tp); core != nil {
			c.want = func(t types.Type) bool { return sameKind(t.Underlying(), core) }
		}
		return nil
	}
	return t
}

// coreType returns the underlying type of the single term of a type
// parameter's constraint (~map[K]V gives map[K]V), or nil.
func coreType(tp *types.TypeParam) types.Type {
	it, ok := tp.Constraint().Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var core types.Type
	for i := range it.NumEmbeddeds() {
		u, ok := it.EmbeddedType(i).(*types.Union)
		if !ok || u.Len() != 1 || core != nil {
			return nil
		}
		core = u.Term(0).Type().Underlying()
	}
	return core
}

func sameKind(a, b types.Type) bool {
	return fmt.Sprintf("%T", a) == fmt.Sprintf("%T", b)
}

func (c *completer) inferType(i int) types.Type {
	info := c.a.Info
	e := c.path[i].(ast.Expr)
	for i+1 < len(c.path) {
		if p, ok := c.path[i+1].(*ast.ParenExpr); ok {
			e, i = p, i+1
			continue
		}
		break
	}
	if i+1 >= len(c.path) {
		return nil
	}
	switch p := c.path[i+1].(type) {
	case *ast.AssignStmt:
		if len(p.Rhs) == 1 && p.Rhs[0] == e {
			c.assignees = len(p.Lhs)
		}
	case *ast.ValueSpec:
		if len(p.Values) == 1 && p.Values[0] == e {
			c.assignees = len(p.Names)
		}
	}
	switch p := c.path[i+1].(type) {
	case *ast.CallExpr:
		if p.Fun == e {
			// f| (...): the call's result is what is expected.
			return c.inferType(i + 1)
		}
		idx := indexOf(p.Args, e)
		if idx < 0 {
			return nil
		}
		tv := info.Types[p.Fun]
		if tv.IsType() {
			if len(p.Args) == 1 && validType(tv.Type) {
				T := tv.Type
				c.want = func(t types.Type) bool { return types.ConvertibleTo(t, T) }
			}
			return nil
		}
		if id, ok := ast.Unparen(p.Fun).(*ast.Ident); ok {
			if b, ok := info.Uses[id].(*types.Builtin); ok && b.Name() == "append" {
				// append(s, x...): s has the type of the call, x its elements.
				st := c.inferType(i + 1)
				if idx == 0 || st == nil {
					return st
				}
				if sl, ok := typeUnder(st).(*types.Slice); ok {
					return sl.Elem()
				}
				return nil
			}
		}
		sig, ok := typeUnder(tv.Type).(*types.Signature)
		if !ok {
			return nil
		}
		params := sig.Params()
		if sig.Variadic() && idx >= params.Len()-1 {
			if s, ok := params.At(params.Len() - 1).Type().(*types.Slice); ok {
				return s.Elem()
			}
			return nil
		}
		if idx < params.Len() {
			return params.At(idx).Type()
		}
	case *ast.AssignStmt:
		idx := indexOf(p.Rhs, e)
		if idx < 0 || p.Tok == token.DEFINE {
			return nil
		}
		if p.Tok != token.ASSIGN {
			return info.TypeOf(p.Lhs[0])
		}
		if len(p.Lhs) == len(p.Rhs) {
			return info.TypeOf(p.Lhs[idx])
		}
	case *ast.ValueSpec:
		if p.Type != nil && indexOf(p.Values, e) >= 0 {
			return info.TypeOf(p.Type)
		}
	case *ast.ReturnStmt:
		idx := indexOf(p.Results, e)
		for _, n := range c.path[i+1:] {
			var t types.Type
			switch f := n.(type) {
			case *ast.FuncDecl:
				if obj := info.Defs[f.Name]; obj != nil {
					t = obj.Type()
				}
			case *ast.FuncLit:
				t = info.TypeOf(f)
			default:
				continue
			}
			if sig, ok := t.(*types.Signature); ok && idx >= 0 && idx < sig.Results().Len() {
				return sig.Results().At(idx).Type()
			}
			return nil
		}
	case *ast.BinaryExpr:
		switch p.Op {
		case token.LAND, token.LOR:
			return types.Typ[types.Bool]
		case token.SHL, token.SHR:
			return nil
		}
		other := p.X
		if p.X == e {
			other = p.Y
		}
		t := info.TypeOf(other)
		if b, ok := t.(*types.Basic); ok && b.Kind() == types.UntypedNil {
			c.want = isNillable // x == nil
			return nil
		}
		if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
			// 100 * x: any number will do.
			if b.Info()&types.IsNumeric != 0 {
				c.want = isNumeric
				return nil
			}
			return types.Default(t)
		}
		return t
	case *ast.UnaryExpr:
		switch p.Op {
		case token.NOT:
			return types.Typ[types.Bool]
		case token.ARROW:
			c.want = isChan
		}
	case *ast.IfStmt:
		if p.Cond == e {
			return types.Typ[types.Bool]
		}
	case *ast.ForStmt:
		if p.Cond == e {
			return types.Typ[types.Bool]
		}
	case *ast.SendStmt:
		if p.Value == e {
			if ch, ok := typeUnder(info.TypeOf(p.Chan)).(*types.Chan); ok {
				return ch.Elem()
			}
		}
	case *ast.SelectorExpr:
		if p.X == e && p.Sel.Name != "_" {
			c.member = p.Sel.Name
		}
	case *ast.RangeStmt:
		if p.X == e {
			c.want = isRangeable
		}
	case *ast.IndexExpr:
		if p.X == e {
			c.want = isIndexable
		}
		if p.Index == e {
			switch t := typeUnder(deref(info.TypeOf(p.X))).(type) {
			case *types.Map:
				return t.Key()
			case *types.Slice, *types.Array, *types.Basic:
				return types.Typ[types.Int]
			}
		}
	case *ast.KeyValueExpr:
		if p.Value != e || i+2 >= len(c.path) {
			return nil
		}
		lit, ok := c.path[i+2].(*ast.CompositeLit)
		if !ok {
			return nil
		}
		switch t := typeUnder(deref(info.TypeOf(lit))).(type) {
		case *types.Struct:
			if key, ok := p.Key.(*ast.Ident); ok {
				for j := range t.NumFields() {
					if t.Field(j).Name() == key.Name {
						return t.Field(j).Type()
					}
				}
			}
		case *types.Map:
			return t.Elem()
		case *types.Slice:
			return t.Elem()
		case *types.Array:
			return t.Elem()
		}
	case *ast.CompositeLit:
		idx := indexOf(p.Elts, e)
		if idx < 0 {
			return nil
		}
		switch t := typeUnder(deref(info.TypeOf(p))).(type) {
		case *types.Struct:
			if idx < t.NumFields() {
				return t.Field(idx).Type()
			}
		case *types.Slice:
			return t.Elem()
		case *types.Array:
			return t.Elem()
		case *types.Map:
			return t.Key()
		}
	case *ast.CaseClause:
		if indexOf(p.List, e) < 0 || i+3 >= len(c.path) {
			return nil
		}
		if sw, ok := c.path[i+3].(*ast.SwitchStmt); ok {
			if sw.Tag == nil {
				return types.Typ[types.Bool]
			}
			return info.TypeOf(sw.Tag)
		}
	}
	return nil
}

func indexOf(list []ast.Expr, e ast.Expr) int {
	for i, x := range list {
		if x == e {
			return i
		}
	}
	return -1
}

func typeUnder(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}

func deref(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func isPointer(t types.Type) bool {
	_, ok := types.Unalias(t).(*types.Pointer)
	return ok
}

func validType(t types.Type) bool {
	return t != nil && t != types.Typ[types.Invalid]
}

func isUntyped(t types.Type) bool {
	b, ok := t.(*types.Basic)
	return ok && b.Info()&types.IsUntyped != 0
}

func itemKind(obj types.Object) int {
	switch obj := obj.(type) {
	case *types.Func:
		if obj.Signature().Recv() != nil {
			return kindMethod
		}
		return kindFunction
	case *types.Builtin:
		return kindFunction
	case *types.Var:
		if obj.IsField() {
			return kindField
		}
		return kindVariable
	case *types.Const, *types.Nil:
		return kindConstant
	case *types.PkgName:
		return kindModule
	case *types.TypeName:
		switch obj.Type().Underlying().(type) {
		case *types.Interface:
			return kindInterface
		case *types.Struct:
			return kindStruct
		}
		return kindClass
	}
	return kindVariable
}

func detail(obj types.Object, qual types.Qualifier) string {
	switch obj := obj.(type) {
	case *types.PkgName:
		return `"` + obj.Imported().Path() + `"`
	case *types.Builtin, *types.Nil:
		return ""
	case *types.TypeName:
		if obj.IsAlias() {
			return types.TypeString(obj.Type(), qual)
		}
		return types.TypeString(obj.Type().Underlying(), qual)
	}
	if obj.Type() == nil || !validType(obj.Type()) {
		return ""
	}
	return types.TypeString(obj.Type(), qual)
}

// repairLine finishes the line that the cursor's identifier (ending at end)
// is on, when nothing but a comment follows it: it closes the brackets the
// line left open, and tries call parentheses after go/defer and a block
// opener after if/for/switch/select/else/func. The variant
// that parses with the fewest syntax errors wins; the text before end is
// never changed, so offsets up to the cursor stay valid.
func repairLine(text string, off, end int) string {
	lineStart := strings.LastIndexByte(text[:off], '\n') + 1
	lineEnd := strings.IndexByte(text[end:], '\n')
	if lineEnd < 0 {
		lineEnd = len(text)
	} else {
		lineEnd += end
	}
	if rest := strings.TrimSpace(text[end:lineEnd]); rest != "" && !strings.HasPrefix(rest, "//") {
		return text
	}
	best, bestErrs := text, parseErrors(text)
	if bestErrs == 0 {
		return text
	}
	var open []byte
	var sc scanner.Scanner
	line := text[lineStart:end]
	fs := token.NewFileSet()
	sc.Init(fs.AddFile("", -1, len(line)), []byte(line), nil, 0)
	first := token.ILLEGAL
	block := false // a keyword on the line can take a block: if x {
	for {
		_, tok, _ := sc.Scan()
		if tok == token.EOF {
			break
		}
		if first == token.ILLEGAL {
			first = tok
		}
		switch tok {
		case token.IF, token.FOR, token.SWITCH, token.SELECT, token.ELSE, token.FUNC:
			block = true
		case token.LPAREN:
			open = append(open, ')')
		case token.LBRACK:
			open = append(open, ']')
		case token.LBRACE:
			open = append(open, '}')
		case token.RPAREN, token.RBRACK, token.RBRACE:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	closers := make([]byte, len(open))
	for i, b := range open {
		closers[len(open)-1-i] = b
	}
	suffixes := []string{string(closers)}
	if first == token.GO || first == token.DEFER {
		suffixes = append(suffixes, string(closers)+"()")
	}
	if block {
		// Not otherwise: "f {" would turn f into a composite literal.
		suffixes = append(suffixes, string(closers)+" {", string(closers)+" {}")
	}
	for _, suffix := range suffixes {
		if suffix == "" {
			continue
		}
		t := text[:end] + suffix + text[end:]
		if n := parseErrors(t); n < bestErrs {
			best, bestErrs = t, n
			if n == 0 {
				break
			}
		}
	}
	return best
}

func parseErrors(src string) int {
	_, err := parser.ParseFile(token.NewFileSet(), "", src, parser.AllErrors|parser.SkipObjectResolution)
	if list, ok := err.(scanner.ErrorList); ok {
		return len(list)
	}
	if err != nil {
		return 1
	}
	return 0
}

func isNumeric(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsNumeric != 0
}

func isIndexable(t types.Type) bool {
	switch t := deref(t).Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
		return true
	case *types.Basic:
		return t.Info()&types.IsString != 0
	}
	return false
}

// isRangeable reports whether a range loop can iterate over a value of type t.
func isRangeable(t types.Type) bool {
	switch t := deref(t).Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map, *types.Chan:
		return true
	case *types.Basic:
		return t.Info()&types.IsString != 0 // ints too, but gopls doesn't offer them
	case *types.Signature:
		// An iterator: func(yield func(...) bool).
		if t.Params().Len() != 1 || t.Results().Len() != 0 {
			return false
		}
		yield, ok := t.Params().At(0).Type().Underlying().(*types.Signature)
		return ok && yield.Results().Len() == 1 && types.Identical(yield.Results().At(0).Type().Underlying(), types.Typ[types.Bool])
	}
	return false
}

func isNillable(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
		return true
	}
	return false
}

func isChan(t types.Type) bool {
	_, ok := t.Underlying().(*types.Chan)
	return ok
}

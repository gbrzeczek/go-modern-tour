package lsplite

import (
	"go/ast"
	"go/types"
	"strings"
	"unicode/utf16"

	"golang.org/x/tools/go/ast/astutil"
)

// SignatureHelp is the result of textDocument/signatureHelp.
type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

type SignatureInformation struct {
	Label           string                 `json:"label"`
	Documentation   *MarkupContent         `json:"documentation,omitempty"`
	Parameters      []ParameterInformation `json:"parameters"`
	ActiveParameter int                    `json:"activeParameter"`
}

// ParameterInformation labels a parameter by its [start, end) offsets in
// the signature label, in UTF-16 code units.
type ParameterInformation struct {
	Label [2]int `json:"label"`
}

type MarkupContent struct {
	Kind  string `json:"kind"` // "markdown" or "plaintext"
	Value string `json:"value"`
}

// SignatureHelpAt returns the signature of the call enclosing byte offset
// off of src, or nil when the cursor is not inside a call's parentheses.
// docs, if non-nil, supplies documentation for the called object.
func SignatureHelpAt(src string, off int, imp types.Importer, last *Analysis, docs func(*Analysis, types.Object) string) *SignatureHelp {
	a, call, obj := callAt(src, off, imp, last)
	if call == nil {
		return nil
	}
	pos := a.Fset.File(a.File.Pos()).Pos(off)
	text := a.Src
	var label string
	var params []string // each "name type", as in the label
	var variadic bool
	paramsAt := 0 // where the parameters start in label
	if b, ok := obj.(*types.Builtin); ok {
		sig, ok := builtinSignatures[b.Name()]
		if !ok || b.Pkg() != nil {
			return nil
		}
		label, params, variadic = builtinLabel(b.Name(), sig)
		paramsAt = len(b.Name()) + 1
	} else {
		tv, ok := a.Info.Types[call.Fun]
		if !ok || tv.IsType() || tv.Type == nil {
			return nil // a conversion, or nothing known
		}
		sig, ok := tv.Type.Underlying().(*types.Signature)
		if !ok {
			return nil
		}
		name := "func"
		if obj != nil {
			name = obj.Name()
		}
		qual := types.RelativeTo(a.Pkg)
		label, params = signatureLabel(name, sig, qual)
		paramsAt = strings.Index(label, "("+strings.Join(params, ", ")+")") + 1
		variadic = sig.Variadic()
	}

	// The argument the cursor is in: the first one ending at or after it,
	// or the next one after a comma.
	active := len(call.Args)
	for i, arg := range call.Args {
		if pos <= arg.End() {
			active = i
			break
		}
	}
	if active == len(call.Args) && active > 0 {
		end := a.offset(call.Args[active-1].End())
		if !strings.Contains(text[end:off], ",") {
			active--
		}
	}
	if variadic && active >= len(params) {
		active = len(params) - 1
	}
	info := SignatureInformation{Label: label, Parameters: []ParameterInformation{}, ActiveParameter: active}
	// Parameter offsets in UTF-16 units, found in order in the label.
	at := paramsAt
	for _, p := range params {
		i := strings.Index(label[at:], p) + at
		start := utf16Len(label[:i])
		info.Parameters = append(info.Parameters, ParameterInformation{Label: [2]int{start, start + utf16Len(p)}})
		at = i + len(p)
	}
	if docs != nil && obj != nil {
		if d := docs(a, obj); d != "" {
			info.Documentation = &MarkupContent{Kind: "markdown", Value: d}
		}
	}
	return &SignatureHelp{Signatures: []SignatureInformation{info}, ActiveParameter: active}
}

// callAt finds the innermost call whose parentheses hold byte offset off of
// src, and the function object it calls (nil for a function value without
// one, e.g. a call of a func literal). The text is repaired as for
// completion when the line is unfinished.
func callAt(src string, off int, imp types.Importer, last *Analysis) (*Analysis, *ast.CallExpr, types.Object) {
	if imp == nil {
		return nil, nil, nil
	}
	off = min(max(off, 0), len(src))
	// Mid-edit recovery: close the brackets the unfinished line left open
	// (f(a, | → f(a, )). The text before the cursor is unchanged.
	text := repairLine(src, off, off)
	a := last
	if a == nil || a.Src != text || a.Info == nil {
		a = Check(text, imp)
	}
	if a.File == nil || a.Info == nil {
		return nil, nil, nil
	}
	tf := a.Fset.File(a.File.Pos())
	if tf == nil {
		return nil, nil, nil
	}
	pos := tf.Pos(off)
	path, _ := astutil.PathEnclosingInterval(a.File, pos, pos)
	var call *ast.CallExpr
	for _, n := range path {
		if c, ok := n.(*ast.CallExpr); ok && c.Lparen < pos && (pos <= c.Rparen || !c.Rparen.IsValid()) {
			call = c
			break
		}
		if _, ok := n.(*ast.FuncLit); ok {
			break // inside a function literal's body: not in the outer call's arguments
		}
	}
	if call == nil {
		return nil, nil, nil
	}
	var obj types.Object
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		obj = a.Info.Uses[f]
	case *ast.SelectorExpr:
		obj = a.Info.Uses[f.Sel]
	case *ast.IndexExpr: // f[T](...)
		obj = usedObject(a.Info, f.X)
	case *ast.IndexListExpr:
		obj = usedObject(a.Info, f.X)
	}
	return a, call, obj
}

func usedObject(info *types.Info, e ast.Expr) types.Object {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return info.Uses[e]
	case *ast.SelectorExpr:
		return info.Uses[e.Sel]
	}
	return nil
}

// signatureLabel formats name(p1 T1, p2 T2) R as gopls does, and returns the
// parameter texts.
func signatureLabel(name string, sig *types.Signature, qual types.Qualifier) (string, []string) {
	var params []string
	ps := sig.Params()
	for i := range ps.Len() {
		p := ps.At(i)
		t := types.TypeString(p.Type(), qual)
		if sig.Variadic() && i == ps.Len()-1 {
			if s, ok := p.Type().(*types.Slice); ok {
				t = "..." + types.TypeString(s.Elem(), qual)
			}
		}
		if p.Name() != "" && p.Name() != "_" {
			t = p.Name() + " " + t
		}
		params = append(params, t)
	}
	var b strings.Builder
	b.WriteString(name)
	if tps := sig.TypeParams(); tps.Len() > 0 {
		// Not instantiated (the arguments don't tell the types yet).
		b.WriteByte('[')
		for i := range tps.Len() {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(tps.At(i).Obj().Name() + " " + types.TypeString(tps.At(i).Constraint(), qual))
		}
		b.WriteByte(']')
	}
	b.WriteByte('(')
	b.WriteString(strings.Join(params, ", "))
	b.WriteByte(')')
	if r := sig.Results(); r.Len() > 0 {
		b.WriteByte(' ')
		named := r.At(0).Name() != ""
		if r.Len() > 1 || named {
			b.WriteByte('(')
		}
		for i := range r.Len() {
			if i > 0 {
				b.WriteString(", ")
			}
			if named {
				b.WriteString(r.At(i).Name() + " ")
			}
			b.WriteString(types.TypeString(r.At(i).Type(), qual))
		}
		if r.Len() > 1 || named {
			b.WriteByte(')')
		}
	}
	return b.String(), params
}

// builtinSignatures are the signatures from the builtin package's
// documentation ("Type" stands for any type), without the name.
var builtinSignatures = map[string]string{
	"append":  "(slice []Type, elems ...Type) []Type",
	"cap":     "(v Type) int",
	"clear":   "(t T)",
	"close":   "(c chan<- Type)",
	"complex": "(r, i FloatType) ComplexType",
	"copy":    "(dst, src []Type) int",
	"delete":  "(m map[Type]Type1, key Type)",
	"imag":    "(c ComplexType) FloatType",
	"len":     "(v Type) int",
	"make":    "(t Type, size ...IntegerType) Type",
	"max":     "(x T, y ...T) T",
	"min":     "(x T, y ...T) T",
	"new":     "(Type) *Type",
	"panic":   "(v any)",
	"print":   "(args ...Type)",
	"println": "(args ...Type)",
	"real":    "(c ComplexType) FloatType",
	"recover": "() any",
}

// builtinLabel splits a builtin's signature into its parameters, expanding
// grouped names (dst, src []Type → dst []Type, src []Type).
func builtinLabel(name, sig string) (string, []string, bool) {
	inner := sig[1:strings.IndexByte(sig, ')')]
	rest := sig[strings.IndexByte(sig, ')')+1:]
	var params []string
	var pending []string
	for _, p := range strings.Split(inner, ", ") {
		if p == "" {
			continue
		}
		if !strings.Contains(p, " ") && p != "Type" {
			pending = append(pending, p) // a name sharing the next type
			continue
		}
		if sp := strings.IndexByte(p, ' '); sp >= 0 && len(pending) > 0 {
			for _, n := range pending {
				params = append(params, n+p[sp:])
			}
			pending = nil
		}
		params = append(params, p)
	}
	label := name + "(" + strings.Join(params, ", ") + ")" + rest
	return label, params, strings.Contains(inner, "...")
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// signatureHelp serves textDocument/signatureHelp.
func (s *Server) signatureHelp(uri string, pos Position) *SignatureHelp {
	src := s.docs[uri]
	return SignatureHelpAt(src, OffsetOf(src, pos), s.importer(), s.analyses[uri], s.docFor)
}

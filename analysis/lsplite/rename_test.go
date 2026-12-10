package lsplite

import (
	"encoding/json"
	"go/format"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// renameAt renames the identifier at | in src to newName through
// Server.Handle and returns the edited source, or the error message.
func renameAt(t *testing.T, src, newName string) (string, string) {
	t.Helper()
	text, pos := cut(t, src)
	s := openServer(t, text)
	var res struct {
		Changes map[string][]TextEdit `json:"changes"`
	}
	r := call(t, s, "textDocument/rename", pos, map[string]any{"newName": newName}, &res)
	var resp struct {
		Error *rpcError `json:"error"`
	}
	json.Unmarshal([]byte(r), &resp)
	if resp.Error != nil {
		if resp.Error.Code != requestFailed {
			t.Errorf("error code %d, want %d", resp.Error.Code, requestFailed)
		}
		return "", resp.Error.Message
	}
	return applyEdits(text, res.Changes["file:///main.go"]), ""
}

func TestRename(t *testing.T) {
	tests := []struct {
		name, src, newName, want string
	}{
		{"local variable",
			"package main\n\nfunc main() {\n\tx| := 1\n\tx++\n\tprintln(x)\n}\n", "count",
			"package main\n\nfunc main() {\n\tcount := 1\n\tcount++\n\tprintln(count)\n}\n"},
		{"from a use",
			"package main\n\nfunc main() {\n\tx := 1\n\tprintln(x|)\n}\n", "y",
			"package main\n\nfunc main() {\n\ty := 1\n\tprintln(y)\n}\n"},
		{"function",
			"package main\n\nfunc add|(a, b int) int { return a + b }\n\nfunc main() { println(add(1, 2)) }\n", "sum",
			"package main\n\nfunc sum(a, b int) int { return a + b }\n\nfunc main() { println(sum(1, 2)) }\n"},
		{"field, in literals and selections",
			"package main\n\ntype P struct{ X|, Y int }\n\nfunc main() {\n\tp := P{X: 1}\n\tprintln(p.X, P{2, 3}.X)\n}\n", "Left",
			"package main\n\ntype P struct{ Left, Y int }\n\nfunc main() {\n\tp := P{Left: 1}\n\tprintln(p.Left, P{2, 3}.Left)\n}\n"},
		{"method",
			"package main\n\ntype T struct{}\n\nfunc (T) Hi|() string { return \"hi\" }\n\nfunc main() {\n\tf := T.Hi\n\tprintln(T{}.Hi(), f(T{}))\n}\n", "Hello",
			"package main\n\ntype T struct{}\n\nfunc (T) Hello() string { return \"hi\" }\n\nfunc main() {\n\tf := T.Hello\n\tprintln(T{}.Hello(), f(T{}))\n}\n"},
		{"type",
			"package main\n\ntype T| int\n\nfunc main() {\n\tvar t T = T(1)\n\tprintln(t)\n}\n", "Num",
			"package main\n\ntype Num int\n\nfunc main() {\n\tvar t Num = Num(1)\n\tprintln(t)\n}\n"},
		{"embedded type renames the field too",
			"package main\n\ntype Base| struct{ ID int }\n\ntype Derived struct {\n\tBase\n\tName string\n}\n\nfunc main() {\n\td := Derived{Base: Base{1}}\n\tprintln(d.Base.ID, d.ID)\n}\n", "Core",
			"package main\n\ntype Core struct{ ID int }\n\ntype Derived struct {\n\tCore\n\tName string\n}\n\nfunc main() {\n\td := Derived{Core: Core{1}}\n\tprintln(d.Core.ID, d.ID)\n}\n"},
		{"embedded field renames the type",
			"package main\n\ntype Base struct{ ID int }\n\ntype Derived struct{ *Base }\n\nfunc main() {\n\td := Derived{&Base{1}}\n\tprintln(d.Ba|se.ID)\n}\n", "Core",
			"package main\n\ntype Core struct{ ID int }\n\ntype Derived struct{ *Core }\n\nfunc main() {\n\td := Derived{&Core{1}}\n\tprintln(d.Core.ID)\n}\n"},
		{"interface method renames the implementations",
			"package main\n\ntype Shape interface{ Area|() float64 }\n\ntype Sq struct{ s float64 }\n\nfunc (q Sq) Area() float64 { return q.s * q.s }\n\ntype Other struct{}\n\nfunc (Other) Area() int { return 0 }\n\nfunc main() {\n\tvar s Shape = Sq{2}\n\tprintln(s.Area(), Sq{1}.Area(), Other{}.Area())\n}\n", "Size",
			"package main\n\ntype Shape interface{ Size() float64 }\n\ntype Sq struct{ s float64 }\n\nfunc (q Sq) Size() float64 { return q.s * q.s }\n\ntype Other struct{}\n\nfunc (Other) Area() int { return 0 }\n\nfunc main() {\n\tvar s Shape = Sq{2}\n\tprintln(s.Size(), Sq{1}.Size(), Other{}.Area())\n}\n"},
		{"implementation's method renames the interface's",
			"package main\n\ntype Shape interface{ Area() float64 }\n\ntype Sq struct{ s float64 }\n\nfunc (q *Sq) Area|() float64 { return q.s * q.s }\n\nfunc main() {\n\tvar s Shape = &Sq{2}\n\tprintln(s.Area())\n}\n", "Size",
			"package main\n\ntype Shape interface{ Size() float64 }\n\ntype Sq struct{ s float64 }\n\nfunc (q *Sq) Size() float64 { return q.s * q.s }\n\nfunc main() {\n\tvar s Shape = &Sq{2}\n\tprintln(s.Size())\n}\n"},
		{"generic type's method",
			"package main\n\ntype List[T any] struct{ items []T }\n\nfunc (l *List[T]) Push|(v T) { l.items = append(l.items, v) }\n\nfunc main() {\n\tvar l List[int]\n\tl.Push(1)\n}\n", "Add",
			"package main\n\ntype List[T any] struct{ items []T }\n\nfunc (l *List[T]) Add(v T) { l.items = append(l.items, v) }\n\nfunc main() {\n\tvar l List[int]\n\tl.Add(1)\n}\n"},
		{"type switch variable",
			"package main\n\nfunc main() {\n\tvar v any = 1\n\tswitch x| := v.(type) {\n\tcase int:\n\t\tprintln(x + 1)\n\tcase string:\n\t\tprintln(x)\n\t}\n}\n", "val",
			"package main\n\nfunc main() {\n\tvar v any = 1\n\tswitch val := v.(type) {\n\tcase int:\n\t\tprintln(val + 1)\n\tcase string:\n\t\tprintln(val)\n\t}\n}\n"},
		{"import gets a name",
			"package main\n\nimport \"strings\"\n\nfunc main() { println(str|ings.ToUpper(\"a\")) }\n", "str",
			"package main\n\nimport str \"strings\"\n\nfunc main() { println(str.ToUpper(\"a\")) }\n"},
		{"import name dropped",
			"package main\n\nimport s \"strings\"\n\nfunc main() { println(s|.ToUpper(\"a\")) }\n", "strings",
			"package main\n\nimport \"strings\"\n\nfunc main() { println(strings.ToUpper(\"a\")) }\n"},
		{"label",
			"package main\n\nfunc main() {\nouter|:\n\tfor {\n\t\tbreak outer\n\t}\n}\n", "done",
			"package main\n\nfunc main() {\ndone:\n\tfor {\n\t\tbreak done\n\t}\n}\n"},
		{"UTF-16 positions",
			"package main\n\nfunc main() {\n\ts := \"🌍\"; hé|llo := 1\n\tprintln(s, héllo)\n}\n", "x",
			"package main\n\nfunc main() {\n\ts := \"🌍\"; x := 1\n\tprintln(s, x)\n}\n"},
		{"shadowing elsewhere is fine",
			"package main\n\nfunc f() { y := 1; println(y) }\n\nfunc main() {\n\tx| := 2\n\tprintln(x)\n}\n", "y",
			"package main\n\nfunc f() { y := 1; println(y) }\n\nfunc main() {\n\ty := 2\n\tprintln(y)\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renameAt(t, tt.src, tt.newName)
			if err != "" {
				t.Fatalf("unexpected error: %s", err)
			}
			if got != tt.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tt.want)
			}
			if a := Check(got, testImporter(t)); len(a.Diagnostics) > 0 {
				t.Errorf("result does not check: %v", a.Diagnostics)
			}
			if f, err := format.Source([]byte(got)); err != nil || string(f) != got && tt.name != "UTF-16 positions" {
				t.Logf("note: not gofmt-formatted:\n%s", f)
			}
		})
	}
}

func TestRenameConflicts(t *testing.T) {
	tests := []struct {
		name, src, newName, want string // want: a substring of the error
	}{
		{"not an identifier", "package main\n\nfunc main() { x| := 1; println(x) }\n", "1x", "not a valid identifier"},
		{"keyword", "package main\n\nfunc main() { x| := 1; println(x) }\n", "func", "not a valid identifier"},
		{"blank", "package main\n\nfunc main() { x| := 1; println(x) }\n", "_", "blank identifier"},
		{"built-in", "package main\n\nfunc main() { println(le|n(\"a\")) }\n", "size", "built-in len"},
		{"other package", "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Prin|tln() }\n", "Say", "declared in package fmt"},
		{"main", "package main\n\nfunc ma|in() {}\n", "start", "main function"},
		{"nothing there", "package main\n\nfunc main() {| }\n", "x", "no identifier"},
		{"same scope", "package main\n\nfunc main() {\n\tx|, y := 1, 2\n\tprintln(x, y)\n}\n", "y",
			"variable y (line 4) is already declared in the same scope"},
		{"package scope", "package main\n\nvar total = 0\n\nfunc add|() {}\n\nfunc main() { add(); println(total) }\n", "total",
			"variable total (line 3) is already declared"},
		{"import", "package main\n\nimport \"strings\"\n\nfunc up|(s string) string { return strings.ToUpper(s) }\n\nfunc main() { println(up(\"a\")) }\n", "strings",
			"conflict with import strings"},
		{"shadowed: the new name is declared in an inner scope",
			"package main\n\nfunc main() {\n\tx| := 1\n\t{\n\t\ty := 2\n\t\tprintln(x, y)\n\t}\n}\n", "y",
			"the reference on line 7 would refer to variable y (line 6) instead"},
		{"shadowed: package-level name, local of the new name",
			"package main\n\nfunc helper|() int { return 1 }\n\nfunc main() {\n\tcount := 2\n\tprintln(count + helper())\n}\n", "count",
			"the reference on line 7 would refer to variable count (line 6) instead"},
		{"hides: an outer name used inside the renamed one's scope",
			"package main\n\nfunc main() {\n\ty := 1\n\t{\n\t\tx| := 2\n\t\tprintln(x, y)\n\t}\n}\n", "y",
			"it would hide variable y (line 4), referenced on line 7"},
		{"hides: a package-level name used where the local is in scope",
			"package main\n\nvar limit = 10\n\nfunc main() {\n\tn| := 1\n\tprintln(n, limit)\n}\n", "limit",
			"it would hide variable limit (line 3), referenced on line 7"},
		{"field collision", "package main\n\ntype P struct{ X|, Y int }\n\nfunc main() { println(P{}.X) }\n", "Y",
			"P already has field Y"},
		{"field and method collision", "package main\n\ntype P struct{ X| int }\n\nfunc (P) Len() int { return 0 }\n\nfunc main() { println(P{}.X) }\n", "Len",
			"P already has method Len"},
		{"method and field collision", "package main\n\ntype P struct{ X int }\n\nfunc (P) Len|() int { return 0 }\n\nfunc main() { println(P{}.Len()) }\n", "X",
			"P already has field X"},
		{"promoted field collision", "package main\n\ntype Base struct{ ID int }\n\ntype D struct {\n\tBase\n\tName| string\n}\n\nfunc main() { println(D{}.Name, D{}.ID) }\n", "ID",
			"D already has field ID"},
		{"embedded field collision", "package main\n\ntype Base struct{ ID int }\n\ntype D struct {\n\tBase\n\tName string\n}\n\nfunc main() { println(D{}.Ba|se.ID, D{}.Name) }\n", "Name",
			"cannot rename field Base to Name: D already has field Name"},
		{"embedded type from another package", "package main\n\nimport \"strings\"\n\ntype B struct{ strings.Builder }\n\nfunc main() { var b B; b.Buil|der.Reset() }\n", "SB",
			"declared in another package"},
		{"breaks an interface of another package", "package main\n\nimport \"fmt\"\n\ntype T struct{}\n\nfunc (T) Str|ing() string { return \"t\" }\n\nvar _ fmt.Stringer = T{}\n\nfunc main() {}\n", "Name",
			"T does not implement fmt.Stringer"},
		{"breaks the error interface", "package main\n\ntype E struct{}\n\nfunc (E) Err|or() string { return \"e\" }\n\nfunc f() error { return E{} }\n\nfunc main() { println(f()) }\n", "Message",
			"E does not implement error"},
		{"label collision", "package main\n\nfunc main() {\na|:\n\tfor {\n\t\tbreak a\n\t}\nb:\n\tfor {\n\t\tbreak b\n\t}\n}\n", "b",
			"already declared"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renameAt(t, tt.src, tt.newName)
			if err == "" {
				t.Fatalf("no error; result:\n%s", got)
			}
			if !strings.Contains(err, tt.want) {
				t.Errorf("error %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestPrepareRename(t *testing.T) {
	text, pos := cut(t, "package main\n\nfunc main() {\n\tcou|nt := 1\n\tprintln(count)\n}\n")
	s := openServer(t, text)
	var res struct {
		Range       Range  `json:"range"`
		Placeholder string `json:"placeholder"`
	}
	call(t, s, "textDocument/prepareRename", pos, nil, &res)
	if res.Placeholder != "count" || res.Range.Start != (Position{Line: 3, Character: 1}) || res.Range.End != (Position{Line: 3, Character: 6}) {
		t.Errorf("got %+v", res)
	}
	text, pos = cut(t, "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Pri|ntln() }\n")
	s = openServer(t, text)
	if r := call(t, s, "textDocument/prepareRename", pos, nil, nil); !strings.Contains(r, "declared in package fmt") {
		t.Errorf("want an error, got %s", r)
	}
	// Syntax errors: refused.
	text, pos = cut(t, "package main\n\nfunc main() {\n\tx| := \n}\n")
	s = openServer(t, text)
	if r := call(t, s, "textDocument/rename", pos, map[string]any{"newName": "y"}, nil); !strings.Contains(r, "syntax errors") {
		t.Errorf("want an error, got %s", r)
	}
	if r := New(func(string) {}).Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(r, `"renameProvider":{"prepareProvider":true}`) {
		t.Errorf("renameProvider not advertised: %s", r)
	}
}

// TestRenameEveryIdentifier renames each identifier of the corpus programs
// to a fresh name: it must succeed (no false conflicts) and the result must
// check clean. The exception: methods another package's interface needs
// (Error for error), which must be refused for that reason. With TOUR_DIR
// set, the real Tour's programs too.
func TestRenameEveryIdentifier(t *testing.T) {
	imp := testImporter(t)
	files, _ := filepath.Glob("testdata/valid/*.go")
	lessons, _ := filepath.Glob("../../web/src/content/code/*/*.go")
	files = append(files, lessons...)
	if dir := os.Getenv("TOUR_DIR"); dir != "" {
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".go") {
				files = append(files, path)
			}
			return err
		})
	}
	n, refused := 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		a := Check(src, imp)
		if len(a.Diagnostics) > 0 {
			continue // a Tour exercise left unfinished on purpose
		}
		for id, obj := range a.Info.Defs {
			if obj == nil || obj.Pkg() != a.Pkg || id.Name == "_" || id.Name == "main" || id.Name == "init" {
				continue
			}
			if _, ok := obj.(*types.PkgName); ok {
				continue
			}
			newName := id.Name + "Zz"
			edits, err := Rename(a, a.offset(id.Pos()), newName, imp)
			if err != nil {
				v, isVar := obj.(*types.Var)
				embeddedForeign := isVar && v.Embedded() && strings.Contains(err.Error(), "declared in")
				if strings.Contains(err.Error(), "does not implement") || embeddedForeign {
					refused++
					continue
				}
				t.Errorf("%s: renaming %s at %v: %v", f, id.Name, a.Fset.Position(id.Pos()), err)
				continue
			}
			out := applyEdits(src, edits)
			if d := Check(out, imp).Diagnostics; len(d) > 0 {
				t.Errorf("%s: renaming %s: result has errors: %v", f, id.Name, d)
			}
			n++
		}
	}
	t.Logf("%d renames, %d refused", n, refused)
	if n < 50 {
		t.Errorf("only %d renames", n)
	}
}

// BenchmarkRename renames a type used throughout a Tour-sized program (one
// extra type check of the result).
func BenchmarkRename(b *testing.B) {
	src, err := os.ReadFile("testdata/valid/tour.go")
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	imp, err := NewImporter(data)
	if err != nil {
		b.Fatal(err)
	}
	a := Check(string(src), imp)
	off := strings.Index(a.Src, "type Image") + len("type ")
	if _, err := Rename(a, off, "Picture", imp); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		Rename(a, off, "Picture", imp)
	}
}

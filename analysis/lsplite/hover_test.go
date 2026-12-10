package lsplite

import (
	"encoding/json"
	"fmt"
	"go/types"
	"os"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/types/objectpath"

	"go-modernized-tour/analysis/docindex"
)

const hoverSrc = `package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"golang.org/x/tour/pic"
)

// T is a thing. See [greet], [T.Hello] and [strings.Builder].
type T struct {
	// Name is the name.
	Name string
	age  int // in years
}

// Hello says hello.
func (T) Hello() string { return "hi" }

func greet(t T) string { return t.Name }

// Answers groups constants.
const (
	// Answer is 42.
	Answer = 42
	Other  = 1
)

func héllo() {}

func main() {
	var b strings.Builder
	b.WriteString("x")
	x := 1
	var r *http.Request
	var e error
	fmt.Println(greet(T{}), len("a"), math.Pi, x, r.Method, e, Answer, Other)
	héllo()
	pic.Show(nil)
	// a comment
}
`

// hoverAt hovers word inside the first occurrence of ctx in hoverSrc, one
// byte into it.
func hoverAt(t *testing.T, s *Server, ctx, word string) *Hover {
	t.Helper()
	c, w := strings.Index(hoverSrc, ctx), strings.Index(ctx, word)
	if c < 0 || w < 0 {
		t.Fatalf("%q in %q not found", word, ctx)
	}
	off := c + w
	var h *Hover
	call(t, s, "textDocument/hover", PositionOf(hoverSrc, off+1), nil, &h)
	return h
}

func TestHover(t *testing.T) {
	s := openServer(t, hoverSrc)
	tests := []struct {
		ctx, word string
		want      []string // substrings of the Markdown, in order
		not       []string
	}{
		{"fmt.Println(greet", "Println", []string{"```go\nfunc fmt.Println(a ...any) (n int, err error)\n```",
			"Println formats using the default formats",
			"[`fmt.Println` on pkg.go.dev](https://pkg.go.dev/fmt#Println)"}, nil},
		{"b.WriteString", "WriteString", []string{"func (*strings.Builder) WriteString(s string) (int, error)",
			"WriteString appends the contents of s to b's buffer",
			"(https://pkg.go.dev/strings#Builder.WriteString)"}, nil},
		{"var b strings.Builder", "Builder", []string{"type Builder struct {\n\t// contains filtered or unexported fields\n}",
			"func (*Builder) WriteString(s string) (int, error)",
			"A Builder is used to efficiently build a string using [Builder.Write](https://pkg.go.dev/strings#Builder.Write) methods", "(https://pkg.go.dev/strings#Builder)"},
			[]string{"addr"}},
		{"r.Method", "Method", []string{"field Method string", "Method specifies the HTTP method",
			"(https://pkg.go.dev/net/http#Request.Method)"}, nil},
		{"fmt.Println(greet", "fmt", []string{"package fmt // import \"fmt\"", "Package fmt implements formatted I/O",
			"(https://pkg.go.dev/fmt)"}, nil},
		{"\t\"strings\"\n", `"strings"`, []string{"package strings // import \"strings\"", "Package strings implements"}, nil},
		{"len(\"a\")", "len", []string{"func len(v Type) int", "The len built-in function returns the length of v",
			"(https://pkg.go.dev/builtin#len)"}, nil},
		{"var e error", "error", []string{"type error interface {\n\tError() string\n}", "The error built-in interface type"}, nil},
		{"math.Pi", "Pi", []string{"const math.Pi untyped float = 3.14159", "(https://pkg.go.dev/math#Pi)"}, nil},
		{"pic.Show", "Show", []string{"func pic.Show(f func(dx int, dy int) [][]uint8)", "(https://pkg.go.dev/golang.org/x/tour/pic#Show)"}, nil},
		// The user's own code: docs from the syntax tree, no link.
		{"type T struct", "T", []string{"type T struct {\n\tName string\n\tage  int\n}\n\nfunc (T) Hello() string",
			"T is a thing. See \\[greet], T.Hello and [strings.Builder](https://pkg.go.dev/strings#Builder)."},
			[]string{"pkg.go.dev/main", "on pkg.go.dev"}},
		{"\tName string", "Name", []string{"field Name string", "Name is the name."}, nil},
		{"\tage  int", "age", []string{"field age int", "in years"}, nil},
		{"func (T) Hello", "Hello", []string{"func (T) Hello() string", "Hello says hello."}, nil},
		{"fmt.Println(greet", "greet", []string{"func greet(t T) string\n```"}, []string{"\n\n"}},
		{"Answer, Other)", "Answer", []string{"const Answer untyped int = 42", "Answer is 42."}, nil},
		{"Answer, Other)", "Other", []string{"const Other untyped int = 1", "Answers groups constants."}, nil},
		{"math.Pi, x,", "x", []string{"```go\nvar x int\n```"}, []string{"\n\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.ctx, func(t *testing.T) {
			h := hoverAt(t, s, tt.ctx, tt.word)
			if h == nil {
				t.Fatal("no hover")
			}
			md := h.Contents.Value
			at := 0
			for _, w := range tt.want {
				i := strings.Index(md[at:], w)
				if i < 0 {
					t.Fatalf("missing %q (in order) in:\n%s", w, md)
				}
				at += i + len(w)
			}
			for _, w := range tt.not {
				if strings.Contains(md, w) {
					t.Errorf("unexpected %q in:\n%s", w, md)
				}
			}
		})
	}
}

func TestHoverRangeAndNothing(t *testing.T) {
	s := openServer(t, hoverSrc)
	// The range is the identifier's, in UTF-16 units.
	h := hoverAt(t, s, "\théllo()", "héllo")
	off := strings.Index(hoverSrc, "\théllo()") + 1
	if h == nil || h.Range == nil || h.Range.Start != PositionOf(hoverSrc, off) || h.Range.End != PositionOf(hoverSrc, off+len("héllo")) {
		t.Fatalf("range %+v, want %v-%v", h, PositionOf(hoverSrc, off), PositionOf(hoverSrc, off+len("héllo")))
	}
	if h.Range.End.Character-h.Range.Start.Character != 5 {
		t.Errorf("héllo is 5 UTF-16 units, got %+v", h.Range)
	}
	// Nothing on keywords, punctuation and comments.
	for _, w := range []string{"func main", "{\n\tvar b", "a comment"} {
		if h := hoverAt(t, s, w, w[:1]); h != nil {
			t.Errorf("%q: unexpected hover %q", w, h.Contents.Value)
		}
	}
}

func TestHoverDocsOnDemand(t *testing.T) {
	text, pos := cut(t, "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Pri|ntln()\n}\n")
	s := openServer(t, text)
	msg := `{"jsonrpc":"2.0","id":3,"method":"textDocument/hover","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":` +
		strconv.Itoa(pos.Line) + `,"character":` + strconv.Itoa(pos.Character) + `}}}`
	// Without the doc file: the signature only.
	r := s.Handle(msg)
	if !strings.Contains(r, "func fmt.Println") || strings.Contains(r, "default formats") {
		t.Fatalf("before docs: %s", r)
	}
	if got := s.DocsNeeded(msg); got != "fmt" {
		t.Fatalf("DocsNeeded = %q, want fmt", got)
	}
	if got := s.DocsNeeded(msg); got != "" {
		t.Errorf("asked twice for %q", got)
	}
	if err := s.SetDocs(testDocs[docindex.FileName("fmt")]); err != nil {
		t.Fatal(err)
	}
	if r := s.Handle(msg); !strings.Contains(r, "default formats") {
		t.Errorf("after docs: %s", r)
	}
	// The capability is advertised.
	if r := New(func(string) {}).Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(r, `"hoverProvider":true`) {
		t.Errorf("hoverProvider not advertised: %s", r)
	}
}

func TestSignatureHelpDocs(t *testing.T) {
	sh := signatureAt(t, "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Printf(|)\n}\n")
	if sh == nil || sh.Signatures[0].Documentation == nil || !strings.Contains(sh.Signatures[0].Documentation.Value, "Printf formats according to a format specifier") {
		t.Fatalf("no docs: %+v", sh)
	}
	// The user's own function: from the syntax tree.
	sh = signatureAt(t, "package main\n\n// add adds.\nfunc add(a, b int) int { return a + b }\n\nfunc main() {\n\t_ = add(1, |)\n}\n")
	if sh == nil || sh.Signatures[0].Documentation == nil || sh.Signatures[0].Documentation.Value != "add adds." {
		t.Fatalf("no docs: %+v", sh)
	}
}

// TestDocKeysResolve checks that every doc key names an object of the
// package decoded from the type data, so the keys computed on the
// source-checked packages at build time agree with the browser's types.
func TestDocKeysResolve(t *testing.T) {
	imp := testImporter(t)
	n := 0
	for name, data := range testDocs {
		p, err := docindex.Read(data)
		if err != nil {
			t.Fatal(name, err)
		}
		if p.Path == docindex.Builtin || p.Path == "unsafe" {
			continue
		}
		pkg, err := imp.Import(p.Path)
		if err != nil {
			t.Fatal(err)
		}
		for key := range p.Docs {
			if key == "" {
				continue
			}
			obj, err := objectpath.Object(pkg, objectpath.Path(key))
			if err != nil {
				t.Errorf("%s: %s: %v", p.Path, key, err)
				continue
			}
			if back, _ := objectpath.For(obj); string(back) != key {
				t.Errorf("%s: %s resolves to %v, whose path is %s", p.Path, key, obj, back)
			}
			n++
		}
	}
	if n < 2000 {
		t.Errorf("only %d documented objects", n)
	}
}

// TestHoverEveryOffset hovers at every offset of a program to catch panics.
func TestHoverEveryOffset(t *testing.T) {
	b, err := os.ReadFile("testdata/valid/modern.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	a := Check(src, testImporter(t))
	noDocs := func(*Analysis, types.Object) string { return "" }
	for off := 0; off <= len(src); off++ {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("offset %d (%v): panic: %v", off, PositionOf(src, off), p)
				}
			}()
			HoverAt(a, off, noDocs)
		}()
	}
}

// BenchmarkHover measures didChange + hover on a Tour-sized program with the
// doc file loaded, as the editor sends them.
func BenchmarkHover(b *testing.B) {
	src, err := os.ReadFile("testdata/valid/tour.go")
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	docs, err := os.ReadFile("../../web/src/lsp/docs/fmt.json")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	s := New(func(string) {})
	if err := s.SetTypeData(data); err != nil {
		b.Fatal(err)
	}
	if err := s.SetDocs(docs); err != nil {
		b.Fatal(err)
	}
	text := string(src)
	change, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange",
		"params": map[string]any{"textDocument": map[string]any{"uri": "file:///main.go"},
			"contentChanges": []map[string]any{{"text": text}}}})
	pos := PositionOf(text, strings.Index(text, "fmt.Println")+5)
	req := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/hover","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":%d,"character":%d}}}`, pos.Line, pos.Character)
	s.Handle(string(change))
	if r := s.Handle(req); !strings.Contains(r, "default formats") {
		b.Fatalf("unexpected response %s", r)
	}
	b.Run("hover", func(b *testing.B) {
		for range b.N {
			s.Handle(req)
		}
	})
	b.Run("didChange+hover", func(b *testing.B) {
		for range b.N {
			s.Handle(string(change))
			s.Handle(req)
		}
	})
}

// TestCompletionDocs: the first items carry the first paragraph of their
// docs, but only from doc files already loaded; DocsPrefetch lists the
// imported packages' files to load in the background.
func TestCompletionDocs(t *testing.T) {
	text, pos := cut(t, "package main\n\nimport \"fmt\"\n\n// greet says hello.\n//\n// More detail.\nfunc greet() {}\n\nfunc main() {\n\tfmt.Pri|\n\tgre\n}\n")
	s := openServer(t, text)
	var list CompletionList
	call(t, s, "textDocument/completion", pos, nil, &list)
	if len(list.Items) == 0 {
		t.Fatal("no items")
	}
	for _, it := range list.Items {
		if it.Documentation != nil {
			t.Fatalf("%s has docs before fmt's doc file is loaded: %+v", it.Label, it.Documentation)
		}
	}
	if got := s.DocsPrefetch(); strings.Join(got, ",") != "builtin,fmt" {
		t.Fatalf("DocsPrefetch = %q, want builtin and fmt", got)
	}
	if got := s.DocsPrefetch(); len(got) != 0 {
		t.Errorf("DocsPrefetch listed %q again", got)
	}
	for _, path := range []string{"fmt", docindex.Builtin} {
		if err := s.SetDocs(testDocs[docindex.FileName(path)]); err != nil {
			t.Fatal(err)
		}
	}
	raw := call(t, s, "textDocument/completion", pos, nil, &list)
	withDocs := 0
	for i, it := range list.Items {
		if it.Documentation == nil {
			continue
		}
		withDocs++
		if i >= maxDocItems {
			t.Errorf("item %d (%s) has docs", i, it.Label)
		}
		if it.Documentation.Kind != "markdown" || strings.Contains(it.Documentation.Value, "\n\n") || len(it.Documentation.Value) > maxDocLen+4 {
			t.Errorf("%s: not a short synopsis: %q", it.Label, it.Documentation.Value)
		}
	}
	if list.Items[0].Label != "Print" || list.Items[0].Documentation == nil ||
		!strings.HasPrefix(list.Items[0].Documentation.Value, "Print formats using the default formats") {
		t.Errorf("first item: %+v", list.Items[0])
	}
	if withDocs < 3 {
		t.Errorf("only %d items with docs", withDocs)
	}
	if len(raw) > 16000 {
		t.Errorf("response is %d bytes", len(raw))
	}

	// The user's own function: its doc comment's first paragraph.
	text, pos = cut(t, "package main\n\n// greet says hello.\n//\n// More detail.\nfunc greet() {}\n\nfunc main() {\n\tgre|\n}\n")
	s = openServer(t, text)
	call(t, s, "textDocument/completion", pos, nil, &list)
	if len(list.Items) == 0 || list.Items[0].Label != "greet" || list.Items[0].Documentation == nil || list.Items[0].Documentation.Value != "greet says hello." {
		t.Errorf("user docs: %+v", list.Items)
	}
}

func TestSynopsis(t *testing.T) {
	long := strings.Repeat("word ", 200)
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"One.\n\nTwo.", "One."},
		{"  Line one\nline two.\n", "Line one\nline two."},
		{long, strings.TrimSpace(long[:maxDocLen-1]) + " …"},
		{strings.Repeat("é", 400), strings.Repeat("é", maxDocLen/2) + " …"},
	} {
		if got := synopsis(c.in); got != c.want {
			t.Errorf("synopsis(%.20q) = %.40q…, want %.40q…", c.in, got, c.want)
		}
	}
}
